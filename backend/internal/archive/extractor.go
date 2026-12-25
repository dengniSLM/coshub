package archive

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/dengniSLM/coshub/backend/internal/scanner"
	"github.com/dengniSLM/coshub/backend/internal/store"
)

const (
	// StagingDirName 为媒体源卷下的隐藏隔离沙箱目录（以 . 开头，扫描器自动忽略，同卷 os.Rename 零拷贝）
	StagingDirName = ".coshub_staging"
	maxExtractDepth = 3
)

// ErrNeedPassword 表示密码本与候选密码全部未命中加密归档包
var ErrNeedPassword = errors.New("需要正确的解压密码")

// ExtractOptions 控制单次归档包解压行为
type ExtractOptions struct {
	OverridePassword string
	SavePassword     bool
	DeleteSource     bool
	OnLayerProgress  func(layer int, detail string)
}

// ExtractOutcome 记录单个归档包完整双层/多层解压与治理结果
type ExtractOutcome struct {
	LayersExtracted  int
	MediaExtracted   int
	JunkRemoved      int
	JunkFreedBytes   int64
	SourceDeleted    bool
	SourceFreedBytes int64
	ExtractedRelDirs []string
	MatchedPasswords []string
	DurationMs       int64
}

// Extractor 封装基于 7zz 的多层防重名隔离解压、垃圾直删与同卷原子落盘引擎
type Extractor struct {
	mediaRoot string
	bin7zz    string
	logger    *slog.Logger
	commitMu  sync.Mutex // 保护多并发任务同时向同一目标父目录落盘与删除源包时的毫秒级临界区
}

// NewExtractor 创建归档解压引擎
func NewExtractor(mediaRoot string, logger *slog.Logger) *Extractor {
	bin := "7zz"
	if _, err := exec.LookPath("7zz"); err != nil {
		if _, err7z := exec.LookPath("7z"); err7z == nil {
			bin = "7z"
		}
	}
	return &Extractor{
		mediaRoot: filepath.Clean(mediaRoot),
		bin7zz:    bin,
		logger:    logger,
	}
}

// CleanStaleStaging 在服务启动时清理可能因异常断电残留的临时解压沙箱目录
func (e *Extractor) CleanStaleStaging() {
	if e.mediaRoot == "" || e.mediaRoot == "/" {
		return
	}
	stagingRoot := filepath.Join(e.mediaRoot, StagingDirName)
	if err := os.RemoveAll(stagingRoot); err != nil && e.logger != nil {
		e.logger.Warn("清理残留解压沙箱目录失败", "path", stagingRoot, "error", err)
	}
}

// Extract 执行单个归档包的多层递归试密解压、垃圾剔除、防套娃落盘与源包安全清理
func (e *Extractor) Extract(
	ctx context.Context,
	pkg store.ArchivePackage,
	passwordBook []string,
	opts ExtractOptions,
) (ExtractOutcome, error) {
	start := time.Now()
	var outcome ExtractOutcome

	// 1. 严格校验源包及全部分卷路径位于 MEDIA_ROOT 边界之内
	primaryAbs, err := e.resolveInsideRoot(pkg.RelPath)
	if err != nil {
		return outcome, err
	}
	pInfo, err := os.Lstat(primaryAbs)
	if err != nil {
		return outcome, fmt.Errorf("源归档文件不存在或不可访问: %w", err)
	}
	if pInfo.IsDir() {
		return outcome, fmt.Errorf("源归档路径不是文件: %s", pkg.RelPath)
	}

	volRels := pkg.VolumePaths
	if len(volRels) == 0 {
		volRels = []string{pkg.RelPath}
	}
	sourceVolAbsList := make([]string, 0, len(volRels))
	sourceVolAbsSet := make(map[string]int64, len(volRels))
	for _, vr := range volRels {
		vAbs, err := e.resolveInsideRoot(vr)
		if err != nil {
			return outcome, err
		}
		var sz int64
		if st, statErr := os.Lstat(vAbs); statErr == nil && !st.IsDir() {
			sz = st.Size()
		}
		sourceVolAbsList = append(sourceVolAbsList, vAbs)
		sourceVolAbsSet[vAbs] = sz
	}

	// 2. 创建同卷独立作业沙箱目录（彻底隔离源目录与各层同名压缩包）
	stagingRoot := filepath.Join(e.mediaRoot, StagingDirName)
	if err := os.MkdirAll(stagingRoot, 0o775); err != nil {
		return outcome, fmt.Errorf("创建同卷解压沙箱根目录失败: %w", err)
	}
	jobDir := filepath.Join(stagingRoot, fmt.Sprintf("job_%d_%d", pkg.ID, time.Now().UnixNano()))
	if err := os.MkdirAll(jobDir, 0o775); err != nil {
		return outcome, fmt.Errorf("创建作业沙箱目录失败: %w", err)
	}
	defer func() {
		_ = forceRemoveAll(jobDir)
	}()

	candidates := buildPasswordCandidates(opts.OverridePassword, passwordBook)
	matchedSet := make(map[string]struct{})

	// 3. 第 1 层：将外层归档解压至沙箱 layer_1
	currentLayerDir := filepath.Join(jobDir, "layer_1")
	if opts.OnLayerProgress != nil {
		opts.OnLayerProgress(1, pkg.FileName)
	}
	hitPwd, err := e.extractSingleArchiveWithCandidates(ctx, primaryAbs, currentLayerDir, candidates)
	if err != nil {
		outcome.DurationMs = time.Since(start).Milliseconds()
		return outcome, err
	}
	if hitPwd != "" {
		matchedSet[hitPwd] = struct{}{}
	}
	outcome.LayersExtracted = 1

	// 4. 多层剥壳探测循环：若当前层包含内层压缩包（含无后缀 7z/rar/zip 或分卷包），继续向下一层沙箱隔离解压并销毁上一层内层包
	for depth := 1; depth < maxExtractDepth; depth++ {
		if err := ctx.Err(); err != nil {
			return outcome, err
		}

		// 先清扫当前层的推广垃圾文件
		jCnt, jBytes := sweepJunkFilesInTree(currentLayerDir)
		outcome.JunkRemoved += jCnt
		outcome.JunkFreedBytes += jBytes

		scanRes, err := inspectStagingTree(currentLayerDir)
		if err != nil {
			return outcome, err
		}
		if len(scanRes.innerPrimaryArchives) == 0 {
			break
		}

		// 若当前层完全是内层压缩包（最典型的双层加密包，如外层 063 -> 内层同名 063）
		if scanRes.mediaCount == 0 {
			nextLayerDir := filepath.Join(jobDir, fmt.Sprintf("layer_%d", depth+1))
			if err := os.MkdirAll(nextLayerDir, 0o775); err != nil {
				return outcome, err
			}

			for idx, innerAbs := range scanRes.innerPrimaryArchives {
				targetOut := nextLayerDir
				if len(scanRes.innerPrimaryArchives) > 1 {
					targetOut = filepath.Join(nextLayerDir, fmt.Sprintf("subpkg_%d_%s", idx+1, stripArchiveExt(filepath.Base(innerAbs))))
				}
				if opts.OnLayerProgress != nil {
					opts.OnLayerProgress(depth+1, filepath.Base(innerAbs))
				}
				innerHit, err := e.extractSingleArchiveWithCandidates(ctx, innerAbs, targetOut, candidates)
				if err != nil {
					outcome.DurationMs = time.Since(start).Milliseconds()
					return outcome, err
				}
				if innerHit != "" {
					matchedSet[innerHit] = struct{}{}
				}
			}

			// 内层解压已成功，立即物理销毁上一层沙箱（彻底删掉内层压缩包并释放临时空间）
			_ = forceRemoveAll(currentLayerDir)
			currentLayerDir = nextLayerDir
			outcome.LayersExtracted++
			continue
		}

		// 混合包兜底：当前层既有图片/视频，又夹带了附赠子压缩包 -> 原地解到子目录并删掉该内层压缩包集
		for idx, innerAbs := range scanRes.innerPrimaryArchives {
			subOut := filepath.Join(filepath.Dir(innerAbs), fmt.Sprintf("_extracted_%d_%s", idx+1, stripArchiveExt(filepath.Base(innerAbs))))
			innerHit, err := e.extractSingleArchiveWithCandidates(ctx, innerAbs, subOut, candidates)
			if err != nil {
				outcome.DurationMs = time.Since(start).Milliseconds()
				return outcome, err
			}
			if innerHit != "" {
				matchedSet[innerHit] = struct{}{}
			}
		}
		for _, archFile := range scanRes.allArchiveFiles {
			_ = os.Remove(archFile)
		}
		outcome.LayersExtracted++
	}

	// 5. 最终层彻底扫荡推广垃圾文件并清理空目录
	jCnt, jBytes := sweepJunkFilesInTree(currentLayerDir)
	outcome.JunkRemoved += jCnt
	outcome.JunkFreedBytes += jBytes
	_ = pruneEmptyDirs(currentLayerDir, false)

	finalInspect, err := inspectStagingTree(currentLayerDir)
	if err != nil {
		return outcome, err
	}
	// 安全门禁：未提取出任何有效图片或视频时，严禁触碰或删除外层源压缩包
	if finalInspect.mediaCount == 0 {
		outcome.DurationMs = time.Since(start).Milliseconds()
		return outcome, fmt.Errorf("解压完成但未检测到任何有效图片或视频文件，已中止操作以保护源包")
	}
	outcome.MediaExtracted = finalInspect.mediaCount

	// 6. 计算防套娃目标路径并通过同卷两阶段原子交换完成落盘（完美兼容“外层无后缀压缩包名 == 解压作品文件夹名”）
	// 加锁保护毫秒级 rename 落盘临界区，确保 3 路并发 Worker 同时向同一批次文件夹落盘时零竞态冲突
	e.commitMu.Lock()
	defer e.commitMu.Unlock()

	parentRelDir := filepath.ToSlash(filepath.Dir(pkg.RelPath))
	if parentRelDir == "." {
		parentRelDir = ""
	}
	parentAbsDir := e.mediaRoot
	if parentRelDir != "" {
		parentAbsDir = filepath.Join(e.mediaRoot, filepath.FromSlash(parentRelDir))
	}
	outerBaseName := stripArchiveExt(pkg.FileName)

	moves, err := planNormalizedMoves(currentLayerDir, parentAbsDir, parentRelDir, outerBaseName, sourceVolAbsSet)
	if err != nil {
		return outcome, err
	}

	// 记录被临时腾挪到沙箱备份位的源压缩包（当目标套图目录名恰好与外层无后缀源包同名时触发），若落盘失败可无损回滚
	type swappedBackup struct {
		origAbs   string
		backupAbs string
	}
	var swappedSources []swappedBackup
	var placedDestPaths []string

	rollbackMoves := func() {
		for _, dst := range placedDestPaths {
			_ = forceRemoveAll(dst)
		}
		for _, sw := range swappedSources {
			_ = os.Rename(sw.backupAbs, sw.origAbs)
		}
	}

	swapBackupDir := filepath.Join(jobDir, "source_swap_backup")
	_ = os.MkdirAll(swapBackupDir, 0o775)

	for idx, mv := range moves {
		finalDstAbs := mv.dstAbs
		// 检查目标落盘路径是否恰好撞上正待删除的外层无后缀源压缩包文件本身
		if _, isSourceFile := sourceVolAbsSet[finalDstAbs]; isSourceFile {
			bkAbs := filepath.Join(swapBackupDir, fmt.Sprintf("src_%d_%s", idx, filepath.Base(finalDstAbs)))
			if err := os.Rename(finalDstAbs, bkAbs); err != nil {
				rollbackMoves()
				return outcome, fmt.Errorf("暂移同名外层源包失败: %w", err)
			}
			swappedSources = append(swappedSources, swappedBackup{origAbs: finalDstAbs, backupAbs: bkAbs})
		} else {
			finalDstAbs, err = resolveNonConflictingDest(finalDstAbs)
			if err != nil {
				rollbackMoves()
				return outcome, err
			}
		}

		if err := os.MkdirAll(filepath.Dir(finalDstAbs), 0o775); err != nil {
			rollbackMoves()
			return outcome, err
		}
		if err := os.Rename(mv.srcAbs, finalDstAbs); err != nil {
			rollbackMoves()
			return outcome, fmt.Errorf("原子落盘作品目录失败 (%s -> %s): %w", mv.srcAbs, finalDstAbs, err)
		}
		if !mv.mergeIntoExistingParent {
			placedDestPaths = append(placedDestPaths, finalDstAbs)
		}

		relDest, relErr := filepath.Rel(e.mediaRoot, finalDstAbs)
		if relErr == nil {
			relSlash := filepath.ToSlash(relDest)
			if mv.mergeIntoExistingParent {
				relSlash = parentRelDir
			}
			outcome.ExtractedRelDirs = appendUniqueString(outcome.ExtractedRelDirs, relSlash)
		}
	}

	// 7. 落盘校验全部通过！按配置物理清理外层源压缩包（含全部分卷；已被暂移至 swapBackupDir 的同名源包在若不删源包时移回异名备份，删源包时随 jobDir 自动销毁）
	if opts.DeleteSource {
		var freed int64
		for _, sw := range swappedSources {
			freed += sourceVolAbsSet[sw.origAbs]
			_ = os.Remove(sw.backupAbs)
		}
		for _, srcAbs := range sourceVolAbsList {
			if st, err := os.Lstat(srcAbs); err == nil && !st.IsDir() {
				sz := st.Size()
				if rmErr := os.Remove(srcAbs); rmErr == nil {
					freed += sz
				} else if e.logger != nil {
					e.logger.Warn("删除外层源压缩包分卷失败", "path", srcAbs, "error", rmErr)
				}
			}
		}
		outcome.SourceDeleted = true
		outcome.SourceFreedBytes = freed
	} else if len(swappedSources) > 0 {
		// 用户显式选择保留源包、但源无后缀包与新作品文件夹同名时，为源包追加 .7z 后缀写回原目录避免冲突
		for _, sw := range swappedSources {
			keepAbs, _ := resolveNonConflictingDest(sw.origAbs + "." + pkg.DetectedFormat)
			_ = os.Rename(sw.backupAbs, keepAbs)
		}
	}

	for pwd := range matchedSet {
		outcome.MatchedPasswords = append(outcome.MatchedPasswords, pwd)
	}
	sort.Strings(outcome.MatchedPasswords)
	outcome.DurationMs = time.Since(start).Milliseconds()
	return outcome, nil
}

func (e *Extractor) extractSingleArchiveWithCandidates(
	ctx context.Context,
	archiveAbs string,
	outDir string,
	candidates []string,
) (string, error) {
	sawPasswordErr := false
	var lastErrMsg string

	for _, pwd := range candidates {
		if err := ctx.Err(); err != nil {
			return "", err
		}
		_ = forceRemoveAll(outDir)
		if err := os.MkdirAll(outDir, 0o775); err != nil {
			return "", fmt.Errorf("准备解压输出目录失败: %w", err)
		}

		// 注意：即使空密码也必须显式传 -p"" 并置 Stdin=nil，防止 7zz 遇到加密包阻塞等待交互输入
		args := []string{
			"x",
			"-y",
			"-bsp0",
			"-bso0",
			"-p" + pwd,
			"-o" + outDir,
			archiveAbs,
		}
		cmd := exec.CommandContext(ctx, e.bin7zz, args...)
		cmd.Stdin = nil
		var stderr bytes.Buffer
		var stdout bytes.Buffer
		cmd.Stderr = &stderr
		cmd.Stdout = &stdout

		err := cmd.Run()
		if err == nil {
			// 修复可能由 Windows .RH.A 带入的只读目录/文件权限，确保后续垃圾剔除与重命名畅通无阻
			normalizeExtractedPermissions(outDir)
			return pwd, nil
		}

		combinedOut := stderr.String() + "\n" + stdout.String()
		lowerOut := strings.ToLower(combinedOut)
		if strings.Contains(lowerOut, "wrong password") ||
			strings.Contains(lowerOut, "encrypted") ||
			strings.Contains(lowerOut, "password") ||
			strings.Contains(lowerOut, "headers error") {
			sawPasswordErr = true
			lastErrMsg = strings.TrimSpace(stderr.String())
			continue
		}

		// 非密码类致命错误（如磁盘空间不足或归档截断损坏），直接终止不再盲目试密
		_ = forceRemoveAll(outDir)
		detail := strings.TrimSpace(stderr.String())
		if detail == "" {
			detail = err.Error()
		}
		return "", fmt.Errorf("7zz 解压失败: %s", truncateText(detail, 280))
	}

	_ = forceRemoveAll(outDir)
	if sawPasswordErr {
		return "", ErrNeedPassword
	}
	return "", fmt.Errorf("解压失败: %s", truncateText(lastErrMsg, 280))
}

func (e *Extractor) resolveInsideRoot(relPath string) (string, error) {
	cleanedRel := filepath.Clean(filepath.FromSlash(strings.TrimSpace(relPath)))
	if cleanedRel == "." || cleanedRel == "" || strings.HasPrefix(cleanedRel, "..") || filepath.IsAbs(cleanedRel) {
		return "", fmt.Errorf("非法归档相对路径: %s", relPath)
	}
	abs := filepath.Join(e.mediaRoot, cleanedRel)
	prefix := e.mediaRoot + string(filepath.Separator)
	if !strings.HasPrefix(abs, prefix) {
		return "", fmt.Errorf("归档路径越界: %s", relPath)
	}
	return abs, nil
}

type stagingInspection struct {
	mediaCount           int
	innerPrimaryArchives []string
	allArchiveFiles      []string
}

func inspectStagingTree(rootDir string) (stagingInspection, error) {
	var res stagingInspection
	// 按目录分组归并多分卷内层压缩包，确保多卷包只对主卷调用一次 7zz
	type innerGroup struct {
		dir        string
		groupKey   string
		primaryAbs string
		hasPrimary bool
	}
	groups := make(map[string]*innerGroup)
	var groupOrder []string

	err := filepath.WalkDir(rootDir, func(path string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if d.IsDir() {
			if path != rootDir && strings.HasPrefix(d.Name(), ".") {
				return filepath.SkipDir
			}
			return nil
		}
		info, err := d.Info()
		if err != nil {
			return nil
		}
		rel, _ := filepath.Rel(rootDir, path)
		cls := scanner.ClassifyFile(path, filepath.ToSlash(rel), d.Name(), info.Size())
		switch cls.Kind {
		case scanner.FileKindImage, scanner.FileKindVideo:
			if info.Size() > 0 {
				res.mediaCount++
			}
		case scanner.FileKindArchive:
			res.allArchiveFiles = append(res.allArchiveFiles, path)
			mapKey := filepath.Dir(path) + "::" + cls.ArchiveGroupKey
			g, ok := groups[mapKey]
			if !ok {
				g = &innerGroup{dir: filepath.Dir(path), groupKey: cls.ArchiveGroupKey}
				groups[mapKey] = g
				groupOrder = append(groupOrder, mapKey)
			}
			if !cls.IsSecondaryVol {
				g.primaryAbs = path
				g.hasPrimary = true
			} else if !g.hasPrimary && g.primaryAbs == "" {
				g.primaryAbs = path
			}
		}
		return nil
	})
	if err != nil {
		return res, err
	}

	for _, k := range groupOrder {
		if g := groups[k]; g.primaryAbs != "" {
			res.innerPrimaryArchives = append(res.innerPrimaryArchives, g.primaryAbs)
		}
	}
	sort.Strings(res.innerPrimaryArchives)
	return res, nil
}

// sweepJunkFilesInTree 递归扫荡并物理删除解压目录中的推广垃圾文件，返回删除个数与释放字节数
func sweepJunkFilesInTree(rootDir string) (removedCount int, freedBytes int64) {
	_ = filepath.WalkDir(rootDir, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if d.IsDir() {
			if strings.EqualFold(d.Name(), "__MACOSX") {
				_ = forceRemoveAll(path)
				return filepath.SkipDir
			}
			return nil
		}
		if isJunk, _ := scanner.IsExtractedJunkFile(d.Name()); isJunk {
			var sz int64
			if info, stErr := d.Info(); stErr == nil {
				sz = info.Size()
			}
			_ = os.Chmod(path, 0o664)
			if rmErr := os.Remove(path); rmErr == nil {
				removedCount++
				freedBytes += sz
			}
		}
		return nil
	})
	return removedCount, freedBytes
}

type plannedMove struct {
	srcAbs                  string
	dstAbs                  string
	mergeIntoExistingParent bool
}

// planNormalizedMoves 智能规整解压产出目录树，消除同名目录套娃（Foo/Foo）与父目录重名套娃，并为散图自动补齐外层归档名目录
func planNormalizedMoves(
	stagingDir string,
	parentAbsDir string,
	parentRelDir string,
	outerBaseName string,
	sourceVolAbsSet map[string]int64,
) ([]plannedMove, error) {
	entries, err := readVisibleEntries(stagingDir)
	if err != nil {
		return nil, err
	}
	if len(entries) == 0 {
		return nil, fmt.Errorf("解压目录为空")
	}

	var topFiles []os.DirEntry
	var topDirs []os.DirEntry
	for _, ent := range entries {
		if ent.IsDir() {
			topDirs = append(topDirs, ent)
		} else {
			topFiles = append(topFiles, ent)
		}
	}

	parentDirName := filepath.Base(parentAbsDir)
	parentDepth := 0
	if parentRelDir != "" {
		parentDepth = len(strings.Split(parentRelDir, "/"))
	}

	// 判断父目录是否仅专属于当前这一个归档包（用于防止 parent/Foo/Foo 父子同名重复嵌套）
	parentOnlyHasThisArchive := parentDepth >= 2 && directoryContainsOnlySourceVolumes(parentAbsDir, sourceVolAbsSet)

	// 场景 A：顶层无散落文件，全是子目录
	if len(topFiles) == 0 && len(topDirs) > 0 {
		// 检查顶层子目录是否全部为套图内部子分组（如直接解出了 正片/ + 自拍/，没有外层套图目录）
		allSections := true
		for _, td := range topDirs {
			if _, _, ok := scanner.ClassifySectionDir(td.Name()); !ok {
				allSections = false
				break
			}
		}
		if allSections {
			if parentOnlyHasThisArchive && strings.EqualFold(parentDirName, outerBaseName) {
				return buildChildMovesIntoDir(stagingDir, parentAbsDir)
			}
			return []plannedMove{{
				srcAbs: stagingDir,
				dstAbs: filepath.Join(parentAbsDir, sanitizeDirName(outerBaseName)),
			}}, nil
		}

		// 最常见场景：顶层只有 1 个作品套图文件夹（如 NO.063_森萝财团... 或 森萝财团 写真 团子...）
		if len(topDirs) == 1 {
			unwrappedAbs := unwrapRedundantSameNameDir(filepath.Join(stagingDir, topDirs[0].Name()))
			targetName := filepath.Base(unwrappedAbs)
			if parentOnlyHasThisArchive && strings.EqualFold(parentDirName, targetName) {
				return buildChildMovesIntoDir(unwrappedAbs, parentAbsDir)
			}
			return []plannedMove{{
				srcAbs: unwrappedAbs,
				dstAbs: filepath.Join(parentAbsDir, targetName),
			}}, nil
		}

		// 大合集包场景：顶层包含多个独立作品子目录
		moves := make([]plannedMove, 0, len(topDirs))
		for _, td := range topDirs {
			unwrappedAbs := unwrapRedundantSameNameDir(filepath.Join(stagingDir, td.Name()))
			moves = append(moves, plannedMove{
				srcAbs: unwrappedAbs,
				dstAbs: filepath.Join(parentAbsDir, filepath.Base(unwrappedAbs)),
			})
		}
		return moves, nil
	}

	// 场景 B：顶层直接散落了图片/视频文件（无外层作品文件夹包裹）
	if parentOnlyHasThisArchive && strings.EqualFold(parentDirName, outerBaseName) {
		return buildChildMovesIntoDir(stagingDir, parentAbsDir)
	}
	return []plannedMove{{
		srcAbs: stagingDir,
		dstAbs: filepath.Join(parentAbsDir, sanitizeDirName(outerBaseName)),
	}}, nil
}

// unwrapRedundantSameNameDir 循环剥离形如 Foo/Foo/... 的单子目录同名冗余套娃外壳
func unwrapRedundantSameNameDir(dirAbs string) string {
	cur := dirAbs
	for {
		entries, err := readVisibleEntries(cur)
		if err != nil || len(entries) != 1 || !entries[0].IsDir() {
			return cur
		}
		childName := entries[0].Name()
		// 若唯一子目录属于 正片/自拍/SP 等子分组，则当前目录就是套图根目录，绝不能再向内剥离
		if _, _, isSec := scanner.ClassifySectionDir(childName); isSec {
			return cur
		}
		if strings.EqualFold(filepath.Base(cur), childName) {
			cur = filepath.Join(cur, childName)
			continue
		}
		return cur
	}
}

func buildChildMovesIntoDir(srcDirAbs string, targetParentAbs string) ([]plannedMove, error) {
	entries, err := readVisibleEntries(srcDirAbs)
	if err != nil {
		return nil, err
	}
	moves := make([]plannedMove, 0, len(entries))
	for _, ent := range entries {
		moves = append(moves, plannedMove{
			srcAbs:                  filepath.Join(srcDirAbs, ent.Name()),
			dstAbs:                  filepath.Join(targetParentAbs, ent.Name()),
			mergeIntoExistingParent: true,
		})
	}
	return moves, nil
}

func directoryContainsOnlySourceVolumes(dirAbs string, sourceVolAbsSet map[string]int64) bool {
	entries, err := readVisibleEntries(dirAbs)
	if err != nil || len(entries) == 0 {
		return false
	}
	for _, ent := range entries {
		full := filepath.Join(dirAbs, ent.Name())
		if _, ok := sourceVolAbsSet[full]; !ok {
			return false
		}
	}
	return true
}

func resolveNonConflictingDest(desiredAbs string) (string, error) {
	info, err := os.Lstat(desiredAbs)
	if os.IsNotExist(err) {
		return desiredAbs, nil
	}
	if err != nil {
		return "", err
	}
	// 若目标已存在但只是个空文件夹，可直接移除让位
	if info.IsDir() {
		if ents, rErr := os.ReadDir(desiredAbs); rErr == nil && len(ents) == 0 {
			_ = os.Remove(desiredAbs)
			return desiredAbs, nil
		}
	}
	for i := 2; i <= 999; i++ {
		candidate := fmt.Sprintf("%s (%d)", desiredAbs, i)
		if _, cErr := os.Lstat(candidate); os.IsNotExist(cErr) {
			return candidate, nil
		}
	}
	return "", fmt.Errorf("目标路径重名冲突过多: %s", desiredAbs)
}

func readVisibleEntries(dirAbs string) ([]os.DirEntry, error) {
	raw, err := os.ReadDir(dirAbs)
	if err != nil {
		return nil, err
	}
	out := make([]os.DirEntry, 0, len(raw))
	for _, ent := range raw {
		if strings.HasPrefix(ent.Name(), ".") {
			continue
		}
		out = append(out, ent)
	}
	return out, nil
}

func pruneEmptyDirs(dirAbs string, removeSelf bool) bool {
	entries, err := os.ReadDir(dirAbs)
	if err != nil {
		return false
	}
	empty := true
	for _, ent := range entries {
		childAbs := filepath.Join(dirAbs, ent.Name())
		if ent.IsDir() {
			if !pruneEmptyDirs(childAbs, true) {
				empty = false
			}
		} else if strings.HasPrefix(ent.Name(), ".DS_Store") {
			_ = os.Remove(childAbs)
		} else {
			empty = false
		}
	}
	if empty && removeSelf {
		_ = os.Remove(dirAbs)
	}
	return empty
}

func normalizeExtractedPermissions(rootDir string) {
	_ = filepath.WalkDir(rootDir, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if d.IsDir() {
			_ = os.Chmod(path, 0o775)
		} else {
			_ = os.Chmod(path, 0o664)
		}
		return nil
	})
}

func forceRemoveAll(target string) error {
	if _, err := os.Lstat(target); os.IsNotExist(err) {
		return nil
	}
	normalizeExtractedPermissions(target)
	return os.RemoveAll(target)
}

func buildPasswordCandidates(overridePwd string, book []string) []string {
	seen := make(map[string]struct{}, len(book)+2)
	out := make([]string, 0, len(book)+2)
	add := func(p string) {
		if _, ok := seen[p]; !ok {
			seen[p] = struct{}{}
			out = append(out, p)
		}
	}
	if trimmed := strings.TrimSpace(overridePwd); trimmed != "" {
		add(trimmed)
	}
	for _, p := range book {
		if trimmed := strings.TrimSpace(p); trimmed != "" {
			add(trimmed)
		}
	}
	// 最后追加空密码兜底，以兼容单层加密+单层无密码的混合双层包
	add("")
	return out
}

var archiveTailExtRe = regexp.MustCompile(`(?i)(?:\.part0*\d+\.rar|\.(?:7z|zip)\.\d{3}|\.(?:7z|rar|zip|r\d{2}|z\d{2}))$`)

func stripArchiveExt(fileName string) string {
	trimmed := strings.TrimSpace(fileName)
	base := strings.TrimSpace(archiveTailExtRe.ReplaceAllString(trimmed, ""))
	if base == "" {
		return trimmed
	}
	return base
}

func sanitizeDirName(name string) string {
	cleaned := strings.TrimSpace(strings.ReplaceAll(name, "/", "_"))
	if cleaned == "" || cleaned == "." || cleaned == ".." {
		return "未命名解压作品"
	}
	return cleaned
}

func appendUniqueString(slice []string, item string) []string {
	for _, existing := range slice {
		if existing == item {
			return slice
		}
	}
	return append(slice, item)
}

func truncateText(s string, maxLen int) string {
	if len(s) <= maxLen {
		return s
	}
	return s[:maxLen] + "..."
}

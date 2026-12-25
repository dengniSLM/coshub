package scanner

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/dengniSLM/coshub/backend/internal/store"
)

// ScanMode 定义扫描模式
const (
	ScanModeIncremental = "incremental"
	ScanModeFull        = "full"
)

// ScanStatus 描述扫描控制器的实时状态与上次运行统计
type ScanStatus struct {
	Running                  bool       `json:"running"`
	Mode                     string     `json:"mode"`
	StartedAt                *time.Time `json:"startedAt,omitempty"`
	FinishedAt               *time.Time `json:"finishedAt,omitempty"`
	DurationMs               int64      `json:"durationMs"`
	LastError                string     `json:"lastError,omitempty"`
	ScannedDirs              int        `json:"scannedDirs"`
	CosersFound              int        `json:"cosersFound"`
	AlbumsSynced             int        `json:"albumsSynced"`
	AlbumsSkippedIncremental int        `json:"albumsSkippedIncremental"`
	MediaSynced              int        `json:"mediaSynced"`
	ArchivesFound            int        `json:"archivesFound"`
	JunkFound                int        `json:"junkFound"`
}

// Engine 负责扫描 MEDIA_ROOT 并将结构化元数据同步写入 PostgreSQL
type Engine struct {
	mediaRoot string
	store     *store.Store
	logger    *slog.Logger

	mu      sync.Mutex
	execMu  sync.Mutex // 串行化全库扫描与单 Coser 定向同步，避免并发写库冲突
	status  ScanStatus
	onAfter func() // 扫描完成后触发的回调（例如唤醒缩略图生成队列）
}

// NewEngine 创建扫描引擎实例
func NewEngine(mediaRoot string, st *store.Store, logger *slog.Logger) *Engine {
	return &Engine{
		mediaRoot: mediaRoot,
		store:     st,
		logger:    logger,
	}
}

// SetAfterScanHook 注册每次扫描完成后的回调通知
func (e *Engine) SetAfterScanHook(fn func()) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.onAfter = fn
}

// Status 返回当前扫描状态的线程安全快照
func (e *Engine) Status() ScanStatus {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.status
}

// TriggerAsync 异步启动后台扫描任务；若已有任务运行中则直接返回当前状态与 false
func (e *Engine) TriggerAsync(mode string) (ScanStatus, bool) {
	if mode != ScanModeFull {
		mode = ScanModeIncremental
	}

	e.mu.Lock()
	if e.status.Running {
		st := e.status
		e.mu.Unlock()
		return st, false
	}
	now := time.Now()
	e.status = ScanStatus{
		Running:   true,
		Mode:      mode,
		StartedAt: &now,
	}
	snap := e.status
	e.mu.Unlock()

	go func() {
		_ = e.runInternal(context.Background(), mode, false)
	}()

	return snap, true
}

// RunSync 同步执行一次完整扫描（主要用于单元测试与命令行直调）
func (e *Engine) RunSync(ctx context.Context, mode string) (ScanStatus, error) {
	if mode != ScanModeFull {
		mode = ScanModeIncremental
	}

	e.mu.Lock()
	if e.status.Running {
		st := e.status
		e.mu.Unlock()
		return st, fmt.Errorf("已有扫描任务正在运行")
	}
	now := time.Now()
	e.status = ScanStatus{
		Running:   true,
		Mode:      mode,
		StartedAt: &now,
	}
	e.mu.Unlock()

	err := e.runInternal(ctx, mode, true)
	return e.Status(), err
}

type scanTracker struct {
	mode                     string
	existingMtimes           map[string]time.Time
	coserDirs                []string
	albumPaths               []string
	archivePaths             []string
	junkPaths                []string
	scannedDirs              int
	albumsSynced             int
	albumsSkippedIncremental int
	mediaSynced              int
}

type rawFileEntry struct {
	name      string
	absPath   string
	relPath   string
	sizeBytes int64
	mtime     time.Time
	cls       ClassifiedFile
}

type dirSnapshot struct {
	absPath   string
	relPath   string
	name      string
	mtime     time.Time
	media     []rawFileEntry
	archives  []rawFileEntry
	junks     []rawFileEntry
	subDirs   []*dirSnapshot
	hasMediaInSubtree bool
}

func (e *Engine) runInternal(ctx context.Context, mode string, _ bool) (retErr error) {
	e.execMu.Lock()
	defer e.execMu.Unlock()

	start := time.Now()
	var hook func()

	defer func() {
		fin := time.Now()
		e.mu.Lock()
		e.status.Running = false
		e.status.FinishedAt = &fin
		e.status.DurationMs = fin.Sub(start).Milliseconds()
		if retErr != nil {
			e.status.LastError = retErr.Error()
		}
		hook = e.onAfter
		e.mu.Unlock()

		if retErr == nil && hook != nil {
			hook()
		}
	}()

	if e.store == nil {
		return fmt.Errorf("数据库未连接，无法执行扫描")
	}

	rootInfo, err := os.Stat(e.mediaRoot)
	if err != nil || !rootInfo.IsDir() {
		return fmt.Errorf("媒体根目录不可访问 (%s): %w", e.mediaRoot, err)
	}

	existingMtimes := make(map[string]time.Time)
	if mode == ScanModeIncremental {
		if m, err := e.store.GetAlbumDirMtimes(ctx); err == nil {
			existingMtimes = m
		}
	}

	tr := &scanTracker{
		mode:           mode,
		existingMtimes: existingMtimes,
	}

	topEntries, err := os.ReadDir(e.mediaRoot)
	if err != nil {
		return fmt.Errorf("读取媒体根目录失败: %w", err)
	}

	for _, entry := range topEntries {
		if err := ctx.Err(); err != nil {
			return err
		}
		name := entry.Name()
		if strings.HasPrefix(name, ".") {
			continue
		}
		absPath := filepath.Join(e.mediaRoot, name)
		relPath := name

		info, err := entry.Info()
		if err != nil {
			continue
		}

		// 根目录文件（检查是否为垃圾文件或顶层未归类归档包）
		if !info.IsDir() {
			cls := ClassifyFile(absPath, relPath, name, info.Size())
			switch cls.Kind {
			case FileKindJunk:
				if err := e.store.UpsertJunkFile(ctx, store.UpsertJunkInput{
					RelPath:       relPath,
					FileName:      name,
					FileSizeBytes: info.Size(),
					MatchedRule:   cls.JunkRule,
				}); err == nil {
					tr.junkPaths = append(tr.junkPaths, relPath)
				}
			case FileKindArchive:
				if !cls.IsSecondaryVol {
					if _, err := e.store.UpsertArchivePackage(ctx, store.UpsertArchiveInput{
						CoserID:        nil,
						BatchLabel:     "根目录",
						RelPath:        relPath,
						FileName:       name,
						VolumePaths:    []string{relPath},
						DetectedFormat: cls.ArchiveFormat,
						TotalSizeBytes: info.Size(),
						FileMtime:      info.ModTime().UTC().Truncate(time.Second),
					}); err == nil {
						tr.archivePaths = append(tr.archivePaths, relPath)
					}
				}
			}
			continue
		}

		// 一级目录对应 Coser
		parsedCoser := ParseCoserDir(name)
		coserID, err := e.store.UpsertCoser(ctx, store.UpsertCoserInput{
			DirName:    name,
			CodePrefix: parsedCoser.CodePrefix,
			Name:       parsedCoser.Name,
			Aliases:    parsedCoser.Aliases,
		})
		if err != nil {
			e.logger.Error("保存 Coser 失败", "dir", name, "error", err)
			continue
		}
		tr.coserDirs = append(tr.coserDirs, name)

		// 构建该 Coser 目录子树内存快照（仅元数据，极轻量）
		coserTree, err := e.buildDirSnapshot(ctx, absPath, relPath, name, tr)
		if err != nil {
			e.logger.Warn("读取 Coser 子目录部分失败", "dir", name, "error", err)
			continue
		}

		// 先递归持久化子树中的所有归档包与推广垃圾文件
		if err := e.persistArchivesAndJunk(ctx, coserID, coserTree, "", tr); err != nil {
			return err
		}

		// 处理该 Coser 根目录下直属散落的媒体（如有）
		if len(coserTree.media) > 0 {
			if err := e.persistLeafAlbum(ctx, coserID, parsedCoser, nil, coserTree, "散图合集", tr); err != nil {
				return err
			}
		}

		// 遍历一级 Coser 的子目录，识别 Collection、Album 与 Section
		for idx, child := range coserTree.subDirs {
			if !child.hasMediaInSubtree {
				continue
			}
			if err := e.classifyAndPersistNode(ctx, coserID, parsedCoser, nil, child, 1, idx, tr); err != nil {
				return err
			}
		}

		// 实时同步进度到内存状态
		e.updateProgress(tr)
	}

	// 全量模式下清理物理磁盘已移除的孤儿记录
	if mode == ScanModeFull {
		if err := e.store.PruneMissingRecords(ctx, tr.albumPaths, tr.archivePaths, tr.junkPaths, tr.coserDirs); err != nil {
			return err
		}
	}

	// 汇总计算全部统计数字与默认封面/头像
	if err := e.store.RefreshAggregatesAndDefaults(ctx); err != nil {
		return err
	}

	e.updateProgress(tr)
	e.logger.Info("媒体库目录扫描完成",
		"mode", mode,
		"cosers", len(tr.coserDirs),
		"albums_synced", tr.albumsSynced,
		"albums_skipped_incremental", tr.albumsSkippedIncremental,
		"media_synced", tr.mediaSynced,
		"archives", len(tr.archivePaths),
		"junks", len(tr.junkPaths),
		"duration_ms", time.Since(start).Milliseconds(),
	)
	return nil
}

func (e *Engine) updateProgress(tr *scanTracker) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.status.ScannedDirs = tr.scannedDirs
	e.status.CosersFound = len(tr.coserDirs)
	e.status.AlbumsSynced = tr.albumsSynced
	e.status.AlbumsSkippedIncremental = tr.albumsSkippedIncremental
	e.status.MediaSynced = tr.mediaSynced
	e.status.ArchivesFound = len(tr.archivePaths)
	e.status.JunkFound = len(tr.junkPaths)
}

func (e *Engine) buildDirSnapshot(ctx context.Context, absDir, relDir, name string, tr *scanTracker) (*dirSnapshot, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	info, err := os.Stat(absDir)
	if err != nil {
		return nil, err
	}
	tr.scannedDirs++

	snap := &dirSnapshot{
		absPath: absDir,
		relPath: filepath.ToSlash(relDir),
		name:    name,
		mtime:   info.ModTime().UTC().Truncate(time.Second),
	}

	entries, err := os.ReadDir(absDir)
	if err != nil {
		return snap, err
	}

	for _, entry := range entries {
		ename := entry.Name()
		if strings.HasPrefix(ename, ".") {
			continue
		}
		childAbs := filepath.Join(absDir, ename)
		childRel := filepath.ToSlash(filepath.Join(relDir, ename))
		einfo, err := entry.Info()
		if err != nil {
			continue
		}

		if einfo.IsDir() {
			subSnap, err := e.buildDirSnapshot(ctx, childAbs, childRel, ename, tr)
			if err != nil {
				continue
			}
			snap.subDirs = append(snap.subDirs, subSnap)
			if subSnap.hasMediaInSubtree {
				snap.hasMediaInSubtree = true
			}
			continue
		}

		cls := ClassifyFile(childAbs, childRel, ename, einfo.Size())
		fe := rawFileEntry{
			name:      ename,
			absPath:   childAbs,
			relPath:   childRel,
			sizeBytes: einfo.Size(),
			mtime:     einfo.ModTime().UTC().Truncate(time.Second),
			cls:       cls,
		}
		switch cls.Kind {
		case FileKindImage, FileKindVideo:
			snap.media = append(snap.media, fe)
			snap.hasMediaInSubtree = true
		case FileKindArchive:
			snap.archives = append(snap.archives, fe)
		case FileKindJunk:
			snap.junks = append(snap.junks, fe)
		}
	}

	return snap, nil
}

// persistArchivesAndJunk 递归保存目录树中的所有压缩包（自动合并同目录分卷）与推广垃圾文件
func (e *Engine) persistArchivesAndJunk(ctx context.Context, coserID int64, node *dirSnapshot, batchLabel string, tr *scanTracker) error {
	for _, jf := range node.junks {
		if err := e.store.UpsertJunkFile(ctx, store.UpsertJunkInput{
			RelPath:       jf.relPath,
			FileName:      jf.name,
			FileSizeBytes: jf.sizeBytes,
			MatchedRule:   jf.cls.JunkRule,
		}); err != nil {
			return err
		}
		tr.junkPaths = append(tr.junkPaths, jf.relPath)
	}

	if len(node.archives) > 0 {
		type archGroup struct {
			primary    rawFileEntry
			hasPrimary bool
			volPaths   []string
			totalBytes int64
		}
		groups := make(map[string]*archGroup)
		var orderKeys []string

		for _, af := range node.archives {
			gk := af.cls.ArchiveGroupKey
			g, exists := groups[gk]
			if !exists {
				g = &archGroup{}
				groups[gk] = g
				orderKeys = append(orderKeys, gk)
			}
			g.volPaths = append(g.volPaths, af.relPath)
			g.totalBytes += af.sizeBytes
			if !af.cls.IsSecondaryVol || !g.hasPrimary {
				if !af.cls.IsSecondaryVol {
					g.primary = af
					g.hasPrimary = true
				} else if !g.hasPrimary {
					g.primary = af
				}
			}
		}

		for _, gk := range orderKeys {
			g := groups[gk]
			sort.Strings(g.volPaths)
			label := batchLabel
			if label == "" && node.relPath != "" {
				parts := strings.Split(node.relPath, "/")
				if len(parts) > 1 {
					label = strings.Join(parts[1:], "/")
				}
			}
			if _, err := e.store.UpsertArchivePackage(ctx, store.UpsertArchiveInput{
				CoserID:        &coserID,
				BatchLabel:     label,
				RelPath:        g.primary.relPath,
				FileName:       g.primary.name,
				VolumePaths:    g.volPaths,
				DetectedFormat: g.primary.cls.ArchiveFormat,
				TotalSizeBytes: g.totalBytes,
				FileMtime:      g.primary.mtime,
			}); err != nil {
				return err
			}
			tr.archivePaths = append(tr.archivePaths, g.primary.relPath)
		}
	}

	for _, sub := range node.subDirs {
		nextLabel := batchLabel
		if strings.Contains(node.relPath, "/") {
			parts := strings.SplitN(sub.relPath, "/", 2)
			if len(parts) == 2 {
				nextLabel = filepath.ToSlash(filepath.Dir(parts[1]))
				if nextLabel == "." {
					nextLabel = sub.name
				}
			}
		} else {
			nextLabel = sub.name
		}
		if err := e.persistArchivesAndJunk(ctx, coserID, sub, nextLabel, tr); err != nil {
			return err
		}
	}
	return nil
}

// classifyAndPersistNode 核心子树角色判定：区分叶子套图、带子分组套图、二级分类夹与单层套娃包裹目录
func (e *Engine) classifyAndPersistNode(
	ctx context.Context,
	coserID int64,
	parsedCoser ParsedCoser,
	collectionID *int64,
	node *dirSnapshot,
	depth int,
	siblingOrder int,
	tr *scanTracker,
) error {
	var mediaSubDirs []*dirSnapshot
	for _, sub := range node.subDirs {
		if sub.hasMediaInSubtree {
			mediaSubDirs = append(mediaSubDirs, sub)
		}
	}

	// Case 1: 叶子套图（无包含媒体的子目录）
	if len(mediaSubDirs) == 0 {
		if len(node.media) == 0 {
			return nil
		}
		return e.persistLeafAlbum(ctx, coserID, parsedCoser, collectionID, node, "", tr)
	}

	// 检查子目录是否为套图内部子分组（正片 / 自拍 / SP / yuanz 等）
	sectionHits := 0
	standaloneAlbumHits := 0
	for _, sub := range mediaSubDirs {
		if _, _, ok := ClassifySectionDir(sub.name); ok {
			sectionHits++
		} else if LooksLikeStandaloneAlbumDir(sub.name) {
			standaloneAlbumHits++
		}
	}

	// Case 2: 带内部子分组的完整套图
	if sectionHits > 0 && standaloneAlbumHits == 0 {
		return e.persistSectionedAlbum(ctx, coserID, parsedCoser, collectionID, node, mediaSubDirs, tr)
	}

	// Case 3: 解压套娃同名包裹夹（自身无直属媒体、且仅含 1 个同名/包裹子目录）-> 直接向下穿透
	if len(node.media) == 0 && len(mediaSubDirs) == 1 && depth >= 2 {
		return e.classifyAndPersistNode(ctx, coserID, parsedCoser, collectionID, mediaSubDirs[0], depth+1, 0, tr)
	}

	// Case 4: 中间分类合集夹（如 '柚木/2017'、'001森萝财团/小樱'、'白莉...24套'）
	nextColID := collectionID
	if depth == 1 {
		cid, err := e.store.UpsertCollection(ctx, store.UpsertCollectionInput{
			CoserID:   coserID,
			Name:      node.name,
			RelPath:   node.relPath,
			SortOrder: siblingOrder + 1,
		})
		if err != nil {
			return err
		}
		nextColID = &cid
	}

	// 若中间分类夹自身也散落了直属媒体，保存为该分类下的独立套图
	if len(node.media) > 0 {
		if err := e.persistLeafAlbum(ctx, coserID, parsedCoser, nextColID, node, "", tr); err != nil {
			return err
		}
	}

	for idx, sub := range mediaSubDirs {
		if err := e.classifyAndPersistNode(ctx, coserID, parsedCoser, nextColID, sub, depth+1, idx, tr); err != nil {
			return err
		}
	}
	return nil
}

func (e *Engine) persistLeafAlbum(
	ctx context.Context,
	coserID int64,
	parsedCoser ParsedCoser,
	collectionID *int64,
	node *dirSnapshot,
	overrideTheme string,
	tr *scanTracker,
) error {
	tr.albumPaths = append(tr.albumPaths, node.relPath)

	// 增量扫描加速：目录 mtime 未变化时直接跳过文件级同步
	if tr.mode == ScanModeIncremental {
		if prevMtime, ok := tr.existingMtimes[node.relPath]; ok && prevMtime.Equal(node.mtime) {
			tr.albumsSkippedIncremental++
			return nil
		}
	}

	parsedAlb := ParseAlbumDir(node.name, parsedCoser.Name, parsedCoser.Aliases)
	if overrideTheme != "" {
		parsedAlb.ThemeTitle = overrideTheme
		parsedAlb.IssueCode = ""
	}

	albumID, err := e.store.UpsertAlbum(ctx, store.UpsertAlbumInput{
		CoserID:      coserID,
		CollectionID: collectionID,
		RelPath:      node.relPath,
		RawDirName:   node.name,
		IssueCode:    parsedAlb.IssueCode,
		ThemeTitle:   parsedAlb.ThemeTitle,
		DeclaredSpec: parsedAlb.DeclaredSpec,
		DirMtime:     node.mtime,
	})
	if err != nil {
		return err
	}

	items := make([]store.UpsertMediaInput, 0, len(node.media))
	for _, mf := range node.media {
		items = append(items, toMediaInput(albumID, nil, mf))
	}

	if err := e.store.SyncAlbumMediaItems(ctx, albumID, items); err != nil {
		return err
	}
	tr.albumsSynced++
	tr.mediaSynced += len(items)
	return nil
}

func (e *Engine) persistSectionedAlbum(
	ctx context.Context,
	coserID int64,
	parsedCoser ParsedCoser,
	collectionID *int64,
	node *dirSnapshot,
	mediaSubDirs []*dirSnapshot,
	tr *scanTracker,
) error {
	tr.albumPaths = append(tr.albumPaths, node.relPath)

	parsedAlb := ParseAlbumDir(node.name, parsedCoser.Name, parsedCoser.Aliases)
	albumID, err := e.store.UpsertAlbum(ctx, store.UpsertAlbumInput{
		CoserID:      coserID,
		CollectionID: collectionID,
		RelPath:      node.relPath,
		RawDirName:   node.name,
		IssueCode:    parsedAlb.IssueCode,
		ThemeTitle:   parsedAlb.ThemeTitle,
		DeclaredSpec: parsedAlb.DeclaredSpec,
		DirMtime:     node.mtime,
	})
	if err != nil {
		return err
	}

	var allItems []store.UpsertMediaInput
	for _, mf := range node.media {
		allItems = append(allItems, toMediaInput(albumID, nil, mf))
	}

	for idx, sub := range mediaSubDirs {
		dispName, order, ok := ClassifySectionDir(sub.name)
		if !ok {
			dispName = sub.name
			order = 100 + idx
		}
		secID, err := e.store.UpsertAlbumSection(ctx, store.UpsertSectionInput{
			AlbumID:   albumID,
			Name:      dispName,
			RelPath:   sub.relPath,
			SortOrder: order,
		})
		if err != nil {
			return err
		}
		sid := secID
		for _, mf := range collectAllSubtreeMedia(sub) {
			allItems = append(allItems, toMediaInput(albumID, &sid, mf))
		}
	}

	if err := e.store.SyncAlbumMediaItems(ctx, albumID, allItems); err != nil {
		return err
	}
	tr.albumsSynced++
	tr.mediaSynced += len(allItems)
	return nil
}

func collectAllSubtreeMedia(node *dirSnapshot) []rawFileEntry {
	var out []rawFileEntry
	out = append(out, node.media...)
	for _, sub := range node.subDirs {
		out = append(out, collectAllSubtreeMedia(sub)...)
	}
	return out
}

func toMediaInput(albumID int64, sectionID *int64, mf rawFileEntry) store.UpsertMediaInput {
	mtype := "image"
	if mf.cls.Kind == FileKindVideo {
		mtype = "video"
	}
	return store.UpsertMediaInput{
		AlbumID:       albumID,
		SectionID:     sectionID,
		RelPath:       mf.relPath,
		FileName:      mf.name,
		Ext:           mf.cls.Ext,
		MediaType:     mtype,
		SortKey:       NaturalSortKey(mf.name),
		FileSizeBytes: mf.sizeBytes,
		FileMtime:     mf.mtime,
	}
}

// SyncCoserByID 针对单个 Coser 目录执行极速定向增量同步（用于单个压缩包解压落盘后的毫秒级实时入库与封面唤醒）
func (e *Engine) SyncCoserByID(ctx context.Context, coserID int64) error {
	if e.store == nil {
		return fmt.Errorf("数据库未连接")
	}

	e.execMu.Lock()
	defer e.execMu.Unlock()

	coserDetail, err := e.store.GetCoserDetail(ctx, coserID)
	if err != nil {
		return fmt.Errorf("查询目标 Coser 失败: %w", err)
	}

	dirName := coserDetail.DirName
	absPath := filepath.Join(e.mediaRoot, dirName)
	info, err := os.Stat(absPath)
	if err != nil || !info.IsDir() {
		return fmt.Errorf("Coser 目录不可访问 (%s): %w", absPath, err)
	}

	existingMtimes, _ := e.store.GetAlbumDirMtimes(ctx)
	tr := &scanTracker{
		mode:           ScanModeIncremental,
		existingMtimes: existingMtimes,
	}

	parsedCoser := ParseCoserDir(dirName)
	coserTree, err := e.buildDirSnapshot(ctx, absPath, dirName, dirName, tr)
	if err != nil {
		return err
	}

	if err := e.persistArchivesAndJunk(ctx, coserID, coserTree, "", tr); err != nil {
		return err
	}
	if len(coserTree.media) > 0 {
		if err := e.persistLeafAlbum(ctx, coserID, parsedCoser, nil, coserTree, "散图合集", tr); err != nil {
			return err
		}
	}
	for idx, child := range coserTree.subDirs {
		if !child.hasMediaInSubtree {
			continue
		}
		if err := e.classifyAndPersistNode(ctx, coserID, parsedCoser, nil, child, 1, idx, tr); err != nil {
			return err
		}
	}

	if err := e.store.RefreshAggregatesAndDefaults(ctx); err != nil {
		return err
	}

	e.mu.Lock()
	hook := e.onAfter
	e.mu.Unlock()
	if hook != nil {
		hook()
	}
	return nil
}

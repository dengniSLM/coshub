package archive

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/dengniSLM/coshub/backend/internal/store"
)

// InspectEntry 表示压缩包内部单个条目（免解压头部清单探测）
type InspectEntry struct {
	Path      string `json:"path"`
	SizeBytes int64  `json:"sizeBytes"`
	IsDir     bool   `json:"isDir"`
	Encrypted bool   `json:"encrypted"`
	Category  string `json:"category"` // "image" | "video" | "archive" | "junk" | "folder" | "other"
}

// InspectResult 汇总免解压探测到的压缩包内部目录结构与加密/嵌套特征
type InspectResult struct {
	ArchiveID          int64          `json:"archiveId"`
	FileName           string         `json:"fileName"`
	RelPath            string         `json:"relPath"`
	DetectedFormat     string         `json:"detectedFormat"`
	HeaderEncrypted    bool           `json:"headerEncrypted"`
	UnlockRequired     bool           `json:"unlockRequired"`
	ContentEncrypted   bool           `json:"contentEncrypted"`
	TotalFiles         int            `json:"totalFiles"`
	TotalFolders       int            `json:"totalFolders"`
	UnpackedBytes      int64          `json:"unpackedBytes"`
	MediaCount         int            `json:"mediaCount"`
	NestedArchiveCount int            `json:"nestedArchiveCount"`
	JunkCount          int            `json:"junkCount"`
	EntriesTruncated   bool           `json:"entriesTruncated"`
	Entries            []InspectEntry `json:"entries"`
}

// Inspect 调用 7zz l -slt 快速读取压缩包头部文件清单（零磁盘写入，自动代入密码本尝试解开加密头）
func (e *Extractor) Inspect(
	ctx context.Context,
	pkg store.ArchivePackage,
	passwordBook []string,
	overridePwd string,
) (InspectResult, error) {
	base := InspectResult{
		ArchiveID:      pkg.ID,
		FileName:       pkg.FileName,
		RelPath:        pkg.RelPath,
		DetectedFormat: pkg.DetectedFormat,
		Entries:        make([]InspectEntry, 0),
	}

	primaryAbs, err := e.resolveInsideRoot(pkg.RelPath)
	if err != nil {
		return base, err
	}
	if info, stErr := os.Stat(primaryAbs); stErr != nil || info.IsDir() {
		return base, fmt.Errorf("归档源文件不可访问: %s", pkg.RelPath)
	}

	// 优先尝试临时指定密码，若未指定则先用空密码秒列非头加密包，遇到加密头再依次用密码本解密目录表
	var candidates []string
	if trimmed := strings.TrimSpace(overridePwd); trimmed != "" {
		candidates = buildPasswordCandidates(trimmed, passwordBook)
	} else {
		candidates = append([]string{""}, buildPasswordCandidates("", passwordBook)...)
	}

	seen := make(map[string]struct{}, len(candidates))
	sawHeaderLock := false

	for _, pwd := range candidates {
		if _, dup := seen[pwd]; dup {
			continue
		}
		seen[pwd] = struct{}{}

		subCtx, cancel := context.WithTimeout(ctx, 8*time.Second)
		cmd := exec.CommandContext(subCtx, e.bin7zz, "l", "-slt", "-y", "-p"+pwd, primaryAbs)
		var stdout, stderr bytes.Buffer
		cmd.Stdout = &stdout
		cmd.Stderr = &stderr
		runErr := cmd.Run()
		cancel()

		combined := stdout.String() + "\n" + stderr.String()
		if runErr == nil {
			parsed := Parse7zzSLTOutput(stdout.String(), 160)
			parsed.ArchiveID = pkg.ID
			parsed.FileName = pkg.FileName
			parsed.RelPath = pkg.RelPath
			parsed.DetectedFormat = pkg.DetectedFormat
			if pwd != "" && sawHeaderLock {
				parsed.HeaderEncrypted = true
			}
			return parsed, nil
		}

		low := strings.ToLower(combined)
		if strings.Contains(low, "wrong password") ||
			strings.Contains(low, "can not open encrypted archive") ||
			strings.Contains(low, "headers error") ||
			strings.Contains(low, "encrypted") {
			sawHeaderLock = true
			continue
		}
	}

	if sawHeaderLock {
		base.HeaderEncrypted = true
		base.ContentEncrypted = true
		base.UnlockRequired = true
		return base, nil
	}

	return base, fmt.Errorf("无法读取压缩包目录表，请检查 7zz 工具或归档完整性")
}

// Parse7zzSLTOutput 解析 `7zz l -slt` 技术清单文本并自动分类统计包内媒体、内层嵌套包与广告文件
func Parse7zzSLTOutput(raw string, maxEntries int) InspectResult {
	if maxEntries <= 0 {
		maxEntries = 150
	}
	res := InspectResult{
		Entries: make([]InspectEntry, 0, min(maxEntries, 32)),
	}

	// 7zz -slt 输出以 "----------" 分隔归档元信息头与后续逐文件属性块
	idxSep := strings.Index(raw, "----------")
	body := raw
	if idxSep >= 0 {
		headerPart := raw[:idxSep]
		if strings.Contains(strings.ToLower(headerPart), "encrypted = +") {
			res.HeaderEncrypted = true
			res.ContentEncrypted = true
		}
		body = raw[idxSep+len("----------"):]
	}

	lines := strings.Split(strings.ReplaceAll(body, "\r\n", "\n"), "\n")
	curBlock := make(map[string]string, 8)

	flushBlock := func() {
		if len(curBlock) == 0 {
			return
		}
		entryPath := strings.TrimSpace(curBlock["Path"])
		if entryPath == "" {
			clear(curBlock)
			return
		}

		isDir := curBlock["Folder"] == "+"
		if attr := curBlock["Attributes"]; strings.HasPrefix(strings.ToUpper(attr), "D") {
			isDir = true
		}
		encrypted := curBlock["Encrypted"] == "+"
		if encrypted {
			res.ContentEncrypted = true
		}
		var sz int64
		if rawSz := strings.TrimSpace(curBlock["Size"]); rawSz != "" {
			if parsed, err := strconv.ParseInt(rawSz, 10, 64); err == nil && parsed > 0 {
				sz = parsed
			}
		}

		cat := classifyInspectEntry(entryPath, sz, isDir)
		if isDir {
			res.TotalFolders++
		} else {
			res.TotalFiles++
			res.UnpackedBytes += sz
			switch cat {
			case "image", "video":
				res.MediaCount++
			case "archive":
				res.NestedArchiveCount++
			case "junk":
				res.JunkCount++
			}
		}

		if len(res.Entries) < maxEntries {
			res.Entries = append(res.Entries, InspectEntry{
				Path:      entryPath,
				SizeBytes: sz,
				IsDir:     isDir,
				Encrypted: encrypted,
				Category:  cat,
			})
		} else {
			res.EntriesTruncated = true
		}
		clear(curBlock)
	}

	for _, line := range lines {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" {
			flushBlock()
			continue
		}
		eq := strings.Index(trimmed, " = ")
		if eq > 0 {
			k := strings.TrimSpace(trimmed[:eq])
			v := strings.TrimSpace(trimmed[eq+3:])
			curBlock[k] = v
		}
	}
	flushBlock()

	return res
}

func classifyInspectEntry(entryPath string, sizeBytes int64, isDir bool) string {
	if isDir {
		return "folder"
	}
	base := filepath.Base(filepath.FromSlash(entryPath))
	ext := strings.ToLower(filepath.Ext(base))

	switch ext {
	case ".jpg", ".jpeg", ".png", ".webp", ".gif", ".bmp", ".avif":
		return "image"
	case ".mp4", ".mov", ".webm", ".mkv", ".mts", ".m2ts", ".ts", ".wmv", ".avi", ".flv":
		return "video"
	case ".7z", ".rar", ".zip", ".001", ".z01":
		return "archive"
	case ".url", ".lnk", ".bat", ".html", ".htm", ".chm", ".ug-tmp":
		return "junk"
	case ".txt":
		lowName := strings.ToLower(base)
		for _, kw := range []string{"网站", "地址", "浏览器", "资源", "分享", "福利", "打开", "http", "www"} {
			if strings.Contains(lowName, kw) {
				return "junk"
			}
		}
		return "other"
	case "":
		// 无扩展名且大于 1MB 的包内大文件大概率是第二层防和谐内层压缩包（如 "063"）
		if sizeBytes >= 1024*1024 {
			return "archive"
		}
	}
	return "other"
}

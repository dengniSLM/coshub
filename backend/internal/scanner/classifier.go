package scanner

import (
	"bytes"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

// FileKind 表示扫描过程中单个物理文件的分类结果
type FileKind int

const (
	FileKindIgnore FileKind = iota
	FileKindImage
	FileKindVideo
	FileKindArchive
	FileKindJunk
)

// ClassifiedFile 保存文件分类及附加详情
type ClassifiedFile struct {
	Kind           FileKind
	Ext            string
	ArchiveFormat  string // "7z" | "rar5" | "rar4" | "zip"
	ArchiveGroupKey string // 用于将多分卷归并到同一主归档包
	IsSecondaryVol bool   // 是否为非首卷分卷（如 .7z.002 / .part2.rar）
	JunkRule       string
}

var imageExts = map[string]struct{}{
	"jpg": {}, "jpeg": {}, "png": {}, "webp": {}, "gif": {}, "bmp": {}, "avif": {},
}

var videoExts = map[string]struct{}{
	"mp4": {}, "mov": {}, "webm": {}, "mkv": {}, "mts": {}, "ts": {},
	"m2ts": {}, "wmv": {}, "avi": {}, "flv": {}, "m4v": {},
}

var junkExts = map[string]string{
	"url":    "shortcut_url",
	"ug-tmp": "ugreen_temp",
	"bat":    "batch_script",
	"html":   "promo_html",
	"htm":    "promo_html",
	"lnk":    "windows_lnk",
	"chm":    "promo_chm",
}

var adTxtKeywords = []string{
	"网站", "浏览器", "地址", "声明", "天堂", "资源", "论坛", "关注",
	"说明", "福利", "解压", "电报", "群", "最新",
	".com", ".net", ".vip", ".cc", ".org", ".xyz", "http",
}

var (
	multi7zOrZipVolRe = regexp.MustCompile(`(?i)^(.+\.(?:7z|zip))\.(\d{3})$`)
	partRarVolRe      = regexp.MustCompile(`(?i)^(.+)\.part0*(\d+)\.rar$`)
	oldRarVolRe       = regexp.MustCompile(`(?i)^(.+)\.r(\d{2})$`)
)

var (
	magic7z   = []byte{0x37, 0x7A, 0xBC, 0xAF, 0x27, 0x1C}
	magicRAR5 = []byte{0x52, 0x61, 0x72, 0x21, 0x1A, 0x07, 0x01, 0x00}
	magicRAR4 = []byte{0x52, 0x61, 0x72, 0x21, 0x1A, 0x07, 0x00}
	magicZIP  = []byte{0x50, 0x4B, 0x03, 0x04}
)

// ClassifyFile 根据文件名、路径深度、体积及头部魔数对单个文件进行精准归类
func ClassifyFile(absPath string, relPath string, fileName string, sizeBytes int64) ClassifiedFile {
	// 1. 忽略隐藏文件与根目录用户自用维护脚本
	if strings.HasPrefix(fileName, ".") {
		return ClassifiedFile{Kind: FileKindIgnore}
	}
	if relPath == "清理其他文件" {
		return ClassifiedFile{Kind: FileKindIgnore}
	}

	lowerName := strings.ToLower(fileName)

	// 2. 优先检查多分卷压缩包命名模式（如 xxx.7z.001 / xxx.7z.002 / xxx.part1.rar / xxx.r00）
	if m := multi7zOrZipVolRe.FindStringSubmatch(fileName); m != nil {
		baseKey := strings.ToLower(m[1])
		volNo := m[2]
		fmtGuess := "7z"
		if strings.HasSuffix(baseKey, ".zip") {
			fmtGuess = "zip"
		}
		if volNo == "001" {
			if sniffed := SniffArchiveMagic(absPath); sniffed != "" {
				fmtGuess = sniffed
			}
		}
		return ClassifiedFile{
			Kind:            FileKindArchive,
			Ext:             volNo,
			ArchiveFormat:   fmtGuess,
			ArchiveGroupKey: baseKey,
			IsSecondaryVol:  volNo != "001",
		}
	}
	if m := partRarVolRe.FindStringSubmatch(fileName); m != nil {
		baseKey := strings.ToLower(m[1]) + ".rar"
		isFirst := m[2] == "1"
		fmtGuess := "rar5"
		if isFirst {
			if sniffed := SniffArchiveMagic(absPath); sniffed != "" {
				fmtGuess = sniffed
			}
		}
		return ClassifiedFile{
			Kind:            FileKindArchive,
			Ext:             "rar",
			ArchiveFormat:   fmtGuess,
			ArchiveGroupKey: baseKey,
			IsSecondaryVol:  !isFirst,
		}
	}
	if m := oldRarVolRe.FindStringSubmatch(fileName); m != nil {
		return ClassifiedFile{
			Kind:            FileKindArchive,
			Ext:             "rar",
			ArchiveFormat:   "rar4",
			ArchiveGroupKey: strings.ToLower(m[1]) + ".rar",
			IsSecondaryVol:  true,
		}
	}

	ext := strings.TrimPrefix(strings.ToLower(filepath.Ext(lowerName)), ".")

	// 3. 推广垃圾文件判定
	if rule, isJunkExt := junkExts[ext]; isJunkExt {
		return ClassifiedFile{Kind: FileKindJunk, Ext: ext, JunkRule: rule}
	}
	if ext == "txt" {
		for _, kw := range adTxtKeywords {
			if strings.Contains(lowerName, kw) {
				return ClassifiedFile{Kind: FileKindJunk, Ext: ext, JunkRule: "promo_txt"}
			}
		}
		return ClassifiedFile{Kind: FileKindIgnore, Ext: ext}
	}

	// 4. 图片与视频判定
	if _, ok := imageExts[ext]; ok {
		return ClassifiedFile{Kind: FileKindImage, Ext: ext}
	}
	if _, ok := videoExts[ext]; ok {
		return ClassifiedFile{Kind: FileKindVideo, Ext: ext}
	}

	// 5. 标准压缩后缀或无扩展名文件（魔数嗅探，如 001森萝财团/070-075 [GG]/070）
	if ext == "7z" || ext == "rar" || ext == "zip" {
		detected := SniffArchiveMagic(absPath)
		if detected == "" {
			detected = ext
		}
		return ClassifiedFile{
			Kind:            FileKindArchive,
			Ext:             ext,
			ArchiveFormat:   detected,
			ArchiveGroupKey: lowerName,
		}
	}

	if ext == "" && sizeBytes >= 32 {
		if detected := SniffArchiveMagic(absPath); detected != "" {
			return ClassifiedFile{
				Kind:            FileKindArchive,
				Ext:             "",
				ArchiveFormat:   detected,
				ArchiveGroupKey: lowerName,
			}
		}
	}

	return ClassifiedFile{Kind: FileKindIgnore, Ext: ext}
}

// SniffArchiveMagic 读取文件前 32 字节匹配常见压缩归档魔数签名
func SniffArchiveMagic(absPath string) string {
	f, err := os.Open(absPath)
	if err != nil {
		return ""
	}
	defer f.Close()

	var header [32]byte
	n, err := io.ReadFull(f, header[:])
	if err != nil && err != io.ErrUnexpectedEOF && err != io.EOF {
		return ""
	}
	buf := header[:n]

	switch {
	case bytes.HasPrefix(buf, magic7z):
		return "7z"
	case bytes.HasPrefix(buf, magicRAR5):
		return "rar5"
	case bytes.HasPrefix(buf, magicRAR4):
		return "rar4"
	case bytes.HasPrefix(buf, magicZIP):
		return "zip"
	default:
		return ""
	}
}

// IsExtractedJunkFile 判断解压工作区中的单个文件是否属于可安全直接物理剔除的推广垃圾或系统残留文件。
// 安全红线：凡扩展名命中图片、视频或压缩归档格式的，一律返回 false，确保绝不误伤任何媒体文件（即使文件名含网址前缀）。
func IsExtractedJunkFile(fileName string) (bool, string) {
	lowerName := strings.ToLower(strings.TrimSpace(fileName))
	if lowerName == "" {
		return false, ""
	}
	switch lowerName {
	case "thumbs.db", "desktop.ini", ".ds_store", "__macosx":
		return true, "os_metadata"
	}

	ext := strings.TrimPrefix(strings.ToLower(filepath.Ext(lowerName)), ".")
	if _, isImg := imageExts[ext]; isImg {
		return false, ""
	}
	if _, isVid := videoExts[ext]; isVid {
		return false, ""
	}
	switch ext {
	case "7z", "rar", "zip", "001", "z01":
		return false, ""
	}

	if rule, isJunk := junkExts[ext]; isJunk {
		return true, rule
	}
	if ext == "txt" {
		for _, kw := range adTxtKeywords {
			if strings.Contains(lowerName, kw) {
				return true, "promo_txt"
			}
		}
	}
	return false, ""
}

package media

import (
	"fmt"
	"image"
	_ "image/gif"
	_ "image/jpeg"
	_ "image/png"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"golang.org/x/image/webp"
)

// CacheUsageStats 汇总衍生缓存卷下 L1 缩略图、L2 阅读高清预览图与兼容 MP4 视频缓存的占用指标
type CacheUsageStats struct {
	CacheRoot    string `json:"cacheRoot"`
	ThumbFiles   int    `json:"thumbFiles"`
	ThumbBytes   int64  `json:"thumbBytes"`
	PreviewFiles int    `json:"previewFiles"`
	PreviewBytes int64  `json:"previewBytes"`
	VideoFiles   int    `json:"videoFiles"`
	VideoBytes   int64  `json:"videoBytes"`
	TotalFiles   int    `json:"totalFiles"`
	TotalBytes   int64  `json:"totalBytes"`
}

// CacheCleanupResult 描述一次孤儿缓存清理或 L2 LRU 瘦身操作的结果
type CacheCleanupResult struct {
	DeletedFiles int             `json:"deletedFiles"`
	FreedBytes   int64           `json:"freedBytes"`
	UsageAfter   CacheUsageStats `json:"usageAfter"`
}

// ComputeImageDHash 计算图像的 64-bit 水平差值感知哈希（9x8 盒式平均灰度矩阵）
func ComputeImageDHash(img image.Image) int64 {
	if img == nil {
		return 0
	}
	b := img.Bounds()
	w, h := b.Dx(), b.Dy()
	if w < 2 || h < 2 {
		return 0
	}

	const cols = 9
	const rows = 8
	var gray [rows][cols]float64

	// 每个网格单元内最多取 4x4 均匀采样点求均值，兼顾抗锯齿稳定性与亚毫秒级计算速度
	for r := 0; r < rows; r++ {
		y0 := b.Min.Y + (r*h)/rows
		y1 := b.Min.Y + ((r+1)*h)/rows
		if y1 <= y0 {
			y1 = y0 + 1
		}
		stepY := maxInt((y1-y0)/4, 1)

		for c := 0; c < cols; c++ {
			x0 := b.Min.X + (c*w)/cols
			x1 := b.Min.X + ((c+1)*w)/cols
			if x1 <= x0 {
				x1 = x0 + 1
			}
			stepX := maxInt((x1-x0)/4, 1)

			var lumSum float64
			var samples int
			for y := y0; y < y1; y += stepY {
				for x := x0; x < x1; x += stepX {
					cr, cg, cb, _ := img.At(x, y).RGBA()
					lum := 0.299*float64(cr>>8) + 0.587*float64(cg>>8) + 0.114*float64(cb>>8)
					lumSum += lum
					samples++
				}
			}
			if samples > 0 {
				gray[r][c] = lumSum / float64(samples)
			}
		}
	}

	var hash uint64
	for r := 0; r < rows; r++ {
		for c := 0; c < cols-1; c++ {
			hash <<= 1
			if gray[r][c] > gray[r][c+1] {
				hash |= 1
			}
		}
	}
	return int64(hash)
}

// ComputeDHashFromCachedThumb 从本地缓存的 L1 缩略图计算 64-bit dHash（无需读取源目录大体积原图）
func (p *Processor) ComputeDHashFromCachedThumb(thumbRelPath string) (int64, error) {
	if strings.TrimSpace(thumbRelPath) == "" {
		return 0, fmt.Errorf("缩略图缓存路径为空")
	}
	abs := filepath.Clean(filepath.Join(p.cacheRoot, filepath.FromSlash(thumbRelPath)))
	prefix := p.cacheRoot + string(filepath.Separator)
	if !strings.HasPrefix(abs, prefix) {
		return 0, fmt.Errorf("非法的缩略图缓存路径")
	}

	f, err := os.Open(abs)
	if err != nil {
		return 0, err
	}
	defer f.Close()

	var img image.Image
	if strings.HasSuffix(strings.ToLower(abs), ".webp") {
		img, err = webp.Decode(f)
	} else {
		img, _, err = image.Decode(f)
	}
	if err != nil || img == nil {
		return 0, fmt.Errorf("解码缩略图失败: %w", err)
	}
	return ComputeImageDHash(img), nil
}

// InspectCacheUsage 统计衍生缓存卷下 thumbs、previews 与 videos 的文件数量及磁盘体积
func (p *Processor) InspectCacheUsage() CacheUsageStats {
	stats := CacheUsageStats{
		CacheRoot: p.cacheRoot,
	}
	if p.cacheRoot == "" {
		return stats
	}

	stats.ThumbFiles, stats.ThumbBytes = walkBucketStats(filepath.Join(p.cacheRoot, "thumbs"))
	stats.PreviewFiles, stats.PreviewBytes = walkBucketStats(filepath.Join(p.cacheRoot, "previews"))
	stats.VideoFiles, stats.VideoBytes = walkBucketStats(filepath.Join(p.cacheRoot, "videos"))
	stats.TotalFiles = stats.ThumbFiles + stats.PreviewFiles + stats.VideoFiles
	stats.TotalBytes = stats.ThumbBytes + stats.PreviewBytes + stats.VideoBytes
	return stats
}

func walkBucketStats(dir string) (files int, bytes int64) {
	_ = filepath.WalkDir(dir, func(_ string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return nil
		}
		if strings.Contains(d.Name(), ".tmp.") {
			return nil
		}
		if info, stErr := d.Info(); stErr == nil {
			files++
			bytes += info.Size()
		}
		return nil
	})
	return files, bytes
}

type cachedFileMeta struct {
	absPath string
	size    int64
	mtime   time.Time
}

// PrunePreviewCacheLRU 将 L2 阅读高清预览图缓存按修改时间从旧到新淘汰至不超过 maxKeepBytes（传 0 则清空全部 L2 预览缓存，保留 L1 缩略图）
func (p *Processor) PrunePreviewCacheLRU(maxKeepBytes int64) CacheCleanupResult {
	return p.pruneBucketLRU("previews", maxKeepBytes)
}

// PruneVideoCacheLRU 将兼容重封装/转码 MP4 视频缓存按访问/修改时间从旧到新淘汰至不超过 maxKeepBytes（传 0 则清空全部兼容视频缓存）
func (p *Processor) PruneVideoCacheLRU(maxKeepBytes int64) CacheCleanupResult {
	return p.pruneBucketLRU("videos", maxKeepBytes)
}

func (p *Processor) pruneBucketLRU(bucket string, maxKeepBytes int64) CacheCleanupResult {
	if maxKeepBytes < 0 {
		maxKeepBytes = 0
	}
	targetDir := filepath.Join(p.cacheRoot, bucket)
	prefix := p.cacheRoot + string(filepath.Separator)

	var entries []cachedFileMeta
	var currentBytes int64

	_ = filepath.WalkDir(targetDir, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return nil
		}
		if strings.Contains(d.Name(), ".tmp.") {
			return nil
		}
		cleanAbs := filepath.Clean(path)
		if !strings.HasPrefix(cleanAbs, prefix) {
			return nil
		}
		if info, stErr := d.Info(); stErr == nil {
			sz := info.Size()
			currentBytes += sz
			entries = append(entries, cachedFileMeta{
				absPath: cleanAbs,
				size:    sz,
				mtime:   info.ModTime(),
			})
		}
		return nil
	})

	var deleted int
	var freed int64
	if currentBytes > maxKeepBytes {
		// 最旧的文件排在最前优先淘汰
		sort.Slice(entries, func(i, j int) bool {
			return entries[i].mtime.Before(entries[j].mtime)
		})
		for _, item := range entries {
			if currentBytes <= maxKeepBytes {
				break
			}
			if err := os.Remove(item.absPath); err == nil {
				deleted++
				freed += item.size
				currentBytes -= item.size
			}
		}
	}

	return CacheCleanupResult{
		DeletedFiles: deleted,
		FreedBytes:   freed,
		UsageAfter:   p.InspectCacheUsage(),
	}
}

// CleanOrphanCacheFiles 对比数据库中现存的全部媒体相对路径，精确清扫因源套图删除/重命名遗留的孤儿衍生缓存
func (p *Processor) CleanOrphanCacheFiles(validMediaRelPaths []string) CacheCleanupResult {
	validBasenames := make(map[string]struct{}, len(validMediaRelPaths)*4)
	for _, rel := range validMediaRelPaths {
		for _, ext := range []string{"webp", "png"} {
			tRel := CacheShardRelPath("thumbs", rel, ext)
			validBasenames[filepath.Base(tRel)] = struct{}{}
		}
		validBasenames[filepath.Base(CompatVideoCacheRelPath(rel, CompatModeAuto))] = struct{}{}
		validBasenames[filepath.Base(CompatVideoCacheRelPath(rel, CompatModeH264))] = struct{}{}
	}

	prefix := p.cacheRoot + string(filepath.Separator)
	var deleted int
	var freed int64

	for _, bucket := range []string{"thumbs", "previews", "videos"} {
		dir := filepath.Join(p.cacheRoot, bucket)
		_ = filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
			if err != nil || d.IsDir() {
				return nil
			}
			name := d.Name()
			if strings.Contains(name, ".tmp.") {
				return nil
			}
			if _, ok := validBasenames[name]; ok {
				return nil
			}
			cleanAbs := filepath.Clean(path)
			if !strings.HasPrefix(cleanAbs, prefix) {
				return nil
			}
			if info, stErr := d.Info(); stErr == nil {
				if rmErr := os.Remove(cleanAbs); rmErr == nil {
					deleted++
					freed += info.Size()
				}
			}
			return nil
		})
	}

	return CacheCleanupResult{
		DeletedFiles: deleted,
		FreedBytes:   freed,
		UsageAfter:   p.InspectCacheUsage(),
	}
}

package media

import (
	"image"
	"image/color"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestComputeImageDHashConsistency(t *testing.T) {
	// 构造左亮右暗渐变图案（高分辨率 180x160 vs 缩小版 45x40 应产出完全一致的感知 dHash）
	makeGradient := func(w, h int) image.Image {
		img := image.NewRGBA(image.Rect(0, 0, w, h))
		for y := 0; y < h; y++ {
			for x := 0; x < w; x++ {
				v := uint8(255 - (x*200)/w + (y*30)/h)
				img.Set(x, y, color.RGBA{R: v, G: v, B: v, A: 255})
			}
		}
		return img
	}

	hLarge := ComputeImageDHash(makeGradient(180, 160))
	hSmall := ComputeImageDHash(makeGradient(45, 40))
	if hLarge == 0 {
		t.Fatalf("渐变图像 dHash 不应为 0")
	}
	if hLarge != hSmall {
		t.Fatalf("不同缩放尺寸的同构图应具有相同 dHash: large=%016x small=%016x", uint64(hLarge), uint64(hSmall))
	}
}

func TestCacheUsageLRUPruneAndOrphanClean(t *testing.T) {
	cacheRoot := t.TempDir()
	proc := NewProcessor(t.TempDir(), cacheRoot, "", nil)

	// 写入 1 个合法缩略图 + 1 个孤儿缩略图 + 2 个新旧不同的 L2 预览图
	validRel := "001Coser/NO.001/1.jpg"
	validThumb := filepath.Join(cacheRoot, filepath.FromSlash(CacheShardRelPath("thumbs", validRel, "webp")))
	orphanThumb := filepath.Join(cacheRoot, "thumbs", "ff", "ee", "deadbeef.webp")
	oldPreview := filepath.Join(cacheRoot, filepath.FromSlash(CacheShardRelPath("previews", validRel, "webp")))
	newPreviewRel := "001Coser/NO.001/2.jpg"
	newPreview := filepath.Join(cacheRoot, filepath.FromSlash(CacheShardRelPath("previews", newPreviewRel, "webp")))

	for _, p := range []string{validThumb, orphanThumb, oldPreview, newPreview} {
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	_ = os.WriteFile(validThumb, make([]byte, 100), 0o644)
	_ = os.WriteFile(orphanThumb, make([]byte, 150), 0o644)
	_ = os.WriteFile(oldPreview, make([]byte, 400), 0o644)
	_ = os.WriteFile(newPreview, make([]byte, 400), 0o644)

	oldTime := time.Now().Add(-2 * time.Hour)
	_ = os.Chtimes(oldPreview, oldTime, oldTime)

	usage := proc.InspectCacheUsage()
	if usage.ThumbFiles != 2 || usage.PreviewFiles != 2 || usage.TotalBytes != 1050 {
		t.Fatalf("缓存统计不符: %+v", usage)
	}

	// 1. 孤儿清理：仅保留 validRel 与 newPreviewRel，orphanThumb 应被删除
	orphanRes := proc.CleanOrphanCacheFiles([]string{validRel, newPreviewRel})
	if orphanRes.DeletedFiles != 1 || orphanRes.FreedBytes != 150 {
		t.Fatalf("孤儿缓存清理结果不符: %+v", orphanRes)
	}

	// 2. L2 预览图 LRU 淘汰至上限 500 字节：应淘汰较旧的 oldPreview，保留 newPreview 与全部 L1 thumbs
	lruRes := proc.PrunePreviewCacheLRU(500)
	if lruRes.DeletedFiles != 1 || lruRes.FreedBytes != 400 {
		t.Fatalf("LRU 预览缓存瘦身不符: %+v", lruRes)
	}
	if _, err := os.Stat(oldPreview); !os.IsNotExist(err) {
		t.Fatalf("旧预览图应被 LRU 淘汰")
	}
	if _, err := os.Stat(newPreview); err != nil {
		t.Fatalf("新预览图应被保留")
	}
	if _, err := os.Stat(validThumb); err != nil {
		t.Fatalf("L1 缩略图不应受 L2 LRU 瘦身影响")
	}

	// 3. 验证 videos/ 兼容视频缓存统计、孤儿清理与独立 LRU 回收
	validVidRel := "097少女映画/NO.040/SP.MTS"
	validVidCache := filepath.Join(cacheRoot, filepath.FromSlash(CompatVideoCacheRelPath(validVidRel, CompatModeAuto)))
	orphanVidCache := filepath.Join(cacheRoot, "videos", "aa", "bb", "orphanvideo.mp4")
	for _, p := range []string{validVidCache, orphanVidCache} {
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	_ = os.WriteFile(validVidCache, make([]byte, 1024), 0o644)
	_ = os.WriteFile(orphanVidCache, make([]byte, 2048), 0o644)

	usageWithVid := proc.InspectCacheUsage()
	if usageWithVid.VideoFiles != 2 || usageWithVid.VideoBytes != 3072 {
		t.Fatalf("兼容视频缓存统计不符: %+v", usageWithVid)
	}

	vidOrphanRes := proc.CleanOrphanCacheFiles([]string{validRel, newPreviewRel, validVidRel})
	if vidOrphanRes.DeletedFiles != 1 || vidOrphanRes.FreedBytes != 2048 {
		t.Fatalf("孤儿视频缓存清理结果不符: %+v", vidOrphanRes)
	}

	vidClearRes := proc.PruneVideoCacheLRU(0)
	if vidClearRes.DeletedFiles != 1 || vidClearRes.FreedBytes != 1024 || vidClearRes.UsageAfter.VideoFiles != 0 {
		t.Fatalf("清空兼容视频缓存结果不符: %+v", vidClearRes)
	}
}

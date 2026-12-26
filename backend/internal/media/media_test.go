package media

import (
	"context"
	"image"
	"image/color"
	"image/jpeg"
	"io"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/dengniSLM/coshub/backend/internal/store"
)

func TestProcessorImageThumbAndPreview(t *testing.T) {
	mediaRoot := t.TempDir()
	cacheRoot := t.TempDir()

	// 故意使用含中文、空格与方括号的真实目录风格，验证 libvips/fallback 兼容性
	relPath := "0002咬一口兔娘(Yiko湿润兔)/咬一口兔娘 NO.001 特别授课 [52P 638MB]/(1).jpg"
	srcAbs := filepath.Join(mediaRoot, filepath.FromSlash(relPath))
	if err := os.MkdirAll(filepath.Dir(srcAbs), 0o755); err != nil {
		t.Fatal(err)
	}

	// 生成一张 2400x1600 的大红调明暗中心高光测试 JPEG（同时验证主色调提取与非零 64-bit dHash）
	img := image.NewRGBA(image.Rect(0, 0, 2400, 1600))
	for y := 0; y < 1600; y++ {
		for x := 0; x < 2400; x++ {
			rVal := uint8(230)
			if x > 1200 {
				rVal = uint8(170)
			}
			img.Set(x, y, color.RGBA{R: rVal, G: 50, B: 70, A: 255})
		}
	}
	f, err := os.Create(srcAbs)
	if err != nil {
		t.Fatal(err)
	}
	if err := jpeg.Encode(f, img, &jpeg.Options{Quality: 90}); err != nil {
		f.Close()
		t.Fatal(err)
	}
	f.Close()

	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	proc := NewProcessor(mediaRoot, cacheRoot, "", logger)

	item := store.MediaItem{
		ID:        101,
		RelPath:   relPath,
		FileName:  "(1).jpg",
		Ext:       "jpg",
		MediaType: "image",
	}

	ctx := context.Background()
	thumbAbs, upd, err := proc.EnsureThumb(ctx, item)
	if err != nil {
		t.Fatalf("EnsureThumb 失败: %v", err)
	}
	if info, err := os.Stat(thumbAbs); err != nil || info.Size() == 0 {
		t.Fatalf("缩略图文件不存在或为空: %s err=%v", thumbAbs, err)
	}
	if upd.Width != 2400 || upd.Height != 1600 {
		t.Fatalf("期望识别原图宽高 2400x1600，实际获得 %dx%d", upd.Width, upd.Height)
	}
	if upd.DominantColor == "" || upd.DominantColor == "#18181d" {
		t.Fatalf("期望提取出有效主色调，实际获得 %s", upd.DominantColor)
	}
	if upd.DHash == 0 {
		t.Fatalf("期望生成缩略图时同步计算出非零 64-bit dHash 视觉指纹")
	}

	previewAbs, err := proc.EnsurePreview(ctx, item)
	if err != nil {
		t.Fatalf("EnsurePreview 失败: %v", err)
	}
	pw, ph, _, _ := inspectDerivativeImage(previewAbs)
	if pw != 1920 || ph != 1280 {
		t.Fatalf("期望预览图等比缩放到 1920x1280，实际获得 %dx%d", pw, ph)
	}

	// 验证越界路径拦截
	if _, err := proc.ResolveMediaAbsPath("../../etc/passwd"); err == nil {
		t.Fatalf("期望越界路径被拦截但未报错")
	}
}

func TestProcessorVideoProbeAndPoster(t *testing.T) {
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		t.Skip("当前测试环境无 ffmpeg，跳过视频封面抽帧测试")
	}

	mediaRoot := t.TempDir()
	cacheRoot := t.TempDir()
	relPath := "0002咬一口兔娘/舞蹈合集 [9V]/【01】nobody.mp4"
	srcAbs := filepath.Join(mediaRoot, filepath.FromSlash(relPath))
	if err := os.MkdirAll(filepath.Dir(srcAbs), 0o755); err != nil {
		t.Fatal(err)
	}

	// 使用 ffmpeg lavfi 生成 1.5 秒 640x360 H.264 测试视频
	genCmd := exec.Command("ffmpeg",
		"-hide_banner", "-loglevel", "error",
		"-f", "lavfi", "-i", "color=c=dodgerblue:s=640x360:d=1.5",
		"-c:v", "libx264", "-pix_fmt", "yuv420p",
		"-y", srcAbs,
	)
	if out, err := genCmd.CombinedOutput(); err != nil {
		t.Fatalf("生成测试 MP4 失败: %v (%s)", err, string(out))
	}

	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	proc := NewProcessor(mediaRoot, cacheRoot, "", logger)

	item := store.MediaItem{
		ID:        202,
		RelPath:   relPath,
		FileName:  "【01】nobody.mp4",
		Ext:       "mp4",
		MediaType: "video",
	}

	thumbAbs, upd, err := proc.EnsureThumb(context.Background(), item)
	if err != nil {
		t.Fatalf("视频封面抽帧失败: %v", err)
	}
	if info, err := os.Stat(thumbAbs); err != nil || info.Size() == 0 {
		t.Fatalf("视频缩略图未落盘: %v", err)
	}
	if upd.Width != 640 || upd.Height != 360 || upd.VideoCodec != "h264" || upd.NeedsTranscode || upd.DurationSec < 1.0 {
		t.Fatalf("视频探测结果不符合预期: %+v", upd)
	}
}

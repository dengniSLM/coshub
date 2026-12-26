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

func TestShouldTranscodeVideoRules(t *testing.T) {
	cases := []struct {
		name     string
		ext      string
		vCodec   string
		vTag     string
		pixFmt   string
		aCodec   string
		expected bool
	}{
		{"标准 H.264 + AAC MP4", "mp4", "h264", "avc1", "yuv420p", "aac", false},
		{"Apple 兼容 hvc1 HEVC MP4", "mp4", "hevc", "hvc1", "yuv420p10le", "aac", false},
		{"Apple 不兼容 hev1 HEVC MP4", "mp4", "hevc", "hev1", "yuv420p", "aac", true},
		{"10-bit H.264 需重编", "mp4", "h264", "avc1", "yuv420p10le", "aac", true},
		{"MTS 容器 H.264 + AC3 需重封装", "mts", "h264", "hdpr", "yuv420p", "ac3", true},
		{"MP4 内嵌 PCM 音轨需重封装音频", "mp4", "h264", "avc1", "yuv420p", "pcm_s16le", true},
		{"MOV 内嵌 PCM 音轨原生兼容", "mov", "h264", "avc1", "yuv420p", "pcm_s16le", false},
		{"MPEG-4 Part 2 老 MP4 需转码", "mp4", "mpeg4", "mp4v", "yuv420p", "aac", true},
		{"WMV3 需转码", "wmv", "wmv3", "wmv3", "yuv420p", "wmav2", true},
	}

	for _, tc := range cases {
		got := shouldTranscodeVideo(tc.ext, tc.vCodec, tc.vTag, tc.pixFmt, tc.aCodec)
		if got != tc.expected {
			t.Errorf("[%s] shouldTranscodeVideo=%v, 期望 %v", tc.name, got, tc.expected)
		}
	}
}

func TestCompatVideoRemuxMTSAndTranscodeAVI(t *testing.T) {
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		t.Skip("当前测试环境无 ffmpeg，跳过兼容视频重封装与转码测试")
	}

	mediaRoot := t.TempDir()
	cacheRoot := t.TempDir()
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	proc := NewProcessor(mediaRoot, cacheRoot, "", logger)

	// 1. 构造复刻真实故障案例的 .MTS 视频（H.264 视频 + AC-3 音频）
	mtsRel := "097少女映画/少女映画 NO.040 时崎狂三 圣诞SM [121P-535.09 MB]/SP.MTS"
	mtsAbs := filepath.Join(mediaRoot, filepath.FromSlash(mtsRel))
	if err := os.MkdirAll(filepath.Dir(mtsAbs), 0o755); err != nil {
		t.Fatal(err)
	}
	genMTS := exec.Command("ffmpeg",
		"-hide_banner", "-loglevel", "error",
		"-f", "lavfi", "-i", "color=c=crimson:s=640x360:d=1.2",
		"-f", "lavfi", "-i", "sine=frequency=440:duration=1.2",
		"-c:v", "libx264", "-pix_fmt", "yuv420p",
		"-c:a", "ac3", "-b:a", "192k",
		"-f", "mpegts", "-y", mtsAbs,
	)
	if out, err := genMTS.CombinedOutput(); err != nil {
		t.Fatalf("生成测试 MTS 失败: %v (%s)", err, string(out))
	}

	probeMTS, err := proc.ProbeVideo(context.Background(), mtsAbs, "mts")
	if err != nil {
		t.Fatalf("ProbeVideo MTS 失败: %v", err)
	}
	if !probeMTS.NeedsTranscode || probeMTS.VideoCodec != "h264" || probeMTS.AudioCodec != "ac3" {
		t.Fatalf("MTS 探测元数据不符: %+v", probeMTS)
	}

	mtsItem := store.MediaItem{
		ID:          106907,
		RelPath:     mtsRel,
		FileName:    "SP.MTS",
		Ext:         "mts",
		MediaType:   "video",
		DurationSec: probeMTS.DurationSec,
	}

	compatMTSAbs, err := proc.EnsureCompatVideo(context.Background(), mtsItem, CompatModeAuto)
	if err != nil {
		t.Fatalf("EnsureCompatVideo MTS 无损重封装失败: %v", err)
	}
	outProbeMTS, err := proc.ProbeVideo(context.Background(), compatMTSAbs, "mp4")
	if err != nil {
		t.Fatalf("探测重封装后 MP4 失败: %v", err)
	}
	if outProbeMTS.NeedsTranscode || outProbeMTS.VideoCodec != "h264" || outProbeMTS.AudioCodec != "aac" {
		t.Fatalf("重封装后 MP4 应为浏览器原生直出兼容 (h264+aac): %+v", outProbeMTS)
	}

	// 2. 构造老编码 .AVI (mpeg4 视频 + mp3 音频)，验证自动降级重编码为 H.264 + AAC 标准 MP4
	aviRel := "037Fantasy Factory小丁/Fox miko_/MIKO1080.avi"
	aviAbs := filepath.Join(mediaRoot, filepath.FromSlash(aviRel))
	if err := os.MkdirAll(filepath.Dir(aviAbs), 0o755); err != nil {
		t.Fatal(err)
	}
	genAVI := exec.Command("ffmpeg",
		"-hide_banner", "-loglevel", "error",
		"-f", "lavfi", "-i", "color=c=seagreen:s=320x240:d=1.0",
		"-c:v", "mpeg4", "-pix_fmt", "yuv420p",
		"-y", aviAbs,
	)
	if out, err := genAVI.CombinedOutput(); err != nil {
		t.Fatalf("生成测试 AVI 失败: %v (%s)", err, string(out))
	}

	aviItem := store.MediaItem{
		ID:        106908,
		RelPath:   aviRel,
		FileName:  "MIKO1080.avi",
		Ext:       "avi",
		MediaType: "video",
	}
	compatAVIAbs, err := proc.EnsureCompatVideo(context.Background(), aviItem, CompatModeAuto)
	if err != nil {
		t.Fatalf("EnsureCompatVideo AVI 转码失败: %v", err)
	}
	outProbeAVI, err := proc.ProbeVideo(context.Background(), compatAVIAbs, "mp4")
	if err != nil {
		t.Fatalf("探测转码后 AVI->MP4 失败: %v", err)
	}
	if outProbeAVI.NeedsTranscode || outProbeAVI.VideoCodec != "h264" {
		t.Fatalf("AVI 转码后应产出标准 h264 MP4: %+v", outProbeAVI)
	}
}

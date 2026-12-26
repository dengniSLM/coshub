package media

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"image"
	_ "image/gif"
	_ "image/jpeg"
	"image/png"
	"log/slog"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"

	"github.com/dengniSLM/coshub/backend/internal/store"
	"golang.org/x/image/draw"
	"golang.org/x/image/webp"
	"golang.org/x/sync/singleflight"
)

// Processor 负责图片双级衍生图生成（L1 缩略图 / L2 阅读预览图）、视频探测抽帧、兼容 MP4 构建与路径安全校验
type Processor struct {
	mediaRoot   string
	cacheRoot   string
	vaapiDevice string
	logger      *slog.Logger
	sfThumb     singleflight.Group
	sfPreview   singleflight.Group
	videoJobs   sync.Map
	hasVips     bool
	hasFFmpeg   bool
	hasFFprobe  bool
}

// VideoProbeInfo 保存 ffprobe 提取出的视频流元数据
type VideoProbeInfo struct {
	Width          int
	Height         int
	DurationSec    float64
	VideoCodec     string
	VideoCodecTag  string
	PixFmt         string
	AudioCodec     string
	AudioChannels  int
	NeedsTranscode bool
}

// NewProcessor 初始化媒体处理器并自动探测系统可用外部工具（vipsthumbnail / ffmpeg / ffprobe）
func NewProcessor(mediaRoot, cacheRoot, vaapiDevice string, logger *slog.Logger) *Processor {
	_, vipsErr := exec.LookPath("vipsthumbnail")
	_, ffmpegErr := exec.LookPath("ffmpeg")
	_, ffprobeErr := exec.LookPath("ffprobe")

	return &Processor{
		mediaRoot:   filepath.Clean(mediaRoot),
		cacheRoot:   filepath.Clean(cacheRoot),
		vaapiDevice: vaapiDevice,
		logger:      logger,
		hasVips:     vipsErr == nil,
		hasFFmpeg:   ffmpegErr == nil,
		hasFFprobe:  ffprobeErr == nil,
	}
}

// ResolveMediaAbsPath 安全解析媒体源文件的绝对路径，阻止任何目录越界访问
func (p *Processor) ResolveMediaAbsPath(relPath string) (string, error) {
	cleanedRel := filepath.FromSlash(strings.TrimPrefix(filepath.ToSlash(relPath), "/"))
	abs := filepath.Clean(filepath.Join(p.mediaRoot, cleanedRel))
	prefix := p.mediaRoot + string(filepath.Separator)
	if !strings.HasPrefix(abs, prefix) {
		return "", fmt.Errorf("非法的媒体相对路径: %s", relPath)
	}
	return abs, nil
}

// CacheShardRelPath 根据类别（thumbs/previews）与媒体相对路径生成两级哈希分片缓存路径
func CacheShardRelPath(bucket string, relPath string, ext string) string {
	sum := sha256.Sum256([]byte(relPath))
	hexStr := hex.EncodeToString(sum[:])
	return filepath.ToSlash(filepath.Join(bucket, hexStr[:2], hexStr[2:4], hexStr+"."+ext))
}

// VAAPIAvailable 判断当前运行环境是否可访问配置的核显 VAAPI 渲染节点
func (p *Processor) VAAPIAvailable() bool {
	if p.vaapiDevice == "" {
		return false
	}
	info, err := os.Stat(p.vaapiDevice)
	return err == nil && !info.IsDir()
}

// EnsureThumb 确保指定媒体项的 L1 缩略图已生成落盘（并发合并防击穿），并返回缩略图绝对路径与元数据更新项
func (p *Processor) EnsureThumb(ctx context.Context, item store.MediaItem) (string, store.MediaThumbUpdate, error) {
	if item.ThumbStatus == store.ThumbStatusReady && item.ThumbRelPath != "" {
		absThumb := filepath.Join(p.cacheRoot, filepath.FromSlash(item.ThumbRelPath))
		if info, err := os.Stat(absThumb); err == nil && info.Size() > 0 {
			return absThumb, store.MediaThumbUpdate{}, nil
		}
	}

	key := strconv.FormatInt(item.ID, 10)
	type thumbRes struct {
		absPath string
		upd     store.MediaThumbUpdate
	}

	val, err, _ := p.sfThumb.Do(key, func() (any, error) {
		srcAbs, err := p.ResolveMediaAbsPath(item.RelPath)
		if err != nil {
			return nil, err
		}

		ext := "webp"
		if !p.hasVips {
			ext = "png"
		}
		thumbRel := CacheShardRelPath("thumbs", item.RelPath, ext)
		thumbAbs := filepath.Join(p.cacheRoot, filepath.FromSlash(thumbRel))

		if err := os.MkdirAll(filepath.Dir(thumbAbs), 0o775); err != nil {
			return nil, fmt.Errorf("创建缩略图分片目录失败: %w", err)
		}

		upd := store.MediaThumbUpdate{
			MediaID:      item.ID,
			ThumbRelPath: thumbRel,
			ThumbStatus:  store.ThumbStatusReady,
		}

		if item.MediaType == "video" {
			probe, probeErr := p.ProbeVideo(ctx, srcAbs, item.Ext)
			if probeErr == nil {
				upd.Width = probe.Width
				upd.Height = probe.Height
				upd.DurationSec = probe.DurationSec
				upd.VideoCodec = probe.VideoCodec
				upd.AudioCodec = probe.AudioCodec
				upd.NeedsTranscode = probe.NeedsTranscode
			} else {
				upd.NeedsTranscode = isLikelyTranscodeExt(item.Ext)
			}

			if err := p.generateVideoPoster(ctx, srcAbs, thumbAbs, upd.DurationSec); err != nil {
				return nil, err
			}
			w, h, dom, dhash := inspectDerivativeImage(thumbAbs)
			if upd.Width == 0 && w > 0 {
				upd.Width = w
				upd.Height = h
			}
			upd.DominantColor = dom
			upd.DHash = dhash
		} else {
			origW, origH := readImageHeaderDimensions(srcAbs)
			if err := p.generateImageDerivative(ctx, srcAbs, thumbAbs, 600, 600, 80); err != nil {
				return nil, err
			}
			w, h, dom, dhash := inspectDerivativeImage(thumbAbs)
			if origW > 0 && origH > 0 {
				// 若缩略图发生 EXIF 90/270 度旋转，长宽比方向以旋转后的缩略图为准
				if (origW > origH) != (w > h) && w > 0 && h > 0 {
					upd.Width, upd.Height = origH, origW
				} else {
					upd.Width, upd.Height = origW, origH
				}
			} else {
				upd.Width, upd.Height = w, h
			}
			upd.DominantColor = dom
			upd.DHash = dhash
		}

		return thumbRes{absPath: thumbAbs, upd: upd}, nil
	})

	if err != nil {
		return "", store.MediaThumbUpdate{
			MediaID:     item.ID,
			ThumbStatus: store.ThumbStatusFailed,
		}, err
	}
	res := val.(thumbRes)
	return res.absPath, res.upd, nil
}

// EnsurePreview 按需生成并缓存图片的 L2 阅读高清预览图（1920x2560 上限 WebP）
func (p *Processor) EnsurePreview(ctx context.Context, item store.MediaItem) (string, error) {
	if item.MediaType != "image" {
		return "", fmt.Errorf("仅图片支持生成阅读预览图")
	}

	ext := "webp"
	if !p.hasVips {
		ext = "png"
	}
	previewRel := CacheShardRelPath("previews", item.RelPath, ext)
	previewAbs := filepath.Join(p.cacheRoot, filepath.FromSlash(previewRel))

	if info, err := os.Stat(previewAbs); err == nil && info.Size() > 0 {
		return previewAbs, nil
	}

	key := strconv.FormatInt(item.ID, 10)
	val, err, _ := p.sfPreview.Do(key, func() (any, error) {
		if info, err := os.Stat(previewAbs); err == nil && info.Size() > 0 {
			return previewAbs, nil
		}
		srcAbs, err := p.ResolveMediaAbsPath(item.RelPath)
		if err != nil {
			return "", err
		}
		if err := os.MkdirAll(filepath.Dir(previewAbs), 0o775); err != nil {
			return "", err
		}
		if err := p.generateImageDerivative(ctx, srcAbs, previewAbs, 1920, 2560, 85); err != nil {
			return "", err
		}
		return previewAbs, nil
	})
	if err != nil {
		return "", err
	}
	return val.(string), nil
}

func (p *Processor) generateImageDerivative(ctx context.Context, srcAbs, dstAbs string, maxW, maxH, quality int) error {
	tmpFile := fmt.Sprintf("%s.tmp.%d%s", dstAbs, os.Getpid(), filepath.Ext(dstAbs))
	defer func() { _ = os.Remove(tmpFile) }()

	if p.hasVips {
		sizeArg := fmt.Sprintf("%dx%d>", maxW, maxH)
		outOpt := fmt.Sprintf("%s[Q=%d,strip]", tmpFile, quality)
		cmd := exec.CommandContext(ctx, "vipsthumbnail", srcAbs, "--size", sizeArg, "--rotate", "-o", outOpt)
		var stderr bytes.Buffer
		cmd.Stderr = &stderr
		if err := cmd.Run(); err != nil {
			return fmt.Errorf("vipsthumbnail 处理失败 (%s): %w (%s)", filepath.Base(srcAbs), err, strings.TrimSpace(stderr.String()))
		}
	} else {
		if err := fallbackResizeToPNG(srcAbs, tmpFile, maxW, maxH); err != nil {
			return err
		}
	}

	return os.Rename(tmpFile, dstAbs)
}

func (p *Processor) generateVideoPoster(ctx context.Context, srcAbs, dstAbs string, durationSec float64) error {
	if !p.hasFFmpeg {
		return fmt.Errorf("未检测到 ffmpeg，无法提取视频封面")
	}

	seekSec := 0.0
	if durationSec > 1.0 {
		seekSec = math.Min(durationSec*0.1, 5.0)
	}

	tmpPNG := fmt.Sprintf("%s.frame.%d.png", dstAbs, os.Getpid())
	defer func() { _ = os.Remove(tmpPNG) }()

	args := []string{
		"-hide_banner", "-loglevel", "error",
		"-ss", fmt.Sprintf("%.2f", seekSec),
		"-i", srcAbs,
		"-frames:v", "1",
		"-vf", "scale='min(720,iw)':-2",
		"-y", tmpPNG,
	}
	cmd := exec.CommandContext(ctx, "ffmpeg", args...)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		// 若 seek 失败（如极短视频），退回 0 秒重试一次
		retryCmd := exec.CommandContext(ctx, "ffmpeg",
			"-hide_banner", "-loglevel", "error",
			"-i", srcAbs, "-frames:v", "1", "-vf", "scale='min(720,iw)':-2", "-y", tmpPNG,
		)
		if retryErr := retryCmd.Run(); retryErr != nil {
			return fmt.Errorf("ffmpeg 提取视频帧失败: %w (%s)", err, strings.TrimSpace(stderr.String()))
		}
	}

	return p.generateImageDerivative(ctx, tmpPNG, dstAbs, 600, 600, 80)
}

// ProbeVideo 调用 ffprobe 解析视频宽高、时长、编码及浏览器原生直出兼容性
func (p *Processor) ProbeVideo(ctx context.Context, srcAbs, ext string) (VideoProbeInfo, error) {
	if !p.hasFFprobe {
		return VideoProbeInfo{NeedsTranscode: isLikelyTranscodeExt(ext)}, fmt.Errorf("ffprobe 不可用")
	}

	cmd := exec.CommandContext(ctx, "ffprobe",
		"-v", "quiet",
		"-print_format", "json",
		"-show_format",
		"-show_streams",
		srcAbs,
	)
	out, err := cmd.Output()
	if err != nil {
		return VideoProbeInfo{NeedsTranscode: isLikelyTranscodeExt(ext)}, err
	}

	var parsed struct {
		Streams []struct {
			CodecType      string            `json:"codec_type"`
			CodecName      string            `json:"codec_name"`
			CodecTagString string            `json:"codec_tag_string"`
			PixFmt         string            `json:"pix_fmt"`
			Width          int               `json:"width"`
			Height         int               `json:"height"`
			Channels       int               `json:"channels"`
			Tags           map[string]string `json:"tags"`
		} `json:"streams"`
		Format struct {
			Duration string `json:"duration"`
		} `json:"format"`
	}
	if err := json.Unmarshal(out, &parsed); err != nil {
		return VideoProbeInfo{NeedsTranscode: isLikelyTranscodeExt(ext)}, err
	}

	var info VideoProbeInfo
	if d, err := strconv.ParseFloat(parsed.Format.Duration, 64); err == nil && d > 0 {
		info.DurationSec = d
	}

	for _, st := range parsed.Streams {
		switch st.CodecType {
		case "video":
			if info.VideoCodec == "" {
				info.VideoCodec = strings.ToLower(st.CodecName)
				info.VideoCodecTag = strings.ToLower(st.CodecTagString)
				info.PixFmt = strings.ToLower(st.PixFmt)
				info.Width = st.Width
				info.Height = st.Height
				if rot := st.Tags["rotate"]; rot == "90" || rot == "270" || rot == "-90" {
					info.Width, info.Height = info.Height, info.Width
				}
			}
		case "audio":
			if info.AudioCodec == "" {
				info.AudioCodec = strings.ToLower(st.CodecName)
				info.AudioChannels = st.Channels
			}
		}
	}

	info.NeedsTranscode = shouldTranscodeVideo(ext, info.VideoCodec, info.VideoCodecTag, info.PixFmt, info.AudioCodec)
	return info, nil
}

func shouldTranscodeVideo(ext, videoCodec, videoCodecTag, pixFmt, audioCodec string) bool {
	lowerExt := strings.ToLower(strings.TrimSpace(ext))
	if isLikelyTranscodeExt(lowerExt) {
		return true
	}

	switch videoCodec {
	case "h264":
		if !is8Bit420PixFmt(pixFmt) {
			return true
		}
	case "hevc", "h265":
		if !isAppleCompatibleHEVCPixFmt(pixFmt) {
			return true
		}
		// Apple iOS / macOS Safari 要求 MP4/MOV 容器内的 HEVC Sample Entry 必须为 hvc1/dvh1，hev1 会导致黑屏报错
		if (lowerExt == "mp4" || lowerExt == "mov" || lowerExt == "m4v") &&
			videoCodecTag != "" && videoCodecTag != "hvc1" && videoCodecTag != "dvh1" {
			return true
		}
	case "vp8":
		if lowerExt == "webm" {
			return true
		}
	case "vp9", "av1", "":
		// 现代浏览器原生支持
	default:
		return true
	}

	// 检查容器内的音频编码跨平台兼容性（如 MP4 内嵌 AC3/PCM/ADPCM 在 Safari 或 Chrome 会无声或解码报错）
	if audioCodec != "" {
		switch audioCodec {
		case "aac", "mp3", "opus", "alac", "flac":
			// 跨平台浏览器广泛支持
		case "pcm_s16le", "pcm_s24le", "pcm_s16be":
			if lowerExt != "mov" {
				return true
			}
		default:
			return true
		}
	}

	return false
}

func isLikelyTranscodeExt(ext string) bool {
	switch strings.ToLower(ext) {
	case "wmv", "mts", "m2ts", "ts", "avi", "flv", "mkv":
		return true
	default:
		return false
	}
}

func readImageHeaderDimensions(absPath string) (int, int) {
	f, err := os.Open(absPath)
	if err != nil {
		return 0, 0
	}
	defer f.Close()

	cfg, _, err := image.DecodeConfig(f)
	if err == nil && cfg.Width > 0 && cfg.Height > 0 {
		return cfg.Width, cfg.Height
	}
	if _, err := f.Seek(0, 0); err == nil {
		if wcfg, werr := webp.DecodeConfig(f); werr == nil {
			return wcfg.Width, wcfg.Height
		}
	}
	return 0, 0
}

func inspectDerivativeImage(absPath string) (width int, height int, dominantHex string, dhash int64) {
	dominantHex = "#18181d"
	f, err := os.Open(absPath)
	if err != nil {
		return 0, 0, dominantHex, 0
	}
	defer f.Close()

	var img image.Image
	if strings.HasSuffix(strings.ToLower(absPath), ".webp") {
		img, err = webp.Decode(f)
	} else {
		img, _, err = image.Decode(f)
	}
	if err != nil || img == nil {
		return 0, 0, dominantHex, 0
	}

	b := img.Bounds()
	width, height = b.Dx(), b.Dy()
	if width <= 0 || height <= 0 {
		return 0, 0, dominantHex, 0
	}

	dhash = ComputeImageDHash(img)

	// 均匀网格采样计算柔和占位主色调
	stepX := maxInt(width/16, 1)
	stepY := maxInt(height/16, 1)
	var rSum, gSum, bSum, count uint64
	for y := b.Min.Y; y < b.Max.Y; y += stepY {
		for x := b.Min.X; x < b.Max.X; x += stepX {
			cr, cg, cb, ca := img.At(x, y).RGBA()
			if ca < 8192 {
				continue
			}
			rSum += uint64(cr >> 8)
			gSum += uint64(cg >> 8)
			bSum += uint64(cb >> 8)
			count++
		}
	}
	if count > 0 {
		// 适度压暗亮度以契合深色画廊卡片底色
		avgR := (rSum / count) * 7 / 10
		avgG := (gSum / count) * 7 / 10
		avgB := (bSum / count) * 7 / 10
		dominantHex = fmt.Sprintf("#%02x%02x%02x", avgR, avgG, avgB)
	}
	return width, height, dominantHex, dhash
}

func fallbackResizeToPNG(srcAbs, dstAbs string, maxW, maxH int) error {
	f, err := os.Open(srcAbs)
	if err != nil {
		return err
	}
	defer f.Close()

	var srcImg image.Image
	if strings.HasSuffix(strings.ToLower(srcAbs), ".webp") {
		srcImg, err = webp.Decode(f)
	} else {
		srcImg, _, err = image.Decode(f)
	}
	if err != nil {
		return fmt.Errorf("解码图片失败: %w", err)
	}

	b := srcImg.Bounds()
	sw, sh := b.Dx(), b.Dy()
	if sw <= 0 || sh <= 0 {
		return fmt.Errorf("图片尺寸无效")
	}

	scale := math.Min(float64(maxW)/float64(sw), float64(maxH)/float64(sh))
	if scale > 1.0 {
		scale = 1.0
	}
	dw := maxInt(int(math.Round(float64(sw)*scale)), 1)
	dh := maxInt(int(math.Round(float64(sh)*scale)), 1)

	dstImg := image.NewRGBA(image.Rect(0, 0, dw, dh))
	draw.CatmullRom.Scale(dstImg, dstImg.Bounds(), srcImg, b, draw.Over, nil)

	out, err := os.Create(dstAbs)
	if err != nil {
		return err
	}
	defer out.Close()
	return png.Encode(out, dstImg)
}

func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}

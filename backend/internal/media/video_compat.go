package media

import (
	"bufio"
	"bytes"
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"github.com/dengniSLM/coshub/backend/internal/store"
)

// CompatVideoMode 定义兼容视频构建档位
type CompatVideoMode string

const (
	// CompatModeAuto 优先采用无损极速重封装（H.264 remux / HEVC hev1->hvc1），不满足条件时走核显 VAAPI 或 CPU 转码 H.264
	CompatModeAuto CompatVideoMode = "compat"
	// CompatModeH264 强制将视频流重编码为 8-bit H.264 + AAC（用于不支持 HEVC 的旧设备二级兜底）
	CompatModeH264 CompatVideoMode = "h264"
)

// ParseCompatVideoMode 解析请求传入的兼容模式参数
func ParseCompatVideoMode(raw string) CompatVideoMode {
	if strings.EqualFold(strings.TrimSpace(raw), "h264") {
		return CompatModeH264
	}
	return CompatModeAuto
}

// CompatVideoStatus 描述兼容视频缓存的准备进度与采用策略
type CompatVideoStatus struct {
	Status      string `json:"status"`      // "ready" | "processing" | "failed"
	Strategy    string `json:"strategy"`    // "cached" | "remux" | "vaapi_transcode" | "cpu_transcode"
	ProgressPct int    `json:"progressPct"` // 0 ~ 100
	Error       string `json:"error,omitempty"`
}

type videoJobState struct {
	done        chan struct{}
	progressPct atomic.Int32
	strategy    atomic.Value // string
	absPath     string
	err         error
}

func (j *videoJobState) getStrategy() string {
	if v := j.strategy.Load(); v != nil {
		if s, ok := v.(string); ok {
			return s
		}
	}
	return "remux"
}

func (j *videoJobState) setStrategy(s string) {
	j.strategy.Store(s)
}

// CompatVideoCacheRelPath 生成兼容 MP4 衍生缓存的分片相对路径（隔离存储于 cache/videos/，零源目录污染）
func CompatVideoCacheRelPath(relPath string, mode CompatVideoMode) string {
	key := relPath
	if mode == CompatModeH264 {
		key = relPath + "#h264"
	}
	return CacheShardRelPath("videos", key, "mp4")
}

// PrepareCompatVideo 检查或异步启动兼容 MP4 构建任务；若在 waitFast 窗口内极速完成则直接返回 ready
func (p *Processor) PrepareCompatVideo(item store.MediaItem, mode CompatVideoMode, waitFast time.Duration) (CompatVideoStatus, error) {
	if item.MediaType != "video" {
		return CompatVideoStatus{Status: "failed", Error: "非视频媒体项"}, fmt.Errorf("非视频媒体项")
	}
	if !p.hasFFmpeg {
		return CompatVideoStatus{Status: "failed", Error: "运行环境未安装 ffmpeg"}, fmt.Errorf("未检测到 ffmpeg")
	}

	cacheRel := CompatVideoCacheRelPath(item.RelPath, mode)
	cacheAbs := filepath.Join(p.cacheRoot, filepath.FromSlash(cacheRel))
	if info, err := os.Stat(cacheAbs); err == nil && info.Size() > 0 {
		now := time.Now()
		_ = os.Chtimes(cacheAbs, now, now)
		return CompatVideoStatus{
			Status:      "ready",
			Strategy:    "cached",
			ProgressPct: 100,
		}, nil
	}

	job := p.getOrStartVideoJob(item, mode, cacheRel, cacheAbs)

	if waitFast > 0 {
		timer := time.NewTimer(waitFast)
		defer timer.Stop()
		select {
		case <-job.done:
			if job.err != nil {
				return CompatVideoStatus{
					Status:   "failed",
					Strategy: job.getStrategy(),
					Error:    job.err.Error(),
				}, job.err
			}
			return CompatVideoStatus{
				Status:      "ready",
				Strategy:    job.getStrategy(),
				ProgressPct: 100,
			}, nil
		case <-timer.C:
		}
	} else {
		select {
		case <-job.done:
			if job.err != nil {
				return CompatVideoStatus{
					Status:   "failed",
					Strategy: job.getStrategy(),
					Error:    job.err.Error(),
				}, job.err
			}
			return CompatVideoStatus{
				Status:      "ready",
				Strategy:    job.getStrategy(),
				ProgressPct: 100,
			}, nil
		default:
		}
	}

	return CompatVideoStatus{
		Status:      "processing",
		Strategy:    job.getStrategy(),
		ProgressPct: int(job.progressPct.Load()),
	}, nil
}

// EnsureCompatVideo 等待兼容标准 +faststart MP4 构建落盘完成并返回其绝对路径，供 http.ServeContent 输出 206 Range 流
func (p *Processor) EnsureCompatVideo(ctx context.Context, item store.MediaItem, mode CompatVideoMode) (string, error) {
	if !p.hasFFmpeg {
		return "", fmt.Errorf("未检测到 ffmpeg，无法构建兼容视频流")
	}

	cacheRel := CompatVideoCacheRelPath(item.RelPath, mode)
	cacheAbs := filepath.Join(p.cacheRoot, filepath.FromSlash(cacheRel))
	if info, err := os.Stat(cacheAbs); err == nil && info.Size() > 0 {
		now := time.Now()
		_ = os.Chtimes(cacheAbs, now, now)
		return cacheAbs, nil
	}

	job := p.getOrStartVideoJob(item, mode, cacheRel, cacheAbs)
	select {
	case <-job.done:
		if job.err != nil {
			return "", job.err
		}
		return job.absPath, nil
	case <-ctx.Done():
		// 注意：仅解除当前 HTTP 请求阻塞，后台 FFmpeg 任务继续完成落盘以避免浏览器 Range 探测重连导致重复转码
		return "", ctx.Err()
	}
}

func (p *Processor) getOrStartVideoJob(item store.MediaItem, mode CompatVideoMode, cacheRel, cacheAbs string) *videoJobState {
	newJob := &videoJobState{
		done: make(chan struct{}),
	}
	newJob.setStrategy("remux")

	actual, loaded := p.videoJobs.LoadOrStore(cacheRel, newJob)
	if loaded {
		return actual.(*videoJobState)
	}

	go func() {
		defer func() {
			p.videoJobs.Delete(cacheRel)
			close(newJob.done)
		}()

		// 独立 20 分钟后台超时，不受单次 HTTP Range 探测取消影响
		bgCtx, cancel := context.WithTimeout(context.Background(), 20*time.Minute)
		defer cancel()

		abs, err := p.buildCompatVideoFile(bgCtx, item, mode, cacheAbs, newJob)
		newJob.absPath = abs
		newJob.err = err
		if err == nil {
			newJob.progressPct.Store(100)
		}
	}()

	return newJob
}

func (p *Processor) buildCompatVideoFile(
	ctx context.Context,
	item store.MediaItem,
	mode CompatVideoMode,
	dstAbs string,
	job *videoJobState,
) (string, error) {
	if info, err := os.Stat(dstAbs); err == nil && info.Size() > 0 {
		return dstAbs, nil
	}

	srcAbs, err := p.ResolveMediaAbsPath(item.RelPath)
	if err != nil {
		return "", err
	}
	if _, err := os.Stat(srcAbs); err != nil {
		return "", fmt.Errorf("源视频文件不存在: %w", err)
	}
	if err := os.MkdirAll(filepath.Dir(dstAbs), 0o775); err != nil {
		return "", fmt.Errorf("创建兼容视频缓存目录失败: %w", err)
	}

	probe, _ := p.ProbeVideo(ctx, srcAbs, item.Ext)
	totalDur := probe.DurationSec
	if totalDur <= 0 && item.DurationSec > 0 {
		totalDur = item.DurationSec
	}

	tmpFile := fmt.Sprintf("%s.tmp.%d.%d.mp4", dstAbs, os.Getpid(), time.Now().UnixNano())
	defer func() { _ = os.Remove(tmpFile) }()

	// Tier 1: 尝试极速无损重封装（视频流零重编码，仅重封装容器/修正 hvc1 标签/转码非兼容音轨为立体声 AAC）
	if remuxVideoArgs, canRemux := buildLosslessRemuxVideoArgs(probe, mode); canRemux {
		job.setStrategy("remux")
		job.progressPct.Store(2)

		args := []string{
			"-y", "-hide_banner", "-loglevel", "error",
			"-nostats", "-progress", "pipe:1",
			"-fflags", "+genpts",
			"-i", srcAbs,
			"-map", "0:v:0",
			"-map", "0:a:0?",
		}
		args = append(args, remuxVideoArgs...)
		args = append(args, buildCompatAudioArgs(probe)...)
		args = append(args,
			"-movflags", "+faststart",
			"-avoid_negative_ts", "make_zero",
			"-f", "mp4",
			tmpFile,
		)

		if err := runFFmpegWithProgress(ctx, args, totalDur, job); err == nil {
			if info, stErr := os.Stat(tmpFile); stErr == nil && info.Size() > 0 {
				if rnErr := os.Rename(tmpFile, dstAbs); rnErr == nil {
					return dstAbs, nil
				}
			}
		} else if p.logger != nil {
			p.logger.Warn("无损重封装失败，自动降级至视频重编码", "id", item.ID, "path", item.RelPath, "error", err)
		}
		_ = os.Remove(tmpFile)
	}

	// Tier 2A: 混合自适应解码 + Intel 核显 h264_vaapi 硬件编码（兼容 wmv3 / mpeg4 等核显无法硬解的老格式）
	if p.VAAPIAvailable() {
		job.setStrategy("vaapi_transcode")
		job.progressPct.Store(2)

		vaapiArgs := []string{
			"-y", "-hide_banner", "-loglevel", "error",
			"-nostats", "-progress", "pipe:1",
			"-vaapi_device", p.vaapiDevice,
			"-i", srcAbs,
			"-map", "0:v:0",
			"-map", "0:a:0?",
			"-vf", "scale='if(gt(iw,3840),3840,iw)':'if(gt(ih,3840),3840,ih)':force_original_aspect_ratio=decrease,scale='trunc(iw/2)*2':'trunc(ih/2)*2',format=nv12,hwupload",
			"-c:v", "h264_vaapi",
			"-qp", "23",
			"-c:a", "aac",
			"-ac", "2",
			"-b:a", "128k",
			"-movflags", "+faststart",
			"-avoid_negative_ts", "make_zero",
			"-f", "mp4",
			tmpFile,
		}

		if err := runFFmpegWithProgress(ctx, vaapiArgs, totalDur, job); err == nil {
			if info, stErr := os.Stat(tmpFile); stErr == nil && info.Size() > 0 {
				if rnErr := os.Rename(tmpFile, dstAbs); rnErr == nil {
					return dstAbs, nil
				}
			}
		} else if p.logger != nil {
			p.logger.Warn("VAAPI 硬件编码失败，自动回退至 libx264 软编", "id", item.ID, "path", item.RelPath, "error", err)
		}
		_ = os.Remove(tmpFile)
	}

	// Tier 2B: 纯 CPU libx264 通用兜底编码
	job.setStrategy("cpu_transcode")
	job.progressPct.Store(2)

	cpuArgs := []string{
		"-y", "-hide_banner", "-loglevel", "error",
		"-nostats", "-progress", "pipe:1",
		"-i", srcAbs,
		"-map", "0:v:0",
		"-map", "0:a:0?",
		"-vf", "scale='if(gt(iw,2560),2560,iw)':'if(gt(ih,2560),2560,ih)':force_original_aspect_ratio=decrease,scale='trunc(iw/2)*2':'trunc(ih/2)*2'",
		"-c:v", "libx264",
		"-preset", "veryfast",
		"-crf", "23",
		"-pix_fmt", "yuv420p",
		"-c:a", "aac",
		"-ac", "2",
		"-b:a", "128k",
		"-movflags", "+faststart",
		"-avoid_negative_ts", "make_zero",
		"-f", "mp4",
		tmpFile,
	}

	if err := runFFmpegWithProgress(ctx, cpuArgs, totalDur, job); err != nil {
		return "", fmt.Errorf("FFmpeg 兼容视频转码失败: %w", err)
	}
	info, err := os.Stat(tmpFile)
	if err != nil || info.Size() == 0 {
		return "", fmt.Errorf("转码输出文件为空")
	}
	if err := os.Rename(tmpFile, dstAbs); err != nil {
		return "", fmt.Errorf("原子落盘兼容视频缓存失败: %w", err)
	}
	return dstAbs, nil
}

func buildLosslessRemuxVideoArgs(probe VideoProbeInfo, mode CompatVideoMode) ([]string, bool) {
	if mode == CompatModeH264 {
		return nil, false
	}
	switch probe.VideoCodec {
	case "h264":
		if is8Bit420PixFmt(probe.PixFmt) {
			return []string{"-c:v", "copy"}, true
		}
	case "hevc", "h265":
		if isAppleCompatibleHEVCPixFmt(probe.PixFmt) {
			return []string{"-c:v", "copy", "-tag:v", "hvc1"}, true
		}
	}
	return nil, false
}

func buildCompatAudioArgs(probe VideoProbeInfo) []string {
	if probe.AudioCodec == "aac" && probe.AudioChannels > 0 && probe.AudioChannels <= 2 {
		return []string{"-c:a", "copy"}
	}
	return []string{"-c:a", "aac", "-ac", "2", "-b:a", "160k"}
}

func is8Bit420PixFmt(pixFmt string) bool {
	switch strings.ToLower(strings.TrimSpace(pixFmt)) {
	case "", "yuv420p", "yuvj420p", "nv12":
		return true
	default:
		return false
	}
}

func isAppleCompatibleHEVCPixFmt(pixFmt string) bool {
	switch strings.ToLower(strings.TrimSpace(pixFmt)) {
	case "", "yuv420p", "yuvj420p", "nv12", "yuv420p10le", "p010le":
		return true
	default:
		return false
	}
}

func runFFmpegWithProgress(ctx context.Context, args []string, totalDurSec float64, job *videoJobState) error {
	cmd := exec.CommandContext(ctx, "ffmpeg", args...)
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return err
	}
	var stderr bytes.Buffer
	cmd.Stderr = &stderr

	if err := cmd.Start(); err != nil {
		return err
	}

	scanner := bufio.NewScanner(stdout)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if strings.HasPrefix(line, "out_time_us=") && totalDurSec > 0.2 {
			rawUs := strings.TrimPrefix(line, "out_time_us=")
			if us, parseErr := strconv.ParseInt(rawUs, 10, 64); parseErr == nil && us > 0 {
				pct := int(float64(us) / (totalDurSec * 1_000_000.0) * 96.0)
				if pct < 2 {
					pct = 2
				}
				if pct > 96 {
					pct = 96
				}
				job.progressPct.Store(int32(pct))
			}
		} else if line == "progress=end" {
			job.progressPct.Store(98)
		}
	}

	if err := cmd.Wait(); err != nil {
		errMsg := strings.TrimSpace(stderr.String())
		if errMsg != "" {
			return fmt.Errorf("%w: %s", err, errMsg)
		}
		return err
	}
	return nil
}

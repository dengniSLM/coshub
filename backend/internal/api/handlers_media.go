package api

import (
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/dengniSLM/coshub/backend/internal/store"
	"github.com/go-chi/chi/v5"
)

func (s *Server) lookupMediaItem(w http.ResponseWriter, req *http.Request) (store.MediaItem, bool) {
	if !s.requireStore(w) {
		return store.MediaItem{}, false
	}
	if s.media == nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "媒体处理器尚未初始化"})
		return store.MediaItem{}, false
	}
	id, err := strconv.ParseInt(chi.URLParam(req, "id"), 10, 64)
	if err != nil || id <= 0 {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "无效的媒体 ID"})
		return store.MediaItem{}, false
	}
	item, err := s.store.GetMediaByID(req.Context(), id)
	if errors.Is(err, store.ErrNotFound) {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "媒体文件记录不存在"})
		return store.MediaItem{}, false
	}
	if err != nil {
		s.logger.Error("查询媒体记录失败", "id", id, "error", err)
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "查询媒体记录失败"})
		return store.MediaItem{}, false
	}
	return item, true
}

// handleMediaThumb 输出 L1 缩略图（若尚未生成则立即同步插队生成并回写状态）
func (s *Server) handleMediaThumb(w http.ResponseWriter, req *http.Request) {
	item, ok := s.lookupMediaItem(w, req)
	if !ok {
		return
	}

	thumbAbs, upd, err := s.media.EnsureThumb(req.Context(), item)
	if upd.MediaID > 0 {
		_ = s.store.UpdateMediaThumbResult(req.Context(), upd)
	}
	if err != nil {
		s.logger.Warn("按需生成缩略图失败", "id", item.ID, "path", item.RelPath, "error", err)
		writeJSON(w, http.StatusUnprocessableEntity, map[string]string{"error": "生成缩略图失败"})
		return
	}

	w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
	http.ServeFile(w, req, thumbAbs)
}

// handleMediaPreview 输出 L2 阅读高清预览图（视频请求自动回退返回海报缩略图）
func (s *Server) handleMediaPreview(w http.ResponseWriter, req *http.Request) {
	item, ok := s.lookupMediaItem(w, req)
	if !ok {
		return
	}

	if item.MediaType == "video" {
		s.handleMediaThumb(w, req)
		return
	}

	previewAbs, err := s.media.EnsurePreview(req.Context(), item)
	if err != nil {
		s.logger.Warn("生成阅读预览图失败，回退输出原图", "id", item.ID, "error", err)
		s.serveOriginalFile(w, req, item)
		return
	}

	w.Header().Set("Cache-Control", "public, max-age=604800")
	http.ServeFile(w, req, previewAbs)
}

// handleMediaOriginal 零拷贝输出 L3 原始媒体文件
func (s *Server) handleMediaOriginal(w http.ResponseWriter, req *http.Request) {
	item, ok := s.lookupMediaItem(w, req)
	if !ok {
		return
	}
	s.serveOriginalFile(w, req, item)
}

func (s *Server) serveOriginalFile(w http.ResponseWriter, req *http.Request, item store.MediaItem) {
	srcAbs, err := s.media.ResolveMediaAbsPath(item.RelPath)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	if _, err := os.Stat(srcAbs); err != nil {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "源媒体文件不存在"})
		return
	}

	if req.URL.Query().Get("download") == "1" {
		w.Header().Set("Content-Disposition", fmt.Sprintf("attachment; filename=%q", item.FileName))
	}
	w.Header().Set("Cache-Control", "public, max-age=86400")
	http.ServeFile(w, req, srcAbs)
}

// handleMediaStream 提供视频播放流：原生兼容格式走 HTTP 206 Range 秒播，不兼容格式走 FFmpeg fMP4 流式转码
func (s *Server) handleMediaStream(w http.ResponseWriter, req *http.Request) {
	item, ok := s.lookupMediaItem(w, req)
	if !ok {
		return
	}
	if item.MediaType != "video" {
		s.serveOriginalFile(w, req, item)
		return
	}

	srcAbs, err := s.media.ResolveMediaAbsPath(item.RelPath)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}

	f, err := os.Open(srcAbs)
	if err != nil {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "源视频文件不存在"})
		return
	}
	defer f.Close()

	stat, err := f.Stat()
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "读取视频文件状态失败"})
		return
	}

	forceTranscode := req.URL.Query().Get("transcode") == "1"
	if !item.NeedsTranscode && !forceTranscode {
		ct := mime.TypeByExtension("." + strings.ToLower(item.Ext))
		if ct == "" {
			ct = "video/mp4"
		}
		w.Header().Set("Content-Type", ct)
		w.Header().Set("Cache-Control", "public, max-age=86400")
		http.ServeContent(w, req, filepath.Base(srcAbs), stat.ModTime(), f)
		return
	}

	// 流式转码为浏览器 100% 兼容的 fragmented MP4 (H.264 + AAC)
	startSec := 0.0
	if sv := req.URL.Query().Get("start"); sv != "" {
		if parsed, err := strconv.ParseFloat(sv, 64); err == nil && parsed > 0 {
			startSec = parsed
		}
	}

	var args []string
	args = append(args, "-hide_banner", "-loglevel", "error")
	if startSec > 0 {
		args = append(args, "-ss", fmt.Sprintf("%.2f", startSec))
	}

	if s.media.VAAPIAvailable() {
		args = append(args,
			"-hwaccel", "vaapi",
			"-hwaccel_device", s.cfg.VAAPIDevice,
			"-hwaccel_output_format", "vaapi",
			"-i", srcAbs,
			"-vf", "scale_vaapi=format=nv12",
			"-c:v", "h264_vaapi",
			"-qp", "23",
		)
	} else {
		args = append(args,
			"-i", srcAbs,
			"-vf", "scale='trunc(iw/2)*2':'trunc(ih/2)*2'",
			"-c:v", "libx264",
			"-preset", "veryfast",
			"-crf", "23",
			"-pix_fmt", "yuv420p",
		)
	}

	args = append(args,
		"-c:a", "aac",
		"-b:a", "128k",
		"-movflags", "frag_keyframe+empty_moov+default_base_moof",
		"-f", "mp4",
		"pipe:1",
	)

	cmd := exec.CommandContext(req.Context(), "ffmpeg", args...)
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "初始化转码流失败"})
		return
	}
	if err := cmd.Start(); err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "启动 FFmpeg 转码失败"})
		return
	}

	w.Header().Set("Content-Type", "video/mp4")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusOK)
	_, _ = io.Copy(w, stdout)
	_ = cmd.Wait()
}

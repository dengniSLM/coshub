package api

import (
	"context"
	"errors"
	"fmt"
	"mime"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/dengniSLM/coshub/backend/internal/media"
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

// handlePrepareMediaStream 异步构建或查询兼容标准 +faststart MP4 衍生缓存进度（解决 Safari 拒绝 chunked empty_moov 与大文件转码超时问题）
func (s *Server) handlePrepareMediaStream(w http.ResponseWriter, req *http.Request) {
	item, ok := s.lookupMediaItem(w, req)
	if !ok {
		return
	}
	if item.MediaType != "video" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "仅视频媒体支持流准备操作"})
		return
	}

	modeRaw := req.URL.Query().Get("mode")
	if modeRaw == "" && req.URL.Query().Get("transcode") == "h264" {
		modeRaw = "h264"
	}
	mode := media.ParseCompatVideoMode(modeRaw)

	// 若客户端因原生直出解码报错回退触发了兼容构建，顺手持久化标记 needs_transcode 以便下次秒走缓存
	if !item.NeedsTranscode && req.URL.Query().Get("fallback") == "1" {
		_ = s.store.MarkMediaNeedsTranscode(req.Context(), item.ID)
	}

	status, err := s.media.PrepareCompatVideo(item, mode, 320*time.Millisecond)
	if err != nil && status.Status == "failed" {
		s.logger.Warn("准备兼容视频流失败", "id", item.ID, "path", item.RelPath, "mode", mode, "error", err)
		writeJSON(w, http.StatusUnprocessableEntity, status)
		return
	}
	writeJSON(w, http.StatusOK, status)
}

// handleMediaStream 提供视频播放流：
// 1. 原生兼容格式直接走 HTTP 206 Range 秒播；
// 2. 非兼容格式（如 .MTS / .WMV / .AVI / hev1 / mpeg4 / AC3）统一构建为带 +faststart 的标准 MP4 衍生缓存并通过 HTTP 206 Range 输出，
//    完美兼容 iPhone Safari / macOS Safari / Chrome 原生进度条拖拽与倍速播放。
func (s *Server) handleMediaStream(w http.ResponseWriter, req *http.Request) {
	item, ok := s.lookupMediaItem(w, req)
	if !ok {
		return
	}
	if item.MediaType != "video" {
		s.serveOriginalFile(w, req, item)
		return
	}

	transcodeParam := strings.TrimSpace(req.URL.Query().Get("transcode"))
	modeParam := strings.TrimSpace(req.URL.Query().Get("mode"))
	wantCompat := item.NeedsTranscode || transcodeParam != "" || modeParam != ""

	if !wantCompat {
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

		ct := mime.TypeByExtension("." + strings.ToLower(item.Ext))
		if ct == "" {
			ct = "video/mp4"
		}
		w.Header().Set("Content-Type", ct)
		w.Header().Set("Cache-Control", "public, max-age=86400")
		http.ServeContent(w, req, filepath.Base(srcAbs), stat.ModTime(), f)
		return
	}

	rawMode := modeParam
	if rawMode == "" && strings.EqualFold(transcodeParam, "h264") {
		rawMode = "h264"
	}
	mode := media.ParseCompatVideoMode(rawMode)

	compatAbs, err := s.media.EnsureCompatVideo(req.Context(), item, mode)
	if err != nil {
		if errors.Is(err, context.Canceled) {
			return
		}
		s.logger.Warn("构建兼容视频流失败", "id", item.ID, "path", item.RelPath, "mode", mode, "error", err)
		writeJSON(w, http.StatusUnprocessableEntity, map[string]string{"error": "构建兼容视频流失败"})
		return
	}

	cf, err := os.Open(compatAbs)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "读取兼容视频缓存失败"})
		return
	}
	defer cf.Close()

	cstat, err := cf.Stat()
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "读取兼容视频缓存状态失败"})
		return
	}

	w.Header().Set("Content-Type", "video/mp4")
	w.Header().Set("Cache-Control", "public, max-age=86400")
	http.ServeContent(w, req, filepath.Base(compatAbs), cstat.ModTime(), cf)
}

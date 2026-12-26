package api

import (
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/dengniSLM/coshub/backend/internal/store"
	"github.com/go-chi/chi/v5"
)

var allowedJunkDeleteExts = map[string]struct{}{
	".url":    {},
	".ug-tmp": {},
	".bat":    {},
	".txt":    {},
	".html":   {},
	".htm":    {},
	".lnk":    {},
	".chm":    {},
}

func (s *Server) handleUpdateAlbumProgress(w http.ResponseWriter, req *http.Request) {
	if !s.requireStore(w) {
		return
	}
	id, err := strconv.ParseInt(chi.URLParam(req, "id"), 10, 64)
	if err != nil || id <= 0 {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "无效的套图 ID"})
		return
	}

	var body struct {
		LastReadMediaID *int64 `json:"lastReadMediaId"`
		LastReadIndex   int    `json:"lastReadIndex"`
		ReadStatus      int16  `json:"readStatus"`
	}
	if err := json.NewDecoder(req.Body).Decode(&body); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "JSON 请求体无效"})
		return
	}

	err = s.store.UpdateAlbumProgress(req.Context(), id, store.AlbumProgressInput{
		LastReadMediaID: body.LastReadMediaID,
		LastReadIndex:   body.LastReadIndex,
		ReadStatus:      body.ReadStatus,
	})
	if errors.Is(err, store.ErrNotFound) {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "套图不存在"})
		return
	}
	if err != nil {
		s.logger.Error("更新套图阅读进度失败", "id", id, "error", err)
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "保存阅读进度失败"})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (s *Server) handleUpdateMediaProgress(w http.ResponseWriter, req *http.Request) {
	if !s.requireStore(w) {
		return
	}
	id, err := strconv.ParseInt(chi.URLParam(req, "id"), 10, 64)
	if err != nil || id <= 0 {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "无效的媒体 ID"})
		return
	}

	var body struct {
		LastPositionSec float64 `json:"lastPositionSec"`
	}
	if err := json.NewDecoder(req.Body).Decode(&body); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "JSON 请求体无效"})
		return
	}

	err = s.store.UpdateMediaProgress(req.Context(), id, body.LastPositionSec)
	if errors.Is(err, store.ErrNotFound) {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "媒体不存在"})
		return
	}
	if err != nil {
		s.logger.Error("更新视频播放进度失败", "id", id, "error", err)
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "保存播放进度失败"})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (s *Server) handleRandomAlbum(w http.ResponseWriter, req *http.Request) {
	if !s.requireStore(w) {
		return
	}
	qv := req.URL.Query()
	filter := store.RandomAlbumFilter{
		UnreadOnly: qv.Get("unreadOnly") == "true",
	}
	if v := qv.Get("hasVideo"); v == "true" || v == "false" {
		hv := v == "true"
		filter.HasVideo = &hv
	}
	if v := qv.Get("coserId"); v != "" {
		if cid, err := strconv.ParseInt(v, 10, 64); err == nil && cid > 0 {
			filter.CoserID = &cid
		}
	}

	alb, err := s.store.GetRandomAlbum(req.Context(), filter)
	if errors.Is(err, store.ErrNotFound) {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "未找到符合条件的随机作品"})
		return
	}
	if err != nil {
		s.logger.Error("随机抽取作品失败", "error", err)
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "随机抽取作品失败"})
		return
	}
	writeJSON(w, http.StatusOK, alb)
}

func parseCSVInt64IDs(raw string, maxCount int) []int64 {
	raw = strings.TrimSpace(raw)
	if raw == "" || maxCount <= 0 {
		return nil
	}
	parts := strings.Split(raw, ",")
	rawIDs := make([]int64, 0, min(len(parts), maxCount))
	for _, part := range parts {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		if id, err := strconv.ParseInt(part, 10, 64); err == nil && id > 0 {
			rawIDs = append(rawIDs, id)
		}
	}
	return store.SanitizeExcludeIDs(rawIDs, maxCount)
}

func (s *Server) handleRandomMedia(w http.ResponseWriter, req *http.Request) {
	if !s.requireStore(w) {
		return
	}
	qv := req.URL.Query()
	limit := parseQueryInt(qv.Get("limit"), 18)
	mediaType := qv.Get("mediaType")
	excludeIDs := parseCSVInt64IDs(qv.Get("excludeIds"), 500)

	items, err := s.store.GetRandomMedia(req.Context(), limit, mediaType, excludeIDs...)
	if err != nil {
		s.logger.Error("随机抽取单图流失败", "error", err)
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "随机抽取单图失败"})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items, "total": len(items)})
}

// handleDeleteJunkFiles 批量安全清理推广垃圾文件（含多重路径边界与扩展名白名单校验）
func (s *Server) handleDeleteJunkFiles(w http.ResponseWriter, req *http.Request) {
	if !s.requireStore(w) {
		return
	}
	if s.media == nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "媒体安全路径组件未初始化"})
		return
	}

	var body struct {
		IDs []int64 `json:"ids"`
		All bool    `json:"all"`
	}
	if err := json.NewDecoder(req.Body).Decode(&body); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "JSON 请求体无效"})
		return
	}
	if !body.All && len(body.IDs) == 0 {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "请指定待清理的文件 ID 列表或开启 all=true"})
		return
	}

	targets, err := s.store.GetJunkFilesForCleanup(req.Context(), body.IDs, body.All)
	if err != nil {
		s.logger.Error("查询待清理垃圾记录失败", "error", err)
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "查询待清理记录失败"})
		return
	}

	var removedIDs []int64
	var deletedCount int
	var freedBytes int64
	var skippedErrors []string

	for _, jf := range targets {
		// 护栏 1：严禁根目录维护脚本或非白名单后缀被清理
		if jf.RelPath == "清理其他文件" {
			skippedErrors = append(skippedErrors, "跳过受保护脚本: "+jf.RelPath)
			continue
		}
		ext := strings.ToLower(filepath.Ext(jf.FileName))
		if _, allowed := allowedJunkDeleteExts[ext]; !allowed {
			skippedErrors = append(skippedErrors, "扩展名不在安全清理白名单内: "+jf.FileName)
			continue
		}

		// 护栏 2：严格限定在 MEDIA_ROOT 之内，防止路径穿越
		absPath, err := s.media.ResolveMediaAbsPath(jf.RelPath)
		if err != nil {
			skippedErrors = append(skippedErrors, err.Error())
			continue
		}

		info, statErr := os.Lstat(absPath)
		if os.IsNotExist(statErr) {
			// 外部已被删除，直接清理孤儿数据库记录
			removedIDs = append(removedIDs, jf.ID)
			continue
		}
		if statErr != nil {
			skippedErrors = append(skippedErrors, jf.RelPath+": "+statErr.Error())
			continue
		}
		if info.IsDir() {
			skippedErrors = append(skippedErrors, "禁止删除目录: "+jf.RelPath)
			continue
		}

		if rmErr := os.Remove(absPath); rmErr != nil {
			skippedErrors = append(skippedErrors, jf.RelPath+": "+rmErr.Error())
			continue
		}

		removedIDs = append(removedIDs, jf.ID)
		deletedCount++
		freedBytes += info.Size()
	}

	if err := s.store.DeleteJunkRecordsByIDs(req.Context(), removedIDs); err != nil {
		s.logger.Error("移除已清理垃圾文件数据库记录失败", "error", err)
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "同步清理记录失败"})
		return
	}

	s.logger.Info("推广垃圾文件清理完成",
		"deleted_count", deletedCount,
		"freed_bytes", freedBytes,
		"skipped_count", len(skippedErrors),
	)

	writeJSON(w, http.StatusOK, map[string]any{
		"deletedCount":  deletedCount,
		"freedBytes":    freedBytes,
		"skippedErrors": skippedErrors,
	})
}

package api

import (
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"strings"

	"github.com/dengniSLM/coshub/backend/internal/store"
	"github.com/go-chi/chi/v5"
)

func (s *Server) handleListArchivePasswords(w http.ResponseWriter, req *http.Request) {
	if !s.requireStore(w) {
		return
	}
	enabledOnly := req.URL.Query().Get("enabledOnly") == "true"
	items, err := s.store.ListArchivePasswords(req.Context(), enabledOnly)
	if err != nil {
		s.logger.Error("查询解压密码本失败", "error", err)
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "查询密码本失败"})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"items": items,
		"total": len(items),
	})
}

func (s *Server) handleUpsertArchivePassword(w http.ResponseWriter, req *http.Request) {
	if !s.requireStore(w) {
		return
	}
	var body struct {
		Password string `json:"password"`
		Note     string `json:"note"`
	}
	if err := json.NewDecoder(req.Body).Decode(&body); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "无效的 JSON 请求体"})
		return
	}
	if strings.TrimSpace(body.Password) == "" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "密码不能为空"})
		return
	}

	item, err := s.store.UpsertArchivePassword(req.Context(), body.Password, body.Note)
	if err != nil {
		s.logger.Error("保存解压密码失败", "error", err)
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "保存解压密码失败"})
		return
	}
	writeJSON(w, http.StatusCreated, item)
}

func (s *Server) handlePatchArchivePassword(w http.ResponseWriter, req *http.Request) {
	if !s.requireStore(w) {
		return
	}
	id, err := strconv.ParseInt(chi.URLParam(req, "id"), 10, 64)
	if err != nil || id <= 0 {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "无效的密码记录 ID"})
		return
	}
	var body struct {
		Note    *string `json:"note"`
		Enabled *bool   `json:"enabled"`
	}
	if err := json.NewDecoder(req.Body).Decode(&body); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "无效的 JSON 请求体"})
		return
	}

	item, err := s.store.PatchArchivePassword(req.Context(), id, store.PatchArchivePasswordInput{
		Note:    body.Note,
		Enabled: body.Enabled,
	})
	if errors.Is(err, store.ErrNotFound) {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "密码条目不存在"})
		return
	}
	if err != nil {
		s.logger.Error("更新解压密码失败", "id", id, "error", err)
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "更新密码失败"})
		return
	}
	writeJSON(w, http.StatusOK, item)
}

func (s *Server) handleDeleteArchivePassword(w http.ResponseWriter, req *http.Request) {
	if !s.requireStore(w) {
		return
	}
	id, err := strconv.ParseInt(chi.URLParam(req, "id"), 10, 64)
	if err != nil || id <= 0 {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "无效的密码记录 ID"})
		return
	}
	if err := s.store.DeleteArchivePassword(req.Context(), id); err != nil {
		if errors.Is(err, store.ErrNotFound) {
			writeJSON(w, http.StatusNotFound, map[string]string{"error": "密码条目不存在"})
			return
		}
		s.logger.Error("删除解压密码失败", "id", id, "error", err)
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "删除密码失败"})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"deletedId": id})
}

func (s *Server) handleListArchiveExtractionLogs(w http.ResponseWriter, req *http.Request) {
	if !s.requireStore(w) {
		return
	}
	limit := parseQueryInt(req.URL.Query().Get("limit"), 50)
	items, err := s.store.ListExtractionLogs(req.Context(), limit)
	if err != nil {
		s.logger.Error("查询解压战报日志失败", "error", err)
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "查询解压记录失败"})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"items": items,
		"total": len(items),
	})
}

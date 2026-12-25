package api

import (
	"encoding/json"
	"errors"
	"net/http"

	"github.com/dengniSLM/coshub/backend/internal/archive"
	"github.com/dengniSLM/coshub/backend/internal/store"
)

func (s *Server) requireArchiveManager(w http.ResponseWriter) bool {
	if !s.requireStore(w) {
		return false
	}
	if s.archiveMgr == nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{
			"error": "归档自动解压引擎尚未初始化",
		})
		return false
	}
	return true
}

func (s *Server) handleEnqueueArchiveExtract(w http.ResponseWriter, req *http.Request) {
	if !s.requireArchiveManager(w) {
		return
	}

	var body struct {
		IDs          []int64 `json:"ids"`
		CoserID      *int64  `json:"coserId"`
		All          bool    `json:"all"`
		Password     string  `json:"password"`
		SavePassword *bool   `json:"savePassword"`
		DeleteSource *bool   `json:"deleteSource"`
	}
	if err := json.NewDecoder(req.Body).Decode(&body); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "无效的 JSON 请求体"})
		return
	}
	if !body.All && (body.CoserID == nil || *body.CoserID <= 0) && len(body.IDs) == 0 {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "请指定待解压的归档 ID 列表、Coser ID 或开启 all=true"})
		return
	}

	savePwd := true
	if body.SavePassword != nil {
		savePwd = *body.SavePassword
	}

	added, queueSt, err := s.archiveMgr.Enqueue(req.Context(), archive.EnqueueRequest{
		IDs:          body.IDs,
		CoserID:      body.CoserID,
		All:          body.All,
		Password:     body.Password,
		SavePassword: savePwd,
		DeleteSource: body.DeleteSource,
	})
	if err != nil {
		if errors.Is(err, archive.ErrLowDiskSpace) {
			writeJSON(w, http.StatusConflict, map[string]any{
				"error": queueSt.StopReason,
				"queue": queueSt,
			})
			return
		}
		s.logger.Error("归档包入队解压失败", "error", err)
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "入队解压任务失败"})
		return
	}

	writeJSON(w, http.StatusAccepted, map[string]any{
		"enqueuedCount": added,
		"queue":         queueSt,
	})
}

func (s *Server) handleCancelArchiveExtract(w http.ResponseWriter, req *http.Request) {
	if !s.requireArchiveManager(w) {
		return
	}
	canceled, queueSt := s.archiveMgr.CancelQueued(req.Context())
	writeJSON(w, http.StatusOK, map[string]any{
		"canceledCount": canceled,
		"queue":         queueSt,
	})
}

func (s *Server) handleGetArchiveExtractJobs(w http.ResponseWriter, req *http.Request) {
	if !s.requireStore(w) {
		return
	}
	var queueSt archive.QueueStatus
	if s.archiveMgr != nil {
		queueSt = s.archiveMgr.Status()
	} else {
		queueSt.ActiveJobs = []archive.ActiveJobSnapshot{}
		queueSt.QueuedArchiveIDs = []int64{}
	}

	limit := parseQueryInt(req.URL.Query().Get("limit"), 30)
	logs, err := s.store.ListExtractionLogs(req.Context(), limit)
	if err != nil {
		logs = []store.ArchiveExtractionLog{}
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"queue": queueSt,
		"logs":  logs,
	})
}

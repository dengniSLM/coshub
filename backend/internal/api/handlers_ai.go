package api

import (
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"strings"

	"github.com/dengniSLM/coshub/backend/internal/ai"
	"github.com/dengniSLM/coshub/backend/internal/store"
	"github.com/go-chi/chi/v5"
)

func (s *Server) requireAICoordinator(w http.ResponseWriter) bool {
	if s.aiCoord == nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{
			"error": "离线 AI 视觉引擎协调器尚未初始化",
		})
		return false
	}
	return true
}

// GET /api/v1/ai/status
func (s *Server) handleGetAIStatus(w http.ResponseWriter, req *http.Request) {
	if !s.requireAICoordinator(w) {
		return
	}
	writeJSON(w, http.StatusOK, s.aiCoord.Status(req.Context()))
}

// POST /api/v1/ai/index/control
func (s *Server) handleControlAIIndex(w http.ResponseWriter, req *http.Request) {
	if !s.requireAICoordinator(w) {
		return
	}

	var body struct {
		Action string `json:"action"` // "start_representatives" | "start_all" | "pause" | "reclassify_tags"
	}
	if err := json.NewDecoder(req.Body).Decode(&body); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "无效的控制请求体"})
		return
	}

	switch strings.TrimSpace(body.Action) {
	case "start_representatives":
		if err := s.aiCoord.SetMode(req.Context(), ai.IndexModeRepresentatives); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
			return
		}
	case "start_all":
		if err := s.aiCoord.SetMode(req.Context(), ai.IndexModeAll); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
			return
		}
	case "pause":
		if err := s.aiCoord.SetMode(req.Context(), ai.IndexModePaused); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
			return
		}
	case "reclassify_tags":
		started := s.aiCoord.TriggerReclassifyAllTags()
		writeJSON(w, http.StatusOK, map[string]any{
			"started": started,
			"status":  s.aiCoord.Status(req.Context()),
		})
		return
	default:
		writeJSON(w, http.StatusBadRequest, map[string]string{
			"error": "不支持的控制指令，可选: start_representatives | start_all | pause | reclassify_tags",
		})
		return
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"ok":     true,
		"status": s.aiCoord.Status(req.Context()),
	})
}

// GET /api/v1/ai/search
func (s *Server) handleAISemanticSearch(w http.ResponseWriter, req *http.Request) {
	if !s.requireAICoordinator(w) {
		return
	}

	q := req.URL.Query()
	queryText := strings.TrimSpace(q.Get("q"))
	if queryText == "" {
		writeJSON(w, http.StatusBadRequest, map[string]string{
			"error": "请输入要搜索的自然语言画面描述（例如：海边 逆光 白裙）",
		})
		return
	}

	target := strings.TrimSpace(q.Get("target"))
	mediaLimit := parseQueryInt(q.Get("limit"), 48)
	albumLimit := parseQueryInt(q.Get("albumLimit"), 24)
	var coserID int64
	if rawCoser := strings.TrimSpace(q.Get("coserId")); rawCoser != "" {
		if parsed, err := strconv.ParseInt(rawCoser, 10, 64); err == nil && parsed > 0 {
			coserID = parsed
		}
	}
	var minScore float32 = 0.20
	if rawMin := strings.TrimSpace(q.Get("minScore")); rawMin != "" {
		if parsed, err := strconv.ParseFloat(rawMin, 32); err == nil && parsed > 0 && parsed < 1 {
			minScore = float32(parsed)
		}
	}

	res, err := s.aiCoord.SearchByText(req.Context(), ai.SemanticSearchRequest{
		Query:      queryText,
		Target:     target,
		CoserID:    coserID,
		MediaLimit: mediaLimit,
		AlbumLimit: albumLimit,
		MinScore:   minScore,
	})
	if err != nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, res)
}

// GET /api/v1/media/{id}/similar
func (s *Server) handleFindSimilarMedia(w http.ResponseWriter, req *http.Request) {
	if !s.requireAICoordinator(w) {
		return
	}

	mediaID, err := strconv.ParseInt(chi.URLParam(req, "id"), 10, 64)
	if err != nil || mediaID <= 0 {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "无效的媒体 ID"})
		return
	}

	q := req.URL.Query()
	limit := parseQueryInt(q.Get("limit"), 30)
	crossAlbumOnly := q.Get("crossAlbumOnly") != "false" && q.Get("crossAlbumOnly") != "0"
	var minScore float32 = 0.25
	if rawMin := strings.TrimSpace(q.Get("minScore")); rawMin != "" {
		if parsed, err := strconv.ParseFloat(rawMin, 32); err == nil && parsed > 0 && parsed < 1 {
			minScore = float32(parsed)
		}
	}

	res, err := s.aiCoord.FindSimilarMedia(req.Context(), mediaID, limit, crossAlbumOnly, minScore)
	if errors.Is(err, store.ErrNotFound) {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "目标媒体不存在"})
		return
	}
	if err != nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, res)
}

// POST /api/v1/albums/{id}/ai-tags
func (s *Server) handleAlbumAITagFeedback(w http.ResponseWriter, req *http.Request) {
	if !s.requireStore(w) {
		return
	}

	albumID, err := strconv.ParseInt(chi.URLParam(req, "id"), 10, 64)
	if err != nil || albumID <= 0 {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "无效的套图 ID"})
		return
	}

	var body struct {
		Tag    string `json:"tag"`
		Action string `json:"action"` // "promote" | "reject"
	}
	if err := json.NewDecoder(req.Body).Decode(&body); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "无效的请求参数"})
		return
	}

	if err := s.store.SetAlbumAITagFeedback(req.Context(), albumID, body.Tag, body.Action); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}

	detail, err := s.store.GetAlbumDetail(req.Context(), albumID)
	if errors.Is(err, store.ErrNotFound) {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "套图不存在"})
		return
	}
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, detail)
}

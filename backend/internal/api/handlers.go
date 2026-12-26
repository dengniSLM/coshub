package api

import (
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"strings"

	"github.com/dengniSLM/coshub/backend/internal/scanner"
	"github.com/dengniSLM/coshub/backend/internal/store"
	"github.com/go-chi/chi/v5"
)

func (s *Server) requireStore(w http.ResponseWriter) bool {
	if s.store == nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{
			"error": "数据库尚未连接",
		})
		return false
	}
	return true
}

func (s *Server) handleExploreOverview(w http.ResponseWriter, req *http.Request) {
	if !s.requireStore(w) {
		return
	}
	ov, err := s.store.GetLibraryOverview(req.Context(), 12)
	if err != nil {
		s.logger.Error("获取概览失败", "error", err)
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "查询概览数据失败"})
		return
	}
	writeJSON(w, http.StatusOK, ov)
}

func (s *Server) handleExploreThemes(w http.ResponseWriter, req *http.Request) {
	if !s.requireStore(w) {
		return
	}
	limit := parseQueryInt(req.URL.Query().Get("limit"), 36)
	res, err := s.store.GetExploreThemes(req.Context(), limit)
	if err != nil {
		s.logger.Error("获取热门主题与标签聚合失败", "error", err)
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "查询热门主题失败"})
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) handleGlobalSearch(w http.ResponseWriter, req *http.Request) {
	if !s.requireStore(w) {
		return
	}
	q := strings.TrimSpace(req.URL.Query().Get("q"))
	if q == "" {
		writeJSON(w, http.StatusOK, map[string]any{
			"cosers":      []store.Coser{},
			"albums":      []store.Album{},
			"themes":      []store.ThemeChip{},
			"totalAlbums": 0,
		})
		return
	}

	cosers, err := s.store.ListCosers(req.Context(), store.CoserFilter{Query: q, SortBy: "albums"})
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "搜索 Coser 失败"})
		return
	}
	if len(cosers) > 12 {
		cosers = cosers[:12]
	}

	albRes, err := s.store.ListAlbums(req.Context(), store.AlbumFilter{Query: q, Limit: 24})
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "搜索作品失败"})
		return
	}

	themes, _ := s.store.MatchThemesByQuery(req.Context(), q, 10)
	if themes == nil {
		themes = []store.ThemeChip{}
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"cosers":      cosers,
		"albums":      albRes.Items,
		"themes":      themes,
		"totalAlbums": albRes.Total,
	})
}

func (s *Server) handleListCosers(w http.ResponseWriter, req *http.Request) {
	if !s.requireStore(w) {
		return
	}
	qv := req.URL.Query()
	items, err := s.store.ListCosers(req.Context(), store.CoserFilter{
		Query:        qv.Get("q"),
		FavoriteOnly: qv.Get("favoriteOnly") == "true",
		SortBy:       qv.Get("sort"),
	})
	if err != nil {
		s.logger.Error("查询 Coser 列表失败", "error", err)
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "查询 Coser 列表失败"})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items, "total": len(items)})
}

func (s *Server) handleGetCoserDetail(w http.ResponseWriter, req *http.Request) {
	if !s.requireStore(w) {
		return
	}
	id, err := strconv.ParseInt(chi.URLParam(req, "id"), 10, 64)
	if err != nil || id <= 0 {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "无效的 Coser ID"})
		return
	}
	detail, err := s.store.GetCoserDetail(req.Context(), id)
	if errors.Is(err, store.ErrNotFound) {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "Coser 不存在"})
		return
	}
	if err != nil {
		s.logger.Error("查询 Coser 详情失败", "id", id, "error", err)
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "查询 Coser 详情失败"})
		return
	}
	writeJSON(w, http.StatusOK, detail)
}

func (s *Server) handleListAlbums(w http.ResponseWriter, req *http.Request) {
	if !s.requireStore(w) {
		return
	}
	qv := req.URL.Query()
	filter := store.AlbumFilter{
		Query:        qv.Get("q"),
		FavoriteOnly: qv.Get("favoriteOnly") == "true",
		SortBy:       qv.Get("sort"),
		Limit:        parseQueryInt(qv.Get("limit"), 48),
		Offset:       parseQueryInt(qv.Get("offset"), 0),
	}
	if v := qv.Get("coserId"); v != "" {
		if cid, err := strconv.ParseInt(v, 10, 64); err == nil && cid > 0 {
			filter.CoserID = &cid
		}
	}
	if v := qv.Get("collectionId"); v != "" {
		if colID, err := strconv.ParseInt(v, 10, 64); err == nil && colID > 0 {
			filter.CollectionID = &colID
		}
	}
	if v := qv.Get("hasVideo"); v == "true" || v == "false" {
		hv := v == "true"
		filter.HasVideo = &hv
	}
	if v := qv.Get("readStatus"); v != "" {
		if rs, err := strconv.Atoi(v); err == nil && rs >= 0 && rs <= 2 {
			rs16 := int16(rs)
			filter.ReadStatus = &rs16
		}
	}

	res, err := s.store.ListAlbums(req.Context(), filter)
	if err != nil {
		s.logger.Error("查询作品列表失败", "error", err)
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "查询作品列表失败"})
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) handleGetAlbumDetail(w http.ResponseWriter, req *http.Request) {
	if !s.requireStore(w) {
		return
	}
	id, err := strconv.ParseInt(chi.URLParam(req, "id"), 10, 64)
	if err != nil || id <= 0 {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "无效的套图 ID"})
		return
	}
	detail, err := s.store.GetAlbumDetail(req.Context(), id)
	if errors.Is(err, store.ErrNotFound) {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "套图不存在"})
		return
	}
	if err != nil {
		s.logger.Error("查询套图详情失败", "id", id, "error", err)
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "查询套图详情失败"})
		return
	}
	writeJSON(w, http.StatusOK, detail)
}

func (s *Server) handleTriggerScan(w http.ResponseWriter, req *http.Request) {
	if s.scanner == nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "扫描引擎尚未初始化"})
		return
	}

	var body struct {
		Mode string `json:"mode"`
	}
	_ = json.NewDecoder(req.Body).Decode(&body)
	if body.Mode == "" {
		body.Mode = req.URL.Query().Get("mode")
	}
	if body.Mode == "" {
		body.Mode = scanner.ScanModeIncremental
	}

	status, started := s.scanner.TriggerAsync(body.Mode)
	code := http.StatusAccepted
	if !started {
		code = http.StatusOK
	}
	writeJSON(w, code, map[string]any{
		"started": started,
		"scan":    status,
	})
}

func (s *Server) handleLibraryStatus(w http.ResponseWriter, req *http.Request) {
	var scanSt scanner.ScanStatus
	if s.scanner != nil {
		scanSt = s.scanner.Status()
	}

	thumbReady := 0
	thumbPending := 0
	if s.store != nil {
		if ov, err := s.store.GetLibraryOverview(req.Context(), 1); err == nil {
			thumbReady = ov.ThumbReadyCount
			thumbPending = ov.ThumbPendingCount
		}
	}

	var archQueue any
	if s.archiveMgr != nil {
		archQueue = s.archiveMgr.Status()
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"scan":              scanSt,
		"thumbReadyCount":   thumbReady,
		"thumbPendingCount": thumbPending,
		"archiveQueue":      archQueue,
	})
}

func (s *Server) handleListArchives(w http.ResponseWriter, req *http.Request) {
	if !s.requireStore(w) {
		return
	}
	var coserID *int64
	if v := req.URL.Query().Get("coserId"); v != "" {
		if cid, err := strconv.ParseInt(v, 10, 64); err == nil && cid > 0 {
			coserID = &cid
		}
	}
	items, err := s.store.ListArchives(req.Context(), coserID)
	if err != nil {
		s.logger.Error("查询未解压归档列表失败", "error", err)
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "查询未解压归档失败"})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items, "total": len(items)})
}

func (s *Server) handleListJunkFiles(w http.ResponseWriter, req *http.Request) {
	if !s.requireStore(w) {
		return
	}
	items, err := s.store.ListJunkFiles(req.Context())
	if err != nil {
		s.logger.Error("查询推广垃圾文件失败", "error", err)
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "查询垃圾文件列表失败"})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items, "total": len(items)})
}

func parseQueryInt(raw string, fallback int) int {
	if raw == "" {
		return fallback
	}
	n, err := strconv.Atoi(raw)
	if err != nil {
		return fallback
	}
	return n
}

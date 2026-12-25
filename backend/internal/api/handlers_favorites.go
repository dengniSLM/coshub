package api

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strconv"

	"github.com/dengniSLM/coshub/backend/internal/store"
	"github.com/go-chi/chi/v5"
)

func decodeOptionalFavoriteBody(req *http.Request) (*bool, error) {
	if req.Body == nil || req.ContentLength == 0 {
		return nil, nil
	}
	var payload struct {
		Favorite *bool `json:"favorite"`
	}
	err := json.NewDecoder(req.Body).Decode(&payload)
	if errors.Is(err, io.EOF) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return payload.Favorite, nil
}

func (s *Server) handleToggleCoserFavorite(w http.ResponseWriter, req *http.Request) {
	if !s.requireStore(w) {
		return
	}
	id, err := strconv.ParseInt(chi.URLParam(req, "id"), 10, 64)
	if err != nil || id <= 0 {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "无效的 Coser ID"})
		return
	}
	fav, err := decodeOptionalFavoriteBody(req)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "请求参数格式错误"})
		return
	}
	state, err := s.store.SetCoserFavorite(req.Context(), id, fav)
	if errors.Is(err, store.ErrNotFound) {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "Coser 不存在"})
		return
	}
	if err != nil {
		s.logger.Error("更新 Coser 收藏状态失败", "id", id, "error", err)
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "更新收藏状态失败"})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"id": id, "isFavorite": state})
}

func (s *Server) handleToggleAlbumFavorite(w http.ResponseWriter, req *http.Request) {
	if !s.requireStore(w) {
		return
	}
	id, err := strconv.ParseInt(chi.URLParam(req, "id"), 10, 64)
	if err != nil || id <= 0 {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "无效的套图 ID"})
		return
	}
	fav, err := decodeOptionalFavoriteBody(req)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "请求参数格式错误"})
		return
	}
	state, err := s.store.SetAlbumFavorite(req.Context(), id, fav)
	if errors.Is(err, store.ErrNotFound) {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "套图不存在"})
		return
	}
	if err != nil {
		s.logger.Error("更新套图收藏状态失败", "id", id, "error", err)
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "更新收藏状态失败"})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"id": id, "isFavorite": state})
}

func (s *Server) handleToggleMediaFavorite(w http.ResponseWriter, req *http.Request) {
	if !s.requireStore(w) {
		return
	}
	id, err := strconv.ParseInt(chi.URLParam(req, "id"), 10, 64)
	if err != nil || id <= 0 {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "无效的媒体 ID"})
		return
	}
	fav, err := decodeOptionalFavoriteBody(req)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "请求参数格式错误"})
		return
	}
	state, err := s.store.SetMediaFavorite(req.Context(), id, fav)
	if errors.Is(err, store.ErrNotFound) {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "媒体不存在"})
		return
	}
	if err != nil {
		s.logger.Error("更新单张媒体收藏状态失败", "id", id, "error", err)
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "更新收藏状态失败"})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"id": id, "isFavorite": state})
}

func (s *Server) handleListFavoriteMedia(w http.ResponseWriter, req *http.Request) {
	if !s.requireStore(w) {
		return
	}
	qv := req.URL.Query()
	filter := store.FavoriteMediaFilter{
		MediaType: qv.Get("mediaType"),
		SortBy:    qv.Get("sort"),
		Limit:     parseQueryInt(qv.Get("limit"), 60),
		Offset:    parseQueryInt(qv.Get("offset"), 0),
	}
	if v := qv.Get("coserId"); v != "" {
		if cid, err := strconv.ParseInt(v, 10, 64); err == nil && cid > 0 {
			filter.CoserID = &cid
		}
	}

	res, err := s.store.ListFavoriteMedia(req.Context(), filter)
	if err != nil {
		s.logger.Error("查询精选墙收藏列表失败", "error", err)
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "查询精选收藏失败"})
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) handlePatchCoser(w http.ResponseWriter, req *http.Request) {
	if !s.requireStore(w) {
		return
	}
	id, err := strconv.ParseInt(chi.URLParam(req, "id"), 10, 64)
	if err != nil || id <= 0 {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "无效的 Coser ID"})
		return
	}

	var body struct {
		Name          *string   `json:"name"`
		Aliases       *[]string `json:"aliases"`
		Description   *string   `json:"description"`
		AvatarMediaID *int64    `json:"avatarMediaId"`
	}
	if err := json.NewDecoder(req.Body).Decode(&body); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "JSON 请求体无效"})
		return
	}

	updated, err := s.store.PatchCoser(req.Context(), id, store.PatchCoserInput{
		Name:          body.Name,
		Aliases:       body.Aliases,
		Description:   body.Description,
		AvatarMediaID: body.AvatarMediaID,
	})
	if errors.Is(err, store.ErrNotFound) {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "Coser 不存在"})
		return
	}
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, updated)
}

func (s *Server) handlePatchAlbum(w http.ResponseWriter, req *http.Request) {
	if !s.requireStore(w) {
		return
	}
	id, err := strconv.ParseInt(chi.URLParam(req, "id"), 10, 64)
	if err != nil || id <= 0 {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "无效的套图 ID"})
		return
	}

	var body struct {
		ThemeTitle   *string   `json:"themeTitle"`
		IssueCode    *string   `json:"issueCode"`
		CoserID      *int64    `json:"coserId"`
		CoverMediaID *int64    `json:"coverMediaId"`
		Tags         *[]string `json:"tags"`
	}
	if err := json.NewDecoder(req.Body).Decode(&body); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "JSON 请求体无效"})
		return
	}

	updated, err := s.store.PatchAlbum(req.Context(), id, store.PatchAlbumInput{
		ThemeTitle:   body.ThemeTitle,
		IssueCode:    body.IssueCode,
		CoserID:      body.CoserID,
		CoverMediaID: body.CoverMediaID,
		Tags:         body.Tags,
	})
	if errors.Is(err, store.ErrNotFound) {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "套图不存在"})
		return
	}
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, updated)
}

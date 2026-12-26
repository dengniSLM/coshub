package api

import (
	"archive/zip"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/dengniSLM/coshub/backend/internal/store"
	"github.com/go-chi/chi/v5"
)

var unsafeFilenameCharsRe = regexp.MustCompile(`[<>:"/\\|?*\x00-\x1f]+`)

// ZipSourceFile 描述一个待写入流式 ZIP 归档的本地源文件路径与目标归档内路径
type ZipSourceFile struct {
	AbsPath       string
	EntryPathHint string
}

func sanitizeArchiveComponent(raw string) string {
	cleaned := strings.TrimSpace(unsafeFilenameCharsRe.ReplaceAllString(raw, "_"))
	cleaned = strings.Trim(cleaned, ". ")
	if cleaned == "" {
		return "untitled"
	}
	return cleaned
}

func deduplicateZipEntryPath(desired string, used map[string]int) string {
	norm := filepath.ToSlash(strings.TrimPrefix(desired, "/"))
	low := strings.ToLower(norm)
	if count, exists := used[low]; exists {
		used[low] = count + 1
		ext := filepath.Ext(norm)
		base := strings.TrimSuffix(norm, ext)
		candidate := fmt.Sprintf("%s_%d%s", base, count+1, ext)
		used[strings.ToLower(candidate)] = 1
		return candidate
	}
	used[low] = 1
	return norm
}

// StreamFilesAsZip 以零压缩率 Store 模式将本地媒体文件零临时文件流式打包写入 w
func StreamFilesAsZip(w io.Writer, files []ZipSourceFile) (int, error) {
	zw := zip.NewWriter(w)
	usedNames := make(map[string]int, len(files))
	writtenFiles := 0

	for _, src := range files {
		info, err := os.Stat(src.AbsPath)
		if err != nil || info.IsDir() {
			continue
		}

		f, err := os.Open(src.AbsPath)
		if err != nil {
			continue
		}

		hdr, err := zip.FileInfoHeader(info)
		if err != nil {
			_ = f.Close()
			continue
		}

		entryName := src.EntryPathHint
		if strings.TrimSpace(entryName) == "" {
			entryName = filepath.Base(src.AbsPath)
		}
		hdr.Name = deduplicateZipEntryPath(entryName, usedNames)
		// 图片/视频均为已高度压缩格式，采用 zip.Store 直通避免无谓 CPU 损耗并跑满局域网线速
		hdr.Method = zip.Store
		hdr.Modified = info.ModTime().UTC()

		ew, err := zw.CreateHeader(hdr)
		if err != nil {
			_ = f.Close()
			_ = zw.Close()
			return writtenFiles, err
		}

		_, copyErr := io.Copy(ew, f)
		_ = f.Close()
		if copyErr != nil {
			_ = zw.Close()
			return writtenFiles, copyErr
		}
		writtenFiles++
	}

	if err := zw.Close(); err != nil {
		return writtenFiles, err
	}
	return writtenFiles, nil
}

// handleBatchMediaFavorite 批量设置一组媒体项的红心精选状态
func (s *Server) handleBatchMediaFavorite(w http.ResponseWriter, req *http.Request) {
	if !s.requireStore(w) {
		return
	}
	var body struct {
		MediaIDs []int64 `json:"mediaIds"`
		Favorite *bool   `json:"favorite"`
	}
	if err := json.NewDecoder(req.Body).Decode(&body); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "JSON 请求体无效"})
		return
	}
	if len(body.MediaIDs) == 0 {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "请提供至少一个媒体 ID"})
		return
	}
	fav := true
	if body.Favorite != nil {
		fav = *body.Favorite
	}

	updated, err := s.store.BatchSetMediaFavorite(req.Context(), body.MediaIDs, fav)
	if err != nil {
		s.logger.Error("批量更新媒体精选状态失败", "error", err)
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "批量更新精选失败"})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"updatedCount": updated,
		"isFavorite":   fav,
	})
}

func (s *Server) handleListPlaylists(w http.ResponseWriter, req *http.Request) {
	if !s.requireStore(w) {
		return
	}
	items, err := s.store.ListPlaylists(req.Context())
	if err != nil {
		s.logger.Error("查询画册列表失败", "error", err)
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "查询画册列表失败"})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items, "total": len(items)})
}

func (s *Server) handleCreatePlaylist(w http.ResponseWriter, req *http.Request) {
	if !s.requireStore(w) {
		return
	}
	var body struct {
		Name        string `json:"name"`
		Description string `json:"description"`
	}
	if err := json.NewDecoder(req.Body).Decode(&body); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "JSON 请求体无效"})
		return
	}
	pl, err := s.store.CreatePlaylist(req.Context(), body.Name, body.Description)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusCreated, pl)
}

func (s *Server) handleGetPlaylistDetail(w http.ResponseWriter, req *http.Request) {
	if !s.requireStore(w) {
		return
	}
	id, err := strconv.ParseInt(chi.URLParam(req, "id"), 10, 64)
	if err != nil || id <= 0 {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "无效的画册 ID"})
		return
	}
	qv := req.URL.Query()
	det, err := s.store.GetPlaylistDetail(
		req.Context(),
		id,
		qv.Get("mediaType"),
		qv.Get("sort"),
		parseQueryInt(qv.Get("limit"), 72),
		parseQueryInt(qv.Get("offset"), 0),
	)
	if errors.Is(err, store.ErrNotFound) {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "画册不存在"})
		return
	}
	if err != nil {
		s.logger.Error("查询画册详情失败", "id", id, "error", err)
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "查询画册详情失败"})
		return
	}
	writeJSON(w, http.StatusOK, det)
}

func (s *Server) handlePatchPlaylist(w http.ResponseWriter, req *http.Request) {
	if !s.requireStore(w) {
		return
	}
	id, err := strconv.ParseInt(chi.URLParam(req, "id"), 10, 64)
	if err != nil || id <= 0 {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "无效的画册 ID"})
		return
	}
	var body struct {
		Name         *string `json:"name"`
		Description  *string `json:"description"`
		CoverMediaID *int64  `json:"coverMediaId"`
	}
	if err := json.NewDecoder(req.Body).Decode(&body); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "JSON 请求体无效"})
		return
	}
	updated, err := s.store.PatchPlaylist(req.Context(), id, store.PatchPlaylistInput{
		Name:         body.Name,
		Description:  body.Description,
		CoverMediaID: body.CoverMediaID,
	})
	if errors.Is(err, store.ErrNotFound) {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "画册不存在"})
		return
	}
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, updated)
}

func (s *Server) handleDeletePlaylist(w http.ResponseWriter, req *http.Request) {
	if !s.requireStore(w) {
		return
	}
	id, err := strconv.ParseInt(chi.URLParam(req, "id"), 10, 64)
	if err != nil || id <= 0 {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "无效的画册 ID"})
		return
	}
	err = s.store.DeletePlaylist(req.Context(), id)
	if errors.Is(err, store.ErrNotFound) {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "画册不存在"})
		return
	}
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "删除画册失败"})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"deletedId": id})
}

func (s *Server) handleAddPlaylistItems(w http.ResponseWriter, req *http.Request) {
	if !s.requireStore(w) {
		return
	}
	id, err := strconv.ParseInt(chi.URLParam(req, "id"), 10, 64)
	if err != nil || id <= 0 {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "无效的画册 ID"})
		return
	}
	var body struct {
		MediaIDs []int64 `json:"mediaIds"`
		AlbumID  *int64  `json:"albumId"`
	}
	if err := json.NewDecoder(req.Body).Decode(&body); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "JSON 请求体无效"})
		return
	}
	if len(body.MediaIDs) == 0 && (body.AlbumID == nil || *body.AlbumID <= 0) {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "请指定待加入画册的 mediaIds 或 albumId"})
		return
	}
	added, pl, err := s.store.AddMediaToPlaylist(req.Context(), id, body.MediaIDs, body.AlbumID)
	if errors.Is(err, store.ErrNotFound) {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "画册不存在"})
		return
	}
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "加入画册失败"})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"addedCount": added,
		"playlist":   pl,
	})
}

func (s *Server) handleRemovePlaylistItems(w http.ResponseWriter, req *http.Request) {
	if !s.requireStore(w) {
		return
	}
	id, err := strconv.ParseInt(chi.URLParam(req, "id"), 10, 64)
	if err != nil || id <= 0 {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "无效的画册 ID"})
		return
	}
	var body struct {
		MediaIDs []int64 `json:"mediaIds"`
	}
	if err := json.NewDecoder(req.Body).Decode(&body); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "JSON 请求体无效"})
		return
	}
	removed, pl, err := s.store.RemoveMediaFromPlaylist(req.Context(), id, body.MediaIDs)
	if errors.Is(err, store.ErrNotFound) {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "画册不存在"})
		return
	}
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "移出画册失败"})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"removedCount": removed,
		"playlist":     pl,
	})
}

// handlePromoteCollection 将厂牌/合集下的二级子模特目录一键拆分为独立 Coser 或划转合并至目标 Coser
func (s *Server) handlePromoteCollection(w http.ResponseWriter, req *http.Request) {
	if !s.requireStore(w) {
		return
	}
	id, err := strconv.ParseInt(chi.URLParam(req, "id"), 10, 64)
	if err != nil || id <= 0 {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "无效的二级分类 ID"})
		return
	}
	var body struct {
		TargetCoserID *int64 `json:"targetCoserId"`
		NewCoserName  string `json:"newCoserName"`
	}
	if req.Body != nil && req.ContentLength != 0 {
		if err := json.NewDecoder(req.Body).Decode(&body); err != nil && !errors.Is(err, io.EOF) {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "JSON 请求体无效"})
			return
		}
	}

	res, err := s.store.PromoteCollectionToCoser(req.Context(), id, store.PromoteCollectionInput{
		TargetCoserID: body.TargetCoserID,
		NewCoserName:  body.NewCoserName,
	})
	if errors.Is(err, store.ErrNotFound) {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "二级分类不存在"})
		return
	}
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, res)
}

// handleExportMediaZip 零临时文件流式打包下载选定原图/视频、套图精选原图或主题画册
func (s *Server) handleExportMediaZip(w http.ResponseWriter, req *http.Request) {
	if !s.requireStore(w) {
		return
	}
	if s.media == nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "媒体安全路径组件尚未初始化"})
		return
	}

	qv := req.URL.Query()
	var albumID *int64
	if v := qv.Get("albumId"); v != "" {
		if parsed, err := strconv.ParseInt(v, 10, 64); err == nil && parsed > 0 {
			albumID = &parsed
		}
	}
	var playlistID *int64
	if v := qv.Get("playlistId"); v != "" {
		if parsed, err := strconv.ParseInt(v, 10, 64); err == nil && parsed > 0 {
			playlistID = &parsed
		}
	}
	favoritesOnly := qv.Get("favoritesOnly") == "true" || qv.Get("favoritesOnly") == "1"
	mediaIDs := parseCSVInt64IDs(qv.Get("mediaIds"), 1000)

	if req.Method == http.MethodPost && req.Body != nil {
		var body struct {
			AlbumID       *int64  `json:"albumId"`
			PlaylistID    *int64  `json:"playlistId"`
			MediaIDs      []int64 `json:"mediaIds"`
			FavoritesOnly *bool   `json:"favoritesOnly"`
		}
		if err := json.NewDecoder(req.Body).Decode(&body); err == nil {
			if body.AlbumID != nil && *body.AlbumID > 0 {
				albumID = body.AlbumID
			}
			if body.PlaylistID != nil && *body.PlaylistID > 0 {
				playlistID = body.PlaylistID
			}
			if len(body.MediaIDs) > 0 {
				mediaIDs = body.MediaIDs
			}
			if body.FavoritesOnly != nil {
				favoritesOnly = *body.FavoritesOnly
			}
		}
	}

	title, entries, err := s.store.QueryMediaForZipExport(req.Context(), albumID, playlistID, mediaIDs, favoritesOnly)
	if errors.Is(err, store.ErrNotFound) {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "导出的目标作品或画册不存在"})
		return
	}
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	if len(entries) == 0 {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "没有符合条件的媒体文件可供导出"})
		return
	}

	isMultiAlbum := playlistID != nil || (albumID == nil && len(mediaIDs) > 0)
	sources := make([]ZipSourceFile, 0, len(entries))
	for _, e := range entries {
		abs, pathErr := s.media.ResolveMediaAbsPath(e.RelPath)
		if pathErr != nil {
			continue
		}
		if info, stErr := os.Stat(abs); stErr != nil || info.IsDir() {
			continue
		}

		var entryHint string
		safeFile := sanitizeArchiveComponent(e.FileName)
		if isMultiAlbum {
			folder := sanitizeArchiveComponent(strings.TrimSpace(e.CoserName + "_" + e.AlbumTitle))
			entryHint = folder + "/" + safeFile
		} else if e.Section != "" {
			entryHint = sanitizeArchiveComponent(e.Section) + "/" + safeFile
		} else {
			entryHint = safeFile
		}
		sources = append(sources, ZipSourceFile{
			AbsPath:       abs,
			EntryPathHint: entryHint,
		})
	}

	if len(sources) == 0 {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "源媒体文件在磁盘上均不可访问"})
		return
	}

	zipBaseName := sanitizeArchiveComponent(title)
	if zipBaseName == "" {
		zipBaseName = fmt.Sprintf("CosHub_Export_%s", time.Now().Format("20060102_150405"))
	}
	zipFileName := zipBaseName + ".zip"
	encodedUTF8 := url.PathEscape(zipFileName)

	w.Header().Set("Content-Type", "application/zip")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set(
		"Content-Disposition",
		fmt.Sprintf(`attachment; filename="coshub_export.zip"; filename*=UTF-8''%s`, encodedUTF8),
	)
	w.WriteHeader(http.StatusOK)

	if _, streamErr := StreamFilesAsZip(w, sources); streamErr != nil {
		s.logger.Warn("流式 ZIP 下载中途结束或客户端断开", "title", zipFileName, "error", streamErr)
	}
}

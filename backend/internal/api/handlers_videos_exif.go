package api

import (
	"fmt"
	"math"
	"net/http"
	"strconv"

	"github.com/dengniSLM/coshub/backend/internal/media"
	"github.com/dengniSLM/coshub/backend/internal/store"
)

// MediaExifResponse 聚合媒体文件基础物理规格与原片相机 EXIF 拍摄参数
type MediaExifResponse struct {
	MediaID       int64           `json:"mediaId"`
	FileName      string          `json:"fileName"`
	RelPath       string          `json:"relPath"`
	Ext           string          `json:"ext"`
	MediaType     string          `json:"mediaType"`
	FileSizeBytes int64           `json:"fileSizeBytes"`
	Width         int             `json:"width"`
	Height        int             `json:"height"`
	Megapixels    string          `json:"megapixels,omitempty"`
	DurationSec   float64         `json:"durationSec,omitempty"`
	VideoCodec    string          `json:"videoCodec,omitempty"`
	AudioCodec    string          `json:"audioCodec,omitempty"`
	Exif          media.PhotoExif `json:"exif"`
}

func (s *Server) handleListVideos(w http.ResponseWriter, req *http.Request) {
	if !s.requireStore(w) {
		return
	}
	qv := req.URL.Query()
	filter := store.VideoFilter{
		Query:          qv.Get("q"),
		FavoriteOnly:   qv.Get("favoriteOnly") == "true",
		DurationBucket: qv.Get("duration"),
		SortBy:         qv.Get("sort"),
		Limit:          parseQueryInt(qv.Get("limit"), 48),
		Offset:         parseQueryInt(qv.Get("offset"), 0),
	}
	if v := qv.Get("coserId"); v != "" {
		if cid, err := strconv.ParseInt(v, 10, 64); err == nil && cid > 0 {
			filter.CoserID = &cid
		}
	}

	res, err := s.store.ListVideos(req.Context(), filter)
	if err != nil {
		s.logger.Error("查询全库视频列表失败", "error", err)
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "查询视频列表失败"})
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) handleMediaExif(w http.ResponseWriter, req *http.Request) {
	item, ok := s.lookupMediaItem(w, req)
	if !ok {
		return
	}

	resp := MediaExifResponse{
		MediaID:       item.ID,
		FileName:      item.FileName,
		RelPath:       item.RelPath,
		Ext:           item.Ext,
		MediaType:     item.MediaType,
		FileSizeBytes: item.FileSizeBytes,
		Width:         item.Width,
		Height:        item.Height,
		DurationSec:   item.DurationSec,
		VideoCodec:    item.VideoCodec,
		AudioCodec:    item.AudioCodec,
	}

	if item.Width > 0 && item.Height > 0 {
		mp := float64(item.Width*item.Height) / 1_000_000.0
		if mp >= 0.1 {
			resp.Megapixels = fmt.Sprintf("%.1f MP", math.Round(mp*10)/10)
		}
	}

	if item.MediaType == "image" {
		if srcAbs, err := s.media.ResolveMediaAbsPath(item.RelPath); err == nil {
			resp.Exif = media.ReadImageExif(srcAbs)
		}
	}

	w.Header().Set("Cache-Control", "public, max-age=86400")
	writeJSON(w, http.StatusOK, resp)
}

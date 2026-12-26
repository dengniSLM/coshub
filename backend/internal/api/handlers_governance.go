package api

import (
	"encoding/json"
	"net/http"

	"github.com/dengniSLM/coshub/backend/internal/media"
)

func (s *Server) handleGetCacheUsage(w http.ResponseWriter, _ *http.Request) {
	if s.media == nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "媒体处理器尚未初始化"})
		return
	}
	writeJSON(w, http.StatusOK, s.media.InspectCacheUsage())
}

func (s *Server) handlePruneCache(w http.ResponseWriter, req *http.Request) {
	if s.media == nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "媒体处理器尚未初始化"})
		return
	}

	var body struct {
		Mode         string `json:"mode"`         // "orphans" | "previews_lru"
		MaxKeepBytes int64  `json:"maxKeepBytes"` // previews_lru 模式保留的字节上限（0 表示清空全部 L2 预览缓存）
	}
	if err := json.NewDecoder(req.Body).Decode(&body); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "无效的 JSON 请求体"})
		return
	}

	var res media.CacheCleanupResult
	switch body.Mode {
	case "orphans":
		if !s.requireStore(w) {
			return
		}
		validPaths, err := s.store.ListAllMediaRelPaths(req.Context())
		if err != nil {
			s.logger.Error("读取有效媒体路径列表失败", "error", err)
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "读取媒体库路径失败"})
			return
		}
		res = s.media.CleanOrphanCacheFiles(validPaths)
	case "previews_lru":
		res = s.media.PrunePreviewCacheLRU(body.MaxKeepBytes)
	case "videos_lru":
		res = s.media.PruneVideoCacheLRU(body.MaxKeepBytes)
	default:
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "不支持的缓存清理模式 (可选: orphans | previews_lru | videos_lru)"})
		return
	}

	writeJSON(w, http.StatusOK, res)
}

func (s *Server) handleCheckIntegrity(w http.ResponseWriter, req *http.Request) {
	if !s.requireStore(w) {
		return
	}
	report, err := s.store.CheckLibraryIntegrity(req.Context())
	if err != nil {
		s.logger.Error("执行套图完整性体检失败", "error", err)
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "套图完整性体检失败"})
		return
	}
	writeJSON(w, http.StatusOK, report)
}

func (s *Server) handleFindDuplicates(w http.ResponseWriter, req *http.Request) {
	if !s.requireStore(w) {
		return
	}
	report, err := s.store.FindLibraryDuplicates(req.Context())
	if err != nil {
		s.logger.Error("执行媒体库查重分析失败", "error", err)
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "媒体库查重分析失败"})
		return
	}
	writeJSON(w, http.StatusOK, report)
}

// handleBackfillDHash 从本地已生成的 L1 WebP 缩略图快速批量回填存量图片的 64-bit dHash（不打扰源媒体盘）
func (s *Server) handleBackfillDHash(w http.ResponseWriter, req *http.Request) {
	if !s.requireStore(w) {
		return
	}
	if s.media == nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "媒体处理器尚未初始化"})
		return
	}

	batchSize := parseQueryInt(req.URL.Query().Get("limit"), 800)
	pending, err := s.store.ListReadyThumbsMissingDHash(req.Context(), batchSize)
	if err != nil {
		s.logger.Error("查询待回填 dHash 列表失败", "error", err)
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "查询待回填图片失败"})
		return
	}

	updates := make(map[int64]int64, len(pending))
	computed := 0
	for _, item := range pending {
		if req.Context().Err() != nil {
			break
		}
		dh, calcErr := s.media.ComputeDHashFromCachedThumb(item.ThumbRelPath)
		if calcErr != nil {
			// 若缩略图缺失或纯色写 -1 避免死循环重扫
			updates[item.ID] = -1
			continue
		}
		if dh == 0 {
			updates[item.ID] = -1
		} else {
			updates[item.ID] = dh
			computed++
		}
	}

	if err := s.store.BatchUpdateMediaDHashes(req.Context(), updates); err != nil {
		s.logger.Error("批量写回 dHash 失败", "error", err)
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "保存视觉指纹失败"})
		return
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"processedCount": len(updates),
		"computedCount":  computed,
		"hasMore":        len(pending) == batchSize,
	})
}

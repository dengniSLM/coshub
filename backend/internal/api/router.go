package api

import (
	"encoding/json"
	"io/fs"
	"log/slog"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"strings"
	"time"

	"github.com/dengniSLM/coshub/backend/internal/ai"
	"github.com/dengniSLM/coshub/backend/internal/archive"
	"github.com/dengniSLM/coshub/backend/internal/config"
	"github.com/dengniSLM/coshub/backend/internal/maintenance"
	"github.com/dengniSLM/coshub/backend/internal/media"
	"github.com/dengniSLM/coshub/backend/internal/scanner"
	"github.com/dengniSLM/coshub/backend/internal/store"
	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"
)

// Server 封装 HTTP 路由与依赖组件
type Server struct {
	cfg        config.Config
	store      *store.Store
	scanner    *scanner.Engine
	media      *media.Processor
	archiveMgr *archive.Manager
	maintMgr   *maintenance.Manager
	aiCoord    *ai.Coordinator
	logger     *slog.Logger
	startedAt  time.Time
}

// RouterOption 定义可选的 Server 依赖注入项
type RouterOption func(*Server)

// WithArchiveManager 为 HTTP 服务注入双层归档自动解压队列管理器
func WithArchiveManager(mgr *archive.Manager) RouterOption {
	return func(s *Server) {
		s.archiveMgr = mgr
	}
}

// WithMaintenanceManager 为 HTTP 服务注入定时巡检、自动备份与访客 PIN 门禁管理器
func WithMaintenanceManager(mgr *maintenance.Manager) RouterOption {
	return func(s *Server) {
		s.maintMgr = mgr
	}
}

// WithAICoordinator 为 HTTP 服务注入离线多模态 AI 视觉检索与两阶段索引协调调度器
func WithAICoordinator(coord *ai.Coordinator) RouterOption {
	return func(s *Server) {
		s.aiCoord = coord
	}
}

// HealthResponse 定义健康检查返回结构
type HealthResponse struct {
	Status          string `json:"status"`
	Service         string `json:"service"`
	Version         string `json:"version"`
	Env             string `json:"env"`
	UptimeSec       int64  `json:"uptimeSec"`
	DBConnected     bool   `json:"dbConnected"`
	MediaRoot       string `json:"mediaRoot"`
	MediaRootExists bool   `json:"mediaRootExists"`
	CacheRoot       string `json:"cacheRoot"`
	CacheRootExists bool   `json:"cacheRootExists"`
}

// NewRouter 构建全局 Chi 路由器，挂载 API 与静态前端 SPA 处理器
func NewRouter(cfg config.Config, st *store.Store, sc *scanner.Engine, mp *media.Processor, logger *slog.Logger, opts ...RouterOption) http.Handler {
	srv := &Server{
		cfg:       cfg,
		store:     st,
		scanner:   sc,
		media:     mp,
		logger:    logger,
		startedAt: time.Now(),
	}
	for _, opt := range opts {
		if opt != nil {
			opt(srv)
		}
	}

	r := chi.NewRouter()
	r.Use(middleware.RealIP)
	r.Use(middleware.RequestID)
	r.Use(srv.accessLogMiddleware)
	r.Use(middleware.Recoverer)
	r.Use(srv.corsMiddleware)
	r.Use(middleware.GetHead)

	r.Route("/api/v1", func(apiRouter chi.Router) {
		apiRouter.Use(srv.pinAuthMiddleware)

		apiRouter.Get("/health", srv.handleHealth)
		apiRouter.Get("/auth/status", srv.handleAuthStatus)
		apiRouter.Post("/auth/unlock", srv.handleAuthUnlock)
		apiRouter.Post("/auth/lock", srv.handleAuthLock)

		apiRouter.Get("/system/settings", srv.handleGetSystemSettings)
		apiRouter.Patch("/system/settings", srv.handleUpdateSystemSettings)
		apiRouter.Post("/system/pin", srv.handleUpdateVisitorPin)
		apiRouter.Get("/system/backups", srv.handleListBackups)
		apiRouter.Post("/system/backups", srv.handleCreateBackupSnapshot)
		apiRouter.Get("/system/backups/export", srv.handleExportMetadataJSON)
		apiRouter.Post("/system/backups/import", srv.handleImportMetadataJSON)
		apiRouter.Get("/system/backups/{name}/download", srv.handleDownloadBackupSnapshot)
		apiRouter.Post("/system/backups/{name}/restore", srv.handleRestoreBackupSnapshot)
		apiRouter.Delete("/system/backups/{name}", srv.handleDeleteBackupSnapshot)

		apiRouter.Get("/explore/overview", srv.handleExploreOverview)
		apiRouter.Get("/explore/themes", srv.handleExploreThemes)
		apiRouter.Get("/explore/search", srv.handleGlobalSearch)
		apiRouter.Get("/explore/random-album", srv.handleRandomAlbum)
		apiRouter.Get("/explore/random-media", srv.handleRandomMedia)

		apiRouter.Get("/cosers", srv.handleListCosers)
		apiRouter.Get("/cosers/{id}", srv.handleGetCoserDetail)
		apiRouter.Patch("/cosers/{id}", srv.handlePatchCoser)
		apiRouter.Post("/cosers/{id}/favorite", srv.handleToggleCoserFavorite)
		apiRouter.Post("/collections/{id}/promote", srv.handlePromoteCollection)

		apiRouter.Get("/albums", srv.handleListAlbums)
		apiRouter.Get("/albums/{id}", srv.handleGetAlbumDetail)
		apiRouter.Patch("/albums/{id}", srv.handlePatchAlbum)
		apiRouter.Post("/albums/{id}/favorite", srv.handleToggleAlbumFavorite)
		apiRouter.Post("/albums/{id}/ai-tags", srv.handleAlbumAITagFeedback)
		apiRouter.Put("/albums/{id}/progress", srv.handleUpdateAlbumProgress)

		apiRouter.Get("/videos", srv.handleListVideos)

		apiRouter.Get("/media/{id}/thumb", srv.handleMediaThumb)
		apiRouter.Get("/media/{id}/preview", srv.handleMediaPreview)
		apiRouter.Get("/media/{id}/original", srv.handleMediaOriginal)
		apiRouter.Get("/media/{id}/stream", srv.handleMediaStream)
		apiRouter.Post("/media/{id}/stream/prepare", srv.handlePrepareMediaStream)
		apiRouter.Get("/media/{id}/exif", srv.handleMediaExif)
		apiRouter.Get("/media/{id}/similar", srv.handleFindSimilarMedia)
		apiRouter.Post("/media/{id}/favorite", srv.handleToggleMediaFavorite)
		apiRouter.Put("/media/{id}/progress", srv.handleUpdateMediaProgress)

		apiRouter.Get("/ai/status", srv.handleGetAIStatus)
		apiRouter.Post("/ai/index/control", srv.handleControlAIIndex)
		apiRouter.Get("/ai/search", srv.handleAISemanticSearch)

		apiRouter.Get("/favorites/media", srv.handleListFavoriteMedia)
		apiRouter.Post("/favorites/media/batch", srv.handleBatchMediaFavorite)

		apiRouter.Get("/playlists", srv.handleListPlaylists)
		apiRouter.Post("/playlists", srv.handleCreatePlaylist)
		apiRouter.Get("/playlists/{id}", srv.handleGetPlaylistDetail)
		apiRouter.Patch("/playlists/{id}", srv.handlePatchPlaylist)
		apiRouter.Delete("/playlists/{id}", srv.handleDeletePlaylist)
		apiRouter.Post("/playlists/{id}/items", srv.handleAddPlaylistItems)
		apiRouter.Delete("/playlists/{id}/items", srv.handleRemovePlaylistItems)

		apiRouter.Get("/export/zip", srv.handleExportMediaZip)
		apiRouter.Post("/export/zip", srv.handleExportMediaZip)

		apiRouter.Post("/library/scan", srv.handleTriggerScan)
		apiRouter.Get("/library/status", srv.handleLibraryStatus)
		apiRouter.Get("/library/cache", srv.handleGetCacheUsage)
		apiRouter.Post("/library/cache/prune", srv.handlePruneCache)
		apiRouter.Get("/library/integrity", srv.handleCheckIntegrity)
		apiRouter.Get("/library/duplicates", srv.handleFindDuplicates)
		apiRouter.Post("/library/dhash/backfill", srv.handleBackfillDHash)
		apiRouter.Get("/library/archives", srv.handleListArchives)
		apiRouter.Get("/library/archives/{id}/inspect", srv.handleInspectArchive)
		apiRouter.Post("/library/archives/extract", srv.handleEnqueueArchiveExtract)
		apiRouter.Post("/library/archives/cancel", srv.handleCancelArchiveExtract)
		apiRouter.Get("/library/archives/jobs", srv.handleGetArchiveExtractJobs)
		apiRouter.Get("/library/archives/logs", srv.handleListArchiveExtractionLogs)
		apiRouter.Get("/library/passwords", srv.handleListArchivePasswords)
		apiRouter.Post("/library/passwords", srv.handleUpsertArchivePassword)
		apiRouter.Patch("/library/passwords/{id}", srv.handlePatchArchivePassword)
		apiRouter.Delete("/library/passwords/{id}", srv.handleDeleteArchivePassword)
		apiRouter.Get("/library/junk-files", srv.handleListJunkFiles)
		apiRouter.Delete("/library/junk-files", srv.handleDeleteJunkFiles)

		apiRouter.NotFound(func(w http.ResponseWriter, req *http.Request) {
			writeJSON(w, http.StatusNotFound, map[string]string{
				"error": "接口路径不存在: " + req.URL.Path,
			})
		})
	})

	// 未知 /api/* 路径统一返回 JSON 404，防止落入前端 HTML 回退
	r.HandleFunc("/api/*", func(w http.ResponseWriter, req *http.Request) {
		writeJSON(w, http.StatusNotFound, map[string]string{
			"error": "接口路径不存在: " + req.URL.Path,
		})
	})

	// 托管前端 Vue 3 SPA 构建产物
	r.NotFound(srv.spaHandler())

	return r
}

func (s *Server) handleHealth(w http.ResponseWriter, req *http.Request) {
	dbOK := false
	if s.store != nil {
		dbOK = s.store.Ping(req.Context()) == nil
	}
	resp := HealthResponse{
		Status:          "ok",
		Service:         "coshub",
		Version:         s.cfg.Version,
		Env:             s.cfg.Env,
		UptimeSec:       int64(time.Since(s.startedAt).Seconds()),
		DBConnected:     dbOK,
		MediaRoot:       s.cfg.MediaRoot,
		MediaRootExists: dirExists(s.cfg.MediaRoot),
		CacheRoot:       s.cfg.CacheRoot,
		CacheRootExists: dirExists(s.cfg.CacheRoot),
	}
	writeJSON(w, http.StatusOK, resp)
}

func (s *Server) spaHandler() http.HandlerFunc {
	return func(w http.ResponseWriter, req *http.Request) {
		if req.Method != http.MethodGet && req.Method != http.MethodHead {
			writeJSON(w, http.StatusMethodNotAllowed, map[string]string{
				"error": "不支持的请求方法",
			})
			return
		}

		indexFile := filepath.Join(s.cfg.WebDistDir, "index.html")
		if _, err := os.Stat(indexFile); err != nil {
			writeJSON(w, http.StatusOK, map[string]string{
				"service": "coshub",
				"message": "前端静态资源尚未构建，当前运行于纯 API 模式",
			})
			return
		}

		cleanPath := strings.TrimPrefix(path.Clean("/"+req.URL.Path), "/")
		if cleanPath != "" {
			targetPath := filepath.Join(s.cfg.WebDistDir, filepath.FromSlash(cleanPath))
			if info, err := os.Stat(targetPath); err == nil && !info.IsDir() {
				if strings.HasPrefix(cleanPath, "assets/") {
					w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
				}
				http.ServeFile(w, req, targetPath)
				return
			}
		}

		// 前端 History 路由统一回退至 index.html
		w.Header().Set("Cache-Control", "no-cache")
		http.ServeFile(w, req, indexFile)
	}
}

func (s *Server) accessLogMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		start := time.Now()
		ww := middleware.NewWrapResponseWriter(w, req.ProtoMajor)
		next.ServeHTTP(ww, req)

		// 静态资源 200/304 降噪为 Debug 级别
		level := slog.LevelInfo
		if strings.HasPrefix(req.URL.Path, "/assets/") && ww.Status() < 400 {
			level = slog.LevelDebug
		}
		s.logger.Log(req.Context(), level, "http_request",
			"method", req.Method,
			"path", req.URL.Path,
			"status", ww.Status(),
			"bytes", ww.BytesWritten(),
			"duration_ms", time.Since(start).Milliseconds(),
		)
	})
}

func (s *Server) corsMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		if s.cfg.Env == "development" {
			w.Header().Set("Access-Control-Allow-Origin", "*")
			w.Header().Set("Access-Control-Allow-Methods", "GET, POST, PUT, PATCH, DELETE, OPTIONS")
			w.Header().Set("Access-Control-Allow-Headers", "Content-Type, Authorization")
			if req.Method == http.MethodOptions {
				w.WriteHeader(http.StatusNoContent)
				return
			}
		}
		next.ServeHTTP(w, req)
	})
}

func dirExists(dirPath string) bool {
	if dirPath == "" {
		return false
	}
	info, err := os.Stat(dirPath)
	return err == nil && info.Mode().Type() == fs.ModeDir
}

func writeJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(payload)
}

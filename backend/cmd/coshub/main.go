package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/dengniSLM/coshub/backend/internal/ai"
	"github.com/dengniSLM/coshub/backend/internal/api"
	"github.com/dengniSLM/coshub/backend/internal/archive"
	"github.com/dengniSLM/coshub/backend/internal/config"
	"github.com/dengniSLM/coshub/backend/internal/maintenance"
	"github.com/dengniSLM/coshub/backend/internal/media"
	"github.com/dengniSLM/coshub/backend/internal/scanner"
	"github.com/dengniSLM/coshub/backend/internal/store"
)

func main() {
	healthCheckFlag := flag.Bool("healthcheck", false, "执行本地容器健康检查探针后退出")
	flag.Parse()

	cfg := config.Load()

	if *healthCheckFlag {
		os.Exit(runHealthProbe(cfg.Port))
	}

	logLevel := slog.LevelInfo
	if cfg.Env == "development" {
		logLevel = slog.LevelDebug
	}
	logger := slog.New(slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{
		Level: logLevel,
	}))

	// 确保本地缓存根目录存在
	if cfg.CacheRoot != "" {
		if err := os.MkdirAll(cfg.CacheRoot, 0o775); err != nil {
			logger.Warn("创建缓存目录失败，请检查挂载卷权限", "cache_root", cfg.CacheRoot, "error", err)
		}
	}

	appCtx, appCancel := context.WithCancel(context.Background())
	defer appCancel()

	mediaProc := media.NewProcessor(cfg.MediaRoot, cfg.CacheRoot, cfg.VAAPIDevice, logger)

	var st *store.Store
	var scanEngine *scanner.Engine
	var archiveMgr *archive.Manager
	var maintMgr *maintenance.Manager
	var aiCoord *ai.Coordinator
	aiClient := ai.NewWorkerClient(cfg.AIWorkerURL)
	if cfg.DatabaseURL != "" {
		initCtx, cancel := context.WithTimeout(appCtx, 15*time.Second)
		var err error
		st, err = store.Open(initCtx, cfg.DatabaseURL)
		cancel()
		if err != nil {
			logger.Error("初始化 PostgreSQL 存储层失败", "error", err)
			os.Exit(1)
		}
		defer st.Close()
		logger.Info("PostgreSQL 数据库连接与 Schema 自动迁移已完成")

		if len(cfg.DefaultArchivePasswords) > 0 {
			seedCtx, seedCancel := context.WithTimeout(appCtx, 5*time.Second)
			seeded, seedErr := st.SeedArchivePasswords(seedCtx, cfg.DefaultArchivePasswords, "环境变量自动预置")
			seedCancel()
			if seedErr != nil {
				logger.Warn("种子化默认解压密码失败", "error", seedErr)
			} else if seeded > 0 {
				logger.Info("已向解压密码本幂等预置默认密码", "count", seeded)
			}
		}

		thumbPool := media.NewWorkerPool(st, mediaProc, cfg.ThumbWorkers, logger)
		thumbPool.Start(appCtx)

		scanEngine = scanner.NewEngine(cfg.MediaRoot, st, logger)

		archiveMgr = archive.NewManager(
			cfg.MediaRoot,
			st,
			scanEngine,
			logger,
			archive.WithMaxWorkers(cfg.MaxExtractWorkers),
			archive.WithMinFreeDiskPercent(cfg.MinFreeDiskPercent),
		)
		archiveMgr.Start(appCtx)

		aiCoord = ai.NewCoordinator(
			st,
			aiClient,
			func() bool {
				return (scanEngine != nil && scanEngine.Status().Running) ||
					(archiveMgr != nil && archiveMgr.Status().Running)
			},
			logger,
		)
		warmCtx, warmCancel := context.WithTimeout(appCtx, 25*time.Second)
		if err := aiCoord.LoadAndWarmup(warmCtx); err != nil {
			logger.Warn("预热离线 AI 内存向量索引失败", "error", err)
		}
		warmCancel()
		aiCoord.Start(appCtx)
		thumbPool.SetAfterBatchHook(aiCoord.Wake)

		scanEngine.SetAfterScanHook(func() {
			thumbPool.Wake()
			aiCoord.Wake()
		})

		maintMgr = maintenance.NewManager(
			st,
			scanEngine,
			func() bool {
				return archiveMgr != nil && archiveMgr.Status().Running
			},
			cfg.CacheRoot,
			cfg.Version,
			logger,
		)
		loadCtx, loadCancel := context.WithTimeout(appCtx, 5*time.Second)
		if err := maintMgr.LoadFromStore(loadCtx); err != nil {
			logger.Warn("加载系统持久化配置失败，使用默认值继续启动", "error", err)
		}
		loadCancel()
		maintMgr.Start(appCtx)
	} else {
		logger.Warn("未配置 DATABASE_URL，服务以无数据库模式启动")
		maintMgr = maintenance.NewManager(nil, nil, nil, cfg.CacheRoot, cfg.Version, logger)
		aiCoord = ai.NewCoordinator(nil, aiClient, nil, logger)
	}

	addr := fmt.Sprintf(":%d", cfg.Port)
	srv := &http.Server{
		Addr: addr,
		Handler: api.NewRouter(
			cfg,
			st,
			scanEngine,
			mediaProc,
			logger,
			api.WithArchiveManager(archiveMgr),
			api.WithMaintenanceManager(maintMgr),
			api.WithAICoordinator(aiCoord),
		),
		ReadHeaderTimeout: 10 * time.Second,
		IdleTimeout:       120 * time.Second,
	}

	go func() {
		logger.Info("CosHub 服务启动成功",
			"addr", addr,
			"env", cfg.Env,
			"media_root", cfg.MediaRoot,
			"cache_root", cfg.CacheRoot,
			"web_dist_dir", cfg.WebDistDir,
		)
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			logger.Error("HTTP 服务异常退出", "error", err)
			os.Exit(1)
		}
	}()

	stopChan := make(chan os.Signal, 1)
	signal.Notify(stopChan, syscall.SIGINT, syscall.SIGTERM)
	sig := <-stopChan
	logger.Info("收到退出信号，正在优雅关闭服务...", "signal", sig.String())

	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	if err := srv.Shutdown(ctx); err != nil {
		logger.Error("优雅关闭超时", "error", err)
		os.Exit(1)
	}
	logger.Info("CosHub 服务已安全停止")
}

func runHealthProbe(port int) int {
	client := &http.Client{Timeout: 3 * time.Second}
	resp, err := client.Get(fmt.Sprintf("http://127.0.0.1:%d/api/v1/health", port))
	if err != nil {
		return 1
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusOK {
		return 0
	}
	return 1
}

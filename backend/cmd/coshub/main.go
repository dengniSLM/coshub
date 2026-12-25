package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/dengniSLM/coshub/backend/internal/api"
	"github.com/dengniSLM/coshub/backend/internal/config"
)

func main() {
	cfg := config.Load()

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

	addr := fmt.Sprintf(":%d", cfg.Port)
	srv := &http.Server{
		Addr:              addr,
		Handler:           api.NewRouter(cfg, logger),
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

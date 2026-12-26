package api

import (
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/dengniSLM/coshub/backend/internal/config"
)

func newTestLogger() *slog.Logger {
	return slog.New(slog.NewTextHandler(io.Discard, nil))
}

func TestHealthEndpoint(t *testing.T) {
	mediaDir := t.TempDir()
	cacheDir := t.TempDir()

	cfg := config.Config{
		Env:        "test",
		Port:       38095,
		MediaRoot:  mediaDir,
		CacheRoot:  cacheDir,
		WebDistDir: filepath.Join(t.TempDir(), "nonexistent"),
		Version:    "0.1.0-test",
	}

	router := NewRouter(cfg, nil, nil, nil, newTestLogger())
	req := httptest.NewRequest(http.MethodGet, "/api/v1/health", nil)
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("期望状态码 200，实际获得 %d", rec.Code)
	}

	var resp HealthResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatalf("解析健康检查 JSON 失败: %v", err)
	}
	if resp.Status != "ok" || resp.Service != "coshub" {
		t.Fatalf("健康检查字段不符合预期: %+v", resp)
	}
	if !resp.MediaRootExists || !resp.CacheRootExists {
		t.Fatalf("目录存在性检查应为 true: %+v", resp)
	}

	// 验证 HTTP HEAD 探测请求在所有 GET 路由上自动兼容（供 Safari / 播放器媒体流元数据探测）
	headReq := httptest.NewRequest(http.MethodHead, "/api/v1/health", nil)
	headRec := httptest.NewRecorder()
	router.ServeHTTP(headRec, headReq)
	if headRec.Code != http.StatusOK {
		t.Fatalf("期望 HEAD 请求返回 200，实际获得 %d", headRec.Code)
	}
}

func TestUnknownAPIReturnsJSON404(t *testing.T) {
	distDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(distDir, "index.html"), []byte("<html>SPA</html>"), 0o644); err != nil {
		t.Fatal(err)
	}

	cfg := config.Config{
		Env:        "production",
		WebDistDir: distDir,
	}
	router := NewRouter(cfg, nil, nil, nil, newTestLogger())

	for _, p := range []string{"/api/v1/does-not-exist", "/api/v2/foo"} {
		req := httptest.NewRequest(http.MethodGet, p, nil)
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)

		if rec.Code != http.StatusNotFound {
			t.Fatalf("路径 %s 期望 404，实际获得 %d", p, rec.Code)
		}
		if ct := rec.Header().Get("Content-Type"); !strings.Contains(ct, "application/json") {
			t.Fatalf("路径 %s 期望 JSON Content-Type，实际获得 %s", p, ct)
		}
	}
}

func TestSPAStaticAndHistoryFallback(t *testing.T) {
	distDir := t.TempDir()
	assetsDir := filepath.Join(distDir, "assets")
	if err := os.MkdirAll(assetsDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(distDir, "index.html"), []byte("<!doctype html><div id=\"app\">CosHub</div>"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(assetsDir, "main.1234.js"), []byte("console.log('coshub');"), 0o644); err != nil {
		t.Fatal(err)
	}

	cfg := config.Config{
		Env:        "production",
		WebDistDir: distDir,
	}
	router := NewRouter(cfg, nil, nil, nil, newTestLogger())

	// 1. 静态带指纹资源返回文件内容与 immutable 缓存头
	assetReq := httptest.NewRequest(http.MethodGet, "/assets/main.1234.js", nil)
	assetRec := httptest.NewRecorder()
	router.ServeHTTP(assetRec, assetReq)
	if assetRec.Code != http.StatusOK || !strings.Contains(assetRec.Body.String(), "coshub") {
		t.Fatalf("静态资源访问异常: code=%d body=%s", assetRec.Code, assetRec.Body.String())
	}
	if cc := assetRec.Header().Get("Cache-Control"); !strings.Contains(cc, "immutable") {
		t.Fatalf("期望 immutable 缓存头，实际获得: %s", cc)
	}

	// 2. 前端 History 路由（如 /cosers/42）回退至 index.html
	spaReq := httptest.NewRequest(http.MethodGet, "/cosers/42", nil)
	spaRec := httptest.NewRecorder()
	router.ServeHTTP(spaRec, spaReq)
	if spaRec.Code != http.StatusOK || !strings.Contains(spaRec.Body.String(), "id=\"app\"") {
		t.Fatalf("SPA 路由回退异常: code=%d body=%s", spaRec.Code, spaRec.Body.String())
	}
}

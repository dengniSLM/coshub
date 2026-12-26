package api

import (
	"bytes"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/dengniSLM/coshub/backend/internal/config"
	"github.com/dengniSLM/coshub/backend/internal/maintenance"
)

func TestPinAuthMiddlewareAndSystemSettingsAPI(t *testing.T) {
	cacheDir := t.TempDir()
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	cfg := config.Config{
		Env:       "test",
		Version:   "0.4.0",
		MediaRoot: t.TempDir(),
		CacheRoot: cacheDir,
	}
	maintMgr := maintenance.NewManager(nil, nil, nil, cacheDir, "0.4.0", logger)
	router := NewRouter(cfg, nil, nil, nil, logger, WithMaintenanceManager(maintMgr))

	// 1. 默认未开启 PIN 时，/api/v1/system/settings 免锁访问返回 200
	req := httptest.NewRequest(http.MethodGet, "/api/v1/system/settings", nil)
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("未开启 PIN 时期望 200，实际=%d body=%s", rec.Code, rec.Body.String())
	}

	// 2. 开启 4 位 PIN "8095"（响应应自动携带解锁 Cookie）
	setPinBody := bytes.NewBufferString(`{"enabled":true,"pin":"8095"}`)
	req = httptest.NewRequest(http.MethodPost, "/api/v1/system/pin", setPinBody)
	rec = httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("设置 PIN 失败: code=%d body=%s", rec.Code, rec.Body.String())
	}
	var sessionCookie *http.Cookie
	for _, c := range rec.Result().Cookies() {
		if c.Name == maintenance.PinSessionCookieName && c.Value != "" {
			sessionCookie = c
		}
	}
	if sessionCookie == nil {
		t.Fatalf("开启 PIN 时应自动为当前设备下发 coshub_pin_session Cookie")
	}

	// 3. 未携带 Cookie 的新访客访问业务接口应被 401 拦截，但 /api/v1/health 探针必须正常 200
	req = httptest.NewRequest(http.MethodGet, "/api/v1/system/settings", nil)
	rec = httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("未解锁访客期望 401，实际=%d", rec.Code)
	}
	var errResp struct {
		PinLocked bool `json:"pinLocked"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &errResp)
	if !errResp.PinLocked {
		t.Fatalf("期望 401 响应标记 pinLocked=true，实际=%s", rec.Body.String())
	}

	req = httptest.NewRequest(http.MethodGet, "/api/v1/health", nil)
	rec = httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("容器健康检查 /api/v1/health 绝不应被 PIN 门禁拦截，实际=%d", rec.Code)
	}

	// 4. 访客提交错误 PIN 返回 401；提交正确 PIN "8095" 解锁成功并获得 Cookie
	req = httptest.NewRequest(http.MethodPost, "/api/v1/auth/unlock", bytes.NewBufferString(`{"pin":"1234"}`))
	req.RemoteAddr = "192.168.9.55:50123"
	rec = httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("错误 PIN 期望 401，实际=%d", rec.Code)
	}

	req = httptest.NewRequest(http.MethodPost, "/api/v1/auth/unlock", bytes.NewBufferString(`{"pin":"8095"}`))
	req.RemoteAddr = "192.168.9.55:50123"
	rec = httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("正确 PIN 解锁期望 200，实际=%d body=%s", rec.Code, rec.Body.String())
	}
	var visitorCookie *http.Cookie
	for _, c := range rec.Result().Cookies() {
		if c.Name == maintenance.PinSessionCookieName && c.Value != "" {
			visitorCookie = c
		}
	}
	if visitorCookie == nil {
		t.Fatalf("解锁成功后应下发 Cookie")
	}

	// 5. 携带 Cookie 请求 PATCH /api/v1/system/settings 修改定时扫描周期为 60 分钟
	req = httptest.NewRequest(http.MethodPatch, "/api/v1/system/settings", bytes.NewBufferString(`{"autoScanIntervalMin":60}`))
	req.AddCookie(visitorCookie)
	rec = httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("携带解锁 Cookie 修改设置期望 200，实际=%d body=%s", rec.Code, rec.Body.String())
	}
}

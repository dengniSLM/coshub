package api

import (
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"strings"
	"time"

	"github.com/dengniSLM/coshub/backend/internal/maintenance"
	"github.com/dengniSLM/coshub/backend/internal/store"
	"github.com/go-chi/chi/v5"
)

const maxBackupImportBytes = 64 * 1024 * 1024 // 64 MiB 上限

// pinAuthMiddleware 在用户启用 4 位访客 PIN 门禁时保护 /api/v1/* 接口（放行健康检查与 PIN 解锁端点）
func (s *Server) pinAuthMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		if s.maintMgr == nil || !s.maintMgr.IsPinEnabled() {
			next.ServeHTTP(w, req)
			return
		}

		p := req.URL.Path
		if p == "/api/v1/health" || strings.HasPrefix(p, "/api/v1/auth/") {
			next.ServeHTTP(w, req)
			return
		}

		token := extractPinSessionToken(req)
		if s.maintMgr.VerifySessionToken(token) {
			next.ServeHTTP(w, req)
			return
		}

		writeJSON(w, http.StatusUnauthorized, map[string]any{
			"error":     "已开启访客 PIN 门禁，请先输入 4 位 PIN 码解锁",
			"pinLocked": true,
		})
	})
}

func extractPinSessionToken(req *http.Request) string {
	if c, err := req.Cookie(maintenance.PinSessionCookieName); err == nil && strings.TrimSpace(c.Value) != "" {
		return strings.TrimSpace(c.Value)
	}
	return strings.TrimSpace(req.Header.Get("X-CosHub-Pin-Session"))
}

func writePinSessionCookie(w http.ResponseWriter, token string) {
	http.SetCookie(w, &http.Cookie{
		Name:     maintenance.PinSessionCookieName,
		Value:    token,
		Path:     "/",
		MaxAge:   365 * 24 * 3600,
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
	})
}

func clearPinSessionCookie(w http.ResponseWriter) {
	http.SetCookie(w, &http.Cookie{
		Name:     maintenance.PinSessionCookieName,
		Value:    "",
		Path:     "/",
		MaxAge:   -1,
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
	})
}

// GET /api/v1/auth/status
func (s *Server) handleAuthStatus(w http.ResponseWriter, req *http.Request) {
	if s.maintMgr == nil {
		writeJSON(w, http.StatusOK, map[string]any{
			"pinEnabled": false,
			"unlocked":   true,
		})
		return
	}
	pinEnabled := s.maintMgr.IsPinEnabled()
	unlocked := !pinEnabled || s.maintMgr.VerifySessionToken(extractPinSessionToken(req))
	writeJSON(w, http.StatusOK, map[string]any{
		"pinEnabled": pinEnabled,
		"unlocked":   unlocked,
	})
}

// POST /api/v1/auth/unlock
func (s *Server) handleAuthUnlock(w http.ResponseWriter, req *http.Request) {
	if s.maintMgr == nil || !s.maintMgr.IsPinEnabled() {
		writeJSON(w, http.StatusOK, map[string]any{
			"ok":         true,
			"pinEnabled": false,
			"unlocked":   true,
		})
		return
	}

	var body struct {
		Pin string `json:"pin"`
	}
	if err := json.NewDecoder(req.Body).Decode(&body); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "无效的请求参数"})
		return
	}

	clientIP := req.RemoteAddr
	if host, _, err := net.SplitHostPort(req.RemoteAddr); err == nil && host != "" {
		clientIP = host
	}

	token, ok, retrySec := s.maintMgr.VerifyVisitorPin(clientIP, body.Pin)
	if !ok {
		if retrySec > 0 {
			writeJSON(w, http.StatusTooManyRequests, map[string]any{
				"error":         fmt.Sprintf("PIN 连续输错次数过多，请等待 %d 秒后再试", retrySec),
				"retryAfterSec": retrySec,
			})
			return
		}
		writeJSON(w, http.StatusUnauthorized, map[string]any{
			"error": "PIN 码不正确，请重试",
		})
		return
	}

	writePinSessionCookie(w, token)
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":         true,
		"pinEnabled": true,
		"unlocked":   true,
	})
}

// POST /api/v1/auth/lock
func (s *Server) handleAuthLock(w http.ResponseWriter, _ *http.Request) {
	clearPinSessionCookie(w)
	pinEnabled := s.maintMgr != nil && s.maintMgr.IsPinEnabled()
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":         true,
		"pinEnabled": pinEnabled,
		"unlocked":   !pinEnabled,
	})
}

// GET /api/v1/system/settings
func (s *Server) handleGetSystemSettings(w http.ResponseWriter, _ *http.Request) {
	if s.maintMgr == nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "系统维护管理器未初始化"})
		return
	}
	writeJSON(w, http.StatusOK, s.maintMgr.GetStatus())
}

// PATCH /api/v1/system/settings
func (s *Server) handleUpdateSystemSettings(w http.ResponseWriter, req *http.Request) {
	if s.maintMgr == nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "系统维护管理器未初始化"})
		return
	}
	var in maintenance.UpdateSettingsInput
	if err := json.NewDecoder(req.Body).Decode(&in); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "无效的设置参数"})
		return
	}
	status, err := s.maintMgr.UpdateSettings(req.Context(), in)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, status)
}

// POST /api/v1/system/pin
func (s *Server) handleUpdateVisitorPin(w http.ResponseWriter, req *http.Request) {
	if s.maintMgr == nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "系统维护管理器未初始化"})
		return
	}
	var body struct {
		Enabled bool   `json:"enabled"`
		Pin     string `json:"pin"`
	}
	if err := json.NewDecoder(req.Body).Decode(&body); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "无效的请求体"})
		return
	}

	targetPin := ""
	if body.Enabled {
		targetPin = strings.TrimSpace(body.Pin)
		if err := maintenance.ValidatePinFormat(targetPin); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
			return
		}
	}

	token, err := s.maintMgr.SetVisitorPin(req.Context(), targetPin)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}

	if token != "" {
		writePinSessionCookie(w, token)
	} else {
		clearPinSessionCookie(w)
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"ok":       true,
		"settings": s.maintMgr.GetStatus(),
	})
}

// GET /api/v1/system/backups
func (s *Server) handleListBackups(w http.ResponseWriter, _ *http.Request) {
	if s.maintMgr == nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "系统维护管理器未初始化"})
		return
	}
	items, err := s.maintMgr.ListSnapshots()
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "读取备份目录失败: " + err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"items": items,
		"total": len(items),
	})
}

// POST /api/v1/system/backups
func (s *Server) handleCreateBackupSnapshot(w http.ResponseWriter, req *http.Request) {
	if s.maintMgr == nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "系统维护管理器未初始化"})
		return
	}
	entry, err := s.maintMgr.CreateSnapshot(req.Context(), "manual")
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "创建心血元数据快照失败: " + err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, entry)
}

// GET /api/v1/system/backups/export
func (s *Server) handleExportMetadataJSON(w http.ResponseWriter, req *http.Request) {
	if s.store == nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "数据库未连接"})
		return
	}
	payload, err := s.store.ExportMetadataBackup(req.Context(), s.cfg.Version)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	fileName := fmt.Sprintf("coshub-metadata-%s.json", time.Now().Format("20060102-150405"))
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="%s"`, fileName))
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	_ = enc.Encode(payload)
}

// POST /api/v1/system/backups/import
func (s *Server) handleImportMetadataJSON(w http.ResponseWriter, req *http.Request) {
	if s.store == nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "数据库未连接"})
		return
	}

	raw, err := io.ReadAll(io.LimitReader(req.Body, maxBackupImportBytes))
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "读取上传的备份文件失败"})
		return
	}

	var payload store.MetadataBackupPayload
	if err := json.Unmarshal(raw, &payload); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "无效的备份 JSON 格式: " + err.Error()})
		return
	}

	// 导入前自动生成一份 pre-import 本地快照兜底，确保任何情况下均可一键回退
	if s.maintMgr != nil {
		_, _ = s.maintMgr.CreateSnapshot(req.Context(), "pre-import")
	}

	res, err := s.store.ImportMetadataBackup(req.Context(), &payload)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "恢复心血元数据失败: " + err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, res)
}

// GET /api/v1/system/backups/{name}/download
func (s *Server) handleDownloadBackupSnapshot(w http.ResponseWriter, req *http.Request) {
	if s.maintMgr == nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "系统维护管理器未初始化"})
		return
	}
	fileName := chi.URLParam(req, "name")
	raw, err := s.maintMgr.ReadSnapshotBytes(fileName)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="%s"`, fileName))
	_, _ = w.Write(raw)
}

// POST /api/v1/system/backups/{name}/restore
func (s *Server) handleRestoreBackupSnapshot(w http.ResponseWriter, req *http.Request) {
	if s.maintMgr == nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "系统维护管理器未初始化"})
		return
	}
	fileName := chi.URLParam(req, "name")
	res, err := s.maintMgr.RestoreFromSnapshot(req.Context(), fileName)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, res)
}

// DELETE /api/v1/system/backups/{name}
func (s *Server) handleDeleteBackupSnapshot(w http.ResponseWriter, req *http.Request) {
	if s.maintMgr == nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "系统维护管理器未初始化"})
		return
	}
	fileName := chi.URLParam(req, "name")
	if err := s.maintMgr.DeleteSnapshot(fileName); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"deleted": fileName,
	})
}

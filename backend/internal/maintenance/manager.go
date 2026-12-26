package maintenance

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/dengniSLM/coshub/backend/internal/scanner"
	"github.com/dengniSLM/coshub/backend/internal/store"
)

const (
	settingAutoScanIntervalMin     = "auto_scan_interval_min"
	settingAutoBackupEnabled       = "auto_backup_enabled"
	settingAutoBackupIntervalHours = "auto_backup_interval_hours"
	settingAutoBackupKeepCount     = "auto_backup_keep_count"
	settingVisitorPinHash          = "visitor_pin_hash"
	settingVisitorPinSalt          = "visitor_pin_salt"

	PinSessionCookieName = "coshub_pin_session"
)

var fourDigitPinRe = regexp.MustCompile(`^\d{4}$`)

// SystemSettingsStatus 描述定时巡检、自动备份与访客 PIN 门禁的完整配置及运行状态
type SystemSettingsStatus struct {
	AutoScanIntervalMin     int        `json:"autoScanIntervalMin"`
	LastAutoScanAt          *time.Time `json:"lastAutoScanAt,omitempty"`
	NextAutoScanAt          *time.Time `json:"nextAutoScanAt,omitempty"`
	AutoScanRunCount        int        `json:"autoScanRunCount"`
	AutoBackupEnabled       bool       `json:"autoBackupEnabled"`
	AutoBackupIntervalHours int        `json:"autoBackupIntervalHours"`
	AutoBackupKeepCount     int        `json:"autoBackupKeepCount"`
	LastAutoBackupAt        *time.Time `json:"lastAutoBackupAt,omitempty"`
	LastAutoBackupFile      string     `json:"lastAutoBackupFile,omitempty"`
	BackupDir               string     `json:"backupDir"`
	PinEnabled              bool       `json:"pinEnabled"`
}

// UpdateSettingsInput 定义前端更新定时巡检与自动快照策略的参数
type UpdateSettingsInput struct {
	AutoScanIntervalMin     *int  `json:"autoScanIntervalMin,omitempty"`
	AutoBackupEnabled       *bool `json:"autoBackupEnabled,omitempty"`
	AutoBackupIntervalHours *int  `json:"autoBackupIntervalHours,omitempty"`
	AutoBackupKeepCount     *int  `json:"autoBackupKeepCount,omitempty"`
}

// BackupFileEntry 描述 CACHE_ROOT/backups/ 下的单个 JSON 快照文件信息
type BackupFileEntry struct {
	FileName  string                    `json:"fileName"`
	SizeBytes int64                     `json:"sizeBytes"`
	CreatedAt time.Time                 `json:"createdAt"`
	IsAuto    bool                      `json:"isAuto"`
	Summary   *store.BackupSummaryCounts `json:"summary,omitempty"`
}

type pinAttemptRecord struct {
	failures    int
	lockedUntil time.Time
}

// Manager 负责后台定时静默增量扫描、心血元数据定期滚动快照备份及 4 位访客 PIN 门禁校验
type Manager struct {
	store         *store.Store
	scanner       *scanner.Engine
	isArchiveBusy func() bool
	backupDir     string
	appVersion    string
	logger        *slog.Logger

	mu                      sync.RWMutex
	autoScanIntervalMin     int
	lastAutoScanCheckBase   time.Time
	lastAutoScanAt          *time.Time
	autoScanRunCount        int
	autoBackupEnabled       bool
	autoBackupIntervalHours int
	autoBackupKeepCount     int
	lastAutoBackupAt        *time.Time
	lastAutoBackupFile      string
	pinHash                 string
	pinSalt                 string

	attemptMu sync.Mutex
	attempts  map[string]*pinAttemptRecord
}

// NewManager 创建系统自动化巡检、备份与隐私门禁管理器
func NewManager(
	st *store.Store,
	sc *scanner.Engine,
	isArchiveBusy func() bool,
	cacheRoot string,
	appVersion string,
	logger *slog.Logger,
) *Manager {
	if logger == nil {
		logger = slog.Default()
	}
	backupDir := ""
	if strings.TrimSpace(cacheRoot) != "" {
		backupDir = filepath.Join(cacheRoot, "backups")
		_ = os.MkdirAll(backupDir, 0o775)
	}
	now := time.Now()
	return &Manager{
		store:                   st,
		scanner:                 sc,
		isArchiveBusy:           isArchiveBusy,
		backupDir:               backupDir,
		appVersion:              appVersion,
		logger:                  logger,
		autoScanIntervalMin:     30,
		lastAutoScanCheckBase:   now,
		autoBackupEnabled:       true,
		autoBackupIntervalHours: 24,
		autoBackupKeepCount:     10,
		attempts:                make(map[string]*pinAttemptRecord),
	}
}

// LoadFromStore 从数据库 app_settings 加载已保存的持久化设置，并扫描现有本地最新快照时间
func (m *Manager) LoadFromStore(ctx context.Context) error {
	m.refreshLatestSnapshotStat()
	if m.store == nil {
		return nil
	}
	kv, err := m.store.GetAppSettingsMap(ctx)
	if err != nil {
		return err
	}

	m.mu.Lock()
	defer m.mu.Unlock()

	if v, ok := kv[settingAutoScanIntervalMin]; ok {
		if n, err := strconv.Atoi(v); err == nil && n >= 0 && n <= 1440 {
			m.autoScanIntervalMin = n
		}
	}
	if v, ok := kv[settingAutoBackupEnabled]; ok {
		m.autoBackupEnabled = v == "true" || v == "1"
	}
	if v, ok := kv[settingAutoBackupIntervalHours]; ok {
		if n, err := strconv.Atoi(v); err == nil && n >= 1 && n <= 720 {
			m.autoBackupIntervalHours = n
		}
	}
	if v, ok := kv[settingAutoBackupKeepCount]; ok {
		if n, err := strconv.Atoi(v); err == nil && n >= 1 && n <= 100 {
			m.autoBackupKeepCount = n
		}
	}
	m.pinHash = strings.TrimSpace(kv[settingVisitorPinHash])
	m.pinSalt = strings.TrimSpace(kv[settingVisitorPinSalt])
	return nil
}

// Start 启动后台轻量守护协程（每 30 秒检查一次定时增量扫描与自动快照备份周期）
func (m *Manager) Start(ctx context.Context) {
	go func() {
		ticker := time.NewTicker(30 * time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				m.tick(ctx)
			}
		}
	}()
}

func (m *Manager) tick(ctx context.Context) {
	now := time.Now()

	m.mu.RLock()
	scanInterval := m.autoScanIntervalMin
	scanBase := m.lastAutoScanCheckBase
	backupEnabled := m.autoBackupEnabled
	backupHours := m.autoBackupIntervalHours
	lastBackup := m.lastAutoBackupAt
	m.mu.RUnlock()

	// 1. 检查定时静默增量扫描
	if scanInterval > 0 && m.scanner != nil && now.Sub(scanBase) >= time.Duration(scanInterval)*time.Minute {
		busy := m.scanner.Status().Running || (m.isArchiveBusy != nil && m.isArchiveBusy())
		if !busy {
			if _, started := m.scanner.TriggerAsync(scanner.ScanModeIncremental); started {
				t := time.Now()
				m.mu.Lock()
				m.lastAutoScanCheckBase = t
				m.lastAutoScanAt = &t
				m.autoScanRunCount++
				m.mu.Unlock()
				m.logger.Info("已触发定时静默增量扫描", "interval_min", scanInterval)
			}
		}
	}

	// 2. 检查定时心血元数据自动快照备份
	if backupEnabled && m.store != nil && m.backupDir != "" {
		needBackup := false
		if lastBackup == nil {
			needBackup = true
		} else if now.Sub(*lastBackup) >= time.Duration(backupHours)*time.Hour {
			needBackup = true
		}
		if needBackup {
			snapCtx, cancel := context.WithTimeout(ctx, 30*time.Second)
			entry, err := m.CreateSnapshot(snapCtx, "auto")
			cancel()
			if err != nil {
				m.logger.Warn("自动创建心血元数据快照失败", "error", err)
			} else {
				m.logger.Info("自动创建心血元数据快照完成", "file", entry.FileName, "bytes", entry.SizeBytes)
			}
		}
	}
}

// GetStatus 返回系统自动化设置与 PIN 门禁状态快照
func (m *Manager) GetStatus() SystemSettingsStatus {
	m.mu.RLock()
	defer m.mu.RUnlock()

	var nextScan *time.Time
	if m.autoScanIntervalMin > 0 {
		t := m.lastAutoScanCheckBase.Add(time.Duration(m.autoScanIntervalMin) * time.Minute)
		nextScan = &t
	}

	return SystemSettingsStatus{
		AutoScanIntervalMin:     m.autoScanIntervalMin,
		LastAutoScanAt:          m.lastAutoScanAt,
		NextAutoScanAt:          nextScan,
		AutoScanRunCount:        m.autoScanRunCount,
		AutoBackupEnabled:       m.autoBackupEnabled,
		AutoBackupIntervalHours: m.autoBackupIntervalHours,
		AutoBackupKeepCount:     m.autoBackupKeepCount,
		LastAutoBackupAt:        m.lastAutoBackupAt,
		LastAutoBackupFile:      m.lastAutoBackupFile,
		BackupDir:               m.backupDir,
		PinEnabled:              m.pinHash != "" && m.pinSalt != "",
	}
}

// UpdateSettings 动态修改并持久化定时巡检与自动备份配置
func (m *Manager) UpdateSettings(ctx context.Context, in UpdateSettingsInput) (SystemSettingsStatus, error) {
	m.mu.Lock()
	nextScanMin := m.autoScanIntervalMin
	if in.AutoScanIntervalMin != nil {
		if *in.AutoScanIntervalMin < 0 || *in.AutoScanIntervalMin > 1440 {
			m.mu.Unlock()
			return SystemSettingsStatus{}, fmt.Errorf("定时扫描周期需在 0 ~ 1440 分钟之间")
		}
		nextScanMin = *in.AutoScanIntervalMin
	}

	nextBackupEnabled := m.autoBackupEnabled
	if in.AutoBackupEnabled != nil {
		nextBackupEnabled = *in.AutoBackupEnabled
	}

	nextBackupHours := m.autoBackupIntervalHours
	if in.AutoBackupIntervalHours != nil {
		if *in.AutoBackupIntervalHours < 1 || *in.AutoBackupIntervalHours > 720 {
			m.mu.Unlock()
			return SystemSettingsStatus{}, fmt.Errorf("自动备份间隔需在 1 ~ 720 小时之间")
		}
		nextBackupHours = *in.AutoBackupIntervalHours
	}

	nextKeepCount := m.autoBackupKeepCount
	if in.AutoBackupKeepCount != nil {
		if *in.AutoBackupKeepCount < 1 || *in.AutoBackupKeepCount > 100 {
			m.mu.Unlock()
			return SystemSettingsStatus{}, fmt.Errorf("快照保留份数需在 1 ~ 100 之间")
		}
		nextKeepCount = *in.AutoBackupKeepCount
	}
	m.mu.Unlock()

	if m.store != nil {
		err := m.store.UpsertAppSettingsMap(ctx, map[string]string{
			settingAutoScanIntervalMin:     strconv.Itoa(nextScanMin),
			settingAutoBackupEnabled:       strconv.FormatBool(nextBackupEnabled),
			settingAutoBackupIntervalHours: strconv.Itoa(nextBackupHours),
			settingAutoBackupKeepCount:     strconv.Itoa(nextKeepCount),
		})
		if err != nil {
			return SystemSettingsStatus{}, fmt.Errorf("保存系统设置失败: %w", err)
		}
	}

	m.mu.Lock()
	if m.autoScanIntervalMin != nextScanMin {
		m.lastAutoScanCheckBase = time.Now()
	}
	m.autoScanIntervalMin = nextScanMin
	m.autoBackupEnabled = nextBackupEnabled
	m.autoBackupIntervalHours = nextBackupHours
	m.autoBackupKeepCount = nextKeepCount
	m.mu.Unlock()

	if nextKeepCount > 0 {
		m.pruneOldAutoSnapshots(nextKeepCount)
	}
	return m.GetStatus(), nil
}

// ==================== 4 位访客 PIN 门禁管理 ====================

// ValidatePinFormat 校验是否为合法的 4 位纯数字 PIN
func ValidatePinFormat(pin string) error {
	if !fourDigitPinRe.MatchString(pin) {
		return fmt.Errorf("访客 PIN 码必须为 4 位纯数字（0000-9999）")
	}
	return nil
}

// IsPinEnabled 返回当前是否已启用 4 位访客 PIN 门禁
func (m *Manager) IsPinEnabled() bool {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.pinHash != "" && m.pinSalt != ""
}

// SetVisitorPin 开启/修改 4 位访客 PIN（传空字符串表示关闭 PIN 门禁）
func (m *Manager) SetVisitorPin(ctx context.Context, newPin string) (string, error) {
	trimmed := strings.TrimSpace(newPin)
	var nextHash, nextSalt, sessionToken string

	if trimmed != "" {
		if err := ValidatePinFormat(trimmed); err != nil {
			return "", err
		}
		saltBytes := make([]byte, 16)
		if _, err := rand.Read(saltBytes); err != nil {
			return "", fmt.Errorf("生成安全盐失败: %w", err)
		}
		nextSalt = hex.EncodeToString(saltBytes)
		nextHash = computePinHash(nextSalt, trimmed)
		sessionToken = computePinSessionToken(nextSalt, nextHash)
	}

	if m.store != nil {
		if err := m.store.UpsertAppSettingsMap(ctx, map[string]string{
			settingVisitorPinHash: nextHash,
			settingVisitorPinSalt: nextSalt,
		}); err != nil {
			return "", fmt.Errorf("保存访客 PIN 设置失败: %w", err)
		}
	}

	m.mu.Lock()
	m.pinHash = nextHash
	m.pinSalt = nextSalt
	m.mu.Unlock()

	m.attemptMu.Lock()
	m.attempts = make(map[string]*pinAttemptRecord)
	m.attemptMu.Unlock()

	return sessionToken, nil
}

// VerifyVisitorPin 校验客户端提交的 4 位 PIN（内置连续 5 次输错锁定 60 秒防枚举保护）
func (m *Manager) VerifyVisitorPin(clientKey, pin string) (sessionToken string, ok bool, retryAfterSec int) {
	m.mu.RLock()
	hash := m.pinHash
	salt := m.pinSalt
	m.mu.RUnlock()

	if hash == "" || salt == "" {
		return "", true, 0
	}

	now := time.Now()
	m.attemptMu.Lock()
	rec, exists := m.attempts[clientKey]
	if !exists {
		rec = &pinAttemptRecord{}
		m.attempts[clientKey] = rec
	}
	if now.Before(rec.lockedUntil) {
		wait := int(rec.lockedUntil.Sub(now).Seconds()) + 1
		m.attemptMu.Unlock()
		return "", false, wait
	}
	m.attemptMu.Unlock()

	candidate := computePinHash(salt, strings.TrimSpace(pin))
	matched := subtle.ConstantTimeCompare([]byte(candidate), []byte(hash)) == 1

	m.attemptMu.Lock()
	defer m.attemptMu.Unlock()
	if matched {
		delete(m.attempts, clientKey)
		return computePinSessionToken(salt, hash), true, 0
	}

	rec.failures++
	if rec.failures >= 5 {
		rec.lockedUntil = now.Add(60 * time.Second)
		rec.failures = 0
		return "", false, 60
	}
	return "", false, 0
}

// VerifySessionToken 校验请求携带的会话 Cookie 令牌是否有效
func (m *Manager) VerifySessionToken(token string) bool {
	m.mu.RLock()
	hash := m.pinHash
	salt := m.pinSalt
	m.mu.RUnlock()

	if hash == "" || salt == "" {
		return true
	}
	if strings.TrimSpace(token) == "" {
		return false
	}
	expected := computePinSessionToken(salt, hash)
	return subtle.ConstantTimeCompare([]byte(strings.TrimSpace(token)), []byte(expected)) == 1
}

func computePinHash(salt, pin string) string {
	sum := sha256.Sum256([]byte(salt + ":coshub-pin:" + pin))
	return hex.EncodeToString(sum[:])
}

func computePinSessionToken(salt, pinHash string) string {
	mac := hmac.New(sha256.New, []byte(salt))
	_, _ = mac.Write([]byte("coshub-pin-session-v1:" + pinHash))
	return hex.EncodeToString(mac.Sum(nil))
}

// ==================== 本地 CACHE_ROOT/backups/ 快照文件管理 ====================

// CreateSnapshot 立即导出全库心血元数据并在 CACHE_ROOT/backups/ 生成原子 JSON 快照文件
func (m *Manager) CreateSnapshot(ctx context.Context, tag string) (BackupFileEntry, error) {
	if m.store == nil {
		return BackupFileEntry{}, fmt.Errorf("数据库未连接")
	}
	if m.backupDir == "" {
		return BackupFileEntry{}, fmt.Errorf("未配置缓存备份目录")
	}
	if err := os.MkdirAll(m.backupDir, 0o775); err != nil {
		return BackupFileEntry{}, fmt.Errorf("创建备份目录失败: %w", err)
	}

	payload, err := m.store.ExportMetadataBackup(ctx, m.appVersion)
	if err != nil {
		return BackupFileEntry{}, err
	}

	rawJSON, err := json.MarshalIndent(payload, "", "  ")
	if err != nil {
		return BackupFileEntry{}, err
	}

	cleanTag := sanitizeTag(tag)
	now := time.Now()
	fileName := fmt.Sprintf("coshub-backup-%s-%s.json", cleanTag, now.Format("20060102-150405"))
	dstAbs := filepath.Join(m.backupDir, fileName)
	tmpAbs := dstAbs + ".tmp"

	if err := os.WriteFile(tmpAbs, rawJSON, 0o664); err != nil {
		return BackupFileEntry{}, fmt.Errorf("写入临时快照失败: %w", err)
	}
	if err := os.Rename(tmpAbs, dstAbs); err != nil {
		_ = os.Remove(tmpAbs)
		return BackupFileEntry{}, fmt.Errorf("原子落盘快照失败: %w", err)
	}

	m.mu.Lock()
	m.lastAutoBackupAt = &now
	m.lastAutoBackupFile = fileName
	keepCount := m.autoBackupKeepCount
	m.mu.Unlock()

	if keepCount > 0 {
		m.pruneOldAutoSnapshots(keepCount)
	}

	summaryCopy := payload.Summary
	return BackupFileEntry{
		FileName:  fileName,
		SizeBytes: int64(len(rawJSON)),
		CreatedAt: now,
		IsAuto:    cleanTag == "auto",
		Summary:   &summaryCopy,
	}, nil
}

// ListSnapshots 按时间倒序列出 CACHE_ROOT/backups/ 中的全部 JSON 备份快照
func (m *Manager) ListSnapshots() ([]BackupFileEntry, error) {
	if m.backupDir == "" {
		return []BackupFileEntry{}, nil
	}
	entries, err := os.ReadDir(m.backupDir)
	if err != nil {
		if os.IsNotExist(err) {
			return []BackupFileEntry{}, nil
		}
		return nil, err
	}

	out := make([]BackupFileEntry, 0, len(entries))
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".json") {
			continue
		}
		info, err := e.Info()
		if err != nil {
			continue
		}
		item := BackupFileEntry{
			FileName:  e.Name(),
			SizeBytes: info.Size(),
			CreatedAt: info.ModTime(),
			IsAuto:    strings.Contains(e.Name(), "-auto-"),
		}
		if summary := sniffBackupSummary(filepath.Join(m.backupDir, e.Name()), info.Size()); summary != nil {
			item.Summary = summary
		}
		out = append(out, item)
	}

	sort.Slice(out, func(i, j int) bool {
		return out[i].CreatedAt.After(out[j].CreatedAt)
	})
	return out, nil
}

// ReadSnapshotBytes 安全校验文件名并读取指定本地快照的原始字节
func (m *Manager) ReadSnapshotBytes(fileName string) ([]byte, error) {
	absPath, err := m.resolveSafeSnapshotPath(fileName)
	if err != nil {
		return nil, err
	}
	return os.ReadFile(absPath)
}

// RestoreFromSnapshot 读取指定本地快照文件并幂等恢复全套心血元数据
func (m *Manager) RestoreFromSnapshot(ctx context.Context, fileName string) (*store.BackupRestoreResult, error) {
	if m.store == nil {
		return nil, fmt.Errorf("数据库未连接")
	}
	raw, err := m.ReadSnapshotBytes(fileName)
	if err != nil {
		return nil, err
	}
	var payload store.MetadataBackupPayload
	if err := json.Unmarshal(raw, &payload); err != nil {
		return nil, fmt.Errorf("解析快照 JSON 失败: %w", err)
	}
	return m.store.ImportMetadataBackup(ctx, &payload)
}

// DeleteSnapshot 物理移除指定的本地快照文件
func (m *Manager) DeleteSnapshot(fileName string) error {
	absPath, err := m.resolveSafeSnapshotPath(fileName)
	if err != nil {
		return err
	}
	if err := os.Remove(absPath); err != nil {
		return err
	}
	m.refreshLatestSnapshotStat()
	return nil
}

func (m *Manager) resolveSafeSnapshotPath(fileName string) (string, error) {
	if m.backupDir == "" {
		return "", fmt.Errorf("未配置备份目录")
	}
	trimmed := strings.TrimSpace(fileName)
	if trimmed == "" || filepath.Base(trimmed) != trimmed || !strings.HasSuffix(trimmed, ".json") || strings.Contains(trimmed, "..") {
		return "", fmt.Errorf("非法的快照文件名")
	}
	return filepath.Join(m.backupDir, trimmed), nil
}

func (m *Manager) pruneOldAutoSnapshots(keepCount int) {
	list, err := m.ListSnapshots()
	if err != nil || len(list) <= keepCount {
		return
	}
	// 优先仅淘汰带 -auto- 标记的自动快照；若总快照过多，保留最新 keepCount 份自动快照，绝不误删手动快照
	autoFound := 0
	for _, item := range list {
		if !item.IsAuto {
			continue
		}
		autoFound++
		if autoFound > keepCount {
			if abs, err := m.resolveSafeSnapshotPath(item.FileName); err == nil {
				_ = os.Remove(abs)
			}
		}
	}
}

func (m *Manager) refreshLatestSnapshotStat() {
	list, err := m.ListSnapshots()
	if err != nil || len(list) == 0 {
		return
	}
	t := list[0].CreatedAt
	m.mu.Lock()
	m.lastAutoBackupAt = &t
	m.lastAutoBackupFile = list[0].FileName
	m.mu.Unlock()
}

func sanitizeTag(tag string) string {
	switch strings.TrimSpace(tag) {
	case "auto", "manual", "pre-import":
		return strings.TrimSpace(tag)
	default:
		return "manual"
	}
}

func sniffBackupSummary(absPath string, sizeBytes int64) *store.BackupSummaryCounts {
	if sizeBytes <= 0 || sizeBytes > 50*1024*1024 {
		return nil
	}
	raw, err := os.ReadFile(absPath)
	if err != nil {
		return nil
	}
	var head struct {
		Summary store.BackupSummaryCounts `json:"summary"`
	}
	if err := json.Unmarshal(raw, &head); err != nil {
		return nil
	}
	return &head.Summary
}

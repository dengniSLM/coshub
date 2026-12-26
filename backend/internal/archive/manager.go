package archive

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"sync"
	"time"

	"github.com/dengniSLM/coshub/backend/internal/scanner"
	"github.com/dengniSLM/coshub/backend/internal/store"
)

const (
	// MaxAllowedExtractConcurrency 硬限制后台同时进行的最大解压任务数绝不超过 3
	MaxAllowedExtractConcurrency = 3
	// DefaultMinFreeDiskPercent 默认最低磁盘剩余可用空间保护比例（10%）
	DefaultMinFreeDiskPercent = 10.0
)

// ErrLowDiskSpace 表示存储卷当前剩余可用空间低于安全保护阈值（10%），拒绝启动新解压任务
var ErrLowDiskSpace = errors.New("NAS 存储卷剩余空间不足安全阈值")

// EnqueueRequest 描述一次单包或批量归档解压入队请求
type EnqueueRequest struct {
	IDs              []int64
	CoserID          *int64
	All              bool
	NeedPasswordOnly bool
	Password         string
	SavePassword     bool
	DeleteSource     *bool // nil 时默认为 true（解压校验成功后直接清理两层压缩包）
}

// ActiveJobSnapshot 描述当前正在执行的单个解压任务实时状态
type ActiveJobSnapshot struct {
	ArchiveID      int64     `json:"archiveId"`
	WorkerID       int       `json:"workerId"`
	CoserName      string    `json:"coserName,omitempty"`
	BatchLabel     string    `json:"batchLabel"`
	FileName       string    `json:"fileName"`
	RelPath        string    `json:"relPath"`
	TotalSizeBytes int64     `json:"totalSizeBytes"`
	CurrentLayer   int       `json:"currentLayer"`
	LayerDetail    string    `json:"layerDetail"`
	StartedAt      time.Time `json:"startedAt"`
}

// QueueStatus 汇总后台并发解压池实时状态、磁盘剩余空间指标与本次会话累积计数
type QueueStatus struct {
	Running           bool                `json:"running"`
	MaxConcurrency    int                 `json:"maxConcurrency"`
	ActiveCount       int                 `json:"activeCount"`
	ActiveJobs        []ActiveJobSnapshot `json:"activeJobs"`
	CurrentJob        *ActiveJobSnapshot  `json:"currentJob,omitempty"`
	QueuedCount       int                 `json:"queuedCount"`
	QueuedArchiveIDs  []int64             `json:"queuedArchiveIds"`
	CompletedCount    int                 `json:"completedCount"`
	NeedPasswordCount int                 `json:"needPasswordCount"`
	FailedCount       int                 `json:"failedCount"`
	StoppedByLowDisk  bool                `json:"stoppedByLowDisk"`
	StopReason        string              `json:"stopReason,omitempty"`
	DiskTotalBytes    uint64              `json:"diskTotalBytes"`
	DiskAvailBytes    uint64              `json:"diskAvailBytes"`
	DiskFreePercent   float64             `json:"diskFreePercent"`
	MinFreePercent    float64             `json:"minFreePercent"`
}

type queuedTask struct {
	archiveID        int64
	overridePassword string
	savePassword     bool
	deleteSource     bool
}

// ManagerOption 配置归档解压队列管理器的可选参数
type ManagerOption func(*Manager)

// WithMaxWorkers 设置后台同时进行的解压 Worker 数量（自动钳制在 1 ~ 3 之间）
func WithMaxWorkers(n int) ManagerOption {
	return func(m *Manager) {
		if n < 1 {
			n = 1
		}
		if n > MaxAllowedExtractConcurrency {
			n = MaxAllowedExtractConcurrency
		}
		m.maxConcurrency = n
	}
}

// WithMinFreeDiskPercent 设置触发低磁盘空间安全停机的最低剩余空间百分比（如 10.0 表示 10%）
func WithMinFreeDiskPercent(pct float64) ManagerOption {
	return func(m *Manager) {
		if pct > 0 && pct < 100 {
			m.minFreeDiskPct = pct
		}
	}
}

// WithDiskSpaceProbe 注入自定义磁盘空间探测函数（主要用于单元测试模拟低磁盘空间）
func WithDiskSpaceProbe(probe DiskSpaceProbe) ManagerOption {
	return func(m *Manager) {
		if probe != nil {
			m.diskProbe = probe
		}
	}
}

// WithTaskMidwayHook 注入单个任务启动第 1 层解压后的钩子函数（主要用于单元测试并发栅栏验证）
func WithTaskMidwayHook(hook func(archiveID int64, activeCount int)) ManagerOption {
	return func(m *Manager) {
		m.onMidwayHook = hook
	}
}

// Manager 负责有界并发（最大 3 路）调度归档双层解压、监测 NAS 磁盘剩余 10% 空间安全熔断、清理源包并触发定向增量入库
type Manager struct {
	mediaRoot      string
	store          *store.Store
	scanner        *scanner.Engine
	extractor      *Extractor
	logger         *slog.Logger
	maxConcurrency int
	minFreeDiskPct float64
	diskProbe      DiskSpaceProbe
	onMidwayHook   func(archiveID int64, activeCount int)

	mu                sync.Mutex
	queue             []queuedTask
	queuedSet         map[int64]struct{}
	activeMap         map[int64]*ActiveJobSnapshot
	activeOrder       []int64
	completedCount    int
	needPasswordCount int
	failedCount       int
	stoppedByLowDisk  bool
	stopReason        string

	wakeCh chan struct{}
}

// NewManager 创建归档解压队列管理器（默认最大 3 路并发、磁盘低于 10% 自动在完成在途任务后停止）
func NewManager(mediaRoot string, st *store.Store, sc *scanner.Engine, logger *slog.Logger, opts ...ManagerOption) *Manager {
	ext := NewExtractor(mediaRoot, logger)
	m := &Manager{
		mediaRoot:      mediaRoot,
		store:          st,
		scanner:        sc,
		extractor:      ext,
		logger:         logger,
		maxConcurrency: MaxAllowedExtractConcurrency,
		minFreeDiskPct: DefaultMinFreeDiskPercent,
		diskProbe:      StatfsDiskSpace,
		queuedSet:      make(map[int64]struct{}),
		activeMap:      make(map[int64]*ActiveJobSnapshot),
	}
	for _, opt := range opts {
		if opt != nil {
			opt(m)
		}
	}
	m.wakeCh = make(chan struct{}, m.maxConcurrency)
	return m
}

// Start 启动最多 maxConcurrency（上限 3）个后台并发解压 Worker，并在启动时清扫残留临时沙箱
func (m *Manager) Start(ctx context.Context) {
	m.extractor.CleanStaleStaging()
	for wid := 1; wid <= m.maxConcurrency; wid++ {
		workerID := wid
		go m.workerLoop(ctx, workerID)
	}
}

// Enqueue 将匹配条件的未解压归档包批量推入后台队列（入队前预检磁盘空间 >= 10%，自动跳过已在队列或正在解压中的包）
func (m *Manager) Enqueue(ctx context.Context, req EnqueueRequest) (int, QueueStatus, error) {
	// 入队前预检 NAS 剩余空间是否低于 10% 保护红线
	if stats, probeErr := m.diskProbe(m.mediaRoot); probeErr == nil && stats.TotalBytes > 0 && stats.FreePercent < m.minFreeDiskPct {
		reason := fmt.Sprintf("NAS 存储卷剩余可用空间仅 %.1f%%（低于 %.0f%% 安全阈值），已阻止启动新的解压任务", stats.FreePercent, m.minFreeDiskPct)
		m.mu.Lock()
		m.stoppedByLowDisk = true
		m.stopReason = reason
		m.mu.Unlock()
		return 0, m.Status(), fmt.Errorf("%w: %s", ErrLowDiskSpace, reason)
	}

	deleteSource := true
	if req.DeleteSource != nil {
		deleteSource = *req.DeleteSource
	}

	trimmedPwd := strings.TrimSpace(req.Password)
	if trimmedPwd != "" && req.SavePassword {
		if _, err := m.store.UpsertArchivePassword(ctx, trimmedPwd, "手动输入保存"); err != nil && m.logger != nil {
			m.logger.Warn("保存新输入密码至密码本失败", "error", err)
		}
	}

	var targets []store.ArchivePackage
	var err error
	switch {
	case req.NeedPasswordOnly:
		allList, lErr := m.store.ListArchives(ctx, req.CoserID)
		err = lErr
		for _, p := range allList {
			if p.Status == "NEED_PASSWORD" {
				targets = append(targets, p)
			}
		}
	case req.All:
		targets, err = m.store.ListArchives(ctx, nil)
	case req.CoserID != nil && *req.CoserID > 0:
		targets, err = m.store.ListArchives(ctx, req.CoserID)
	case len(req.IDs) > 0:
		targets, err = m.store.ListArchivesByIDs(ctx, req.IDs)
	default:
		return 0, m.Status(), nil
	}
	if err != nil {
		return 0, m.Status(), err
	}

	added := 0
	var queuedIDs []int64

	m.mu.Lock()
	// 磁盘空间已恢复充足，重置上次低空间停机告警标记
	m.stoppedByLowDisk = false
	m.stopReason = ""

	for _, pkg := range targets {
		if _, isActive := m.activeMap[pkg.ID]; isActive {
			continue
		}
		if _, exists := m.queuedSet[pkg.ID]; exists {
			continue
		}
		m.queue = append(m.queue, queuedTask{
			archiveID:        pkg.ID,
			overridePassword: trimmedPwd,
			savePassword:     req.SavePassword,
			deleteSource:     deleteSource,
		})
		m.queuedSet[pkg.ID] = struct{}{}
		queuedIDs = append(queuedIDs, pkg.ID)
		added++
	}
	m.mu.Unlock()

	for _, id := range queuedIDs {
		_ = m.store.UpdateArchiveStatus(ctx, id, "QUEUED", "", nil)
	}

	if added > 0 {
		m.broadcastWake()
	}
	return added, m.Status(), nil
}

// InspectArchive 免解压快速读取指定归档包的内部目录清单（自动代入已启用的密码本尝试解开加密头）
func (m *Manager) InspectArchive(ctx context.Context, archiveID int64, overridePwd string) (InspectResult, error) {
	pkgs, err := m.store.ListArchivesByIDs(ctx, []int64{archiveID})
	if err != nil {
		return InspectResult{}, err
	}
	if len(pkgs) == 0 {
		return InspectResult{}, store.ErrNotFound
	}

	var book []string
	if pwList, pwErr := m.store.ListArchivePasswords(ctx, true); pwErr == nil {
		book = make([]string, 0, len(pwList))
		for _, item := range pwList {
			book = append(book, item.Password)
		}
	}
	return m.extractor.Inspect(ctx, pkgs[0], book, overridePwd)
}

// CancelQueued 清空队列中尚未开始执行的排队任务，将其状态恢复为 PENDING（正在解压一半的在途任务继续安全收尾）
func (m *Manager) CancelQueued(ctx context.Context) (int, QueueStatus) {
	m.mu.Lock()
	canceledTasks := m.queue
	m.queue = nil
	m.queuedSet = make(map[int64]struct{})
	m.mu.Unlock()

	for _, t := range canceledTasks {
		_ = m.store.UpdateArchiveStatus(ctx, t.archiveID, "PENDING", "", nil)
	}
	return len(canceledTasks), m.Status()
}

// Status 返回当前并发解压池与磁盘剩余空间指标的线程安全快照
func (m *Manager) Status() QueueStatus {
	diskStats, _ := m.diskProbe(m.mediaRoot)

	m.mu.Lock()
	defer m.mu.Unlock()

	ids := make([]int64, 0, len(m.queue))
	for _, t := range m.queue {
		ids = append(ids, t.archiveID)
	}

	activeList := make([]ActiveJobSnapshot, 0, len(m.activeOrder))
	for _, aid := range m.activeOrder {
		if snap, ok := m.activeMap[aid]; ok {
			activeList = append(activeList, *snap)
		}
	}

	var firstJob *ActiveJobSnapshot
	if len(activeList) > 0 {
		cp := activeList[0]
		firstJob = &cp
	}

	return QueueStatus{
		Running:           len(activeList) > 0 || len(m.queue) > 0,
		MaxConcurrency:    m.maxConcurrency,
		ActiveCount:       len(activeList),
		ActiveJobs:        activeList,
		CurrentJob:        firstJob,
		QueuedCount:       len(m.queue),
		QueuedArchiveIDs:  ids,
		CompletedCount:    m.completedCount,
		NeedPasswordCount: m.needPasswordCount,
		FailedCount:       m.failedCount,
		StoppedByLowDisk:  m.stoppedByLowDisk,
		StopReason:        m.stopReason,
		DiskTotalBytes:    diskStats.TotalBytes,
		DiskAvailBytes:    diskStats.AvailBytes,
		DiskFreePercent:   diskStats.FreePercent,
		MinFreePercent:    m.minFreeDiskPct,
	}
}

func (m *Manager) broadcastWake() {
	for i := 0; i < m.maxConcurrency; i++ {
		select {
		case m.wakeCh <- struct{}{}:
		default:
			return
		}
	}
}

func (m *Manager) workerLoop(ctx context.Context, workerID int) {
	for {
		select {
		case <-ctx.Done():
			return
		default:
		}

		task, ok := m.claimNextTaskWithDiskCheck(ctx)
		if !ok {
			select {
			case <-ctx.Done():
				return
			case <-m.wakeCh:
				continue
			}
		}

		m.processTask(ctx, workerID, task)
	}
}

// claimNextTaskWithDiskCheck 在每个 Worker 准备启动新解压任务前检测 NAS 剩余空间：
// 若剩余空间 < 10%，立即清空后续未开始的排队队列并置停机标记，同时绝不打断其他 Worker 正在进行的在途解压任务。
func (m *Manager) claimNextTaskWithDiskCheck(ctx context.Context) (queuedTask, bool) {
	m.mu.Lock()
	hasQueued := len(m.queue) > 0
	m.mu.Unlock()
	if !hasQueued {
		return queuedTask{}, false
	}

	var lowDisk bool
	var freePct float64
	if stats, err := m.diskProbe(m.mediaRoot); err == nil && stats.TotalBytes > 0 && stats.FreePercent < m.minFreeDiskPct {
		lowDisk = true
		freePct = stats.FreePercent
	}

	m.mu.Lock()
	if len(m.queue) == 0 {
		m.mu.Unlock()
		return queuedTask{}, false
	}

	if lowDisk {
		drained := m.queue
		m.queue = nil
		m.queuedSet = make(map[int64]struct{})
		m.stoppedByLowDisk = true
		inFlight := len(m.activeMap)
		if inFlight > 0 {
			m.stopReason = fmt.Sprintf(
				"NAS 存储卷剩余空间仅 %.1f%%（不足 %.0f%%），已暂停后续 %d 个排队任务，等待正在进行的 %d 个解压任务完成后自动停止",
				freePct, m.minFreeDiskPct, len(drained), inFlight,
			)
		} else {
			m.stopReason = fmt.Sprintf(
				"NAS 存储卷剩余空间仅 %.1f%%（不足 %.0f%%），后台批量解压已自动停止",
				freePct, m.minFreeDiskPct,
			)
		}
		m.mu.Unlock()

		for _, t := range drained {
			_ = m.store.UpdateArchiveStatus(ctx, t.archiveID, "PENDING", "", nil)
		}
		if m.logger != nil {
			m.logger.Warn("触发 NAS 低磁盘空间保护熔断，已停止后续排队任务并等待在途任务安全收尾",
				"free_percent", freePct,
				"min_free_percent", m.minFreeDiskPct,
				"drained_queued", len(drained),
				"in_flight_active", inFlight,
			)
		}
		return queuedTask{}, false
	}

	next := m.queue[0]
	m.queue = m.queue[1:]
	delete(m.queuedSet, next.archiveID)
	// 先占位登记到 activeMap，保证 ActiveCount 在锁内精确反映并发数
	m.activeMap[next.archiveID] = &ActiveJobSnapshot{
		ArchiveID:    next.archiveID,
		CurrentLayer: 1,
		StartedAt:    time.Now(),
	}
	m.activeOrder = append(m.activeOrder, next.archiveID)
	moreWaiting := len(m.queue) > 0 && len(m.activeMap) < m.maxConcurrency
	m.mu.Unlock()

	if moreWaiting {
		m.broadcastWake()
	}
	return next, true
}

func (m *Manager) removeActiveJob(archiveID int64) {
	var stats DiskSpaceStats
	var hasStats bool
	if st, err := m.diskProbe(m.mediaRoot); err == nil && st.TotalBytes > 0 {
		stats = st
		hasStats = true
	}

	m.mu.Lock()
	defer m.mu.Unlock()

	delete(m.activeMap, archiveID)
	filtered := m.activeOrder[:0]
	for _, id := range m.activeOrder {
		if id != archiveID {
			filtered = append(filtered, id)
		}
	}
	m.activeOrder = filtered

	// 若此前已触发低磁盘空间熔断，且最后一个在途任务刚刚安全收尾完毕，更新最终停机提示文案
	if m.stoppedByLowDisk && len(m.activeMap) == 0 {
		if hasStats {
			m.stopReason = fmt.Sprintf(
				"NAS 存储卷剩余空间不足 %.0f%%（当前 %.1f%%），已在正在进行的解压任务全部完成后自动停止",
				m.minFreeDiskPct, stats.FreePercent,
			)
		} else {
			m.stopReason = fmt.Sprintf(
				"NAS 存储卷剩余空间不足 %.0f%%，已在正在进行的解压任务全部完成后自动停止",
				m.minFreeDiskPct,
			)
		}
	}
}

func (m *Manager) processTask(ctx context.Context, workerID int, task queuedTask) {
	defer m.removeActiveJob(task.archiveID)

	pkg, err := m.store.GetArchiveByID(ctx, task.archiveID)
	if err != nil {
		return
	}

	m.mu.Lock()
	m.activeMap[pkg.ID] = &ActiveJobSnapshot{
		ArchiveID:      pkg.ID,
		WorkerID:       workerID,
		CoserName:      pkg.CoserName,
		BatchLabel:     pkg.BatchLabel,
		FileName:       pkg.FileName,
		RelPath:        pkg.RelPath,
		TotalSizeBytes: pkg.TotalSizeBytes,
		CurrentLayer:   1,
		LayerDetail:    pkg.FileName,
		StartedAt:      time.Now(),
	}
	curActive := len(m.activeMap)
	m.mu.Unlock()

	_ = m.store.UpdateArchiveStatus(ctx, pkg.ID, "EXTRACTING", "", nil)

	if m.onMidwayHook != nil {
		m.onMidwayHook(pkg.ID, curActive)
	}

	pwEntries, _ := m.store.ListArchivePasswords(ctx, true)
	pwList := make([]string, 0, len(pwEntries))
	for _, entry := range pwEntries {
		pwList = append(pwList, entry.Password)
	}

	outcome, extractErr := m.extractor.Extract(ctx, pkg, pwList, ExtractOptions{
		OverridePassword: task.overridePassword,
		SavePassword:     task.savePassword,
		DeleteSource:     task.deleteSource,
		OnLayerProgress: func(layer int, detail string) {
			m.mu.Lock()
			if snap, ok := m.activeMap[pkg.ID]; ok {
				snap.CurrentLayer = layer
				snap.LayerDetail = detail
			}
			m.mu.Unlock()
		},
	})

	archIDCopy := pkg.ID
	if extractErr != nil {
		status := "FAILED"
		errMsg := extractErr.Error()
		if errors.Is(extractErr, ErrNeedPassword) {
			status = "NEED_PASSWORD"
			errMsg = "密码本现有密码均未命中，请补充该压缩包密码"
		}
		_ = m.store.UpdateArchiveStatus(ctx, pkg.ID, status, errMsg, nil)
		_, _ = m.store.InsertExtractionLog(ctx, store.CreateExtractionLogInput{
			ArchiveID:       &archIDCopy,
			CoserID:         pkg.CoserID,
			CoserName:       pkg.CoserName,
			BatchLabel:      pkg.BatchLabel,
			RelPath:         pkg.RelPath,
			FileName:        pkg.FileName,
			Status:          status,
			LayersExtracted: outcome.LayersExtracted,
			ErrorMessage:    errMsg,
			DurationMs:      outcome.DurationMs,
		})

		m.mu.Lock()
		if status == "NEED_PASSWORD" {
			m.needPasswordCount++
		} else {
			m.failedCount++
		}
		m.mu.Unlock()

		if m.logger != nil {
			m.logger.Warn("归档包解压未完成", "worker_id", workerID, "id", pkg.ID, "rel_path", pkg.RelPath, "status", status, "error", errMsg)
		}
		return
	}

	for _, hitPwd := range outcome.MatchedPasswords {
		_ = m.store.RecordArchivePasswordHit(ctx, hitPwd)
	}

	if outcome.SourceDeleted {
		_ = m.store.DeleteArchiveRecord(ctx, pkg.ID)
	}

	if m.scanner != nil {
		if pkg.CoserID != nil && *pkg.CoserID > 0 {
			if syncErr := m.scanner.SyncCoserByID(ctx, *pkg.CoserID); syncErr != nil && m.logger != nil {
				m.logger.Warn("解压后单 Coser 定向同步失败，退回后台增量扫描", "coser_id", *pkg.CoserID, "error", syncErr)
				m.scanner.TriggerAsync(scanner.ScanModeIncremental)
			}
		} else {
			_, _ = m.scanner.RunSync(ctx, scanner.ScanModeIncremental)
		}
	}

	extractedAlbumIDs, _ := m.store.FindAlbumIDsByRelPaths(ctx, outcome.ExtractedRelDirs)
	if !outcome.SourceDeleted {
		var firstAlbID *int64
		if len(extractedAlbumIDs) > 0 {
			firstAlbID = &extractedAlbumIDs[0]
		}
		_ = m.store.UpdateArchiveStatus(ctx, pkg.ID, "COMPLETED", "", firstAlbID)
	}

	_, _ = m.store.InsertExtractionLog(ctx, store.CreateExtractionLogInput{
		ArchiveID:         &archIDCopy,
		CoserID:           pkg.CoserID,
		CoserName:         pkg.CoserName,
		BatchLabel:        pkg.BatchLabel,
		RelPath:           pkg.RelPath,
		FileName:          pkg.FileName,
		Status:            "COMPLETED",
		LayersExtracted:   outcome.LayersExtracted,
		MediaExtracted:    outcome.MediaExtracted,
		JunkRemoved:       outcome.JunkRemoved,
		JunkFreedBytes:    outcome.JunkFreedBytes,
		SourceDeleted:     outcome.SourceDeleted,
		SourceFreedBytes:  outcome.SourceFreedBytes,
		ExtractedPaths:    outcome.ExtractedRelDirs,
		ExtractedAlbumIDs: extractedAlbumIDs,
		DurationMs:        outcome.DurationMs,
	})

	m.mu.Lock()
	m.completedCount++
	m.mu.Unlock()

	if m.logger != nil {
		m.logger.Info("归档包双层解压与入库完成",
			"worker_id", workerID,
			"rel_path", pkg.RelPath,
			"layers", outcome.LayersExtracted,
			"media_count", outcome.MediaExtracted,
			"junk_removed", outcome.JunkRemoved,
			"source_deleted", outcome.SourceDeleted,
			"album_ids", extractedAlbumIDs,
			"duration_ms", outcome.DurationMs,
		)
	}
}

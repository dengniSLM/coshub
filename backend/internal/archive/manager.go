package archive

import (
	"context"
	"errors"
	"log/slog"
	"strings"
	"sync"
	"time"

	"github.com/dengniSLM/coshub/backend/internal/scanner"
	"github.com/dengniSLM/coshub/backend/internal/store"
)

// EnqueueRequest 描述一次单包或批量归档解压入队请求
type EnqueueRequest struct {
	IDs          []int64
	CoserID      *int64
	All          bool
	Password     string
	SavePassword bool
	DeleteSource *bool // nil 时默认为 true（解压校验成功后直接清理两层压缩包）
}

// ActiveJobSnapshot 描述当前正在执行的解压任务实时状态
type ActiveJobSnapshot struct {
	ArchiveID      int64     `json:"archiveId"`
	CoserName      string    `json:"coserName,omitempty"`
	BatchLabel     string    `json:"batchLabel"`
	FileName       string    `json:"fileName"`
	RelPath        string    `json:"relPath"`
	TotalSizeBytes int64     `json:"totalSizeBytes"`
	CurrentLayer   int       `json:"currentLayer"`
	LayerDetail    string    `json:"layerDetail"`
	StartedAt      time.Time `json:"startedAt"`
}

// QueueStatus 汇总后台解压队列实时状态与本次会话累积计数
type QueueStatus struct {
	Running           bool               `json:"running"`
	CurrentJob        *ActiveJobSnapshot `json:"currentJob,omitempty"`
	QueuedCount       int                `json:"queuedCount"`
	QueuedArchiveIDs  []int64            `json:"queuedArchiveIds"`
	CompletedCount    int                `json:"completedCount"`
	NeedPasswordCount int                `json:"needPasswordCount"`
	FailedCount       int                `json:"failedCount"`
}

type queuedTask struct {
	archiveID        int64
	overridePassword string
	savePassword     bool
	deleteSource     bool
}

// Manager 负责串行调度归档包双层解压队列、回写密码热度、清理源包并触发定向增量入库
type Manager struct {
	store     *store.Store
	scanner   *scanner.Engine
	extractor *Extractor
	logger    *slog.Logger

	mu                sync.Mutex
	queue             []queuedTask
	queuedSet         map[int64]struct{}
	active            *ActiveJobSnapshot
	completedCount    int
	needPasswordCount int
	failedCount       int

	wakeCh chan struct{}
}

// NewManager 创建归档解压队列管理器
func NewManager(mediaRoot string, st *store.Store, sc *scanner.Engine, logger *slog.Logger) *Manager {
	ext := NewExtractor(mediaRoot, logger)
	return &Manager{
		store:     st,
		scanner:   sc,
		extractor: ext,
		logger:    logger,
		queuedSet: make(map[int64]struct{}),
		wakeCh:    make(chan struct{}, 1),
	}
}

// Start 启动后台串行解压 Worker 并在启动时清扫残留临时沙箱
func (m *Manager) Start(ctx context.Context) {
	m.extractor.CleanStaleStaging()
	go m.workerLoop(ctx)
}

// Enqueue 将匹配条件的未解压归档包推入后台队列（自动跳过已在队列或正在解压中的包）
func (m *Manager) Enqueue(ctx context.Context, req EnqueueRequest) (int, QueueStatus, error) {
	deleteSource := true
	if req.DeleteSource != nil {
		deleteSource = *req.DeleteSource
	}

	// 若用户显式提供了新密码且要求保存到密码本，立即持久化以便整批任务共享
	trimmedPwd := strings.TrimSpace(req.Password)
	if trimmedPwd != "" && req.SavePassword {
		if _, err := m.store.UpsertArchivePassword(ctx, trimmedPwd, "手动输入保存"); err != nil && m.logger != nil {
			m.logger.Warn("保存新输入密码至密码本失败", "error", err)
		}
	}

	var targets []store.ArchivePackage
	var err error
	switch {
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
	for _, pkg := range targets {
		if m.active != nil && m.active.ArchiveID == pkg.ID {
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
		m.signalWake()
	}
	return added, m.Status(), nil
}

// CancelQueued 清空队列中尚未开始执行的排队任务，将其状态恢复为 PENDING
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

// Status 返回当前解压队列的实时线程安全快照
func (m *Manager) Status() QueueStatus {
	m.mu.Lock()
	defer m.mu.Unlock()

	ids := make([]int64, 0, len(m.queue))
	for _, t := range m.queue {
		ids = append(ids, t.archiveID)
	}
	var curCopy *ActiveJobSnapshot
	if m.active != nil {
		cp := *m.active
		curCopy = &cp
	}

	return QueueStatus{
		Running:           curCopy != nil || len(m.queue) > 0,
		CurrentJob:        curCopy,
		QueuedCount:       len(m.queue),
		QueuedArchiveIDs:  ids,
		CompletedCount:    m.completedCount,
		NeedPasswordCount: m.needPasswordCount,
		FailedCount:       m.failedCount,
	}
}

func (m *Manager) signalWake() {
	select {
	case m.wakeCh <- struct{}{}:
	default:
	}
}

func (m *Manager) workerLoop(ctx context.Context) {
	for {
		select {
		case <-ctx.Done():
			return
		default:
		}

		task, ok := m.popNextTask()
		if !ok {
			select {
			case <-ctx.Done():
				return
			case <-m.wakeCh:
				continue
			}
		}

		m.processTask(ctx, task)
	}
}

func (m *Manager) popNextTask() (queuedTask, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if len(m.queue) == 0 {
		m.active = nil
		return queuedTask{}, false
	}
	next := m.queue[0]
	m.queue = m.queue[1:]
	delete(m.queuedSet, next.archiveID)
	return next, true
}

func (m *Manager) processTask(ctx context.Context, task queuedTask) {
	pkg, err := m.store.GetArchiveByID(ctx, task.archiveID)
	if err != nil {
		return
	}

	m.mu.Lock()
	m.active = &ActiveJobSnapshot{
		ArchiveID:      pkg.ID,
		CoserName:      pkg.CoserName,
		BatchLabel:     pkg.BatchLabel,
		FileName:       pkg.FileName,
		RelPath:        pkg.RelPath,
		TotalSizeBytes: pkg.TotalSizeBytes,
		CurrentLayer:   1,
		LayerDetail:    pkg.FileName,
		StartedAt:      time.Now(),
	}
	m.mu.Unlock()

	defer func() {
		m.mu.Lock()
		m.active = nil
		m.mu.Unlock()
	}()

	_ = m.store.UpdateArchiveStatus(ctx, pkg.ID, "EXTRACTING", "", nil)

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
			if m.active != nil && m.active.ArchiveID == pkg.ID {
				m.active.CurrentLayer = layer
				m.active.LayerDetail = detail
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
			m.logger.Warn("归档包解压未完成", "id", pkg.ID, "rel_path", pkg.RelPath, "status", status, "error", errMsg)
		}
		return
	}

	// 记录密码命中热度
	for _, hitPwd := range outcome.MatchedPasswords {
		_ = m.store.RecordArchivePasswordHit(ctx, hitPwd)
	}

	// 若源压缩包已按要求物理清理，先从待解压归档表移除该记录，使紧随其后的定向同步能立刻得到准确的最新 archive_count
	if outcome.SourceDeleted {
		_ = m.store.DeleteArchiveRecord(ctx, pkg.ID)
	}

	// 立即执行定向增量扫描入库并唤醒缩略图生成队列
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

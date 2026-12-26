package ai

import (
	"context"
	"fmt"
	"log/slog"
	"strings"
	"sync"
	"time"

	"github.com/dengniSLM/coshub/backend/internal/store"
)

const settingAIIndexMode = "ai_index_mode"

// IndexMode 定义后台 AI 视觉向量化调度器的运行模式
type IndexMode string

const (
	// IndexModePaused 暂停后台自动向量化（已有内存向量的以文搜图与单图即时相似推荐仍正常可用）
	IndexModePaused IndexMode = "paused"
	// IndexModeRepresentatives [默认推荐] 仅执行 Stage 1 代表帧提取（封面+5帧代表图），极速点亮全库套图 AI 标签与套图搜索
	IndexModeRepresentatives IndexMode = "representatives"
	// IndexModeAll 执行 Stage 1 代表帧提取后自动衔接 Stage 2 全量单图静默巡航
	IndexModeAll IndexMode = "all"
)

// StatusSnapshot 描述离线 AI 视觉引擎、内存索引与后台两阶段队列的完整实时状态
type StatusSnapshot struct {
	WorkerURL        string                `json:"workerUrl"`
	WorkerOnline     bool                  `json:"workerOnline"`
	WorkerReady      bool                  `json:"workerReady"`
	WorkerMessage    string                `json:"workerMessage"`
	ModelName        string                `json:"modelName"`
	TaxonomySize     int                   `json:"taxonomySize"`
	Mode             IndexMode             `json:"mode"`
	ActiveStage      string                `json:"activeStage"` // "idle" | "waiting_busy" | "stage1_representatives" | "stage2_full" | "reclassifying"
	Running          bool                  `json:"running"`
	InMemoryVectors  int                   `json:"inMemoryVectors"`
	InMemoryBytes    int64                 `json:"inMemoryBytes"`
	Progress         store.AIIndexProgress `json:"progress"`
	SpeedPerSec      float64               `json:"speedPerSec"`
	ETASeconds       int64                 `json:"etaSeconds"`
	SessionProcessed int64                 `json:"sessionProcessed"`
	LastError        string                `json:"lastError,omitempty"`
}

// ScoredMediaWithContext 将单图完整上下文与多模态余弦匹配度组合返回给前端
type ScoredMediaWithContext struct {
	store.MediaWithContext
	Score float32 `json:"score"`
}

// ScoredAlbumCard 将套图卡片与套图级多帧聚合语义得分及最匹配高亮帧 ID 组合返回给前端
type ScoredAlbumCard struct {
	store.Album
	Score       float32 `json:"score"`
	BestMediaID int64   `json:"bestMediaId"`
	HitFrames   int     `json:"hitFrames"`
}

// SemanticSearchRequest 定义中文自然语言以文搜图请求参数
type SemanticSearchRequest struct {
	Query      string // 如 "海边 逆光 白裙"
	Target     string // "both" | "media" | "albums"
	CoserID    int64  // > 0 时仅在该 Coser 作品范围内检索
	MediaLimit int
	AlbumLimit int
	MinScore   float32
}

// SemanticSearchResponse 定义自然语言以文搜图响应结构
type SemanticSearchResponse struct {
	Query           string                   `json:"query"`
	IndexedMedia    int                      `json:"indexedMedia"`
	DurationMs      int64                    `json:"durationMs"`
	Albums          []ScoredAlbumCard        `json:"albums"`
	MediaItems      []ScoredMediaWithContext `json:"mediaItems"`
}

// SimilarMediaResponse 定义以单张图为锚点的相似构图神图推荐响应
type SimilarMediaResponse struct {
	AnchorMediaID  int64                    `json:"anchorMediaId"`
	AnchorAlbumID  int64                    `json:"anchorAlbumId"`
	CrossAlbumOnly bool                     `json:"crossAlbumOnly"`
	IndexedMedia   int                      `json:"indexedMedia"`
	DurationMs     int64                    `json:"durationMs"`
	Items          []ScoredMediaWithContext `json:"items"`
}

// Coordinator 统筹管理离线 AI Sidecar 通信、内存 VectorIndex 检索及后台两阶段渐进式向量化任务
type Coordinator struct {
	store        *store.Store
	client       *WorkerClient
	index        *VectorIndex
	isSystemBusy func() bool
	logger       *slog.Logger
	batchSize    int

	mu               sync.RWMutex
	mode             IndexMode
	activeStage      string
	running          bool
	reclassifying    bool
	speedEMA         float64
	sessionProcessed int64
	lastError        string
	tagCategories    map[string]string
	failedCooldown   map[int64]time.Time

	wakeCh chan struct{}
}

// NewCoordinator 创建多模态 AI 检索与两阶段索引协调调度器
func NewCoordinator(
	st *store.Store,
	client *WorkerClient,
	isSystemBusy func() bool,
	logger *slog.Logger,
) *Coordinator {
	if logger == nil {
		logger = slog.Default()
	}
	if client == nil {
		client = NewWorkerClient("")
	}
	return &Coordinator{
		store:          st,
		client:         client,
		index:          NewVectorIndex(150_000),
		isSystemBusy:   isSystemBusy,
		logger:         logger,
		batchSize:      24,
		mode:           IndexModeRepresentatives,
		activeStage:    "idle",
		tagCategories:  make(map[string]string),
		failedCooldown: make(map[int64]time.Time),
		wakeCh:         make(chan struct{}, 1),
	}
}

// Index 暴露底层内存向量索引（主要用于单元测试与诊断）
func (c *Coordinator) Index() *VectorIndex {
	return c.index
}

// LoadAndWarmup 从数据库加载持久化的运行模式并流式预热全部存量媒体向量至连续内存矩阵
func (c *Coordinator) LoadAndWarmup(ctx context.Context) error {
	if c.store == nil {
		return nil
	}

	if kv, err := c.store.GetAppSettingsMap(ctx); err == nil {
		if savedMode := IndexMode(strings.TrimSpace(kv[settingAIIndexMode])); isValidMode(savedMode) {
			c.mu.Lock()
			c.mode = savedMode
			c.mu.Unlock()
		}
	}

	t0 := time.Now()
	batch := make([]IndexEntry, 0, 1024)
	loaded, err := c.store.LoadAllMediaEmbeddings(ctx, CurrentModelVersion, func(mediaID, albumID int64, vecInt8 []byte) error {
		batch = append(batch, IndexEntry{
			MediaID: mediaID,
			AlbumID: albumID,
			VecInt8: vecInt8,
		})
		if len(batch) >= 1024 {
			c.index.UpsertBatch(batch)
			batch = batch[:0]
		}
		return nil
	})
	if len(batch) > 0 {
		c.index.UpsertBatch(batch)
	}
	if err != nil {
		return err
	}

	c.logger.Info("离线 AI 内存向量索引预热完成",
		"vectors", loaded,
		"memory_mb", fmt.Sprintf("%.1f", float64(c.index.MemoryBytes())/(1024*1024)),
		"duration_ms", time.Since(t0).Milliseconds(),
		"mode", c.GetMode(),
	)
	return nil
}

// Start 启动后台渐进式两阶段向量化与自动打标守护协程
func (c *Coordinator) Start(ctx context.Context) {
	c.Wake()
	go func() {
		idleTicker := time.NewTicker(20 * time.Second)
		defer idleTicker.Stop()

		for {
			select {
			case <-ctx.Done():
				return
			case <-c.wakeCh:
				c.runLoopUntilIdle(ctx)
			case <-idleTicker.C:
				c.runLoopUntilIdle(ctx)
			}
		}
	}()
}

// Wake 非阻塞唤醒后台 AI 索引协程（例如缩略图生成完成或切换模式时调用）
func (c *Coordinator) Wake() {
	if c == nil {
		return
	}
	select {
	case c.wakeCh <- struct{}{}:
	default:
	}
}

// GetMode 返回当前配置的后台索引模式
func (c *Coordinator) GetMode() IndexMode {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.mode
}

// SetMode 动态切换后台 AI 索引模式 (paused | representatives | all) 并持久化
func (c *Coordinator) SetMode(ctx context.Context, nextMode IndexMode) error {
	if !isValidMode(nextMode) {
		return fmt.Errorf("不支持的 AI 索引模式: %s", nextMode)
	}
	if c.store != nil {
		if err := c.store.UpsertAppSettingsMap(ctx, map[string]string{
			settingAIIndexMode: string(nextMode),
		}); err != nil {
			return fmt.Errorf("保存 AI 索引模式失败: %w", err)
		}
	}

	c.mu.Lock()
	c.mode = nextMode
	if nextMode == IndexModePaused && !c.reclassifying {
		c.activeStage = "idle"
		c.running = false
	}
	c.lastError = ""
	c.mu.Unlock()

	if nextMode != IndexModePaused {
		c.Wake()
	}
	return nil
}

// Status 汇总离线 AI Sidecar 探活、数据库覆盖率与内存向量索引实时状态
func (c *Coordinator) Status(ctx context.Context) StatusSnapshot {
	c.mu.RLock()
	mode := c.mode
	stage := c.activeStage
	running := c.running
	speed := c.speedEMA
	processed := c.sessionProcessed
	lastErr := c.lastError
	c.mu.RUnlock()

	snap := StatusSnapshot{
		WorkerURL:        c.client.BaseURL(),
		Mode:             mode,
		ActiveStage:      stage,
		Running:          running,
		InMemoryVectors:  c.index.Count(),
		InMemoryBytes:    c.index.MemoryBytes(),
		SpeedPerSec:      roundFloat(speed, 1),
		SessionProcessed: processed,
		LastError:        lastErr,
	}

	if h, err := c.client.Health(ctx); err == nil {
		snap.WorkerOnline = true
		snap.WorkerReady = h.Ready
		snap.WorkerMessage = h.Message
		snap.ModelName = h.ModelName
		snap.TaxonomySize = h.TaxonomySize
	} else {
		snap.WorkerOnline = false
		snap.WorkerReady = false
		snap.WorkerMessage = "离线 AI 推理容器 (coshub-ai) 未连接或正在启动"
	}

	if c.store != nil {
		if prog, err := c.store.GetAIIndexProgressCounts(ctx, CurrentModelVersion); err == nil {
			snap.Progress = prog
			if speed > 0.1 {
				var remaining int
				if mode == IndexModeRepresentatives {
					// 代表帧模式下每套平均约 5 帧
					estTotalRep := prog.TotalAlbums * 5
					if estTotalRep > prog.TotalReadyMedia {
						estTotalRep = prog.TotalReadyMedia
					}
					remaining = estTotalRep - prog.IndexedMedia
				} else if mode == IndexModeAll {
					remaining = prog.TotalReadyMedia - prog.IndexedMedia
				}
				if remaining > 0 {
					snap.ETASeconds = int64(float64(remaining) / speed)
				}
			}
		}
	}

	return snap
}

func (c *Coordinator) runLoopUntilIdle(ctx context.Context) {
	if c.store == nil {
		return
	}

	for {
		if ctx.Err() != nil {
			return
		}

		c.mu.RLock()
		mode := c.mode
		reclassifying := c.reclassifying
		c.mu.RUnlock()

		if mode == IndexModePaused || reclassifying {
			c.setStage("idle", false)
			return
		}

		// 若目录扫描或双层归档自动解压正在高负载运行，主动让路
		if c.isSystemBusy != nil && c.isSystemBusy() {
			c.setStage("waiting_busy", false)
			return
		}

		// 探测 AI Worker 是否在线且离线模型已加载就绪
		h, err := c.client.Health(ctx)
		if err != nil || !h.Ready {
			c.setStage("idle", false)
			return
		}
		c.ensureTaxonomyCached(ctx)

		excludeIDs := c.activeFailedExcludeIDs()

		// Stage 1: 优先提取全库套图的封面与均匀抽样代表帧
		pending, err := c.store.FetchRepresentativePendingThumbs(ctx, CurrentModelVersion, c.batchSize, excludeIDs)
		stageLabel := "stage1_representatives"
		if err != nil {
			c.recordError(err)
			return
		}

		// Stage 2: 若 Stage 1 已全部覆盖且当前为全量模式 (IndexModeAll)，推进剩余全部单图
		if len(pending) == 0 && mode == IndexModeAll {
			pending, err = c.store.FetchRemainingPendingThumbs(ctx, CurrentModelVersion, c.batchSize, excludeIDs)
			stageLabel = "stage2_full"
			if err != nil {
				c.recordError(err)
				return
			}
		}

		if len(pending) == 0 {
			c.setStage("idle", false)
			return
		}

		c.setStage(stageLabel, true)
		batchStart := time.Now()
		okCount, batchErr := c.processPendingBatch(ctx, pending)
		elapsedSec := time.Since(batchStart).Seconds()

		if batchErr != nil {
			c.recordError(batchErr)
			return
		}

		if okCount > 0 && elapsedSec > 0.005 {
			instSpeed := float64(okCount) / elapsedSec
			c.mu.Lock()
			if c.speedEMA <= 0.01 {
				c.speedEMA = instSpeed
			} else {
				c.speedEMA = 0.7*c.speedEMA + 0.3*instSpeed
			}
			c.sessionProcessed += int64(okCount)
			c.lastError = ""
			c.mu.Unlock()
		}

		// 留出 40ms 呼吸时间，确保前台看图请求零抖动
		select {
		case <-ctx.Done():
			return
		case <-time.After(40 * time.Millisecond):
		}
	}
}

func (c *Coordinator) processPendingBatch(ctx context.Context, pending []store.PendingThumbForAI) (int, error) {
	pathToItem := make(map[string]store.PendingThumbForAI, len(pending))
	relPaths := make([]string, 0, len(pending))
	for _, it := range pending {
		if _, dup := pathToItem[it.ThumbRelPath]; !dup {
			pathToItem[it.ThumbRelPath] = it
			relPaths = append(relPaths, it.ThumbRelPath)
		}
	}

	resp, err := c.client.EncodeImages(ctx, relPaths, 6, 0.245)
	if err != nil {
		return 0, err
	}

	// 记录解码失败或缩略图缺失的条目进入 10 分钟冷却池，防止阻塞队列循环
	if len(resp.Errors) > 0 {
		now := time.Now()
		c.mu.Lock()
		for failedPath := range resp.Errors {
			if item, ok := pathToItem[failedPath]; ok {
				c.failedCooldown[item.MediaID] = now.Add(10 * time.Minute)
			}
		}
		c.mu.Unlock()
	}

	dbRecords := make([]store.MediaEmbeddingRecord, 0, len(resp.Items))
	memEntries := make([]IndexEntry, 0, len(resp.Items))
	touchedAlbumSet := make(map[int64]struct{})

	for _, resItem := range resp.Items {
		meta, ok := pathToItem[resItem.RelPath]
		if !ok {
			continue
		}
		qVec, err := QuantizeUnitVec512(resItem.Embedding)
		if err != nil {
			continue
		}
		topTags := make([]string, 0, len(resItem.Tags))
		for _, tg := range resItem.Tags {
			if tg.Name != "" {
				topTags = append(topTags, tg.Name)
			}
		}

		dbRecords = append(dbRecords, store.MediaEmbeddingRecord{
			MediaID: meta.MediaID,
			AlbumID: meta.AlbumID,
			VecInt8: qVec,
			TopTags: topTags,
		})
		memEntries = append(memEntries, IndexEntry{
			MediaID: meta.MediaID,
			AlbumID: meta.AlbumID,
			VecInt8: qVec,
		})
		touchedAlbumSet[meta.AlbumID] = struct{}{}
	}

	if len(dbRecords) == 0 {
		return 0, nil
	}

	if err := c.store.UpsertMediaEmbeddings(ctx, CurrentModelVersion, dbRecords); err != nil {
		return 0, err
	}
	c.index.UpsertBatch(memEntries)

	// 实时对本批涉及的套图聚合更新 source = 'ai' 视觉标签
	if len(touchedAlbumSet) > 0 {
		touchedAlbums := make([]int64, 0, len(touchedAlbumSet))
		for aid := range touchedAlbumSet {
			touchedAlbums = append(touchedAlbums, aid)
		}
		c.mu.RLock()
		catCopy := make(map[string]string, len(c.tagCategories))
		for k, v := range c.tagCategories {
			catCopy[k] = v
		}
		c.mu.RUnlock()
		_, _ = c.store.SyncAlbumAITagsFromEmbeddings(ctx, touchedAlbums, catCopy, 6)
	}

	return len(dbRecords), nil
}

// TriggerReclassifyAllTags 异步执行免视觉推理的全库向量重算标签任务
func (c *Coordinator) TriggerReclassifyAllTags() bool {
	if c.store == nil {
		return false
	}
	c.mu.Lock()
	if c.reclassifying {
		c.mu.Unlock()
		return false
	}
	c.reclassifying = true
	c.activeStage = "reclassifying"
	c.running = true
	c.mu.Unlock()

	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
		defer cancel()
		defer func() {
			c.mu.Lock()
			c.reclassifying = false
			c.activeStage = "idle"
			c.running = false
			c.mu.Unlock()
			c.Wake()
		}()

		c.ensureTaxonomyCached(ctx)
		var cursor int64
		for {
			page, err := c.store.FetchEmbeddingsPage(ctx, CurrentModelVersion, cursor, 256)
			if err != nil {
				c.recordError(err)
				return
			}
			if len(page) == 0 {
				break
			}

			vecs := make([][]float32, 0, len(page))
			validRecs := make([]store.MediaEmbeddingRecord, 0, len(page))
			for _, rec := range page {
				cursor = rec.MediaID
				fvec, err := DequantizeToUnitVec512(rec.VecInt8)
				if err != nil {
					continue
				}
				vecs = append(vecs, fvec)
				validRecs = append(validRecs, rec)
			}
			if len(vecs) == 0 {
				continue
			}

			tagLists, err := c.client.ClassifyEmbeddings(ctx, vecs, 6, 0.245)
			if err != nil {
				c.recordError(err)
				return
			}
			for i := range validRecs {
				if i < len(tagLists) {
					names := make([]string, 0, len(tagLists[i]))
					for _, t := range tagLists[i] {
						if t.Name != "" {
							names = append(names, t.Name)
						}
					}
					validRecs[i].TopTags = names
				}
			}
			if err := c.store.UpdateMediaEmbeddingTopTags(ctx, validRecs); err != nil {
				c.recordError(err)
				return
			}
		}

		c.mu.RLock()
		catCopy := make(map[string]string, len(c.tagCategories))
		for k, v := range c.tagCategories {
			catCopy[k] = v
		}
		c.mu.RUnlock()

		if _, err := c.store.SyncAlbumAITagsFromEmbeddings(ctx, nil, catCopy, 6); err != nil {
			c.recordError(err)
		}
	}()
	return true
}

// SearchByText 执行中文自然语言以文搜单图与搜套图
func (c *Coordinator) SearchByText(ctx context.Context, req SemanticSearchRequest) (*SemanticSearchResponse, error) {
	t0 := time.Now()
	q := strings.TrimSpace(req.Query)
	if q == "" {
		return nil, fmt.Errorf("请输入自然语言画面描述（例如：海边 逆光 白裙）")
	}

	queryVec, err := c.client.EncodeText(ctx, q)
	if err != nil {
		return nil, err
	}

	var allowedAlbums map[int64]struct{}
	if req.CoserID > 0 && c.store != nil {
		allowedAlbums, err = c.store.ListAlbumIDsByCoser(ctx, req.CoserID)
		if err != nil {
			return nil, err
		}
	}

	minScore := req.MinScore
	if minScore <= 0 {
		minScore = 0.20
	}
	mediaLimit := req.MediaLimit
	if mediaLimit <= 0 {
		mediaLimit = 48
	}
	albumLimit := req.AlbumLimit
	if albumLimit <= 0 {
		albumLimit = 24
	}
	target := strings.ToLower(strings.TrimSpace(req.Target))
	if target == "" {
		target = "both"
	}

	resp := &SemanticSearchResponse{
		Query:        q,
		IndexedMedia: c.index.Count(),
		Albums:       []ScoredAlbumCard{},
		MediaItems:   []ScoredMediaWithContext{},
	}

	if target == "both" || target == "albums" {
		rawAlbums := c.index.SearchTopAlbums(queryVec, albumLimit, minScore, allowedAlbums)
		if len(rawAlbums) > 0 && c.store != nil {
			aids := make([]int64, 0, len(rawAlbums))
			scoreMap := make(map[int64]ScoredAlbum, len(rawAlbums))
			for _, sa := range rawAlbums {
				aids = append(aids, sa.AlbumID)
				scoreMap[sa.AlbumID] = sa
			}
			cards, err := c.store.FetchAlbumsByIDsOrdered(ctx, aids)
			if err != nil {
				return nil, err
			}
			for _, card := range cards {
				sa := scoreMap[card.ID]
				resp.Albums = append(resp.Albums, ScoredAlbumCard{
					Album:       card,
					Score:       roundFloat32(sa.Score, 4),
					BestMediaID: sa.BestMediaID,
					HitFrames:   sa.HitFrames,
				})
			}
		} else if len(rawAlbums) > 0 && c.store == nil {
			for _, sa := range rawAlbums {
				var stub store.Album
				stub.ID = sa.AlbumID
				resp.Albums = append(resp.Albums, ScoredAlbumCard{
					Album:       stub,
					Score:       roundFloat32(sa.Score, 4),
					BestMediaID: sa.BestMediaID,
					HitFrames:   sa.HitFrames,
				})
			}
		}
	}

	if target == "both" || target == "media" {
		rawMedia := c.index.SearchTopMedia(queryVec, SearchOptions{
			Limit:         mediaLimit,
			MinScore:      minScore,
			AllowedAlbums: allowedAlbums,
		})
		if len(rawMedia) > 0 && c.store != nil {
			mids := make([]int64, 0, len(rawMedia))
			scoreMap := make(map[int64]float32, len(rawMedia))
			for _, sm := range rawMedia {
				mids = append(mids, sm.MediaID)
				scoreMap[sm.MediaID] = sm.Score
			}
			hydrated, err := c.store.FetchMediaWithContextByIDs(ctx, mids)
			if err != nil {
				return nil, err
			}
			for _, item := range hydrated {
				resp.MediaItems = append(resp.MediaItems, ScoredMediaWithContext{
					MediaWithContext: item,
					Score:            roundFloat32(scoreMap[item.ID], 4),
				})
			}
		} else if len(rawMedia) > 0 && c.store == nil {
			for _, sm := range rawMedia {
				var stub store.MediaWithContext
				stub.ID = sm.MediaID
				stub.AlbumID = sm.AlbumID
				resp.MediaItems = append(resp.MediaItems, ScoredMediaWithContext{
					MediaWithContext: stub,
					Score:            roundFloat32(sm.Score, 4),
				})
			}
		}
	}

	resp.DurationMs = time.Since(t0).Milliseconds()
	return resp, nil
}

// FindSimilarMedia 查找与指定单图构图、色调或穿搭最相似的神图（若锚点图尚未入库向量，自动单张即时编码补入库）
func (c *Coordinator) FindSimilarMedia(
	ctx context.Context,
	mediaID int64,
	limit int,
	crossAlbumOnly bool,
	minScore float32,
) (*SimilarMediaResponse, error) {
	t0 := time.Now()
	if limit <= 0 || limit > 120 {
		limit = 30
	}
	if minScore <= 0 {
		minScore = 0.25
	}

	anchorVec, anchorAlbumID, ok := c.index.GetMediaVector(mediaID)
	if !ok {
		if c.store == nil {
			return nil, fmt.Errorf("指定媒体尚未建立视觉向量")
		}
		// 按需即时为当前浏览的锚点图片提取 512 维向量（单张 WebP ~50ms）并入库
		pendingItem, err := c.store.GetMediaThumbForAI(ctx, mediaID)
		if err != nil {
			return nil, err
		}
		if _, err := c.processPendingBatch(ctx, []store.PendingThumbForAI{pendingItem}); err != nil {
			return nil, err
		}
		anchorVec, anchorAlbumID, ok = c.index.GetMediaVector(mediaID)
		if !ok {
			return nil, fmt.Errorf("提取当前图片的视觉特征向量失败")
		}
	}

	opts := SearchOptions{
		Limit:          limit,
		MinScore:       minScore,
		ExcludeMediaID: mediaID,
	}
	if crossAlbumOnly {
		opts.ExcludeAlbumID = anchorAlbumID
	}

	rawMatches := c.index.SearchTopMedia(anchorVec, opts)
	resp := &SimilarMediaResponse{
		AnchorMediaID:  mediaID,
		AnchorAlbumID:  anchorAlbumID,
		CrossAlbumOnly: crossAlbumOnly,
		IndexedMedia:   c.index.Count(),
		Items:          []ScoredMediaWithContext{},
	}

	if len(rawMatches) > 0 && c.store != nil {
		mids := make([]int64, 0, len(rawMatches))
		scoreMap := make(map[int64]float32, len(rawMatches))
		for _, sm := range rawMatches {
			mids = append(mids, sm.MediaID)
			scoreMap[sm.MediaID] = sm.Score
		}
		hydrated, err := c.store.FetchMediaWithContextByIDs(ctx, mids)
		if err != nil {
			return nil, err
		}
		for _, item := range hydrated {
			resp.Items = append(resp.Items, ScoredMediaWithContext{
				MediaWithContext: item,
				Score:            roundFloat32(scoreMap[item.ID], 4),
			})
		}
	} else if len(rawMatches) > 0 && c.store == nil {
		for _, sm := range rawMatches {
			var stub store.MediaWithContext
			stub.ID = sm.MediaID
			stub.AlbumID = sm.AlbumID
			resp.Items = append(resp.Items, ScoredMediaWithContext{
				MediaWithContext: stub,
				Score:            roundFloat32(sm.Score, 4),
			})
		}
	}

	resp.DurationMs = time.Since(t0).Milliseconds()
	return resp, nil
}

func (c *Coordinator) ensureTaxonomyCached(ctx context.Context) {
	c.mu.RLock()
	has := len(c.tagCategories) > 0
	c.mu.RUnlock()
	if has {
		return
	}
	entries, err := c.client.Taxonomy(ctx)
	if err != nil || len(entries) == 0 {
		return
	}
	c.mu.Lock()
	for _, e := range entries {
		c.tagCategories[e.Name] = e.Category
	}
	c.mu.Unlock()
}

func (c *Coordinator) activeFailedExcludeIDs() []int64 {
	now := time.Now()
	c.mu.Lock()
	defer c.mu.Unlock()

	if len(c.failedCooldown) == 0 {
		return nil
	}
	out := make([]int64, 0, len(c.failedCooldown))
	for mid, until := range c.failedCooldown {
		if now.After(until) {
			delete(c.failedCooldown, mid)
		} else {
			out = append(out, mid)
		}
	}
	return out
}

func (c *Coordinator) setStage(stage string, running bool) {
	c.mu.Lock()
	c.activeStage = stage
	c.running = running
	c.mu.Unlock()
}

func (c *Coordinator) recordError(err error) {
	if err == nil {
		return
	}
	c.mu.Lock()
	c.lastError = err.Error()
	c.running = false
	c.activeStage = "idle"
	c.mu.Unlock()
	c.logger.Warn("离线 AI 协调调度器批次异常", "error", err)
}

func isValidMode(mode IndexMode) bool {
	return mode == IndexModePaused || mode == IndexModeRepresentatives || mode == IndexModeAll
}

func roundFloat(v float64, decimals int) float64 {
	pow := 1.0
	for i := 0; i < decimals; i++ {
		pow *= 10
	}
	return float64(int64(v*pow+0.5)) / pow
}

func roundFloat32(v float32, decimals int) float32 {
	return float32(roundFloat(float64(v), decimals))
}

package media

import (
	"context"
	"log/slog"
	"sync"
	"time"

	"github.com/dengniSLM/coshub/backend/internal/store"
)

// WorkerPool 后台并发消费待生成缩略图队列（封面关联项优先）
type WorkerPool struct {
	store     *store.Store
	processor *Processor
	workers   int
	logger    *slog.Logger
	wakeCh    chan struct{}
	mu        sync.RWMutex
	onBatch   func()
}

// SetAfterBatchHook 注册每批新缩略图落盘完成后的回调（例如即时唤醒离线 AI 向量提取队列）
func (wp *WorkerPool) SetAfterBatchHook(fn func()) {
	if wp == nil {
		return
	}
	wp.mu.Lock()
	wp.onBatch = fn
	wp.mu.Unlock()
}

// NewWorkerPool 创建有界后台缩略图生成队列
func NewWorkerPool(st *store.Store, proc *Processor, workers int, logger *slog.Logger) *WorkerPool {
	if workers <= 0 {
		workers = 4
	}
	return &WorkerPool{
		store:     st,
		processor: proc,
		workers:   workers,
		logger:    logger,
		wakeCh:    make(chan struct{}, 1),
	}
}

// Wake 非阻塞唤醒后台缩略图生成循环
func (wp *WorkerPool) Wake() {
	if wp == nil {
		return
	}
	select {
	case wp.wakeCh <- struct{}{}:
	default:
	}
}

// Start 在后台启动缩略图调度循环，直至 ctx 取消
func (wp *WorkerPool) Start(ctx context.Context) {
	if wp == nil || wp.store == nil || wp.processor == nil {
		return
	}
	wp.Wake()

	go func() {
		ticker := time.NewTicker(30 * time.Second)
		defer ticker.Stop()

		for {
			select {
			case <-ctx.Done():
				return
			case <-wp.wakeCh:
				wp.drainPending(ctx)
			case <-ticker.C:
				wp.drainPending(ctx)
			}
		}
	}()
}

func (wp *WorkerPool) drainPending(ctx context.Context) {
	batchSize := wp.workers * 16
	if batchSize < 32 {
		batchSize = 32
	}

	for {
		if ctx.Err() != nil {
			return
		}
		items, err := wp.store.ListPendingThumbMedia(ctx, batchSize)
		if err != nil {
			wp.logger.Warn("拉取待生成缩略图列表失败", "error", err)
			return
		}
		if len(items) == 0 {
			return
		}

		jobs := make(chan store.MediaItem, len(items))
		for _, item := range items {
			jobs <- item
		}
		close(jobs)

		var wg sync.WaitGroup
		workerCnt := wp.workers
		if len(items) < workerCnt {
			workerCnt = len(items)
		}

		for i := 0; i < workerCnt; i++ {
			wg.Add(1)
			go func() {
				defer wg.Done()
				for item := range jobs {
					if ctx.Err() != nil {
						return
					}
					_, upd, err := wp.processor.EnsureThumb(ctx, item)
					if err != nil {
						wp.logger.Warn("生成媒体缩略图失败",
							"media_id", item.ID,
							"rel_path", item.RelPath,
							"error", err,
						)
					}
					if upd.MediaID > 0 {
						if dbErr := wp.store.UpdateMediaThumbResult(ctx, upd); dbErr != nil {
							wp.logger.Warn("回写缩略图状态失败", "media_id", item.ID, "error", dbErr)
						}
					}
				}
			}()
		}

		wg.Wait()

		wp.mu.RLock()
		hook := wp.onBatch
		wp.mu.RUnlock()
		if hook != nil {
			hook()
		}
	}
}

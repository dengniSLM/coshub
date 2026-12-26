package ai

import (
	"container/heap"
	"runtime"
	"sort"
	"sync"
)

// IndexEntry 表示待装入内存连续向量矩阵的单条媒体记录
type IndexEntry struct {
	MediaID int64
	AlbumID int64
	VecInt8 []byte // 长度必须为 512
}

// ScoredMedia 表示单图语义检索或相似神图推荐的匹配项
type ScoredMedia struct {
	MediaID int64   `json:"mediaId"`
	AlbumID int64   `json:"albumId"`
	Score   float32 `json:"score"`
}

// ScoredAlbum 表示按套图多帧峰值加权聚合后的套图语义检索结果
type ScoredAlbum struct {
	AlbumID     int64   `json:"albumId"`
	BestMediaID int64   `json:"bestMediaId"`
	Score       float32 `json:"score"`
	HitFrames   int     `json:"hitFrames"`
}

// SearchOptions 控制内存余弦检索的过滤条件与返回规模
type SearchOptions struct {
	Limit          int
	MinScore       float32
	ExcludeMediaID int64
	ExcludeAlbumID int64
	AllowedAlbums  map[int64]struct{} // 非 nil 时仅在这些套图范围内检索
}

// VectorIndex 在 Go 进程内维护扁平连续 []int8 向量矩阵，实现 14.4 万+ 向量 < 10ms 精确余弦 Top-K 检索（零 GC 指针负担）
type VectorIndex struct {
	mu       sync.RWMutex
	data     []int8    // len = N * 512
	invNorms []float32 // len = N
	mediaIDs []int64   // len = N
	albumIDs []int64   // len = N
	idToSlot map[int64]int
}

// NewVectorIndex 创建预分配容量的内存向量搜索引擎
func NewVectorIndex(initialCap int) *VectorIndex {
	if initialCap < 64 {
		initialCap = 64
	}
	return &VectorIndex{
		data:     make([]int8, 0, initialCap*EmbeddingDim),
		invNorms: make([]float32, 0, initialCap),
		mediaIDs: make([]int64, 0, initialCap),
		albumIDs: make([]int64, 0, initialCap),
		idToSlot: make(map[int64]int, initialCap),
	}
}

// Count 返回当前内存索引中已加载的媒体向量总数
func (idx *VectorIndex) Count() int {
	idx.mu.RLock()
	defer idx.mu.RUnlock()
	return len(idx.mediaIDs)
}

// MemoryBytes 估算当前扁平向量与元数据切片占用的核心内存字节数
func (idx *VectorIndex) MemoryBytes() int64 {
	idx.mu.RLock()
	defer idx.mu.RUnlock()
	n := int64(len(idx.mediaIDs))
	// 512B vec + 4B invNorm + 8B mediaID + 8B albumID + ~24B map bucket overhead
	return n * (EmbeddingDim + 4 + 8 + 8 + 24)
}

// HasMedia 判断指定 mediaID 是否已在内存向量索引中
func (idx *VectorIndex) HasMedia(mediaID int64) bool {
	idx.mu.RLock()
	defer idx.mu.RUnlock()
	_, ok := idx.idToSlot[mediaID]
	return ok
}

// GetMediaVector 取出指定 mediaID 已还原的 512 维单位向量及所属 albumID（用于 O(1) 启动相似构图推荐）
func (idx *VectorIndex) GetMediaVector(mediaID int64) ([]float32, int64, bool) {
	idx.mu.RLock()
	slot, ok := idx.idToSlot[mediaID]
	if !ok {
		idx.mu.RUnlock()
		return nil, 0, false
	}
	start := slot * EmbeddingDim
	inv := idx.invNorms[slot]
	albumID := idx.albumIDs[slot]
	vec := make([]float32, EmbeddingDim)
	for i := 0; i < EmbeddingDim; i++ {
		vec[i] = float32(idx.data[start+i]) * inv
	}
	idx.mu.RUnlock()
	return vec, albumID, true
}

// UpsertBatch 批量插入或原地更新媒体量化向量
func (idx *VectorIndex) UpsertBatch(entries []IndexEntry) int {
	if len(entries) == 0 {
		return 0
	}
	idx.mu.Lock()
	defer idx.mu.Unlock()

	addedOrUpdated := 0
	for _, e := range entries {
		if e.MediaID <= 0 || len(e.VecInt8) != EmbeddingDim {
			continue
		}
		inv := computeInt8InvNorm(e.VecInt8)
		if inv <= 0 {
			continue
		}

		if slot, exists := idx.idToSlot[e.MediaID]; exists {
			offset := slot * EmbeddingDim
			for i := 0; i < EmbeddingDim; i++ {
				idx.data[offset+i] = int8(e.VecInt8[i])
			}
			idx.invNorms[slot] = inv
			idx.albumIDs[slot] = e.AlbumID
			addedOrUpdated++
			continue
		}

		slot := len(idx.mediaIDs)
		idx.idToSlot[e.MediaID] = slot
		idx.mediaIDs = append(idx.mediaIDs, e.MediaID)
		idx.albumIDs = append(idx.albumIDs, e.AlbumID)
		idx.invNorms = append(idx.invNorms, inv)
		for i := 0; i < EmbeddingDim; i++ {
			idx.data = append(idx.data, int8(e.VecInt8[i]))
		}
		addedOrUpdated++
	}
	return addedOrUpdated
}

// RemoveBatch 采用尾部交换 O(1) 移除已删除的媒体向量
func (idx *VectorIndex) RemoveBatch(mediaIDs []int64) int {
	if len(mediaIDs) == 0 {
		return 0
	}
	idx.mu.Lock()
	defer idx.mu.Unlock()

	removed := 0
	for _, mid := range mediaIDs {
		slot, exists := idx.idToSlot[mid]
		if !exists {
			continue
		}
		last := len(idx.mediaIDs) - 1
		if slot != last {
			lastMediaID := idx.mediaIDs[last]
			idx.mediaIDs[slot] = lastMediaID
			idx.albumIDs[slot] = idx.albumIDs[last]
			idx.invNorms[slot] = idx.invNorms[last]
			copy(
				idx.data[slot*EmbeddingDim:(slot+1)*EmbeddingDim],
				idx.data[last*EmbeddingDim:(last+1)*EmbeddingDim],
			)
			idx.idToSlot[lastMediaID] = slot
		}
		idx.mediaIDs = idx.mediaIDs[:last]
		idx.albumIDs = idx.albumIDs[:last]
		idx.invNorms = idx.invNorms[:last]
		idx.data = idx.data[:last*EmbeddingDim]
		delete(idx.idToSlot, mid)
		removed++
	}
	return removed
}

// SearchTopMedia 执行多协程分片精确余弦点积扫描，返回 Top-K 最匹配单图
func (idx *VectorIndex) SearchTopMedia(queryVec []float32, opts SearchOptions) []ScoredMedia {
	qBytes, err := QuantizeUnitVec512(queryVec)
	if err != nil {
		return []ScoredMedia{}
	}
	qInv := computeInt8InvNorm(qBytes)
	if qInv <= 0 {
		return []ScoredMedia{}
	}
	qInt8 := make([]int8, EmbeddingDim)
	for i := 0; i < EmbeddingDim; i++ {
		qInt8[i] = int8(qBytes[i])
	}

	limit := opts.Limit
	if limit <= 0 {
		limit = 48
	}
	if limit > 500 {
		limit = 500
	}

	idx.mu.RLock()
	total := len(idx.mediaIDs)
	if total == 0 {
		idx.mu.RUnlock()
		return []ScoredMedia{}
	}

	workers := 1
	if total >= 4096 {
		workers = runtime.GOMAXPROCS(0)
		if workers > 6 {
			workers = 6
		}
		if workers < 1 {
			workers = 1
		}
	}

	shards := make([]scoredMinHeap, workers)
	chunkSize := (total + workers - 1) / workers

	var wg sync.WaitGroup
	for w := 0; w < workers; w++ {
		start := w * chunkSize
		if start >= total {
			break
		}
		end := start + chunkSize
		if end > total {
			end = total
		}

		wg.Add(1)
		go func(wIdx, st, ed int) {
			defer wg.Done()
			h := make(scoredMinHeap, 0, limit+1)
			for s := st; s < ed; s++ {
				mid := idx.mediaIDs[s]
				if opts.ExcludeMediaID > 0 && mid == opts.ExcludeMediaID {
					continue
				}
				aid := idx.albumIDs[s]
				if opts.ExcludeAlbumID > 0 && aid == opts.ExcludeAlbumID {
					continue
				}
				if opts.AllowedAlbums != nil {
					if _, ok := opts.AllowedAlbums[aid]; !ok {
						continue
					}
				}

				off := s * EmbeddingDim
				dot := dotInt8Slice512(qInt8, idx.data[off:off+EmbeddingDim])
				score := float32(dot) * qInv * idx.invNorms[s]
				if score < opts.MinScore {
					continue
				}

				if len(h) < limit {
					heap.Push(&h, ScoredMedia{MediaID: mid, AlbumID: aid, Score: score})
				} else if score > h[0].Score {
					h[0] = ScoredMedia{MediaID: mid, AlbumID: aid, Score: score}
					heap.Fix(&h, 0)
				}
			}
			shards[wIdx] = h
		}(w, start, end)
	}
	wg.Wait()
	idx.mu.RUnlock()

	merged := make(scoredMinHeap, 0, limit+1)
	for _, sh := range shards {
		for _, item := range sh {
			if len(merged) < limit {
				heap.Push(&merged, item)
			} else if item.Score > merged[0].Score {
				merged[0] = item
				heap.Fix(&merged, 0)
			}
		}
	}

	out := make([]ScoredMedia, len(merged))
	for i := len(merged) - 1; i >= 0; i-- {
		out[i] = heap.Pop(&merged).(ScoredMedia)
	}
	return out
}

// SearchTopAlbums 对全库向量执行语义扫描并按套图多帧峰值加权 (0.75*Max + 0.25*Top3Mean) 聚合出最匹配套图
func (idx *VectorIndex) SearchTopAlbums(
	queryVec []float32,
	limit int,
	minScore float32,
	allowedAlbums map[int64]struct{},
) []ScoredAlbum {
	if limit <= 0 {
		limit = 24
	}
	// 取较大候选单图池以捕获每套作品的多张高匹配代表帧
	candidatePool := limit * 16
	if candidatePool < 240 {
		candidatePool = 240
	}
	if candidatePool > 500 {
		candidatePool = 500
	}

	topMedia := idx.SearchTopMedia(queryVec, SearchOptions{
		Limit:         candidatePool,
		MinScore:      minScore,
		AllowedAlbums: allowedAlbums,
	})
	if len(topMedia) == 0 {
		return []ScoredAlbum{}
	}

	type albumAcc struct {
		bestMediaID int64
		topScores   []float32 // 已按降序推入
	}
	grouped := make(map[int64]*albumAcc)
	for _, m := range topMedia {
		acc, exists := grouped[m.AlbumID]
		if !exists {
			acc = &albumAcc{
				bestMediaID: m.MediaID,
				topScores:   make([]float32, 0, 4),
			}
			grouped[m.AlbumID] = acc
		}
		acc.topScores = append(acc.topScores, m.Score)
	}

	results := make([]ScoredAlbum, 0, len(grouped))
	for aid, acc := range grouped {
		maxSc := acc.topScores[0]
		topK := len(acc.topScores)
		if topK > 3 {
			topK = 3
		}
		var sumTop float32
		for i := 0; i < topK; i++ {
			sumTop += acc.topScores[i]
		}
		meanTop := sumTop / float32(topK)
		combined := 0.75*maxSc + 0.25*meanTop
		results = append(results, ScoredAlbum{
			AlbumID:     aid,
			BestMediaID: acc.bestMediaID,
			Score:       combined,
			HitFrames:   len(acc.topScores),
		})
	}

	sort.Slice(results, func(i, j int) bool {
		if results[i].Score == results[j].Score {
			return results[i].AlbumID < results[j].AlbumID
		}
		return results[i].Score > results[j].Score
	})
	if len(results) > limit {
		results = results[:limit]
	}
	return results
}

type scoredMinHeap []ScoredMedia

func (h scoredMinHeap) Len() int           { return len(h) }
func (h scoredMinHeap) Less(i, j int) bool { return h[i].Score < h[j].Score }
func (h scoredMinHeap) Swap(i, j int)      { h[i], h[j] = h[j], h[i] }

func (h *scoredMinHeap) Push(x any) {
	*h = append(*h, x.(ScoredMedia))
}

func (h *scoredMinHeap) Pop() any {
	old := *h
	n := len(old)
	x := old[n-1]
	*h = old[:n-1]
	return x
}

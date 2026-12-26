package api

import (
	"bytes"
	"encoding/json"
	"io"
	"log/slog"
	"math"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/dengniSLM/coshub/backend/internal/ai"
	"github.com/dengniSLM/coshub/backend/internal/config"
)

func makeBasisUnitVec(dimIdx int, mixIdx int) []float32 {
	v := make([]float32, ai.EmbeddingDim)
	v[dimIdx] = 0.9
	v[mixIdx] = 0.4358899
	var sum float64
	for _, f := range v {
		sum += float64(f * f)
	}
	inv := float32(1.0 / math.Sqrt(sum))
	for i := range v {
		v[i] *= inv
	}
	return v
}

func TestAIStatusControlSemanticSearchAndSimilarAPI(t *testing.T) {
	// 构造模拟离线 coshub-ai Sidecar 服务
	beachVec := makeBasisUnitVec(0, 1)
	maidVec := makeBasisUnitVec(10, 11)

	mockSidecar := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/health":
			_ = json.NewEncoder(w).Encode(ai.WorkerHealth{
				Status:       "ok",
				Ready:        true,
				Message:      "ok",
				ModelName:    "chinese-clip-vit-base-patch16-int8",
				EmbeddingDim: ai.EmbeddingDim,
				TaxonomySize: 76,
			})
		case "/v1/encode/text":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"dimension":  ai.EmbeddingDim,
				"embeddings": [][]float32{beachVec},
			})
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer mockSidecar.Close()

	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	aiClient := ai.NewWorkerClient(mockSidecar.URL)
	coord := ai.NewCoordinator(nil, aiClient, nil, logger)

	// 向内存向量索引预注入 3 张测试图片向量：
	// - media 1001 (album 10): 海边白裙 1
	// - media 1002 (album 10): 海边白裙 2
	// - media 2001 (album 20): 另一套图里的海边白裙相似构图
	// - media 3001 (album 30): 女仆室内图（不相关）
	qBeach1, _ := ai.QuantizeUnitVec512(beachVec)
	qBeach2, _ := ai.QuantizeUnitVec512(makeBasisUnitVec(0, 2))
	qMaid, _ := ai.QuantizeUnitVec512(maidVec)

	coord.Index().UpsertBatch([]ai.IndexEntry{
		{MediaID: 1001, AlbumID: 10, VecInt8: qBeach1},
		{MediaID: 1002, AlbumID: 10, VecInt8: qBeach2},
		{MediaID: 2001, AlbumID: 20, VecInt8: qBeach2},
		{MediaID: 3001, AlbumID: 30, VecInt8: qMaid},
	})

	cfg := config.Config{
		Env:         "test",
		Version:     "0.5.0",
		MediaRoot:   t.TempDir(),
		CacheRoot:   t.TempDir(),
		AIWorkerURL: mockSidecar.URL,
	}
	router := NewRouter(cfg, nil, nil, nil, logger, WithAICoordinator(coord))

	// 1. GET /api/v1/ai/status
	req := httptest.NewRequest(http.MethodGet, "/api/v1/ai/status", nil)
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /ai/status 期望 200，实际=%d body=%s", rec.Code, rec.Body.String())
	}
	var st ai.StatusSnapshot
	if err := json.Unmarshal(rec.Body.Bytes(), &st); err != nil {
		t.Fatal(err)
	}
	if !st.WorkerOnline || !st.WorkerReady || st.InMemoryVectors != 4 || st.TaxonomySize != 76 {
		t.Fatalf("AI 状态快照不符合预期: %+v", st)
	}

	// 2. POST /api/v1/ai/index/control (切换 pause / start_all)
	req = httptest.NewRequest(http.MethodPost, "/api/v1/ai/index/control", bytes.NewBufferString(`{"action":"pause"}`))
	rec = httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || coord.GetMode() != ai.IndexModePaused {
		t.Fatalf("切换 pause 失败: code=%d mode=%s", rec.Code, coord.GetMode())
	}

	req = httptest.NewRequest(http.MethodPost, "/api/v1/ai/index/control", bytes.NewBufferString(`{"action":"start_all"}`))
	rec = httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || coord.GetMode() != ai.IndexModeAll {
		t.Fatalf("切换 start_all 失败: code=%d mode=%s", rec.Code, coord.GetMode())
	}

	// 3. GET /api/v1/ai/search?q=海边+逆光+白裙
	req = httptest.NewRequest(http.MethodGet, "/api/v1/ai/search?q=%E6%B5%B7%E8%BE%B9+%E9%80%86%E5%85%89+%E7%99%BD%E8%A3%99&minScore=0.5", nil)
	rec = httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /ai/search 失败: code=%d body=%s", rec.Code, rec.Body.String())
	}
	var searchResp ai.SemanticSearchResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &searchResp); err != nil {
		t.Fatal(err)
	}
	if len(searchResp.Albums) != 2 || searchResp.Albums[0].ID != 10 {
		t.Fatalf("以文搜套图期望命中 album 10 与 20 且排除 album 30，实际=%+v", searchResp.Albums)
	}
	if len(searchResp.MediaItems) != 3 || searchResp.MediaItems[0].ID != 1001 {
		t.Fatalf("以文搜单图期望首选 media 1001，实际=%+v", searchResp.MediaItems)
	}

	// 4. GET /api/v1/media/1001/similar?crossAlbumOnly=true (应排除同套图 1002，首选跨套图 2001)
	req = httptest.NewRequest(http.MethodGet, "/api/v1/media/1001/similar?crossAlbumOnly=true&minScore=0.5", nil)
	rec = httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /media/1001/similar 失败: code=%d body=%s", rec.Code, rec.Body.String())
	}
	var simResp ai.SimilarMediaResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &simResp); err != nil {
		t.Fatal(err)
	}
	if len(simResp.Items) != 1 || simResp.Items[0].ID != 2001 {
		t.Fatalf("跨套图相似推荐期望仅命中跨套图 media 2001，实际=%+v", simResp.Items)
	}
}

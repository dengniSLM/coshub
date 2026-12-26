package ai

import (
	"context"
	"encoding/json"
	"math"
	"math/rand"
	"net/http"
	"net/http/httptest"
	"testing"
)

func makeRandomUnitVec(rng *rand.Rand) []float32 {
	v := make([]float32, EmbeddingDim)
	var sumSq float64
	for i := 0; i < EmbeddingDim; i++ {
		x := rng.NormFloat64()
		v[i] = float32(x)
		sumSq += x * x
	}
	inv := float32(1.0 / math.Sqrt(sumSq))
	for i := range v {
		v[i] *= inv
	}
	return v
}

func cosineFloat32(a, b []float32) float32 {
	var dot, na, nb float64
	for i := 0; i < EmbeddingDim; i++ {
		fa, fb := float64(a[i]), float64(b[i])
		dot += fa * fb
		na += fa * fa
		nb += fb * fb
	}
	return float32(dot / (math.Sqrt(na) * math.Sqrt(nb)))
}

func TestQuantizeAndDequantizeCosinePrecision(t *testing.T) {
	rng := rand.New(rand.NewSource(20261226))
	for trial := 0; trial < 50; trial++ {
		u := makeRandomUnitVec(rng)
		v := makeRandomUnitVec(rng)
		// 构造一定相关性的向量对
		for i := range v {
			v[i] = 0.6*u[i] + 0.4*v[i]
		}

		exactSim := cosineFloat32(u, v)

		qu, err := QuantizeUnitVec512(u)
		if err != nil {
			t.Fatalf("量化 u 失败: %v", err)
		}
		qv, err := QuantizeUnitVec512(v)
		if err != nil {
			t.Fatalf("量化 v 失败: %v", err)
		}

		du, err := DequantizeToUnitVec512(qu)
		if err != nil {
			t.Fatalf("反量化 u 失败: %v", err)
		}
		dv, err := DequantizeToUnitVec512(qv)
		if err != nil {
			t.Fatalf("反量化 v 失败: %v", err)
		}

		quantSim := cosineFloat32(du, dv)
		diff := math.Abs(float64(exactSim - quantSim))
		if diff > 0.002 {
			t.Fatalf("Per-Vector 对称 int8 量化余弦误差过大: exact=%.6f quant=%.6f diff=%.6f", exactSim, quantSim, diff)
		}
	}
}

func TestVectorIndexParallelTopKAndAlbumAggregation(t *testing.T) {
	rng := rand.New(rand.NewSource(8095))
	const totalDocs = 6000 // >= 4096 触发多协程分片并发扫描

	idx := NewVectorIndex(totalDocs)
	queryVec := makeRandomUnitVec(rng)

	entries := make([]IndexEntry, 0, totalDocs)
	for i := 1; i <= totalDocs; i++ {
		vec := makeRandomUnitVec(rng)
		albumID := int64((i-1)/10 + 1)

		// 人为植入高匹配目标：
		// - mediaID=101 (albumID=11): 与 queryVec 相似度 ~0.95
		// - mediaID=102 (albumID=11): 与 queryVec 相似度 ~0.88
		// - mediaID=5505 (albumID=551): 与 queryVec 相似度 ~0.91
		switch i {
		case 101:
			for d := range vec {
				vec[d] = 0.95*queryVec[d] + 0.05*vec[d]
			}
		case 102:
			for d := range vec {
				vec[d] = 0.88*queryVec[d] + 0.12*vec[d]
			}
		case 5505:
			for d := range vec {
				vec[d] = 0.91*queryVec[d] + 0.09*vec[d]
			}
		}

		qBytes, err := QuantizeUnitVec512(vec)
		if err != nil {
			t.Fatal(err)
		}
		entries = append(entries, IndexEntry{
			MediaID: int64(i),
			AlbumID: albumID,
			VecInt8: qBytes,
		})
	}

	if n := idx.UpsertBatch(entries); n != totalDocs {
		t.Fatalf("期望插入 %d 条向量，实际=%d", totalDocs, n)
	}
	if idx.Count() != totalDocs {
		t.Fatalf("Count 不匹配: %d", idx.Count())
	}

	// 1. 测试全库单图 Top-3 检索
	topMedia := idx.SearchTopMedia(queryVec, SearchOptions{Limit: 3, MinScore: 0.2})
	if len(topMedia) != 3 {
		t.Fatalf("期望返回 3 条结果，实际=%d", len(topMedia))
	}
	if topMedia[0].MediaID != 101 || topMedia[1].MediaID != 5505 || topMedia[2].MediaID != 102 {
		t.Fatalf("Top-3 排序结果不符合预期: %+v", topMedia)
	}

	// 2. 测试跨套图相似构图推荐 (ExcludeAlbumID = 11 应排除 101 与 102，第一名变为 5505)
	crossAlbum := idx.SearchTopMedia(queryVec, SearchOptions{
		Limit:          3,
		ExcludeMediaID: 101,
		ExcludeAlbumID: 11,
	})
	if len(crossAlbum) == 0 || crossAlbum[0].MediaID != 5505 {
		t.Fatalf("跨套图过滤异常，期望首选 mediaID=5505，实际=%+v", crossAlbum)
	}

	// 3. 测试套图级多帧峰值加权聚合检索
	topAlbums := idx.SearchTopAlbums(queryVec, 5, 0.2, nil)
	if len(topAlbums) < 2 || topAlbums[0].AlbumID != 11 || topAlbums[0].BestMediaID != 101 {
		t.Fatalf("套图语义聚合期望首选 albumID=11 (bestMedia=101)，实际=%+v", topAlbums)
	}
	if topAlbums[1].AlbumID != 551 {
		t.Fatalf("套图语义聚合期望次选 albumID=551，实际=%+v", topAlbums)
	}

	// 4. 测试 RemoveBatch O(1) 删除
	if removed := idx.RemoveBatch([]int64{101, 102}); removed != 2 {
		t.Fatalf("期望移除 2 条，实际=%d", removed)
	}
	afterRemove := idx.SearchTopMedia(queryVec, SearchOptions{Limit: 1})
	if len(afterRemove) != 1 || afterRemove[0].MediaID != 5505 {
		t.Fatalf("移除 101/102 后首选应为 5505，实际=%+v", afterRemove)
	}
}

func TestWorkerClientHTTPContract(t *testing.T) {
	fakeVec := make([]float32, EmbeddingDim)
	fakeVec[0] = 1.0

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/health":
			_ = json.NewEncoder(w).Encode(WorkerHealth{
				Status:       "ok",
				Ready:        true,
				ModelName:    "chinese-clip-vit-base-patch16-int8",
				EmbeddingDim: EmbeddingDim,
				TaxonomySize: 76,
			})
		case "/v1/encode/text":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"dimension":  EmbeddingDim,
				"embeddings": [][]float32{fakeVec},
			})
		case "/v1/encode/images":
			_ = json.NewEncoder(w).Encode(EncodeImagesResponse{
				Dimension: EmbeddingDim,
				Items: []EncodedImageResult{
					{
						RelPath:   "thumbs/a/b/1.webp",
						Embedding: fakeVec,
						Tags: []PredictedTag{
							{Name: "女仆装", Category: "outfit", Score: 0.32},
						},
					},
				},
			})
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	cli := NewWorkerClient(srv.URL)
	ctx := context.Background()

	h, err := cli.Health(ctx)
	if err != nil || !h.Ready || h.TaxonomySize != 76 {
		t.Fatalf("Health 校验失败: h=%+v err=%v", h, err)
	}

	tvec, err := cli.EncodeText(ctx, "海边 逆光 白裙")
	if err != nil || len(tvec) != EmbeddingDim || tvec[0] != 1.0 {
		t.Fatalf("EncodeText 校验失败: len=%d err=%v", len(tvec), err)
	}

	imgResp, err := cli.EncodeImages(ctx, []string{"thumbs/a/b/1.webp"}, 6, 0.245)
	if err != nil || len(imgResp.Items) != 1 || imgResp.Items[0].Tags[0].Name != "女仆装" {
		t.Fatalf("EncodeImages 校验失败: resp=%+v err=%v", imgResp, err)
	}
}

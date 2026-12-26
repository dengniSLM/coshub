package ai

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

// WorkerHealth 描述离线 coshub-ai Sidecar 的健康与模型加载信息
type WorkerHealth struct {
	Status       string `json:"status"`
	Ready        bool   `json:"ready"`
	Message      string `json:"message"`
	ModelName    string `json:"modelName"`
	OnnxFile     string `json:"onnxFile"`
	ModelDir     string `json:"modelDir"`
	EmbeddingDim int    `json:"embeddingDim"`
	TaxonomySize int    `json:"taxonomySize"`
	OmpThreads   int    `json:"ompThreads"`
}

// PredictedTag 描述离线 AI 为单张图片预测的结构化中文视觉标签与余弦置信度
type PredictedTag struct {
	Name     string  `json:"name"`
	Category string  `json:"category"`
	Score    float32 `json:"score"`
}

// EncodedImageResult 描述单张缓存缩略图的向量化与视觉标签推理结果
type EncodedImageResult struct {
	RelPath   string         `json:"relPath"`
	Embedding []float32      `json:"embedding"`
	Tags      []PredictedTag `json:"tags"`
}

// EncodeImagesResponse 描述批量图像编码响应
type EncodeImagesResponse struct {
	Dimension  int                  `json:"dimension"`
	Items      []EncodedImageResult `json:"items"`
	Errors     map[string]string    `json:"errors"`
	DurationMs float64              `json:"durationMs"`
}

// TaxonomyEntry 描述离线分类词典中的单个视觉标签定义
type TaxonomyEntry struct {
	Name     string `json:"name"`
	Category string `json:"category"`
}

// WorkerClient 封装对内网离线 coshub-ai 推理服务的 HTTP 调用
type WorkerClient struct {
	baseURL    string
	httpClient *http.Client
}

// NewWorkerClient 创建离线 AI Sidecar 客户端
func NewWorkerClient(baseURL string) *WorkerClient {
	cleaned := strings.TrimRight(strings.TrimSpace(baseURL), "/")
	if cleaned == "" {
		cleaned = "http://127.0.0.1:38096"
	}
	return &WorkerClient{
		baseURL: cleaned,
		httpClient: &http.Client{
			Timeout: 90 * time.Second,
		},
	}
}

// BaseURL 返回当前连接的 AI Sidecar 地址
func (c *WorkerClient) BaseURL() string {
	return c.baseURL
}

// Health 探测离线 AI Sidecar 在线与模型就绪状态
func (c *WorkerClient) Health(ctx context.Context) (WorkerHealth, error) {
	probeCtx, cancel := context.WithTimeout(ctx, 4*time.Second)
	defer cancel()

	var out WorkerHealth
	if err := c.doJSON(probeCtx, http.MethodGet, "/health", nil, &out); err != nil {
		return out, err
	}
	return out, nil
}

// Taxonomy 获取离线 AI Worker 内置的全部结构化中文视觉标签定义
func (c *WorkerClient) Taxonomy(ctx context.Context) ([]TaxonomyEntry, error) {
	var resp struct {
		Total int             `json:"total"`
		Items []TaxonomyEntry `json:"items"`
	}
	if err := c.doJSON(ctx, http.MethodGet, "/v1/taxonomy", nil, &resp); err != nil {
		return nil, err
	}
	return resp.Items, nil
}

// EncodeText 将单条自然语言中文查询编码为 512 维归一化语义向量
func (c *WorkerClient) EncodeText(ctx context.Context, query string) ([]float32, error) {
	trimmed := strings.TrimSpace(query)
	if trimmed == "" {
		return nil, fmt.Errorf("查询描述不能为空")
	}
	payload := map[string]any{
		"texts": []string{trimmed},
	}
	var resp struct {
		Dimension  int         `json:"dimension"`
		Embeddings [][]float32 `json:"embeddings"`
	}
	if err := c.doJSON(ctx, http.MethodPost, "/v1/encode/text", payload, &resp); err != nil {
		return nil, err
	}
	if len(resp.Embeddings) == 0 || len(resp.Embeddings[0]) != EmbeddingDim {
		return nil, fmt.Errorf("AI Worker 返回了异常维度的文本向量")
	}
	return resp.Embeddings[0], nil
}

// EncodeImages 请求离线 AI Sidecar 批量编码本地缓存缩略图并提取视觉标签
func (c *WorkerClient) EncodeImages(
	ctx context.Context,
	thumbRelPaths []string,
	topKTags int,
	minTagScore float32,
) (EncodeImagesResponse, error) {
	var out EncodeImagesResponse
	if len(thumbRelPaths) == 0 {
		return out, nil
	}
	if topKTags <= 0 {
		topKTags = 6
	}
	if minTagScore <= 0 {
		minTagScore = 0.245
	}
	payload := map[string]any{
		"relPaths":    thumbRelPaths,
		"topKTags":    topKTags,
		"minTagScore": minTagScore,
	}
	if err := c.doJSON(ctx, http.MethodPost, "/v1/encode/images", payload, &out); err != nil {
		return out, err
	}
	return out, nil
}

// ClassifyEmbeddings 免跑图像神经网络，直接对一批 512 维图像向量计算中文视觉分类标签
func (c *WorkerClient) ClassifyEmbeddings(
	ctx context.Context,
	embeddings [][]float32,
	topKTags int,
	minTagScore float32,
) ([][]PredictedTag, error) {
	if len(embeddings) == 0 {
		return nil, nil
	}
	if topKTags <= 0 {
		topKTags = 6
	}
	if minTagScore <= 0 {
		minTagScore = 0.245
	}
	payload := map[string]any{
		"embeddings":  embeddings,
		"topKTags":    topKTags,
		"minTagScore": minTagScore,
	}
	var resp struct {
		Tags [][]PredictedTag `json:"tags"`
	}
	if err := c.doJSON(ctx, http.MethodPost, "/v1/classify/embeddings", payload, &resp); err != nil {
		return nil, err
	}
	return resp.Tags, nil
}

func (c *WorkerClient) doJSON(ctx context.Context, method, path string, reqBody any, dst any) error {
	var reader io.Reader
	if reqBody != nil {
		raw, err := json.Marshal(reqBody)
		if err != nil {
			return err
		}
		reader = bytes.NewReader(raw)
	}

	req, err := http.NewRequestWithContext(ctx, method, c.baseURL+path, reader)
	if err != nil {
		return err
	}
	if reqBody != nil {
		req.Header.Set("Content-Type", "application/json")
	}

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return fmt.Errorf("连接离线 AI Worker (%s) 失败: %w", c.baseURL, err)
	}
	defer resp.Body.Close()

	bodyBytes, err := io.ReadAll(io.LimitReader(resp.Body, 32*1024*1024))
	if err != nil {
		return err
	}
	if resp.StatusCode >= 400 {
		var errPayload struct {
			Detail string `json:"detail"`
			Error  string `json:"error"`
		}
		_ = json.Unmarshal(bodyBytes, &errPayload)
		msg := strings.TrimSpace(errPayload.Detail)
		if msg == "" {
			msg = strings.TrimSpace(errPayload.Error)
		}
		if msg == "" {
			msg = fmt.Sprintf("HTTP %d", resp.StatusCode)
		}
		return fmt.Errorf("AI Worker 请求异常: %s", msg)
	}
	if dst != nil {
		if err := json.Unmarshal(bodyBytes, dst); err != nil {
			return fmt.Errorf("解析 AI Worker JSON 响应失败: %w", err)
		}
	}
	return nil
}

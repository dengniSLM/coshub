package ai

import (
	"fmt"
	"math"
)

const (
	// EmbeddingDim 为 Chinese-CLIP ViT-B/16 统一多模态投影维度
	EmbeddingDim = 512
	// CurrentModelVersion 为当前量化多模态向量版本号（升级模型架构时递增即可平滑触发重索引）
	CurrentModelVersion int16 = 1
)

// QuantizeUnitVec512 将 512 维 float32 语义向量按其最大绝对分量线性映射至 [-127, 127] 对称 int8（512 Bytes）。
// 由于余弦相似度具备正比例缩放不变性 (cos(a*u, b*v) = cos(u, v))，Per-Vector 满量程对称量化在无需额外存储
// scale 因子的前提下将有效精度提升了 4~5 倍（余弦误差 < 0.0005）。
func QuantizeUnitVec512(vec []float32) ([]byte, error) {
	if len(vec) != EmbeddingDim {
		return nil, fmt.Errorf("向量维度不匹配：期望 %d，实际 %d", EmbeddingDim, len(vec))
	}

	var maxAbs float64
	var normSq float64
	for _, v := range vec {
		fv := float64(v)
		if math.IsNaN(fv) || math.IsInf(fv, 0) {
			return nil, fmt.Errorf("向量包含非法 NaN/Inf 数值")
		}
		normSq += fv * fv
		if a := math.Abs(fv); a > maxAbs {
			maxAbs = a
		}
	}
	if normSq < 1e-18 || maxAbs < 1e-12 {
		return nil, fmt.Errorf("零范数向量无法量化")
	}

	scale := 127.0 / maxAbs
	out := make([]byte, EmbeddingDim)
	for i, v := range vec {
		q := math.Round(float64(v) * scale)
		if q > 127 {
			q = 127
		} else if q < -127 {
			q = -127
		}
		out[i] = byte(int8(q))
	}
	return out, nil
}

// DequantizeToUnitVec512 将 512 字节对称 int8 向量还原为 L2 单位范数 float32 向量（供免视觉推理重算标签或以图搜图使用）
func DequantizeToUnitVec512(raw []byte) ([]float32, error) {
	if len(raw) != EmbeddingDim {
		return nil, fmt.Errorf("量化字节长度不匹配：期望 %d，实际 %d", EmbeddingDim, len(raw))
	}
	var sumSq int32
	for i := 0; i < EmbeddingDim; i++ {
		v := int32(int8(raw[i]))
		sumSq += v * v
	}
	if sumSq == 0 {
		return nil, fmt.Errorf("全零量化向量无法归一化")
	}
	invNorm := float32(1.0 / math.Sqrt(float64(sumSq)))
	out := make([]float32, EmbeddingDim)
	for i := 0; i < EmbeddingDim; i++ {
		out[i] = float32(int8(raw[i])) * invNorm
	}
	return out, nil
}

func computeInt8InvNorm(raw []byte) float32 {
	var sumSq int32
	for i := 0; i < EmbeddingDim; i++ {
		v := int32(int8(raw[i]))
		sumSq += v * v
	}
	if sumSq <= 0 {
		return 0
	}
	return float32(1.0 / math.Sqrt(float64(sumSq)))
}

// dotInt8Slice512 采用 8 路循环展开加速 512 维 int8 点积运算，便于 Go 编译器寄存器分配与自动向量化
func dotInt8Slice512(a, b []int8) int32 {
	_ = a[511]
	_ = b[511]
	var s0, s1, s2, s3 int32
	for i := 0; i < EmbeddingDim; i += 8 {
		s0 += int32(a[i])*int32(b[i]) + int32(a[i+1])*int32(b[i+1])
		s1 += int32(a[i+2])*int32(b[i+2]) + int32(a[i+3])*int32(b[i+3])
		s2 += int32(a[i+4])*int32(b[i+4]) + int32(a[i+5])*int32(b[i+5])
		s3 += int32(a[i+6])*int32(b[i+6]) + int32(a[i+7])*int32(b[i+7])
	}
	return s0 + s1 + s2 + s3
}

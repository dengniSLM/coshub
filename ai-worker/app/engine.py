"""
Chinese-CLIP ViT-B/16 INT8 离线 ONNX Runtime 双塔推理引擎

特点：
- 100% 本地磁盘模型加载（零外网连接，零 PyTorch 依赖）；
- 针对绿联 NAS Intel Pentium Gold 8505 (AVX2 + AVX_VNNI) 优化的受控线程配置；
- 严格校验缩略图路径位于 CACHE_ROOT 边界之内，杜绝任意文件读取；
- 启动时预编码 76 个中文写真视觉分类标签原型向量，单次视觉推理同时输出 512 维语义向量与结构化中文标签。
"""

from __future__ import annotations

import logging
import os
from pathlib import Path
from typing import Dict, List, Optional, Sequence, Tuple

import numpy as np
from PIL import Image, ImageOps

from app.taxonomy import VISUAL_TAXONOMY, classify_image_embeddings

logger = logging.getLogger("coshub-ai")

# OpenAI / Chinese-CLIP 标准图像归一化常数
CLIP_IMAGE_SIZE = 224
CLIP_MEAN = np.array([0.48145466, 0.4578275, 0.40821073], dtype=np.float32).reshape(3, 1, 1)
CLIP_STD = np.array([0.26862954, 0.26130258, 0.27577711], dtype=np.float32).reshape(3, 1, 1)
EMBEDDING_DIM = 512
MAX_TEXT_SEQ_LEN = 52


def l2_normalize(vecs: np.ndarray, eps: float = 1e-12) -> np.ndarray:
    arr = np.asarray(vecs, dtype=np.float32)
    norms = np.linalg.norm(arr, axis=-1, keepdims=True)
    return arr / np.maximum(norms, eps)


def preprocess_pil_image(img: Image.Image, target_size: int = CLIP_IMAGE_SIZE) -> np.ndarray:
    """
    将 PIL Image 转换为 Chinese-CLIP 所需的 [3, 224, 224] float32 NCHW 张量：
    1. 处理 EXIF 方向旋转；
    2. 透明通道合成至白色背景并转 RGB；
    3. Bicubic 缩放到 224x224（与 ChineseCLIPFeatureExtractor do_center_crop=False 对齐）；
    4. 归一化到 [0, 1] 并减去 CLIP_MEAN / 除以 CLIP_STD。
    """
    img = ImageOps.exif_transpose(img)
    if img.mode in ("RGBA", "LA") or (img.mode == "P" and "transparency" in img.info):
        rgba = img.convert("RGBA")
        bg = Image.new("RGBA", rgba.size, (255, 255, 255, 255))
        img = Image.alpha_composite(bg, rgba).convert("RGB")
    elif img.mode != "RGB":
        img = img.convert("RGB")

    resized = img.resize((target_size, target_size), Image.Resampling.BICUBIC)
    arr = np.asarray(resized, dtype=np.float32) * (1.0 / 255.0)
    # HWC -> CHW
    chw = np.transpose(arr, (2, 0, 1))
    return (chw - CLIP_MEAN) / CLIP_STD


def resolve_safe_cache_path(cache_root: Path, rel_path: str) -> Path:
    """确保待读取的缩略图路径严格位于 CACHE_ROOT 目录内部，拦截任何路径穿越。"""
    cleaned = rel_path.strip().lstrip("/\\")
    if not cleaned:
        raise ValueError("空的相对路径")
    root_resolved = cache_root.resolve()
    target = (root_resolved / cleaned).resolve()
    if target != root_resolved and root_resolved not in target.parents:
        raise ValueError(f"非法越界缓存路径: {rel_path}")
    return target


class ChineseClipOnnxEngine:
    def __init__(
        self,
        model_dir: str,
        cache_root: str,
        omp_threads: int = 3,
    ) -> None:
        self.model_dir = Path(model_dir)
        self.cache_root = Path(cache_root)
        self.omp_threads = max(1, min(int(omp_threads), 8))

        self.ready = False
        self.status_message = "尚未初始化"
        self.model_name = "chinese-clip-vit-base-patch16-int8"
        self.onnx_file_used = ""

        self._session = None
        self._vision_session = None
        self._text_session = None
        self._tokenizer = None
        self._input_names: List[str] = []
        self._output_names: List[str] = []
        self._tag_prototypes: Optional[np.ndarray] = None

        # 缓存给合一双塔模型的极小占位输入
        self._dummy_input_ids = np.array([[101, 102]], dtype=np.int64)
        self._dummy_attention_mask = np.array([[1, 1]], dtype=np.int64)
        self._dummy_token_type_ids = np.zeros((1, 2), dtype=np.int64)
        self._dummy_pixel_values = np.zeros((1, 3, CLIP_IMAGE_SIZE, CLIP_IMAGE_SIZE), dtype=np.float32)

    def try_load(self) -> bool:
        """尝试从本地 model_dir 离线加载 ONNX 模型与分词器并预热 76 项中文视觉标签原型矩阵。"""
        if self.ready:
            return True

        onnx_candidates = [
            self.model_dir / "onnx" / "model_quantized.onnx",
            self.model_dir / "model_quantized.onnx",
            self.model_dir / "onnx" / "model.onnx",
            self.model_dir / "model.onnx",
        ]
        onnx_path = next((p for p in onnx_candidates if p.is_file() and p.stat().st_size > 1024), None)
        tokenizer_path = self.model_dir / "tokenizer.json"

        if onnx_path is None or not tokenizer_path.is_file():
            self.ready = False
            self.status_message = (
                f"本地离线模型文件未就绪，请将模型放置于 {self.model_dir} "
                f"(需包含 onnx/model_quantized.onnx 与 tokenizer.json)"
            )
            logger.warning(self.status_message)
            return False

        try:
            import onnxruntime as ort
            from tokenizers import Tokenizer

            tokenizer = Tokenizer.from_file(str(tokenizer_path))
            tokenizer.enable_truncation(max_length=MAX_TEXT_SEQ_LEN)
            tokenizer.enable_padding(pad_id=0, pad_token="[PAD]")

            sess_opts = ort.SessionOptions()
            sess_opts.intra_op_num_threads = self.omp_threads
            sess_opts.inter_op_num_threads = 1
            sess_opts.enable_cpu_mem_arena = False
            sess_opts.graph_optimization_level = ort.GraphOptimizationLevel.ORT_ENABLE_ALL

            sess = ort.InferenceSession(
                str(onnx_path),
                sess_options=sess_opts,
                providers=["CPUExecutionProvider"],
            )

            self._tokenizer = tokenizer
            self._session = sess
            self._input_names = [inp.name for inp in sess.get_inputs()]
            self._output_names = [out.name for out in sess.get_outputs()]
            self.onnx_file_used = onnx_path.name
            self.ready = True

            # 预编码全部 76 个中文写真视觉分类标签的多模板 Prompt Ensemble 原型向量
            self._tag_prototypes = self._build_taxonomy_prototypes()
            self.status_message = "ok"
            logger.info(
                "Chinese-CLIP 离线 ONNX 引擎加载完成: file=%s threads=%d inputs=%s outputs=%s tags=%d",
                onnx_path,
                self.omp_threads,
                self._input_names,
                self._output_names,
                len(VISUAL_TAXONOMY),
            )
            return True
        except Exception as exc:  # noqa: BLE001
            self.ready = False
            self.status_message = f"加载离线 ONNX 模型异常: {exc}"
            logger.exception("加载离线 ONNX 模型失败")
            return False

    def _resolve_output_name(self, preferred: str, fallback_substr: str) -> str:
        if preferred in self._output_names:
            return preferred
        for name in self._output_names:
            if fallback_substr in name:
                return name
        raise RuntimeError(f"ONNX 模型中未找到期望的输出张量 {preferred} (现有: {self._output_names})")

    def encode_texts(self, texts: Sequence[str], micro_batch: int = 16) -> np.ndarray:
        """将一批中文查询词按微批次编码为 [B, 512] L2 归一化 float32 语义向量（避免大 Batch 峰值内存冲高）。"""
        if not self.ready and not self.try_load():
            raise RuntimeError(self.status_message)
        if not texts:
            return np.zeros((0, EMBEDDING_DIM), dtype=np.float32)

        cleaned = [t.strip() if t and t.strip() else "写真图片" for t in texts]
        out_name = self._resolve_output_name("text_embeds", "text")
        chunks: List[np.ndarray] = []

        step = max(1, int(micro_batch))
        for start in range(0, len(cleaned), step):
            sub = cleaned[start : start + step]
            encodings = self._tokenizer.encode_batch(sub)

            input_ids = np.array([e.ids for e in encodings], dtype=np.int64)
            attention_mask = np.array([e.attention_mask for e in encodings], dtype=np.int64)
            token_type_ids = np.array([e.type_ids for e in encodings], dtype=np.int64)

            feeds: Dict[str, np.ndarray] = {}
            if "input_ids" in self._input_names:
                feeds["input_ids"] = input_ids
            if "attention_mask" in self._input_names:
                feeds["attention_mask"] = attention_mask
            if "token_type_ids" in self._input_names:
                feeds["token_type_ids"] = token_type_ids
            if "pixel_values" in self._input_names:
                feeds["pixel_values"] = self._dummy_pixel_values

            raw_embeds = self._session.run([out_name], feeds)[0]
            chunks.append(l2_normalize(raw_embeds))

        return np.concatenate(chunks, axis=0)

    def encode_pixel_batch(self, pixel_values: np.ndarray, micro_batch: int = 8) -> np.ndarray:
        """对预处理好的 [B, 3, 224, 224] 图像张量按微批次执行视觉塔推理并返回 [B, 512] L2 归一化向量。"""
        if not self.ready and not self.try_load():
            raise RuntimeError(self.status_message)
        if pixel_values.shape[0] == 0:
            return np.zeros((0, EMBEDDING_DIM), dtype=np.float32)

        out_name = self._resolve_output_name("image_embeds", "image")
        chunks: List[np.ndarray] = []
        step = max(1, int(micro_batch))

        for start in range(0, pixel_values.shape[0], step):
            sub_px = pixel_values[start : start + step]
            feeds: Dict[str, np.ndarray] = {"pixel_values": sub_px}
            if "input_ids" in self._input_names:
                feeds["input_ids"] = self._dummy_input_ids
            if "attention_mask" in self._input_names:
                feeds["attention_mask"] = self._dummy_attention_mask
            if "token_type_ids" in self._input_names:
                feeds["token_type_ids"] = self._dummy_token_type_ids

            raw_embeds = self._session.run([out_name], feeds)[0]
            chunks.append(l2_normalize(raw_embeds))

        return np.concatenate(chunks, axis=0)

    def encode_cache_images(
        self,
        rel_paths: Sequence[str],
        top_k_tags: int = 5,
        min_tag_score: float = 0.29,
    ) -> Tuple[List[Dict[str, object]], Dict[str, str]]:
        """
        批量读取 CACHE_ROOT 下的 WebP/PNG 缩略图，一次 Batch ONNX 前向推理同时输出：
        - 512 维 L2 归一化语义向量
        - 基于 76 项中文写真视觉分类原型的自动视觉标签
        """
        if not self.ready and not self.try_load():
            raise RuntimeError(self.status_message)

        valid_paths: List[str] = []
        tensors: List[np.ndarray] = []
        errors: Dict[str, str] = {}

        for rp in rel_paths:
            try:
                abs_path = resolve_safe_cache_path(self.cache_root, rp)
                with Image.open(abs_path) as im:
                    tensors.append(preprocess_pil_image(im))
                valid_paths.append(rp)
            except Exception as exc:  # noqa: BLE001
                errors[rp] = str(exc)

        if not tensors:
            return [], errors

        batch_pixels = np.stack(tensors, axis=0)
        embeds = self.encode_pixel_batch(batch_pixels)
        batch_tags = self.classify_embeddings(embeds, top_k=top_k_tags, min_score=min_tag_score)

        items: List[Dict[str, object]] = []
        for idx, rp in enumerate(valid_paths):
            items.append(
                {
                    "relPath": rp,
                    "embedding": embeds[idx].tolist(),
                    "tags": batch_tags[idx],
                }
            )
        return items, errors

    def classify_embeddings(
        self,
        embeds: np.ndarray,
        top_k: int = 5,
        min_score: float = 0.29,
    ) -> List[List[Dict[str, object]]]:
        if not self.ready and not self.try_load():
            raise RuntimeError(self.status_message)
        assert self._tag_prototypes is not None
        normed = l2_normalize(embeds)
        return classify_image_embeddings(
            normed,
            self._tag_prototypes,
            specs=VISUAL_TAXONOMY,
            top_k=top_k,
            min_score=min_score,
        )

    def _build_taxonomy_prototypes(self) -> np.ndarray:
        """编码每个视觉标签的多条中文描述并取均值归一化，形成鲁棒的标签语义原型矩阵 [76, 512]。"""
        all_prompts: List[str] = []
        slices: List[Tuple[int, int]] = []
        for spec in VISUAL_TAXONOMY:
            start = len(all_prompts)
            all_prompts.extend(spec.prompts)
            slices.append((start, len(all_prompts)))

        prompt_embeds = self.encode_texts(all_prompts)
        prototypes = np.zeros((len(VISUAL_TAXONOMY), EMBEDDING_DIM), dtype=np.float32)
        for idx, (st, ed) in enumerate(slices):
            mean_vec = np.mean(prompt_embeds[st:ed], axis=0, keepdims=True)
            prototypes[idx] = l2_normalize(mean_vec)[0]
        return prototypes

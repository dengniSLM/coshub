"""
CosHub 离线多模态 AI 视觉推理 Sidecar (FastAPI 服务入口)
仅监听容器内网供 coshub Go 主容器调用，100% 离线运行，零公网数据传输。
"""

from __future__ import annotations

import logging
import os
import time
from typing import Dict, List

import numpy as np
from fastapi import FastAPI, HTTPException
from pydantic import BaseModel, Field

from app.engine import EMBEDDING_DIM, ChineseClipOnnxEngine
from app.taxonomy import VISUAL_TAXONOMY

logging.basicConfig(
    level=logging.INFO,
    format="%(asctime)s [%(levelname)s] %(name)s: %(message)s",
)

MODEL_DIR = os.environ.get("AI_MODEL_DIR", "/app/cache/models/chinese-clip-vit-b16-int8")
CACHE_ROOT = os.environ.get("CACHE_ROOT", "/app/cache")
OMP_THREADS = int(os.environ.get("AI_OMP_THREADS", "3"))

engine = ChineseClipOnnxEngine(
    model_dir=MODEL_DIR,
    cache_root=CACHE_ROOT,
    omp_threads=OMP_THREADS,
)

app = FastAPI(title="CosHub Offline AI Worker", version="0.5.0")


@app.on_event("startup")
def on_startup() -> None:
    engine.try_load()


class EncodeTextRequest(BaseModel):
    texts: List[str] = Field(..., min_length=1, max_length=64)


class EncodeImagesRequest(BaseModel):
    relPaths: List[str] = Field(..., min_length=1, max_length=64)
    topKTags: int = Field(default=6, ge=1, le=20)
    minTagScore: float = Field(default=0.245, ge=0.1, le=0.95)


class ClassifyEmbeddingsRequest(BaseModel):
    embeddings: List[List[float]] = Field(..., min_length=1, max_length=512)
    topKTags: int = Field(default=6, ge=1, le=20)
    minTagScore: float = Field(default=0.245, ge=0.1, le=0.95)


@app.get("/health")
def get_health() -> Dict[str, object]:
    if not engine.ready:
        engine.try_load()
    return {
        "status": "ok" if engine.ready else "model_missing",
        "ready": engine.ready,
        "message": engine.status_message,
        "modelName": engine.model_name,
        "onnxFile": engine.onnx_file_used,
        "modelDir": str(engine.model_dir),
        "embeddingDim": EMBEDDING_DIM,
        "taxonomySize": len(VISUAL_TAXONOMY),
        "ompThreads": engine.omp_threads,
    }


@app.get("/v1/taxonomy")
def get_taxonomy() -> Dict[str, object]:
    return {
        "total": len(VISUAL_TAXONOMY),
        "items": [
            {"name": spec.name, "category": spec.category}
            for spec in VISUAL_TAXONOMY
        ],
    }


@app.post("/v1/encode/text")
def post_encode_text(req: EncodeTextRequest) -> Dict[str, object]:
    t0 = time.perf_counter()
    try:
        embeds = engine.encode_texts(req.texts)
    except RuntimeError as exc:
        raise HTTPException(status_code=503, detail=str(exc)) from exc

    return {
        "dimension": EMBEDDING_DIM,
        "embeddings": embeds.tolist(),
        "durationMs": round((time.perf_counter() - t0) * 1000, 2),
    }


@app.post("/v1/encode/images")
def post_encode_images(req: EncodeImagesRequest) -> Dict[str, object]:
    t0 = time.perf_counter()
    try:
        items, errors = engine.encode_cache_images(
            req.relPaths,
            top_k_tags=req.topKTags,
            min_tag_score=req.minTagScore,
        )
    except RuntimeError as exc:
        raise HTTPException(status_code=503, detail=str(exc)) from exc

    return {
        "dimension": EMBEDDING_DIM,
        "items": items,
        "errors": errors,
        "durationMs": round((time.perf_counter() - t0) * 1000, 2),
    }


@app.post("/v1/classify/embeddings")
def post_classify_embeddings(req: ClassifyEmbeddingsRequest) -> Dict[str, object]:
    t0 = time.perf_counter()
    arr = np.asarray(req.embeddings, dtype=np.float32)
    if arr.ndim != 2 or arr.shape[1] != EMBEDDING_DIM:
        raise HTTPException(status_code=400, detail=f"期望 [B, {EMBEDDING_DIM}] 维度的向量矩阵")
    try:
        tags = engine.classify_embeddings(arr, top_k=req.topKTags, min_score=req.minTagScore)
    except RuntimeError as exc:
        raise HTTPException(status_code=503, detail=str(exc)) from exc

    return {
        "tags": tags,
        "durationMs": round((time.perf_counter() - t0) * 1000, 2),
    }

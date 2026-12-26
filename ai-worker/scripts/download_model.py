#!/usr/bin/env python3
"""
一键预拉取并校验 Chinese-CLIP ViT-B/16 INT8 离线 ONNX 模型权重脚本。
部署前将模型固化到持久化目录 (如 /volume1/Develop/coshub/cache/models/chinese-clip-vit-b16-int8)，
部署后 coshub-ai 容器全程 100% 纯离线断网运行。
"""

from __future__ import annotations

import argparse
import os
import shutil
import sys
import urllib.request
from pathlib import Path

DEFAULT_REPO = "Xenova/chinese-clip-vit-base-patch16"
REQUIRED_FILES = [
    ("config.json", 200),
    ("preprocessor_config.json", 200),
    ("tokenizer.json", 100_000),
    ("tokenizer_config.json", 200),
    ("special_tokens_map.json", 50),
    ("vocab.txt", 50_000),
    ("onnx/model_quantized.onnx", 100_000_000),
]


def download_file(url: str, dst: Path, min_bytes: int) -> None:
    if dst.is_file() and dst.stat().st_size >= min_bytes:
        print(f"  [已就绪] {dst} ({dst.stat().st_size:,} bytes)")
        return

    dst.parent.mkdir(parents=True, exist_ok=True)
    tmp = dst.with_suffix(dst.suffix + ".part")
    print(f"  [下载中] {url} -> {dst} ...")
    req = urllib.request.Request(url, headers={"User-Agent": "coshub-model-fetcher/0.5"})
    with urllib.request.urlopen(req, timeout=120) as resp, open(tmp, "wb") as out:
        shutil.copyfileobj(resp, out)

    size = tmp.stat().st_size
    if size < min_bytes:
        tmp.unlink(missing_ok=True)
        raise RuntimeError(f"下载文件体积异常 ({size} < {min_bytes}): {url}")
    tmp.replace(dst)
    print(f"  [完成]   {dst.name} ({size:,} bytes)")


def main() -> int:
    parser = argparse.ArgumentParser(description="预拉取 Chinese-CLIP ViT-B/16 INT8 离线 ONNX 模型")
    parser.add_argument(
        "--model-dir",
        default=os.environ.get("AI_MODEL_DIR", "./cache/models/chinese-clip-vit-b16-int8"),
        help="模型本地持久化目录",
    )
    parser.add_argument(
        "--base-url",
        default=os.environ.get("HF_ENDPOINT", "https://huggingface.co").rstrip("/"),
        help="HuggingFace 源站或镜像地址",
    )
    args = parser.parse_args()

    target_dir = Path(args.model_dir)
    print(f"==> 准备离线多模态模型目录: {target_dir}")
    for rel_path, min_size in REQUIRED_FILES:
        url = f"{args.base_url}/{DEFAULT_REPO}/resolve/main/{rel_path}"
        download_file(url, target_dir / rel_path, min_size)
    print("==> 离线模型全部校验通过！")
    return 0


if __name__ == "__main__":
    sys.exit(main())

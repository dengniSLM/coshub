from __future__ import annotations

import tempfile
import unittest
from pathlib import Path

import numpy as np

from app.taxonomy import VISUAL_TAXONOMY, classify_image_embeddings


class TestVisualTaxonomyAndClassifier(unittest.TestCase):
    def test_taxonomy_uniqueness_and_categories(self) -> None:
        self.assertGreaterEqual(len(VISUAL_TAXONOMY), 70)
        names = [spec.name for spec in VISUAL_TAXONOMY]
        self.assertEqual(len(names), len(set(names)), "视觉标签名必须全局唯一")
        allowed_cats = {"outfit", "detail", "hair", "scene"}
        for spec in VISUAL_TAXONOMY:
            self.assertIn(spec.category, allowed_cats)
            self.assertGreaterEqual(len(spec.prompts), 2)

    def test_zero_shot_classifier_ranking_and_adaptive_threshold(self) -> None:
        rng = np.random.default_rng(42)
        num_tags = len(VISUAL_TAXONOMY)
        raw_protos = rng.normal(size=(num_tags, 512)).astype(np.float32)
        protos = raw_protos / np.linalg.norm(raw_protos, axis=1, keepdims=True)

        # 构造一张高度贴近第 0 个标签 ("女仆装") 与第 26 个标签 ("黑丝") 的测试图片向量
        target_vec = 0.75 * protos[0] + 0.65 * protos[26]
        target_vec = target_vec / np.linalg.norm(target_vec)

        # 构造一张完全随机低相似度的背景噪声向量
        noise_vec = rng.normal(size=(512,)).astype(np.float32)
        noise_vec = noise_vec / np.linalg.norm(noise_vec)

        batch = np.stack([target_vec, noise_vec], axis=0)
        classified = classify_image_embeddings(batch, protos, top_k=5, min_score=0.25)

        self.assertEqual(len(classified), 2)
        top_names = [item["name"] for item in classified[0]]
        self.assertIn(VISUAL_TAXONOMY[0].name, top_names)
        self.assertIn(VISUAL_TAXONOMY[26].name, top_names)
        self.assertEqual(classified[1], [], "纯随机正交向量不应产生误标")

    def test_safe_cache_path_guard(self) -> None:
        # 仅在安装有 Pillow 的环境中测试 engine.resolve_safe_cache_path；否则独立验证路径逻辑
        try:
            from PIL import Image
            from app.engine import CLIP_IMAGE_SIZE, preprocess_pil_image, resolve_safe_cache_path
        except ImportError:
            self.skipTest("当前宿主机未安装 Pillow，跳过 PIL 预处理单测")
            return

        with tempfile.TemporaryDirectory() as tmp:
            root = Path(tmp)
            safe = resolve_safe_cache_path(root, "thumbs/ab/cd/test.webp")
            self.assertTrue(str(safe).startswith(str(root.resolve())))
            with self.assertRaises(ValueError):
                resolve_safe_cache_path(root, "../../etc/passwd")

            im = Image.new("RGBA", (600, 800), (200, 80, 100, 128))
            tensor = preprocess_pil_image(im)
            self.assertEqual(tensor.shape, (3, CLIP_IMAGE_SIZE, CLIP_IMAGE_SIZE))
            self.assertEqual(tensor.dtype, np.float32)


if __name__ == "__main__":
    unittest.main()

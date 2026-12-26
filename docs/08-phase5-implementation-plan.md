# CosHub 第四阶段后演进：第五阶段（Phase 5 · `v0.5.0`）纯内网离线 AI 视觉增强实施计划

> 本文档制定 **Phase 5（`v0.5.0`）** 的工程架构与分步实施路线，目标是在**纯内网零公网泄露、零公共 PostgreSQL 容器侵入、零 HDD 源盘额外唤醒**的前提下，为绿联 NAS `DXP4800PLUS` 上的 `14.4 万+` 张写真与视频解锁 **中文自然语言以文搜图**、**跨套图相似构图神图推荐** 与 **离线 AI 视觉元素自动打标** 三大能力。

---

## 一、绿联 NAS 实测硬件约束与核心架构决策

1. **硬件算力与数据源选型（零 HDD 源盘打扰）**：
   - 绿联 `DXP4800PLUS` 搭载 `Intel(R) Pentium(R) Gold 8505`（Alder Lake 6 线程），实测原生支持 **`AVX2` + `AVX_VNNI`（Intel DL Boost INT8 神经网络点积加速）+ `FMA`**，空闲可用内存约 `23 GiB`。
   - 所有视觉推理统一读取本地 SSD bcache 加速卷 `/volume1/Develop/coshub/cache/thumbs/` 中已就绪的 `143,919` 张 `480px WebP` L1 缩略图（单张仅 ~`30 KB`），**完全无需读取 `/home/dengniSLM/Cosplay` 源盘中的 20MB 原图**。

2. **多模态模型与轻量 Sidecar 解耦架构（`coshub` + `coshub-ai`）**：
   - 采用主从双容器解耦：新增独立推理 Sidecar `coshub-ai`（`Python 3.11` + `onnxruntime` + `tokenizers` + `Pillow` + `FastAPI`，**无臃肿 PyTorch 依赖**），容器镜像轻量且限制 CPU 线程占用，即使 `coshub-ai` 停止或升级，主画廊看图、视频流与解压功能 100% 不受影响。
   - 模型选用 **`Chinese-CLIP ViT-B/16 INT8`（`Xenova/chinese-clip-vit-base-patch16` 量化 ONNX，`~191 MB`）**，模型权重持久化固化于 `/volume1/Develop/coshub/cache/models/`，运行期 **100% 纯离线断网可用**：
     - **一次视觉前向推理，三项能力复用**：每张图片仅需提取一次 `512` 维 L2 归一化多模态向量，即可同时支撑 **中文自然语言语义检索**、**以图搜相似构图**，以及与预编码的 **80+ 中文写真视觉分类原型矩阵（Prompt Ensemble）** 点积生成高置信度中文视觉标签（且后续扩充标签词典时，全库 14.4 万张存量向量可在 `< 200ms` 内免重跑神经网络即时重算标签）。

3. **零 `pgvector` 侵入的高性能向量存储与检索**：
   - 为保护宿主机多服务共用的 `postgres:17.5` 容器稳定性，无需改装或重启公共 PG 容器：
     - **持久化层**：PostgreSQL `media_embeddings` 表采用原生 `BYTEA` 存储 `512` 维对称 `int8` 量化向量（单条仅 `512 Bytes`，14.4 万张仅占 `~74 MB` 磁盘）；
     - **检索计算层**：Go 主服务在内存中维护连续扁平 `[]int8` 向量矩阵（14.4 万条仅占 `~74 MB` RAM），多协程分片余弦点积扫描全库 100% 精确 Top-K 耗时 **`< 10 ms`**。

4. **两阶段渐进式智能后台索引 & 三态标签隔离（`manual` / `ai` / `rejected`）**：
   - **Stage 1（代表帧优先通道）**：优先索引全库 `3,399` 套作品的封面与 5 帧均匀抽样代表图（约 10~15 分钟即可点亮全库 100% 套图的 AI 视觉标签与套图级以文搜图）；
   - **Stage 2（全量单图静默巡航）**：后台空闲时自动批量索引其余单图（遇到目录扫描或双层归档解压自动退避让路）；
   - **标签三态隔离**：`album_tags` 扩展 `source`（`'manual'` 手工标签 / `'ai'` 自动视觉标签 / `'rejected'` 用户显式剔除黑名单）与 `confidence`，手工编辑绝不误删 AI 标签，用户剔除的误标词重算时永不回弹。

---

## 二、阶段子任务拆解（`P5-1` ~ `P5-4`）

### P5-1：离线多模态 AI 推理 Sidecar (`coshub-ai`) 与 Go 内存极速向量索引底座
- **核心交付项**：
  1. 归档本实施计划 `docs/08-phase5-implementation-plan.md` 并同步更新 `AGENTS.md` 与 `README.md`。
  2. 构建 `ai-worker/` 离线推理服务：
     - ONNX Runtime INT8 双塔推理引擎（图像 `224x224` 标准预处理 + 中文 RoBERTa WordPiece 分词文本编码）；
     - 内置 80+ 个针对 Cosplay / 写真定制的四大维度中文视觉分类词典（`服饰风格`、`穿搭细节`、`发型发色`、`场景光影`）与多模板 Prompt Ensemble 零样本分类器；
     - 幂等模型预置与校验脚本 `download_model.py` + 遵循 `user: "1000:10"` 的 `ai-worker/Dockerfile`。
  3. 数据库迁移 `006_ai_visual_search.sql`（新增 `media_embeddings` 表、扩展 `album_tags.source` 与 `confidence`）及存量标签查询/编辑兼容升级。
  4. Go `internal/ai/` 引擎底座：`512` 维 `float32 <-> int8` 对称量化器、连续内存扁平 `VectorIndex`（并发 Top-K 单图检索、套图多帧峰值加权聚合检索、跨套图 `excludeAlbumId` 过滤）与 `coshub-ai` HTTP 客户端。

---

### P5-2：两阶段智能后台索引调度器、套图 AI 视觉标签聚合与语义检索 REST API
- **核心交付项**：
  1. 实现后台渐进式 `ai.Coordinator` 调度器：
     - 启动时从 `media_embeddings` 秒级流式预热内存 `VectorIndex`；
     - 自动按 **Stage 1（套图封面+代表帧）➔ Stage 2（全库剩余单图）** 顺序调度 `coshub-ai` 批量提取向量，在扫描/解压繁忙时自动让路，支持随时暂停/恢复；
     - 多帧投票聚合生成套图级 `source = 'ai'` 视觉标签，并支持**基于存量向量毫秒级全库免推理重算 AI 标签**。
  2. 暴露全套 AI API 端点：
     - `GET /api/v1/ai/status`（Sidecar 健康度、模型信息、Stage 1/Stage 2 向量化进度、速率与 ETA）；
     - `POST /api/v1/ai/index/control`（启动 / 暂停 / 仅跑代表帧 / 免推理重算全库 AI 标签）；
     - `GET /api/v1/ai/search`（中文自然语言以文搜单图 & 搜套图，支持混合关键词/Coser 过滤）；
     - `GET /api/v1/media/{id}/similar`（基于指定图片视觉向量的相似构图神图推荐，支持 `crossAlbumOnly=true`）；
     - `POST /api/v1/albums/{id}/ai-tags`（一键将 AI 标签转正为手工标签或剔除拉黑误标词）。

---

### P5-3：全站前端 AI 交互集成（自然语言以文搜图、灯箱「相似神图 `M`」、AI 标签徽章与治理看板）
- **核心交付项**：
  1. **自然语言以文搜图视图与入口**：
     - 在探索首页、`Cmd/Ctrl + K` 全局命令面板与作品库中集成「AI 语义搜图」模式（内置灵感词条如 `海边 逆光 白裙`、`黑丝 女仆 室内`、`汉服 古风`、`赛博 霓虹`），支持「匹配神图瀑布流（带相似度徽章）」与「高匹配套图」双视图切换。
  2. **灯箱阅读器「相似构图推荐」抽屉（快捷键 `M`）**：
     - 看图时一键呼出跨 Coser、跨套图相似构图/色调/穿搭神图抽屉，点击即刻无缝穿梭挖宝。
  3. **AI 视觉标签差异化展示与策展微调**：
     - 套图详情页与探索标签墙用专属星标样式区分 `AI 视觉标签` 与 `手工标签`，支持点击一键转正或 `×` 剔除误标。
  4. **维护中心「离线 AI 视觉引擎」看板**：
     - 可视化监控 `coshub-ai` 引擎状态、代表帧与全量单图双进度条、吞吐速率/预计完成时间，以及一键启停和重算标签控制。

---

### P5-4：离线模型预置、`v0.5.0` 双容器上线绿联 NAS 与 `14.4 万` 生产库真机验收
- **核心交付项**：
  1. 将 `Chinese-CLIP ViT-B/16 INT8` 离线模型包预置并固化至绿联 NAS `/volume1/Develop/coshub/cache/models/`，开启纯离线模式（零外网连接）。
  2. 更新 `deploy/docker-compose.yml` 与 `deploy-nas.sh`（编排 `coshub` `v0.5.0` + `coshub-ai` Sidecar，严格遵守 `user: "1000:10"` `ugacl` 权限与 CPU 线程限制）。
  3. 推送上线绿联 NAS `192.168.9.6:38095`，完成 Stage 1 全库套图代表帧极速向量化与自动视觉打标实测、中文自然语言以文搜图与相似神图真机验收，并同步运维台账。

# CosHub

> 专为绿联 NAS（`DXP4800PLUS`）打造的个人私有 Cosplay 写真与视频媒体库应用。

## 一、项目背景与定位

**CosHub** 用于索引、管理并流畅浏览存放在 NAS `/home/dengniSLM/Cosplay` 目录下的海量 Cosplay 套图与视频资源（当前规模约 `2.9 TB`、`14.1 万+` 张高清图片、`2700+` 个视频及 `430+` 个未解压双层归档包）。

### 核心特性一览

- **多目录结构智能适配**：自动从多样化的目录层级中剥离前缀编号、提取 Coser 主名与括号别名、穿透年份/合集分类夹定位真实作品套图，并将套图内的 `正片 / 自拍 / SP / 原片` 聚合为作品内部子分组 Tab，同时支持 UI 手工微调且重扫不覆盖。
- **按 Coser 分组 & 按主题秒搜**：基于 PostgreSQL `pg_trgm` 三元组索引，支持按 Coser 名、别名、作品期号、套图主题、角色名毫秒级检索与多维筛选。
- **双模式沉浸看图 + 全格式流式视频**：
  - 全站支持**原比例零裁切瀑布流（Masonry）与 `3:4` 海报网格**一键切换、桌面端**双页并排跨页画册模式（`P`）**、跨套图无缝连读与 `3s/5s/8s` 自动幻灯片；
  - 套图卡片支持鼠标悬停擦除 5 帧快览与手机端帧切换，灯箱支持按需解析原片相机/镜头 **EXIF 拍摄参数（`I`）**；
  - 独立**「视频馆」**聚合频道支持跨套图单视频检索、多视频选集抽屉、AB 区间循环、手机端长按 `2x` 倍速与双击 `±10s` 快进，以及 FFmpeg VAAPI 实时转码视频任意时间点拖拽跳播。
- **全能检索、精选策展与隐私防护**：
  - **全局 `Cmd/Ctrl + K` 命令面板**与热门角色/题材漫游标签墙；
  - **三级收藏 + 自定义精选画册（Playlists）**：支持跨 Coser 组建无限个专题画册/播单、多选批量收藏、二级子模特合集独立拆分为正式 Coser 以及零临时文件流式 **ZIP 原图打包下载**；
  - **心血元数据 JSON 备份恢复与轻量隐私护盾**：支持相对路径锚定的全量个性化数据 JSON 导入/导出与 `cache/backups/` 自动滚动快照；支持 `` ` `` / 双击 `Esc` **老板键毛玻璃遮罩**与可选 **4 位数字访客 PIN 门禁**。
- **深度媒体库治理与双层归档引擎**：
  - 支持未解压归档**免解压 1 秒列目录预览**、密码本命中热度排序、待补密包一键批量重入队与最大 3 路并发双层沙箱自动解压（含 10% 低磁盘空间保护）；
  - 提供**衍生缓存卷 L1/L2 可视化监控与 LRU 定额瘦身**、**套图规格完整性体检**、**套图指纹 + `64-bit dHash` 视觉感知哈希双层查重**以及**后台定时静默增量巡检**。

---

## 二、技术栈与运行环境

| 模块 | 选型方案 | 说明 |
| --- | --- | --- |
| **后端服务** | Go `1.23+` (`Chi` + `pgx/v5`) | 高并发文件树扫描、自然排序、HTTP Range 流媒体与单二进制静态前端托管 |
| **媒体处理** | `libvips` (`govips`) + `FFmpeg` + `7zz` | 极速低内存 WebP 双级缩略图生成、Intel VAAPI 核显视频抽帧/转码、归档文件头嗅探 |
| **前端应用** | Vue 3 + TypeScript + Vite + Tailwind CSS | 虚拟滚动列表、灯箱/条漫双模阅读器、Pinia 状态管理、PWA 移动端适配 |
| **离线 AI 引擎** | `Chinese-CLIP ViT-B/16 INT8` (`onnxruntime`) | 独立内网 Sidecar `coshub-ai`，读取本地 L1 缩略图实现中文以文搜图、相似构图推荐与 76 项中文视觉打标 |
| **数据存储** | PostgreSQL `17.5` (`pg_trgm` + `BYTEA` 向量) | 复用 NAS 公共 PG 容器（`host.docker.internal:43637`），结合 Go 进程内 74MB 连续内存向量搜索引擎 |
| **部署形态** | Docker Compose (`linux/amd64` 双容器) | 部署于 `/volume1/Develop/coshub`，遵循绿联 `ugacl` 规范（`user: "1000:10"`），端口 `38095` |

---

## 三、目录结构与交付状态

当前已完成 **Phase 1（MVP 核心看图与扫描链路）**、**Phase 2（`v0.2.0` 三级收藏精选墙、阅读进度记忆、随机探索与推广垃圾清理）**、**Phase 3（`v0.3.0` 三槽位跟手丝滑横向滑动画轨、密码本管理与双层加密归档自动解压入库）**、**Phase 4（`v0.4.0` 原比例瀑布流、双页跨页画册、`Cmd+K` 全局命令面板、自定义精选画册、独立视频馆与转码拖拽、缓存 LRU/完整性体检/`dHash` 查重、定时巡检/元数据备份与隐私护盾）** 与 **Phase 5（`v0.5.0` 纯内网离线 Chinese-CLIP 视觉引擎：中文自然语言以文搜图、相似构图神图推荐、两阶段渐进向量化与 76 项中文视觉自动打标）**，生产实例运行于绿联 NAS 内网高位端口 `http://192.168.9.6:38095`：

```text
coshub/
├── README.md                                        # 项目总览与导航（本文档）
├── AGENTS.md                                        # AI 协作规范（Issue -> Worktree -> PR 流程与 NAS 红线）
├── .gitignore                                       # 独立仓库 Git 忽略规则
├── docs/                                            # 设计与技术文档中心
│   ├── 01-product-and-ux.md                         # 产品功能与双端（PC + 手机）交互设计
│   ├── 02-directory-parser-and-media-pipeline.md    # 多目录解析引擎、媒体缓存管道与二期解压设计
│   ├── 03-architecture-database-and-api.md          # 系统架构、PostgreSQL 表结构、API 与部署路线图
│   ├── 04-phase1-implementation-plan.md             # 第一阶段（Phase 1 MVP）7 个子任务细化实施计划
│   ├── 05-phase2-implementation-plan.md             # 第二阶段（Phase 2 个性化体验）6 个子任务细化实施计划
│   ├── 06-phase3-implementation-plan.md             # 第三阶段（Phase 3 丝滑滑动与双层自动解压）5 个子任务实施计划
│   ├── 07-phase4-implementation-plan.md             # 第四阶段（Phase 4 视觉漫游、策展检索与深度治理）6 个子任务实施计划
│   └── 08-phase5-implementation-plan.md             # 第五阶段（Phase 5 离线 AI 视觉增强：以文搜图/相似推荐/自动打标）4 个子任务实施计划
├── ai-worker/                                       # 独立离线多模态 AI 推理 Sidecar (Python ONNX Runtime)
│   ├── Dockerfile                                   # 轻量无 PyTorch 依赖镜像（遵循 user 1000:10）
│   ├── app/                                         # Chinese-CLIP 双塔推理与 76 项中文写真分类词典
│   └── scripts/download_model.py                    # 离线模型权重预拉取与体积校验脚本
├── backend/                                         # Go 1.23 后端工程目录
│   ├── cmd/coshub/main.go                           # 服务启动入口与内置 -healthcheck 探针
│   ├── internal/
│   │   ├── config/                                  # 环境变量与运行配置（默认高位端口 38095）
│   │   ├── scanner/                                 # 多目录启发式扫描器、魔数嗅探与单 Coser 定向增量同步
│   │   ├── archive/                                 # 双层防重名隔离沙箱解压、垃圾直删、删源包与后台串行队列
│   │   ├── media/                                   # libvips 双级 WebP 缓存与 FFmpeg 视频管道
│   │   ├── store/                                   # PostgreSQL 数据访问层、三级收藏、密码本、战报与迁移
│   │   └── api/                                     # REST API 路由与静态资源 SPA 托管
│   └── go.mod
├── web/                                             # Vue 3 + TypeScript 前端工程目录
│   ├── public/                                      # PWA 图标与 manifest.webmanifest
│   ├── src/
│   │   ├── views/                                   # 探索首页、Coser 馆、作品库、精选收藏中心、维护中心
│   │   ├── components/reader/                       # 灯箱看图器（缩放/手势/视频连播）、条漫连续流阅读器
│   │   └── api/                                     # 前端接口封装与类型定义
│   └── package.json
└── deploy/                                          # 容器构建与绿联 NAS 部署编排
    ├── Dockerfile                                   # 多阶段构建（前端构建 + Go/libvips/FFmpeg/7zz 运行镜像）
    ├── docker-compose.yml                           # 绿联 NAS 生产编排（user 1000:10 + Intel VAAPI 核显直通）
    ├── .env.example                                 # 环境变量模板（不含真实密码）
    └── scripts/deploy-nas.sh                        # 跨架构构建与一键流式推送部署脚本
```

---

## 四、设计文档阅读导航

1. **[01 - 产品功能与双端交互设计](./docs/01-product-and-ux.md)**：页面信息架构、阅读器双模式、三级收藏、浏览进度、随机探索与 PC/手机手势快捷键规范。
2. **[02 - 多目录解析引擎与媒体管道设计](./docs/02-directory-parser-and-media-pipeline.md)**：针对真实目录样本的自适应解析算法、双级图片缓存策略、FFmpeg 核显转码及双层压缩包预留方案。
3. **[03 - 系统架构、数据库表结构与部署路线图](./docs/03-architecture-database-and-api.md)**：整体架构拓扑、PostgreSQL 完整表设计、核心 API 定义、绿联 NAS 容器权限配置与四阶段实施计划。
4. **[04 - 第一阶段（Phase 1 MVP）细化实施计划](./docs/04-phase1-implementation-plan.md)**：`P1-1` ~ `P1-7` 实施拆解记录。
5. **[05 - 第二阶段（Phase 2 个性化体验与文件治理）细化实施计划](./docs/05-phase2-implementation-plan.md)**：`P2-1` ~ `P2-6` 实施拆解记录。
6. **[06 - 第三阶段（Phase 3 丝滑跟手滑动与双层加密归档自动解压）细化实施计划](./docs/06-phase3-implementation-plan.md)**：`P3-1` ~ `P3-5` 实施拆解记录。
7. **[07 - 第四阶段（Phase 4 视觉沉浸漫游、全能策展检索与深度媒体库治理）细化实施计划](./docs/07-phase4-implementation-plan.md)**：`P4-1` ~ `P4-6` 实施拆解记录。
8. **[08 - 第五阶段（Phase 5 纯内网离线 AI 视觉增强）细化实施计划](./docs/08-phase5-implementation-plan.md)**：`P5-1` ~ `P5-4` 实施拆解记录。

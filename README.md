# CosHub

> 专为绿联 NAS（`DXP4800PLUS`）打造的个人私有 Cosplay 写真与视频媒体库应用。

## 一、项目背景与定位

**CosHub** 用于索引、管理并流畅浏览存放在 NAS `/home/dengniSLM/Cosplay` 目录下的海量 Cosplay 套图与视频资源（当前规模约 `2.9 TB`、`14.1 万+` 张高清图片、`2700+` 个视频及 `430+` 个未解压双层归档包）。

### 核心特性一览

- **多目录结构智能适配**：自动从多样化的目录层级中剥离前缀编号、提取 Coser 主名与括号别名、穿透年份/合集分类夹定位真实作品套图，并将套图内的 `正片 / 自拍 / SP / 原片` 聚合为作品内部子分组 Tab，同时支持 UI 手工微调且重扫不覆盖。
- **按 Coser 分组 & 按主题秒搜**：基于 PostgreSQL `pg_trgm` 三元组索引，支持按 Coser 名、别名、作品期号、套图主题、角色名毫秒级检索与多维筛选。
- **双模式沉浸看图 + 全格式流式视频**：
  - 套图内支持**网格缩略图挑图**，阅读时可一键切换**「相册灯箱翻页/缩放模式」**与**「条漫式纵向连续长图流」**；
  - **缩略图 + 高清预览图**双级 WebP 缓存加速（独立存储不污染源目录，随时一键切 4K 原图）；
  - 视频默认 **HTTP 206 Range 原码直出秒播**，针对浏览器不支持的 `wmv / mts / avi` 等格式自动调用 NAS Intel 核显（`/dev/dri` VAAPI）按需转码播放。
- **个性化看图体验**：
  - **三级收藏体系**：收藏 Coser、收藏整套作品、收藏单张精选神图/视频（汇聚成专属“精选墙”）；
  - **自定义封面与头像**：看图时一键设为套图封面或 Coser 头像；
  - **浏览足迹与进度记忆**：自动记录已读/未读状态、上次阅读到的图片页码及视频播放进度；
  - **随机探索模式**：支持首页“随便看看 / 随机抽一套作品 / 随机精选瀑布流”。
- **双端自适应 & 内网极简直连**：响应式 Web + PWA 手机主屏沉浸体验，电脑端键盘快捷键与手机触屏手势兼顾；仅限家庭局域网与 WireGuard 内网免登录直连，打开即看。
- **归档识别与文件治理**：自动过滤并支持一键清理包内 `.url / .txt` 推广垃圾文件；一期通过文件头魔数识别无后缀加密压缩包建立「待解压清单」，二期无缝扩展「密码本 + 双层压缩包自动解压队列」。

---

## 二、技术栈与运行环境

| 模块 | 选型方案 | 说明 |
| --- | --- | --- |
| **后端服务** | Go `1.23+` (`Chi` + `pgx/v5`) | 高并发文件树扫描、自然排序、HTTP Range 流媒体与单二进制静态前端托管 |
| **媒体处理** | `libvips` (`govips`) + `FFmpeg` + `7zz` | 极速低内存 WebP 双级缩略图生成、Intel VAAPI 核显视频抽帧/转码、归档文件头嗅探 |
| **前端应用** | Vue 3 + TypeScript + Vite + Tailwind CSS | 虚拟滚动列表、灯箱/条漫双模阅读器、Pinia 状态管理、PWA 移动端适配 |
| **数据存储** | PostgreSQL `17.5` (`pg_trgm`) | 复用 NAS 现有公共 PG 容器（`host.docker.internal:43637`，独立 `coshub` 库） |
| **部署形态** | Docker Compose (`linux/amd64`) | 部署于 `/volume1/Develop/coshub`，遵循绿联 `ugacl` 规范（`user: "1000:10"`），端口 `38095` |

---

## 三、目录结构与交付状态

当前已完成 **Phase 1（MVP 核心看图与扫描链路）**、**Phase 2（`v0.2.0` 三级收藏精选墙、阅读进度记忆、随机探索与推广垃圾清理）** 与 **Phase 3（`v0.3.0` 三槽位跟手丝滑横向滑动画轨、密码本管理与双层加密归档自动解压入库）**，生产实例运行于绿联 NAS 内网高位端口 `http://192.168.9.6:38095`：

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
│   └── 07-phase4-implementation-plan.md             # 第四阶段（Phase 4 视觉漫游、策展检索与深度治理）6 个子任务实施计划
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

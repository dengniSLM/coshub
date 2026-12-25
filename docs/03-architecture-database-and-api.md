# 03 - 系统架构、PostgreSQL 表结构、API 与部署路线图

本文档定义 **CosHub** 的整体容器架构、PostgreSQL 17.5 数据库 Schema、核心 RESTful API 规范、绿联 NAS (`DXP4800PLUS`) 专属容器权限配置，以及分阶段开发实施路线图。

---

## 一、整体系统架构拓扑

CosHub 采用 **前后端单容器一体化打包 + 复用宿主机公共 PostgreSQL 17.5** 的轻量高内聚架构，仅监听家庭内网端口（规划为 `38095`），不暴露任何公网入口。

```mermaid
flowchart TB
    subgraph Clients["访问终端（仅限内网 192.168.9.x 与 WireGuard 192.168.19.x）"]
        PC["💻 电脑浏览器 / 绿联桌面网页快捷入口"]
        Mobile["📱 手机浏览器 / 主屏幕沉浸 PWA"]
    end

    subgraph NAS["绿联 NAS (DXP4800PLUS · 192.168.9.6 · linux/amd64)"]
        subgraph CosHubContainer["Docker 容器: coshub (:38095, user 1000:10)"]
            WebStatic["内置 Vue 3 静态前端资源"]
            GoAPI["Go 核心服务 (Chi Router)"]
            Scanner["多目录启发式扫描器 & 魔数嗅探"]
            ImgPipe["libvips 双级 WebP 图片管道"]
            VidPipe["FFmpeg 视频抽帧 & VAAPI 硬件转码"]
            ArchQueue["[二期] 7zz/unrar 双层密码解压队列"]

            GoAPI --> WebStatic
            GoAPI --> Scanner
            GoAPI --> ImgPipe
            GoAPI --> VidPipe
            GoAPI -.-> ArchQueue
        end

        PG[("公共容器: postgres:17.5<br>host.docker.internal:43637<br>独立数据库: coshub")]
        GPU["Intel UHD 核显<br>/dev/dri/renderD128"]
        SourceVol[("源媒体目录<br>/home/dengniSLM/Cosplay<br>(2.9TB Btrfs + ugacl)")]
        CacheVol[("独立衍生缓存卷<br>/volume1/Develop/coshub/cache<br>(RAID1 + 双 NVMe SSD bcache)")]
    end

    PC -- "HTTP (:38095) 免登录直连" --> GoAPI
    Mobile -- "HTTP (:38095) 免登录直连" --> GoAPI
    GoAPI -- "pgx 连接池" --> PG
    Scanner -- "扫描读取 / 可选清理广告" --> SourceVol
    GoAPI -- "原图 & HTTP 206 Range 视频直出" --> SourceVol
    ImgPipe -- "读写 thumb & preview WebP" --> CacheVol
    VidPipe -- "调用核显硬解硬编" --> GPU
    ArchQueue -. "二期原地/同卷解压" .-> SourceVol
```

---

## 二、PostgreSQL 17.5 数据库表结构设计

复用 NAS 现有 `postgres:17.5` 容器（端口 `43637`），创建独立用户 `coshub` 与数据库 `coshub`，启用 `pg_trgm` 扩展以支持中英日混合字符串的极速模糊检索。

### 1. 初始化扩展
```sql
CREATE EXTENSION IF NOT EXISTS pg_trgm;
```

### 2. 核心业务表清单

```sql
-- 1. Coser 主表
CREATE TABLE cosers (
    id                  BIGSERIAL PRIMARY KEY,
    dir_name            TEXT NOT NULL UNIQUE,           -- 对应的一级目录名（或手动提拔的相对路径标识）
    code_prefix         TEXT NOT NULL DEFAULT '',       -- 提取的编号前缀，如 '0002', '017'
    name                TEXT NOT NULL,                  -- 主显示名称，如 '咬一口兔娘'
    aliases             TEXT[] NOT NULL DEFAULT '{}',   -- 别名数组，如 '{Yiko湿润兔}'
    description         TEXT NOT NULL DEFAULT '',       -- 备注说明
    avatar_media_id     BIGINT,                         -- 自定义/自动选定的头像关联 media_items.id
    is_favorite         BOOLEAN NOT NULL DEFAULT FALSE, -- 一级收藏：收藏 Coser
    favorite_at         TIMESTAMPTZ,
    album_count         INT NOT NULL DEFAULT 0,         -- 冗余统计：已解压套图数
    image_count         INT NOT NULL DEFAULT 0,         -- 冗余统计：总图片数
    video_count         INT NOT NULL DEFAULT 0,         -- 冗余统计：总视频数
    archive_count       INT NOT NULL DEFAULT 0,         -- 冗余统计：待解压归档数
    total_size_bytes    BIGINT NOT NULL DEFAULT 0,
    is_manual_override  BOOLEAN NOT NULL DEFAULT FALSE, -- 手工编辑保护标记
    created_at          TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at          TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX idx_cosers_search_trgm ON cosers
    USING GIN ((name || ' ' || array_to_string(aliases, ' ') || ' ' || code_prefix) gin_trgm_ops);

-- 2. 二级分类合集表（可选中间层：如 '柚木/2017' 中的 '2017'，'001森萝财团/小樱' 中的 '小樱'）
CREATE TABLE collections (
    id          BIGSERIAL PRIMARY KEY,
    coser_id    BIGINT NOT NULL REFERENCES cosers(id) ON DELETE CASCADE,
    name        TEXT NOT NULL,
    rel_path    TEXT NOT NULL UNIQUE,
    sort_order  INT NOT NULL DEFAULT 0,
    created_at  TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

-- 3. 作品套图表（Album）
CREATE TABLE albums (
    id                  BIGSERIAL PRIMARY KEY,
    coser_id            BIGINT NOT NULL REFERENCES cosers(id) ON DELETE CASCADE,
    collection_id       BIGINT REFERENCES collections(id) ON DELETE SET NULL,
    rel_path            TEXT NOT NULL UNIQUE,           -- 相对 Cosplay 根目录的唯一路径
    raw_dir_name        TEXT NOT NULL,                  -- 原始目录名
    issue_code          TEXT NOT NULL DEFAULT '',       -- 提取期号/日期，如 'NO.001', '2017.04.30'
    theme_title         TEXT NOT NULL,                  -- 核心主题/角色名，如 '特别授课', '蕾姆'
    declared_spec       TEXT NOT NULL DEFAULT '',       -- 目录名声明规格，如 '52P 638MB'
    cover_media_id      BIGINT,                         -- 套图封面关联 media_items.id
    image_count         INT NOT NULL DEFAULT 0,
    video_count         INT NOT NULL DEFAULT 0,
    total_size_bytes    BIGINT NOT NULL DEFAULT 0,
    has_video           BOOLEAN NOT NULL DEFAULT FALSE,
    is_favorite         BOOLEAN NOT NULL DEFAULT FALSE, -- 二级收藏：收藏整套作品
    favorite_at         TIMESTAMPTZ,
    read_status         SMALLINT NOT NULL DEFAULT 0,    -- 0:未读, 1:阅读中, 2:已读完
    last_read_media_id  BIGINT,                         -- 上次阅读到的媒体 ID
    last_read_index     INT NOT NULL DEFAULT 0,         -- 上次阅读到的序号（0-based）
    last_read_at        TIMESTAMPTZ,
    dir_mtime           TIMESTAMPTZ,                    -- 目录修改时间（用于增量扫描加速）
    is_manual_override  BOOLEAN NOT NULL DEFAULT FALSE, -- 手工改名/改归属保护标记
    created_at          TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at          TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX idx_albums_coser_id ON albums(coser_id);
CREATE INDEX idx_albums_has_video ON albums(has_video);
CREATE INDEX idx_albums_is_favorite ON albums(is_favorite) WHERE is_favorite = TRUE;
CREATE INDEX idx_albums_last_read_at ON albums(last_read_at DESC NULLS LAST);
CREATE INDEX idx_albums_theme_trgm ON albums
    USING GIN ((theme_title || ' ' || issue_code || ' ' || raw_dir_name) gin_trgm_ops);

-- 4. 套图内部子分组表（如 '正片', '自拍', 'SP', 'yuanz'）
CREATE TABLE album_sections (
    id          BIGSERIAL PRIMARY KEY,
    album_id    BIGINT NOT NULL REFERENCES albums(id) ON DELETE CASCADE,
    name        TEXT NOT NULL,                          -- 分组显示名，默认直属为 '默认'
    rel_path    TEXT NOT NULL UNIQUE,
    sort_order  INT NOT NULL DEFAULT 0,                 -- 正片优先，自拍/SP 次之
    media_count INT NOT NULL DEFAULT 0
);

-- 5. 媒体文件表（图片与视频）
CREATE TABLE media_items (
    id                  BIGSERIAL PRIMARY KEY,
    album_id            BIGINT NOT NULL REFERENCES albums(id) ON DELETE CASCADE,
    section_id          BIGINT REFERENCES album_sections(id) ON DELETE SET NULL,
    rel_path            TEXT NOT NULL UNIQUE,           -- 相对根目录路径
    file_name           TEXT NOT NULL,
    ext                 TEXT NOT NULL,                  -- 小写扩展名，如 'jpg', 'mp4'
    media_type          TEXT NOT NULL,                  -- 'image' | 'video'
    sort_key            TEXT NOT NULL,                  -- 预计算的自然排序键
    file_size_bytes     BIGINT NOT NULL DEFAULT 0,
    file_mtime          TIMESTAMPTZ,
    width               INT NOT NULL DEFAULT 0,
    height              INT NOT NULL DEFAULT 0,
    dominant_color      TEXT NOT NULL DEFAULT '#1f2937',-- 占位主色调
    duration_sec        DOUBLE PRECISION DEFAULT 0,     -- 视频时长（秒）
    video_codec         TEXT NOT NULL DEFAULT '',       -- 如 'h264', 'hevc', 'wmv3'
    audio_codec         TEXT NOT NULL DEFAULT '',
    needs_transcode     BOOLEAN NOT NULL DEFAULT FALSE, -- 是否需走 FFmpeg 转码
    last_position_sec   DOUBLE PRECISION DEFAULT 0,     -- 视频上次播放进度（秒）
    thumb_status        SMALLINT NOT NULL DEFAULT 0,    -- 0:待生成, 1:已就绪, 2:失败
    thumb_rel_path      TEXT NOT NULL DEFAULT '',       -- L1 缩略图缓存路径
    is_favorite         BOOLEAN NOT NULL DEFAULT FALSE, -- 三级收藏：单张精选神图/视频
    favorite_at         TIMESTAMPTZ,
    created_at          TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX idx_media_album_sort ON media_items(album_id, section_id, sort_key);
CREATE INDEX idx_media_favorites ON media_items(favorite_at DESC) WHERE is_favorite = TRUE;
CREATE INDEX idx_media_thumb_pending ON media_items(id) WHERE thumb_status = 0;

-- 6. 自定义标签与关联表（支持角色标签、服装风格标签扩展）
CREATE TABLE tags (
    id          BIGSERIAL PRIMARY KEY,
    name        TEXT NOT NULL UNIQUE,
    category    TEXT NOT NULL DEFAULT 'general',        -- 'character' | 'style' | 'general'
    created_at  TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE TABLE album_tags (
    album_id    BIGINT NOT NULL REFERENCES albums(id) ON DELETE CASCADE,
    tag_id      BIGINT NOT NULL REFERENCES tags(id) ON DELETE CASCADE,
    PRIMARY KEY (album_id, tag_id)
);

-- 7. 未解压归档包表（一期嗅探展示 + 二期双层密码解压任务驱动）
CREATE TABLE archive_packages (
    id                  BIGSERIAL PRIMARY KEY,
    coser_id            BIGINT REFERENCES cosers(id) ON DELETE SET NULL,
    batch_label         TEXT NOT NULL DEFAULT '',       -- 所在批次目录名，如 '070-075 [GG]'
    rel_path            TEXT NOT NULL UNIQUE,           -- 主归档文件相对路径
    file_name           TEXT NOT NULL,
    volume_paths        TEXT[] NOT NULL DEFAULT '{}',   -- 多分卷完整路径列表
    detected_format     TEXT NOT NULL,                  -- 魔数识别格式：'7z' | 'rar5' | 'rar4' | 'zip'
    total_size_bytes    BIGINT NOT NULL DEFAULT 0,
    status              TEXT NOT NULL DEFAULT 'PENDING',-- PENDING | QUEUED | EXTRACTING | NEED_PASSWORD | COMPLETED | FAILED
    error_message       TEXT NOT NULL DEFAULT '',
    extracted_album_id  BIGINT REFERENCES albums(id) ON DELETE SET NULL,
    file_mtime          TIMESTAMPTZ,
    created_at          TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at          TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

-- 8. [二期预留] 解压密码本表
CREATE TABLE archive_passwords (
    id          BIGSERIAL PRIMARY KEY,
    password    TEXT NOT NULL UNIQUE,
    note        TEXT NOT NULL DEFAULT '',               -- 来源备注
    hit_count   INT NOT NULL DEFAULT 0,                 -- 命中次数（按热度优先试密）
    last_hit_at TIMESTAMPTZ,
    created_at  TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

-- 9. 隔离的推广垃圾文件记录表
CREATE TABLE junk_files (
    id              BIGSERIAL PRIMARY KEY,
    rel_path        TEXT NOT NULL UNIQUE,
    file_name       TEXT NOT NULL,
    file_size_bytes BIGINT NOT NULL DEFAULT 0,
    matched_rule    TEXT NOT NULL DEFAULT '',
    discovered_at   TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
```

---

## 三、核心 RESTful API 规划

所有接口统一挂载于 `/api/v1` 前缀下，静态前端 SPA 由同一 Go HTTP 服务在根路径 `/` 托管：

| 领域 | 方法与路由 | 说明 |
| --- | --- | --- |
| **首页与探索** | `GET /api/v1/explore/overview` | 聚合返回继续浏览列表、最近新增套图、全库统计数字 |
| | `GET /api/v1/explore/search?q=...` | 全局快搜（同时返回匹配的 Top Coser、套图主题与标签） |
| | `GET /api/v1/explore/random-album` | 随机抽取一套作品（支持 `?unread_only=true`） |
| | `GET /api/v1/explore/random-media?limit=30` | 随机抽取单张高清美图流（用于首页随机瀑布流） |
| **Coser 管理** | `GET /api/v1/cosers` | 分页/全量获取 Coser 列表（支持排序、首字母/关键词过滤、收藏筛选） |
| | `GET /api/v1/cosers/:id` | 获取 Coser 详情（含下属二级 `collections` 列表与统计信息） |
| | `PATCH /api/v1/cosers/:id` | 手工编辑 Coser 名称、别名、指定头像 `avatar_media_id`（置手工保护位） |
| | `POST /api/v1/cosers/:id/favorite` | 收藏 / 取消收藏该 Coser |
| **作品与主题** | `GET /api/v1/albums` | 按主题关键词、Coser、二级合集、`has_video`、阅读状态、收藏状态多维检索 |
| | `GET /api/v1/albums/:id` | 获取套图详情、子分组 `sections` 列表及全部自然排序后的 `media_items` |
| | `PATCH /api/v1/albums/:id` | 手工修改套图主题名、期号、所属 Coser、标签或封面 `cover_media_id` |
| | `POST /api/v1/albums/:id/favorite` | 收藏 / 取消收藏整套作品 |
| | `PUT /api/v1/albums/:id/progress` | 上报当前阅读进度（`last_read_media_id`、`last_read_index`、`read_status`） |
| **媒体与流服务** | `GET /api/v1/media/:id/thumb` | 输出 L1 400px WebP 缩略图（带强缓存头 `Cache-Control: public, max-age=31536000`） |
| | `GET /api/v1/media/:id/preview` | 输出 L2 1920px WebP 阅读预览图（未缓存时实时调用 `libvips` 毫秒生成并落盘） |
| | `GET /api/v1/media/:id/original` | 零拷贝输出 L3 原始大图文件 |
| | `GET /api/v1/media/:id/stream` | 视频流端点：原生兼容格式走 `HTTP 206 Range`；不兼容格式自动走 `FFmpeg VAAPI` 转码流 |
| | `PUT /api/v1/media/:id/progress` | 记录视频播放秒数进度 `last_position_sec` |
| | `POST /api/v1/media/:id/favorite` | 收藏 / 取消收藏单张神图或单个视频 |
| | `GET /api/v1/favorites/media` | 分页获取「精选墙」全部收藏的单图与视频（支持按 Coser 筛选或随机排序） |
| **扫描与维护** | `POST /api/v1/library/scan` | 触发后台增量扫描（`mode=incremental`）或全量重扫（`mode=full`） |
| | `GET /api/v1/library/status` | 获取扫描进度与缩略图生成队列实时进度（支持 SSE 或轮询） |
| | `GET /api/v1/library/archives` | 查看未解压归档包清单（支持按 Coser 筛选；二期扩展 `POST .../extract`） |
| | `GET /api/v1/library/junk-files` | 预览检测到的 `.url / .txt` 推广垃圾文件列表 |
| | `DELETE /api/v1/library/junk-files` | 确认后批量删除选定或全部推广垃圾文件 |

---

## 四、绿联 NAS 容器部署与权限规范

为完美适配这台绿联 `DXP4800PLUS`（`UGOS Pro`、`linux/amd64`、`ugacl` 文件权限及 Intel 8505 核显），生产 `docker-compose.yml` 设计如下：

```yaml
services:
  coshub:
    image: local/coshub:latest
    container_name: coshub
    restart: unless-stopped
    # 铁律 1：严格使用 dengniSLM(1000):admin(10) 运行，兼容绿联 Btrfs ugacl 扩展权限
    user: "1000:10"
    # 铁律 2：附加宿主机 video(44) 与 render(105) 组权限，使非 root 用户可调用核显硬解硬编
    group_add:
      - "44"
      - "105"
    devices:
      - /dev/dri:/dev/dri
    ports:
      # 仅绑定宿主机 38095 端口供家庭内网与 WireGuard 访问，严禁配置 NPM 公网反代
      - "38095:38095"
    extra_hosts:
      - "host.docker.internal:host-gateway"
    environment:
      - TZ=Asia/Shanghai
      - PORT=38095
      - MEDIA_ROOT=/data/cosplay
      - CACHE_ROOT=/app/cache
      - DATABASE_URL=postgres://coshub:${DB_PASSWORD}@host.docker.internal:43637/coshub?sslmode=disable
      - THUMB_WORKERS=4
      - VAAPI_DEVICE=/dev/dri/renderD128
    volumes:
      # 挂载 Cosplay 媒体源目录（浏览期绝不写入任何缓存文件，仅在用户触发清理广告或二期解压时写入）
      - /home/dengniSLM/Cosplay:/data/cosplay
      # 挂载位于 SSD bcache 加速卷上的独立缓存目录
      - /volume1/Develop/coshub/cache:/app/cache
```

### 跨架构构建与推送流程（Apple Silicon Mac ➔ AMD64 NAS）
由于开发机为 `arm64` Mac，而 NAS 为 `linux/amd64` 且直连 Docker Hub 易超时，构建与更新统一在 Mac 本地完成跨平台编译并通过 SSH 流式导入 NAS：
```bash
docker buildx build --platform linux/amd64 -t local/coshub:latest --load .
docker save local/coshub:latest | ssh nas 'docker load && cd /volume1/Develop/coshub && docker compose up -d'
```

---

## 五、分阶段开发实施路线图（Roadmap）

建议分 **4 个阶段（迭代式交付）** 推进，确保第一阶段就能快速在 NAS 上跑起来看图，再逐步叠加高级体验：

### Phase 1：MVP 核心链路打通（预计最先可上线体验）
- [ ] 初始化 `coshub` 独立 Git 仓库，搭建 Go 后端骨架（`Chi` + `pgx` + 自动迁移）与 Vue 3 + Tailwind 前端工程；
- [ ] 在 NAS 公共 PostgreSQL 中创建 `coshub` 角色与数据库（启用 `pg_trgm`）；
- [ ] 实现**多目录启发式扫描引擎**（Coser 提取、二级分类穿透、`正片/自拍/SP` 子分组聚合、自然排序、无后缀归档魔数识别、垃圾文件隔离）；
- [ ] 实现 `libvips` L1 缩略图后台并发队列、L2 预览图按需生成缓存、L3 原图直出与视频 HTTP 206 Range 直出播放；
- [ ] 完成前端 **Coser 馆**、**作品库（按主题搜索）**、**套图网格页** 及 **灯箱 / 条漫双模式阅读器**；
- [ ] 打包 `linux/amd64` 容器部署至 NAS `:38095`，真机验证 `14.1 万` 张图的扫描与看图流畅度。

### Phase 2：个性化收藏、阅读记忆与元数据微调
- [ ] 实现**三级收藏体系**（Coser、套图、单张神图/视频）与独立的**「精选墙」瀑布流画廊**；
- [ ] 实现**浏览历史与进度记忆**（套图已读/未读状态、上次看到第几张自动定位、视频播放秒数记忆）；
- [ ] 实现**一键设为套图封面 / 设为 Coser 头像**，以及前端手工改名/改标签（带 `is_manual_override` 重扫保护）；
- [ ] 实现首页**「继续浏览」**与**「随机探索（抽一套作品 / 随机精选瀑布流）」**；
- [ ] 实现维护中心的**推广垃圾文件（`.url / .txt`）预览与一键清理**。

### Phase 3：全格式视频核显转码与移动端 PWA 精修
- [ ] 接入 `/dev/dri/renderD128` Intel VAAPI 硬件加速转码管道，解决 `.mts / .wmv / .avi` 等非常规格式在手机 Safari / 电脑 Chrome 上的直接播放与进度拖拽；
- [ ] 完善 PWA `manifest.webmanifest`、桌面级键盘快捷键、手机端下拉关闭灯箱跟手动画与长按快捷操作体验。

### Phase 4（二期专项）：双层加密压缩包自动解压工作流
- [ ] 实现**密码本管理界面**（常用密码增删、命中热度统计）；
- [ ] 实现基于 `7zz` / `unrar` 的**双层递归解压任务队列**（外层试密解压 ➔ 内层自动探测与试密 ➔ 自动剔除推广文件 ➔ 同卷原子归位 ➔ 自动触发单套增量入库与缩略图生成）。

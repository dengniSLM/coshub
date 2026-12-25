# 05 - 第二阶段（Phase 2 个性化体验与文件治理）细化实施计划

在 Phase 1 完成 `2.9 TB` 媒体库扫描、Coser/主题检索与双模阅读器上线的基础上，**Phase 2** 聚焦于打磨高频日常使用的**个性化体验与媒体库治理能力**，并将服务统一迁移至 `3` 开头高位端口 **`38095`**（`http://192.168.9.6:38095`）。

本阶段拆分为 **6 个独立闭环子任务（`P2-1` ~ `P2-6`）**，每个子任务严格执行 **「提 Issue ➔ `.worktrees/` 隔离开发 ➔ 提 PR ➔ 合并关闭 Issue ➔ 清理 Worktree」** 工作流。

---

## 一、子任务精细拆分清单（6 个迭代 PR）

```mermaid
flowchart LR
    P2_1["P2-1 迁移至 38095 高位端口<br>& Phase 2 细化计划"] --> P2_2["P2-2 三级收藏、设封面/头像<br>& 元数据微调后端接口"]
    P2_2 --> P2_3["P2-3 阅读/视频进度记忆、<br>随机探索 & 垃圾清理接口"]
    P2_2 --> P2_4["P2-4 阅读器与详情页升级<br>(收藏/设封面/进度/编辑弹窗)"]
    P2_3 --> P2_4
    P2_4 --> P2_5["P2-5 精选收藏墙、首页随机探索<br>& 垃圾文件一键清理页"]
    P2_5 --> P2_6["P2-6 NAS :38095 滚动部署<br>& 2.9TB 生产全功能验收"]
```

### P2-1：服务端口迁移至 `38095` 高位端口与 Phase 2 计划归档
- 将前后端默认端口、Dockerfile、Compose 编排、一键部署脚本与 NAS `/volume1/Develop/coshub/.env` 统一迁移至 `38095`；
- 释放旧 `8095` 端口并同步更新外层运维台账。

---

### P2-2：三级收藏体系、自定义封面/头像与手工元数据编辑后端实现
- **三级收藏存储层与 API**：
  - `POST /api/v1/cosers/{id}/favorite`：收藏 / 取消收藏 Coser；
  - `POST /api/v1/albums/{id}/favorite`：收藏 / 取消收藏整套作品；
  - `POST /api/v1/media/{id}/favorite`：收藏 / 取消收藏单张精选神图或单个视频；
  - `GET /api/v1/favorites/media`：分页查询「单张精选墙」（关联返回所属 `albumId`、`themeTitle`、`coserId`、`coserName` 供一键溯源，支持按 `coserId`、`mediaType` 过滤及 `recent / random` 排序）。
- **自定义封面/头像与手工元数据编辑（带 `is_manual_override` 保护）**：
  - `PATCH /api/v1/cosers/{id}`：支持修改显示名 `name`、别名列表 `aliases`、描述 `description` 与头像 `avatarMediaId`；
  - `PATCH /api/v1/albums/{id}`：支持修改主题名 `themeTitle`、期号 `issueCode`、所属 `coserId`、封面 `coverMediaId` 及自定义标签数组 `tags`（同步维护 `tags` 与 `album_tags` 表，并纳入 `ListAlbums` 主题模糊检索范围）。

---

### P2-3：浏览足迹与进度记忆、随机探索引擎与推广垃圾文件安全清理后端实现
- **浏览进度记忆**：
  - `PUT /api/v1/albums/{id}/progress`：记录 `lastReadMediaId`、`lastReadIndex`、`readStatus`（`0:未读`, `1:阅读中`, `2:已读完`）与 `last_read_at`；`ListAlbums` 支持 `readStatus` 筛选与 `last_read` 排序；
  - `PUT /api/v1/media/{id}/progress`：记录视频上次播放位置 `lastPositionSec`；
  - `GET /api/v1/explore/overview` 增强：新增 `continueAlbums`（最近未读完/最近浏览作品列表）与 `favoriteMediaCount` 统计。
- **随机探索引擎**：
  - `GET /api/v1/explore/random-album`（支持 `?unreadOnly=true&hasVideo=true&coserId=...`）；
  - `GET /api/v1/explore/random-media`（随机抽取单张图片/视频流及所属套图溯源信息）。
- **推广垃圾文件安全物理清理**：
  - `DELETE /api/v1/library/junk-files`：支持按 `ids` 或 `all: true` 清理 `junk_files` 表登记的 `.url / .txt` 广告文件；内置严格路径越界防护与非媒体后缀二次白名单校验，确保绝不误删任何图片、视频或压缩包。

---

### P2-4：前端阅读器与详情页增强（收藏、设封面/头像、自动进度记忆、元数据编辑）
- **灯箱与条漫阅读器升级**：
  - 接入单图/单视频红心收藏按钮（键盘 `S` / `F` 快捷切换）；
  - 灯箱接入「设为套图封面」与「设为 Coser 头像」快捷按钮及轻量 Toast 提示；
  - 翻页与条漫滚动自动防抖静默保存阅读进度（读至末页自动标为“已看完”）；视频播放器自动恢复上次播放秒数并定时同步新进度。
- **套图详情页与 Coser 主页升级**：
  - 顶栏增加「收藏套图 / 收藏 Coser」按钮；
  - 套图页展示「继续上次阅读（第 X / Y 项）」快捷入口与已读/未读状态切换；
  - 新增「编辑元数据」模态框，支持直观修改 Coser 名/别名、套图主题/期号与自定义标签。

---

### P2-5：前端「精选与收藏」中心、首页随机探索模式与垃圾文件一键清理
- **精选与收藏视图 (`FavoritesView.vue`)**：
  - 实现 `精选神图 & 视频墙`、`收藏的套图`、`收藏的 Coser` 三大 Tab；
  - 精选墙支持按 Coser 筛选、随机打乱、点击全屏灯箱连看全部精选神图，以及卡片角标一键跳回原套图。
- **探索首页与作品库升级**：
  - 首页新增「继续浏览」进度卡片轨、「🎲 随机抽一套作品」盲盒按钮与「✨ 随机神图探索流（换一批）」；
  - 作品库新增阅读状态筛选（`全部 / 未看 / 阅读中 / 已看完`）与 `仅看收藏` 开关。
- **维护中心垃圾清理闭环**：
  - 在推广广告文件表格提供勾选删除与「一键清理全部广告文件（二次确认）」交互，展示清理结果与释放空间。

---

### P2-6：绿联 NAS `:38095` 生产滚动升级与全功能真机验收
- 通过 `./deploy/scripts/deploy-nas.sh` 将 Phase 2 完整镜像滚动部署至 NAS `:38095`；
- 在真实 `2.9 TB` 生产库上端到端验证三级收藏、精选墙、阅读进度恢复、设封面/头像、手工编辑重扫保护、随机探索及垃圾清理接口。

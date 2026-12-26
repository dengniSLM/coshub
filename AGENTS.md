# CosHub 项目 AI 协作与研发工程规范

本仓库（`coshub`）为独立 Git 管理的绿联 NAS 私有 Cosplay 写真与视频媒体库应用。在此项目中执行需求开发、缺陷修复、文档维护与容器部署时，必须严格遵守以下规范。

---

## 一、项目核心上下文

- **运行目标主机**：绿联 NAS `DXP4800PLUS`（`192.168.9.6`，UGOS Pro / Debian 12，`linux/amd64`，SSH 别名 `ssh nas`）。
- **访问边界**：仅限家庭局域网（`192.168.9.0/24`）与 WireGuard 异地组网（`192.168.19.0/24`）通过内网高位端口 `http://192.168.9.6:38095` 免登录直连，**严禁配置公网映射或 NPM 公网反代**。
- **技术栈**：
  - 后端：Go `1.23+`（`Chi` 路由 + `pgx/v5` + `libvips` 图像处理 + `FFmpeg` 视频流/VAAPI 硬解 + `7zz` 归档嗅探）
  - 前端：Vue 3 + TypeScript + Vite + Tailwind CSS + Pinia（单容器内由 Go 托管构建产物）
  - 数据库：复用宿主机公共 `postgres:17.5` 容器（`host.docker.internal:43637`，独立数据库 `coshub`，启用 `pg_trgm` 扩展）
- **权威设计文档（开发前必读）**：
  - 产品功能与双端交互：[docs/01-product-and-ux.md](./docs/01-product-and-ux.md)
  - 多目录解析引擎与媒体管道：[docs/02-directory-parser-and-media-pipeline.md](./docs/02-directory-parser-and-media-pipeline.md)
  - 架构、数据库表结构与 API：[docs/03-architecture-database-and-api.md](./docs/03-architecture-database-and-api.md)
  - 第一阶段细化实施计划：[docs/04-phase1-implementation-plan.md](./docs/04-phase1-implementation-plan.md)
  - 第二阶段细化实施计划：[docs/05-phase2-implementation-plan.md](./docs/05-phase2-implementation-plan.md)
  - 第三阶段细化实施计划：[docs/06-phase3-implementation-plan.md](./docs/06-phase3-implementation-plan.md)
  - 第四阶段细化实施计划：[docs/07-phase4-implementation-plan.md](./docs/07-phase4-implementation-plan.md)
  - 第五阶段细化实施计划：[docs/08-phase5-implementation-plan.md](./docs/08-phase5-implementation-plan.md)

---

## 二、Git 研发协作工作流（Issue ➔ Worktree ➔ PR ➔ 合并清理）

### 1. 标准功能开发与 Bug 修复闭环流程
对于每一个正式的功能需求、阶段子任务（如 `P1-1` ~ `P1-7`）或非平凡的 Bug 修复，**必须执行完整的隔离闭环工作流**：

1. **提 Issue**：
   - 动手写代码前，先在远程 Git 仓库创建对应的 Issue，清晰描述开发目标、任务拆解与验收条件（获取 Issue 编号 `#<id>`）。
2. **创建 Git Worktree**：
   - 保持仓库根目录主工作区（`main` 分支）干净，基于最新 `main` 在 `.worktrees/` 目录（已被 `.gitignore` 忽略）下创建独立分支与工作树：
     ```bash
     # 功能开发分支命名：feat/<issue-id>-<slug>；缺陷修复命名：fix/<issue-id>-<slug>
     git fetch origin
     git worktree add -b feat/<id>-<slug> .worktrees/<id>-<slug> origin/main
     ```
3. **隔离编码与自测**：
   - 进入 `.worktrees/<id>-<slug>` 目录完成编码、单元测试、前后端构建检查及联调验证。
4. **推送与提 PR**：
   - 子任务编码与构建自测通过后，无需额外询问，直接按规范中文语义化 Commit 信息（如 `feat(<scope>): [P4-x] ...`）提交变更，推送分支至远端并创建关联该 Issue 的 Pull Request（在 PR 正文中包含 `Closes #<id>`、变更要点与验证结果）。
5. **合并 PR、关闭 Issue、清理 Worktree 与大节点汇报**：
   - 直接合并 PR 入 `main` 并确认关联 Issue 已自动关闭；
   - 回到主工作区同步最新 `main`，彻底移除已完成的 Worktree 与临时分支：
     ```bash
     git checkout main && git pull --ff-only
     git worktree remove .worktrees/<id>-<slug>
     git branch -d feat/<id>-<slug>
     ```
   - **连续推进与大节点统一汇报**：同一大阶段（Phase）或大需求下的多个子任务，按上述闭环连续自动执行推进，**无需**在每个子任务结束后停下等待确认或发送中间汇报；待整个大节点（含全部子任务及部署验收）全部完成后，再一次性向用户汇报最终交付成果。

### 2. 轻量微调豁免原则（灵活把控尺度）
- 若属于**极小规模改动**——例如纯文档补充/修订、拼写或文案微调、简单配置项调整、或仅涉及寥寥数行代码且风险极低的顺手小修补——**无需**强行创建 Issue、Worktree 和 PR，可直接在主工作区修改并按规范提交，避免流程过度僵化。
- 判断标准：凡涉及新增模块/接口、数据库结构变更、复杂状态逻辑或跨文件业务改造，一律走 **Issue + Worktree + PR** 标准流程；数行以内的局部微调或纯文档维护直接修改提交。

---

## 三、绿联 NAS 安全与部署强制红线

1. **源媒体目录零污染**：
   - `/home/dengniSLM/Cosplay` 扫描与日常浏览期间，**严禁**向源目录写入任何缩略图、预览图或隐藏元数据文件；所有衍生缓存统一写入 `/volume1/Develop/coshub/cache`。
   - 涉及源文件删除（如一键清理 `.url / .txt` 推广垃圾文件）或后续双层解压落盘功能，必须具备明确的路径边界校验与用户确认机制，防止误删任何图片或视频。
2. **绿联 `ugacl` 权限与核显直通规范**：
   - 容器运行必须指定 `user: "1000:10"`（匹配 `dengniSLM:admin`），附加 `group_add: ["44", "105"]` 并挂载 `/dev/dri:/dev/dri` 以启用 Intel 核显 VAAPI 加速。
3. **跨架构构建与敏感凭证保护**：
   - 本机 Mac (`arm64`) 构建生产镜像必须显式声明 `--platform linux/amd64`；
   - 严禁将任何数据库明文密码、密钥写入受 Git 跟踪的文件（统一放入 `.env`）。

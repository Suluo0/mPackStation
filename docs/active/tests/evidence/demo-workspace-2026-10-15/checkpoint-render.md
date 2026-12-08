# Project Handoff

## 当前目标

Minecraft 整合包工作台:模板开局 → 模组/依赖锁定 → 内容/任务书 → 构建 .mrpack → 部署冒烟 → 便携 Prism 导入并启动 Minecraft。流水线终局必须通向启动一个 Minecraft,否则前面工作没有意义(用户 2026-08-30 定调)。

## 当前状态

分支：DEV_2610-WK2；HEAD：e683b07db64bce838964451e31f8267a0db4f3db。

## 最近完成

- [task-1c9fa0c5] L02/L03 日志级别独立开关且默认全启用，按钮始终可见 — verified
- [task-7c9bdba0] M02 解释“通用”/“通用机”的召回排序差异 — verified
- [task-cfa80661] M03 解释 Bookshelf 为什么命中“通用”，追查实际查询与匹配字段 — verified
- [task-99c2bcb3] M04 核查一句话简介是否被解析失败影响，必要时修正获取保存展示链路 — verified
- [task-architecture-review-20261013] 三个模块架构判断与缺陷登记 — delivered

## 项目功能进展

在此按时间倒序维护项目功能的新增、重要修改、验证、废弃或移除。


## 下一步

1. [task-verify-contract-4layer] 四层契约验收体系(可重放) — verified
2. [task-b-series-refactor] 后端架构改造 B1-B7(行为保持,B5 暂缓) — verified
3. [task-ux-trio-20260901] 交互三项:版本日期倒序 + 兼容优先 + CF key 配置全链路 — verified

## 阻塞与已知问题

- [issue-migration-crlf-checksum] 迁移文件 CRLF 被 sha256 校验判篡改导致启动失败 — resolved
- [issue-ac56a422] 假包 tech 路由导致模组搜索 404 — resolved
- [issue-670c4eeb] tool_install 任务首次提交 500 与租约回收 — resolved
- [issue-07c8d9e0] 后端端口 18766 被旧 mc_dev 进程占用 — resolved
- [issue-item-icon-coverage-gap] 剩余自定义渲染/染色图标覆盖缺口（AE2 29 个 item 模型，含辅助模型） — open

## 关键决策

- [decision-dual-source-naming] 双平台配对名称优先 + 添加即钉版 + 一行镜像字段 + 身份表双库分离
- [decision-compat-knowledge-autofix] 兼容知识:自动修复=自动但可见;知识起步只放人工核实
- [decision-9a0c8004] 流水线终局通向启动 Minecraft
- [decision-da2110dc] 模组搜索:单框模糊名称、双平台并发、不加锁
- [decision-f3ee0d92] 否决嵌入 Prism 代码,能力靠协议自研或 CLI 调用

## 首先读取

- docs/active/tests/demo-workspace-smoke-2026-10-15.md
- docs/active/tests/index-mount-demo-2026-10-14.md
- docs/active/decisions/ADR-2026-10-14-parse-and-publication-write-amplification.md
- docs/active/tests/catalog-performance-investigation-2026-10-14.md
- docs/active/tests/primary-repair-and-performance-2026-10-14.md
- docs/active/tests/batch3-independent-review-2026-10-14.md
- docs/active/architecture/architecture-root-audit-2026-10-13.md
- docs/active/issues/architecture-defects-2026-10-13.md
- docs/active/project-state/history/2026-10-13-primary-architecture-audit.md
- docs/active/architecture/architecture-implementation-workpackages-2026-10-13.md
- docs/active/api/launcher-next-work-design.md
- docs/active/architecture/backend-composition-refactor.md
- docs/active/architecture/catalog-projection-design-2026-10-13.md
- docs/active/architecture/architecture-judgments-2026-10-13.md
- docs/active/architecture/architecture-review-2026-10-13.md
- docs/active/decisions/ADR-2026-10-13-derived-catalog-architecture.md
- docs/active/project-state/history/2026-10-13-resourcefs-current-state.md
- docs/active/project-state/history/2026-10-12-resourcefs-index-performance.md
- docs/active/project-state/history/2026-10-12-resourcefs-publisher-lease.md
- docs/active/project-state/history/2026-10-12-resourcefs-runtime.md
- docs/active/project-state/history/2026-10-12-resourcefs-move-index.md
- docs/active/project-state/history/2026-10-12-resourcefs-registration.md
- docs/active/project-state/history/2026-10-12-resourcefs-file-client.md
- docs/active/project-state/history/2026-10-12-resourcefs-item-details.md
- docs/active/project-state/history/2026-10-12-resourcefs-item-edit.md
- docs/active/project-state/history/2026-10-12-resourcefs-sidebar-reads.md
- docs/active/project-state/history/2026-10-12-resourcefs-recipe-reads.md
- docs/active/project-state/history/2026-10-11-resourcefs-catalog-window.md
- docs/active/project-state/history/2026-10-11-resourcefs-takeover.md
- docs/active/project-state/history/2026-10-11-resourcefs-independent-review.md
- docs/active/project-state/capability-status.md
- AGENTS.md
- docs/active/architecture/resourcefs-agent-playbook.md
- docs/active/architecture/backend-project-filesystem.md
- docs/active/architecture/resourcefs-persistence.md
- docs/active/architecture/resourcefs-indexing.md
- docs/active/api/catalog-resources.md
- docs/active/api/catalog-metadata.md
- docs/active/decisions/ADR-2026-10-10-catalog-pinyin-index.md
- docs/active/decisions/ADR-2026-10-10-catalog-query-filters.md
- docs/active/decisions/ADR-2026-10-10-catalog-ordering.md
- docs/active/decisions/ADR-2026-10-10-catalog-regex-query.md
- docs/active/issues/backend-project-filesystem-progress.md
- docs/active/project-state/history/2026-10-11-h07-service-project-file-methods-session-summary.md
- docs/active/tests/evidence/resourcefs-2026-10-11/h07g7c-gates-summary.json
- docs/active/tests/evidence/resourcefs-2026-10-11/h07g7c-post-checkpoint-verification.json
- docs/active/project-state/history/2026-10-11-h07-delete-entry-tombstone-session-summary.md
- docs/active/tests/evidence/resourcefs-2026-10-11/h07g7b-gates-summary.json
- docs/active/tests/evidence/resourcefs-2026-10-11/h07g7b-post-close-addendum.json
- docs/active/project-state/history/2026-10-11-h07-entry-identity-ports-session-summary.md
- docs/active/tests/evidence/resourcefs-2026-10-11/h07g7a-gates-summary.json
- docs/active/issues/workbench-iteration-2026-10-08-wk2.md
- docs/active/project-state/HANDOFF.md
- docs/active/project-state/state.json
- docs/active/api/catalog-resource-detail.md
- docs/active/api/catalog-tag-members.md
- docs/active/api/project-files.md
- docs/active/tests/evidence/resourcefs-2026-10-11/h07f-storage-gates-summary.txt
- docs/active/project-state/history/2026-10-11-h07-directory-identity-storage-session-summary.md
- docs/active/tests/evidence/resourcefs-2026-10-11/h07g7c-post-close-addendum.json

## 验证状态

详细验证证据请查看 `state.json` 中各事项的 `evidence` 与 `verification` 字段。

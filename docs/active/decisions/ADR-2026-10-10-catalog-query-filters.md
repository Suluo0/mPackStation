# ADR：标签、命名空间与组合条件查询已发布索引

记录时间：2026-10-10 07:44:55。本机时区 Asia/Hong_Kong，分支 DEV_2610-WK2。

## 决定与边界

迁移当前工作台 catalogSearch.ts 的标签概念、原始标签匹配、命名空间前缀和 f/fmode 筛选条件到已发布目录的查询接口。匹配完整 generation，再分页摘要；不把当前页当作搜索范围，不截断候选，不重新加载整份定义。

resourcefs 公开宿主定义的 Filter（Field/Text/Aliases）和组合方式，不解释 MC 概念。service 解析现有 value:on 格式并根据当前前端的固定概念表展开标签；store 用绑定参数执行文字/拼音命中集、确认标签成员和有序命名空间范围。通用模块可由非游戏宿主使用作者或审核状态等条件，已有独立只读 View 测试验证这一边界。

标签语义沿用前端的十个概念键及顺序：精确优先，至少三个字符才尝试编辑距离一的概念；原始标签 ID 继续参与命中，成员去重且 registry 分开。@ 表示命名空间前缀，ns 表示完整命名空间，sourceId 才是文件来源。单独 #/@ 沿用物品列表的未完成输入语义；预览可以等有值再请求。AND/OR 只组合 f 内启用条件，整个组与其它参数同时满足。

查询复用 catalog_query_entries、catalog_tag_members、文字/拼音投影和现有范围索引。没有新 migration、第三方依赖或 projection 版本变化。游标指纹包含规范化条件、模式、命名空间及 service 展开的别名；旧请求形状的游标明确冲突。历史 generation 的成员集不随新发布变化。

预算为 4096 字节的 f、最多 16 个启用条件、每个条件 160 字符；参数化 SQL，不将用户值作为标识符。与其它查询共用取消、每页摘要和关系预算。查询计划验证命名空间有序范围和现有 FTS 路径；不据此宣称真实大包的时延或内存已验收。

## 验证与剩余范围

显式生成的前端生产谓词夹具包含 14 个物品、1296 组 q/f/fmode/ns 条件、13 个标签排序查询。前端再次读取夹具核对实际谓词，service 对照解析与概念展开，真实 SQLite 对照结果集合和排名。另测 241 条成员跨页完整性、重复去除、组合文字/混合拼音、历史/当前成员隔离、游标条件绑定、预算、跨 registry 和范围查询计划；HTTP recorder 验证真实 service/SQL 路径，前端 API 验证编码与错误语义。

正则未完成：显式 400/catalog_search_not_supported 保留缺口，不把表达式当文字、不回退全目录。更多别名、排序选项、列表总数/末尾导航、实际页面按需接入、完整来源/增量 generation、修改/Git/固定构建与新包回归继续推进。当前整体目标保持 active，前端 1.7GB 或 R/U 卡顿尚未通过验收。

接口和完整门禁见 [资源查询契约](../api/catalog-resources.md)、[实施进度](../issues/backend-project-filesystem-progress.md)。

最终门禁时间：2026-10-10 07:44:55。独立模块/后端无缓存完整测试、vet及go mod verify通过，328个模块/后端源码、SQL、夹具、许可和依赖指纹稳定；前端20个文件90项Node回归与生产构建通过，215个源码/测试/夹具/配置指纹稳定。14物品1296组筛选和13个标签排序查询对照生产前端谓词；241成员跨页完整/去重、组合拼音、历史/当前成员隔离、游标绑定/预算/跨registry/SQL范围计划及真实HTTP回归通过。实际页面、整包性能和新包未验收。证据见 ../tests/evidence/resourcefs-2026-10-10/filter-final-verification.json 与 filter-frontend-verification.json。完整目标 active，用户验收 pending。

后续扩展 · 2026-10-10 08:16:21：本页07:44:55的正则未实现描述为该阶段历史状态。现已通过有界正则查询及完整回归，400/search_not_supported由现行契约取代；见 [正则ADR](ADR-2026-10-10-catalog-regex-query.md)。完整目标仍active。

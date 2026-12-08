# 第二轮架构判定与缺陷补记

日期：2026-10-13（Asia/Hong_Kong）。本轮属于progress：新增可核对的架构证据，改变下一阶段的输入身份、提交和恢复要求。整体目标保持active。

新增F-16（所需parser/environment未参与当前来源复用）、F-17（目录创建无可恢复intent）、F-18（构建本地fallback未绑定选中字节）、F-19（发布及pack级状态缺少execution提交门禁），当前台账40项。控制流已经核对，尚未把推断后果记为本轮真实故障复现；没有修复代码。

核对兼容目录消费者后确认：主索引页已经分页，旧ItemGrid不应被用来证明主页面全量下载；RecipeCard、ItemIcon、ModeQuest仍使用旧图标入口，后端从兼容表读取字节。此区别用于安排完整迁移，不能直接删掉旧数据。

已形成[D1—D5架构行为契约](../../architecture/architecture-judgments-2026-10-13.md)，覆盖来源权威、发布/持有、文件/预算、启动器生命周期、后端职责。NeoForge 1.21.1标签与条件规则已按官方项目文档核对。下一阶段按明确工作包派GPT-6 Luna；尚需决定具体索引格式、完整语义对照与数值预算，不能将这些未知交给代理自行缩减目标。

证据：[第二轮源码片段与哈希](../../tests/evidence/architecture-review-2026-10-13/second-pass-source-evidence.json)。已复核前一轮source-inventory所有运行源码哈希一致。本轮未提交、推送、重启、迁移、重建共享库或启动游戏，未派修复代理。只验证文档与状态记录，不将其称为运行代码验收。

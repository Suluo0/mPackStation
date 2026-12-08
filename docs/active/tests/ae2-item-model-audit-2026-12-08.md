# AE2 19.2.17 历史物品模型复验

复验追溯至 2026 年 9 月 7 日报告的完整 29 项清单。使用十一月归档的 AE2 19.2.17 和 Minecraft 1.21.1 JAR，逐项运行 Go 归档提取器和库存图标渲染器，并只读核对 AE2 类文件的注册和客户端入口。原始 29 项按模型路径计数，包含辅助资源和技术方块。证据附 JAR 摘要、每个模型的路径、提取结果和注册类名。[原 29 项清单](../../backup/project-state/history/2026-09-07-item-icons-fix.md) · [逐项证据](evidence/historical-resolution-2026-12-08/ae2-item-model-audit.json)

| 分类 | 数量 | 结果 |
| --- | ---: | --- |
| 可按归档资源绘制的物品 | 3 | Annihilation Plane 和 Formation Plane 在基线即可绘制。Cable Anchor 的真实几何和贴图都在 AE2 JAR 中，基线漏提取明确依赖的 `assets/ae2/models/part/cable_anchor.json`。修复后生产提取路径可绘制。 |
| 辅助模型 | 8 | 上色版本 `color_applicator_colored` 由工具自身条件引用，`display_base` 与 `part_base` 分别供面板和部件继承，五种线缆基础模型供实际有色线缆引用。这些模型没有独立的可展示物品。 |
| 遗留模型 | 1 | `security_station` 的 item JSON 仍在包中，声明的 `ae2:block/security_station_off` 不在归档。AE2 本版方块、物品和部件注册类未找到对应注册证据。 |
| 已注册的技术方块 | 3 | `cable_bus`、`paint` 和 `matrix_frame` 都有技术方块注册。三个创意页入口均为空，Matrix Frame 的 `getRenderShape` 返回 `INVISIBLE`。Cable Bus 和 Paint 的世界外观由客户端 baked model 产生。 |
| 依赖客户端染色的物品 | 10 | 九个面板或终端的静态几何使用 tint index，AE2 在客户端注册颜色绑定。部分固定色由 Java 绑定给出，JSON 和 PNG 本身没有完整绑定。Color Applicator 另外读取实际物品栈并按 `ae2:colored` 选择变体，因此保留 `requires_tint`。 |
| 依赖运行时模型的物品 | 4 | Cable Facade、Memory Card、Meteorite Compass 和 Wrapped Generic Stack 的库存 JSON 均为空。客户端模型会使用外观方块、卡片数据、方向或被包装物品来确定外观。现有 Go 静态渲染保留 `unsupported_model`。 |

## 提取与目录兼容性

`mod-content-v3` 保留 `assets/<namespace>/models/` 下额外的 JSON 作为模型依赖。辅助模型的注册域为 `model`。库存入口继续使用已成立的物品和它的 item 模型，不从辅助模型身份生成物品。未能证明加载次序的冲突仍由既有目录规则保留未决。Cable Anchor 的 item、父模型和纹理路径在 194 个模组归档的 ZIP 名录中均只出现在 AE2 JAR。用户资源包或客户端运行时覆盖不在这次比对内。

现有包可继续使用字节、源路径与 Minecraft/加载器环境均吻合的 v2 批次，目录标为 `partial`。重新解析改用 v3，之后重建目录优先使用 v3 的真实定义。隔离 fixture 覆盖了读取旧批次、正常重新解析、发布新库存图标以及未知 loader 继续报不支持。

对原 194 个模组只读 ZIP 中央目录，原范围 127,786 个模型或块状态 JSON，共 101,356,188 个未压缩字节。新范围增加 549 个 JSON 和 1,961,119 个未压缩字节，涉及 13 个 JAR。AE2 增加 96 个 JSON 和 84,153 个未压缩字节。此计数未读取模型正文，不能作为 v3 语义发布时间。真实游戏未启动，无法用本次结果判断客户端染色、依赖物品栈的变体或运行时展示是否与游戏一致。

# Seed-Code 原生 UI 实机补验

测试用 `AE2-Mek-SeedCode-QA` 的新生存存档 `New World (1)`。测试管理员用 MCP 创建干净存档、摆放空台架，并启用与首测相同的物品供应白名单。Seed-Code 通过 Multica 的 `LOCA-67` 执行。各轮均使用原生游戏 MCP，截图和 Computer Use 为零。

| 界面 | 实际动作和结果 | 执行人 |
| --- | --- | --- |
| 原版熔炉 | 读取槽位，放入粗铜和煤，回读开始加工，从槽位取出铜锭 1 个。 | Seed-Code |
| Mek 冶金灌注机与箱子 | 打开侧面配置弹窗，通过节点更改东侧模式 `4 → 7 → 4`，把物品自动输出从关切到开。把铜锭和红石放入原生槽，读到东侧箱子收到灌注合金 1 个，再从箱内取回背包。 | Seed-Code |
| AE2 样板编码终端 | 使用原生虚拟格，设置原木输入，成功编码木板样板。首次介入前，原生菜单读到 CRAFTING_RESULT 木板 4、ENCODED_PATTERN 样板 1。 | Seed-Code |
| AE2 供应器、确认页和终端 | 从编码槽取出样板并放入供应器，存入 4 根原木。读取 AE 原生计划并下单，ME 库存 `0 → 4 → 0`，原木 `4 → 3`，玩家背包木板 `0 → 4`。 | 测试管理员接手 |
| 修复后的 AE2 界面 | 使用同一已安装的样板，Seed-Code 再次打开终端，读取真实确认页、提交订单，读到 ME 库存 4 后取走，回读 ME 库存 0、背包木板由 4 增至 8。 | Seed-Code |

## 界面问题和实机回归

- 通用槽位原来只暴露 Mek 的 `InventoryContainerSlot` 包装类，Seed-Code 把主料和辅料投错槽。现在 `mc_menu(scope="machine",item=...)` 返回原生槽用途和 `acceptsItem`。实测铜锭匹配槽 3 主输入。红石匹配槽 2 辅料和槽 5 能源，因此自动测试仍需结合槽用途选择。
- Mek 配置节点原来需要按相对坐标找侧面。现在真实控件返回 `relativeSide`、`worldSide`、`mode` 和 `transmission`，自动输出按钮返回 `on`。独立重启加载新桥后，无截图完成东侧 `output → input_output → output`，确认自动输出仍然开启。Seed-Code 也用新字段读取同一弹窗。
- `mc_hover` 原先只支持坐标，现可像 `mc_click` 一样按节点操作。新版实测移动到东侧节点中心 `(236,132)`。Python 入口现在提示缺失和不支持的参数及接受字段。
- 新观察会替换上一个 `observationId`。菜单切换和取货由原生数据包异步同步。复测仍出现过提前读菜单、重复取货与旧观察 ID 错误，最后用实际库存回读确认动作完成。

第一轮 Seed-Code 记录 114 次游戏调用、11 次错误、266,209 文本字节。修复后的较短复测记录 43 次调用、4 次错误、10,256 文本字节。两轮任务范围不同。复测保留已安装的样板，因此这些数值只用于审计各自轨迹。未测量模型实际 token。

当前存档保留 1 个灌注合金和 8 块木板，游戏保持在世界内。本次验收覆盖原版、Mek 和 AE2 的原生界面及实际产物，未复跑终极熔炼工厂完整生产链。

## 证据

- `D:/workIn/mPackStation/.tools/seed-code-replay/ui-seed-audit.jsonl` 与 `ui-seed-retest-audit.jsonl` 保留 Seed-Code 的两轮实机调用。
- `D:/workIn/mPackStation/.tools/seed-code-replay/ui-ae2-delivery.json` 保留接手时的订单计划与库存证据。`ui-regression.json` 保留新桥的侧面、自动输出、悬停和槽位验证。

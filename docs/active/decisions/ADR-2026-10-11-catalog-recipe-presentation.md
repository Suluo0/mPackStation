# 固定版本的配方展示数据

记录时间：2026-10-11 23:45:00（本机 Asia/Hong_Kong）。

R/U 和速览需要输入输出边，以及图案尺寸、烹饪时长、经验和解析状态。逐卡读取整份定义会增加交互负担；从旧的可变目录取补充字段会混合不同版本。决定在发布 generation 时保存一份小型配方展示投影，使用新 migration 0045 的 `catalog_recipe_presentations`，生命周期跟随 catalog_entries。

详情端点增加 `recipe` 与 `definitionState` 两个可空字段。recipe 的 parseStatus、diagnostics 来自此次发布的配方，pattern/cookingTime/experience 只保存原定义中已有的展示字段；不产生输入输出边。definitionState 独立转发该 generation 选中定义的 parse_status/runtime_status/diagnostics，没有赢家时为 null；它与兼容目录中的配方状态可能不同，不能相互推断。原始定义仍只通过 definition 端点按需读取。

迁移不从可变目录回填历史 generation。历史展示数据缺失返回 recipe=null，页面明确提示重建，不能当没有配方，也不能读取新版本补齐。工作区代码 schema 从 44 到 45；共享开发库本轮未打开或迁移，历史迁移未编辑。

尚未结构化配方的 JSON 字符串资源 ID 在发布时建立 mention 关系，标签 ID 保留 item_tag 类型。新增 role=mention 查询，分页/总数/游标与 R/U 相同；它仅表示提及，不证明材料或产物。前端只用 input/output 且非 mentioned 的关系绘制槽位。索引 JSON 值而非原始文本子串，不把名称或包含 ID 的句子误作完整资源 ID。

前端每个方向取 20 条，展示数据每组最多四个并行详情请求；每次渲染最多 16 个材料标签、800 个直接物品 ID，超过预算明确提示逐条查看。标签先读 32 个候选，保留完整数量和下一页入口，不遍历所有成员。固定版本缓存统一受已有条数/UTF-8 数据预算管理；这些不是浏览器实际堆内存上限。全进程统一并发和队列预算仍属 H09 待办。

本阶段速览已经调用新读取链路。关系主页面与其他旧调用者尚未迁移，不能据此认定全量下载或真实性能问题已解决。共享窗口已支持不同页大小，并修正首尾定位重新选择 generation 的风险；配方窗口 hook 和配方卡组件为后续关系主页面接入准备，尚无该页面调用者。

续记（2026-10-12 08:52:12）：R/U关系主页面已接入统一窗口，其他未支持配方使用parseState=unparsed按页读取；首尾定位保留打开时的版本。旧远处数字链接定位与H06迁移仍未完成，完整模块和真实运行时验收仍pending。

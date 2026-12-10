# 搜索来源与跨模组目录准备

| 方法 | 路径 | 响应 |
|---|---|---|
| GET | `/api/packs/{packId}/mods/search-sources` | `200 {items:[{id,packId,namespaceIds,displayName,nameZh,fileName,status,origin}]}` |
| GET | `/api/packs/{packId}/catalog/search-coverage` | `200 {current,missingModSources}` |
| POST | `/api/packs/{packId}/catalog/prepare-search` | 无请求体，`202 {accepted:true,state}` |

来源列表返回已安装成员和内置 Minecraft 成员。`id` 是成员 ID，用于打开该成员的归档及配方。`namespaceIds` 从当前成员的模组 ID 和所选 JAR 已登记的声明合并，旧成员没有 `mod_id` 时也能用现有 JAR 声明定位。显示名来自成员记录，社区中文名按本地缓存的平台 slug 反查。没有对应译名时 `nameZh` 为空，展示使用 `displayName`。查询只读取本地成员、JAR 和已缓存项目元数据。缺少整合包返回 404。

`search-coverage` 只读。两个字段均为布尔值。

- `current` 表示已发布目录与当前配置和来源修订一致。
- `missingModSources` 表示至少一个已安装模组缺少对应当前选择和解析环境的发布来源。

R/U 用该接口判断是否缺少来源。目录覆盖所有来源时，当前方向的目录语义仍可能不完整。已确认该方向没有目录配方且语义不完整时，关系页面会同时查找原包候选。已有目录结果也可手动展开原包配方。接口不提交任务，缺少整合包返回 404。

用户发起跨模组语义搜索时，前端可以在读现有目录的同时提交准备意图。按单一来源查配方或浏览归档时直接查对应 API。普通目录和归档 GET 请求都不会提交跨模组语义解析任务。

- `ready` 表示当前发布目录覆盖已安装模组来源。运行时未知和自定义定义仍可能使目录标为部分完成。
- `pending` 表示已提交后台准备，或已有能覆盖该请求的任务。
- `attempted` 表示当前输入已有一次自动准备记录，且现有发布仍缺少覆盖。已有手动重试入口继续可用。

准备请求仅检查配置修订号、发布代次和来源解析绑定。缺少模组来源时复用已有的增量批量解析及后续目录发布，只有发布待更新时复用目录任务。工作进入空闲队列；前台可读可用的发布目录。整合包、配置修订号、解析环境及解析/目录版本相同的重复请求持久去重，失败、取消及进程重开保留去重记录。创建任务时在事务内重核配置和覆盖，避免同一范围并发提交。缺少整合包返回 404，已归档返回 409，队列不可用返回 503。三个接口均返回 `Cache-Control: no-store`。

[来源响应 fixture](../../../apps/web3/src/api/fixtures/modSearchSources.json) · [覆盖响应 fixture](../../../apps/web3/src/api/fixtures/catalogSearchCoverage.json) · [准备响应 fixture](../../../apps/web3/src/api/fixtures/catalogSearchAdmission.json)

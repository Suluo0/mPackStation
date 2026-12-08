# DTO 约定

## CatalogResourcePage / CatalogResourceDefinition

分页摘要与单条原文分开。CatalogResourcePage 包含 generation/stale/completeness/locale/nextCursor/resources；摘要只有选定名称、来源、类型、状态和有证据的关系。CatalogResourceDefinition 用显式 generation/keyId 定位赢家，返回输入 revision 与完整 rawText。字段、预算、错误和真实 fixture 见 [资源查询契约](./catalog-resources.md)，前端 zod 位于 apps/web3/src/api/catalogQuery.ts。现有页面尚未接入，不代表全目录加载已移除。

查询参数增加 ns/f/fmode，并允许 q 的标签、命名空间前缀及 /正则。响应字段保持；非法正则返回空集合，执行超限明确返回 422/catalog_search_budget_exceeded，不返回部分结果。通用 resourcefs.Filter 的 Field/Text/Aliases 由宿主解释，不把 MC 概念或固定正则依赖写入独立模块。细节见 [正则 ADR](../decisions/ADR-2026-10-10-catalog-regex-query.md)。

## WorkbenchFolder

`{id:string,area:"project"|"game"|"mods"|"items"|"recipes"|"assets"|"quest"|"content",parentId:string|null,name:string,categoryKey?:string}`。mods 必须提供稳定 categoryKey，其它分组省略；根 parentId=null。详见 [目录契约](./workbench-folders.md)。Git format=3 的可选 folders 复用此结构；旧清单缺字段保留当前目录。

## ModDescription

`{packId:string, modId:string, sha1:string, description:string|null, source:"custom"|"builtin"|"platform"|"archive"|"none"}`，详情见 [简介契约](./mod-description.md)。空声明与读取失败分别由正常 null 和错误信封表示。

同一领域对象在所有接口复用同一对外结构。Go DTO 必须显式声明 `json` tag；前端响应必须经过对应 zod schema。

## PackAsset

`{id:string, kind:"resourcepack"|"datapack"|"runtime", name:string, path:string, sha1:string, sizeBytes:number}`。path是包实例内的完整相对路径，sha1为40位实测十六进制，sizeBytes为非负整数。列表采用ListEnvelope，缺少绑定/文件或验证失败不得伪造资产。runtime表示其它明确列出的项目文件。资产独立于Mod，不伪造canonicalModId或selectionId。

## Task

```json
{"id":"task_...","type":"build-pack","title":"构建整合包","packId":"pack_...","packName":"示例包","status":"running","progress":42,"error":null,"startedAt":"2026-08-30T03:58:54Z","finishedAt":null}
```

`status`：`queued` / `running` / `paused` / `success` / `failed` / `cancelled`。`type` 是开放字符串，未知值原样返回，不得变成空串。无值字段返回 `null`，不省略。

`startedAt` / `finishedAt` 使用带时区的 RFC 3339 时间，允许 UTC `Z` 或显式偏移（例如 `2026-10-08T00:31:52.452+08:00`）；客户端不得只接受 `Z`。任务列表、详情及控制返回共用校验规则，无时区或非法日期仍拒绝。

## ListEnvelope

所有列表统一返回：

```json
{"items":[],"next_cursor":null,"total":0}
```

即使当前实现不分页，`next_cursor` 也返回 `null`。`total` 始终为整数。

## PackLogAsset

Git清单format=3资源引用：`{id,kind,name,path,sha1,sha256,sha512,sizeBytes,required,downloadUrl?}`。kind与PackAsset一致；id由包ID和完整相对路径确定；SHA-1/256/512分别为40/64/128位十六进制，大小为0至200 MiB。path为规范相对路径，禁止mod路径、Git/私有同步目录及应用生成content/quests等保留路径；大小写冲突也拒绝。assets始终是数组，不能省略或为null；format=1/2旧历史没有该字段时保留当前资源选择。before/after通过现有VCSRestoreFile的JSON字段返回，不新增资源下载或绝对文件路径到列表DTO。

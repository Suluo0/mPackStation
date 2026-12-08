# 工作台目录契约

记录时间以本机时间为准；本文配套 WK2-C01。目录是项目内容的组织信息，不是文件系统路径；创建、重命名和删除目录不得移动模组 JAR。

## DTO

`WorkbenchFolder`：`{id:string, area:FolderArea, parentId:string|null, name:string, categoryKey?:string}`。

`FolderArea` 为 `project | game | mods | items | recipes | assets | quest | content`。根目录的 parentId 为 null；子目录的父目录必须在同一项目、同一分组内。mods 目录必须有稳定 categoryKey；其它分组省略该字段。新 mods 目录以目录 ID 为 categoryKey，重命名不改变成员归属。标识及 categoryKey 供客户端组织内容，不作为用户侧名称。

前端 schema：`apps/web3/src/api/folders.ts`。跨端 fixture：`apps/web3/src/api/fixtures/workbench-folder.json`。

## 接口

| 方法与路径 | 入参 | 成功响应 |
|---|---|---|
| GET `/api/packs/{packId}/folders` | 可选查询 area，省略或空值返回全部分组 | 200 ListEnvelope，空结果 items=[]、total=0、next_cursor=null |
| POST `/api/packs/{packId}/folders` | `{area,parentId:null或父ID,name}` | 201 WorkbenchFolder |
| PATCH `/api/packs/{packId}/folders/{folderId}` | `{name}` | 200 WorkbenchFolder，ID、父目录、成员键保持 |
| DELETE `/api/packs/{packId}/folders/{folderId}` | 无业务入参 | 204，仅允许空目录 |

新建和重命名要求名称 1–128 个 Unicode 字符，不能有首尾空白、控制字符或斜杠，不能为 `.` 或 `..`。同一父目录下名称按 SQLite NOCASE 比较不重复；不同父目录可同名。层级上限 16，每项目最多 2000 个目录。

错误采用现有信封：非法分组、名称、空父 ID、层级超限返回 400 invalid_argument；项目、目录、父目录不存在以及跨项目/分组父引用返回 404 pack_not_found（复用现有未找到映射）；重名、容量超限、有子目录或有未移除模组成员返回 409 conflict。DELETE 不递归删除成员。写请求沿用公共 Host/Origin 校验。

创建、重命名、删除及活动/审计/outbox 写入在同一事务中。模组 PATCH 写 category 时，在同一事务内确保目录存在；未知的保留 wdir- 键拒绝，不能凭键生成另一目录。目录整理不改变目录解析的 config_revision 或 source_revision。

## 兼容及 Git 清单

迁移 0034 将原有非 builtin、未移除模组的非空分类补成根目录。原名称和 categoryKey 保留；旧名称中的斜杠是原标签，不推断为层级。已有大小写不同分类保留，数据库唯一性使用原样名称；新的创建/重命名使用更严格的 NOCASE 校验。

Git pack-log format=3 增加可选 folders 字段，结构为 WorkbenchFolder 数组。新快照始终写数组，包括空数组；旧快照缺少字段时保留当前目录。字段存在则与模组成员及包状态一起恢复；恢复验证唯一身份、项目归属、父节点、同组关系、循环、层级和模组成员键。format=1/2 不接受 folders 字段。目录的运行期时间戳不写入 Git 清单。

旧清单恢复模组成员时同事务补齐没有目录记录的历史分类；已有目录和稳定键照常复用。

验证：store 迁移/重开、service 层级/归属/事务、HTTP 契约、Git 清单恢复及失败回滚、前端 schema/请求契约。左侧树交互通过拦截传输的浏览器夹具：八分组及根入口、嵌套、重读、稳定归属、空目录删除、失败重试及项目隔离。共享服务迁移和真实项目目录/Git历史恢复仍待验收。

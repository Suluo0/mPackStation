# 平台发布

- Modrinth 可向已存在的项目发布已登记的 `.mrpack` 产物。服务端使用 `MODRINTH_TOKEN`，要求该令牌对项目具有版本读取和创建权限。现有项目必须为整合包。提交时使用现有发布接口的 `projectId`（项目 ID 或 slug）和 `versionId`（版本号）。游戏版本、加载器取自制品，更新说明取自登记版本。[Modrinth 创建版本](https://docs.modrinth.com/api/operations/createversion/)
- 同一 Modrinth 项目和版本号复用本地发布记录，包括用户换用幂等键时。远端已有同版本号及同 SHA-512 的制品时回填发布记录。远端同版本号对应不同制品时拒绝上传。
- 请求超时、上传后断线或回执缺失时返回 `publishing` 与 `publish_outcome_unknown`。核对结果和对此状态的显式重试只发 GET。没有查询结果时继续保留该状态。已确认拒绝的上传可显式重试，重试前先检查远端。
- CurseForge 发布需要 CurseForge 作者令牌及平台支持的整合包产物。现有 CurseForge Core API Key 用于查询和下载。当前构建产物为 Modrinth `.mrpack` 或调用方自备的普通 ZIP，界面只提供 Modrinth 发布入口。[CurseForge 上传 API](https://support.curseforge.com/support/solutions/articles/9000197321-curseforge-upload-api)


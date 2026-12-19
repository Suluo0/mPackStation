# 平台发布

构建面板按包读取发布记录，显示项目和版本号。读取失败时允许重新读取，在成功取得记录前禁用提交。重新打开后用请求中的原始别名或正式项目 ID 匹配同一版本。待核对记录仅提供「核对结果」，明确失败的记录提供「重试」，已发布记录显示回执。同一目标已有这些记录时禁用新提交。旧记录缺少目标时仍可展示已知信息，最终去重与状态校验由服务端执行。

版本号核对和已有回执核对都使用发布时固定的项目 ID、版本号和 SHA-512。已知回执还需匹配远端版本 ID。项目别名先换成平台返回的正式 ID。无法确认来源的列表、重复匹配、损坏或超限的响应均不能证明远端不存在该版本。未知结果仍保留待核对状态，不能据此再次上传。已有回执的核对无需重新读取本地导出文件。

- Modrinth 可向已存在的项目发布已登记的 `.mrpack` 产物。服务端使用 `MODRINTH_TOKEN`，要求该令牌对项目具有版本读取和创建权限。现有项目必须为整合包。提交时使用现有发布接口的 `projectId`（项目 ID 或 slug）和 `versionId`（版本号）。游戏版本、加载器取自制品，更新说明取自登记版本。[Modrinth 创建版本](https://docs.modrinth.com/api/operations/createversion/)
- 同一 Modrinth 项目和版本号复用本地发布记录，包括用户换用幂等键时。远端已有同版本号及同 SHA-512 的制品时回填发布记录。远端同版本号对应不同制品时拒绝上传。
- 请求超时、上传后断线或回执缺失时返回 `publishing` 与 `publish_outcome_unknown`。核对结果和对此状态的显式重试只发 GET。没有查询结果时继续保留该状态。已确认拒绝的上传可显式重试，重试前先检查远端。
- CurseForge 发布需要 CurseForge 作者令牌及平台支持的整合包产物。现有 CurseForge Core API Key 用于查询和下载。当前构建产物为 Modrinth `.mrpack` 或调用方自备的普通 ZIP，界面只提供 Modrinth 发布入口。[CurseForge 上传 API](https://support.curseforge.com/support/solutions/articles/9000197321-curseforge-upload-api)


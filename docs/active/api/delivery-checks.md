# 交付检查与构建来源

## 运行面板使用的制品

第 58 号迁移新增 `pack_run_artifacts`，每个包最多记录一个安装目标。组合外键限定制品必须属于该包。新建与复用已校验的 `.mrpack` 都在核对构建输入的同一事务内记录选择，保留原制品的创建时间、来源指纹和字节。失败、撤销事务及其他格式的导出不会置换选择。运行面板只读取可用制品。旧库没有选择记录时按创建时间和 ID 降序取首个可用的 `.mrpack`。

## 检查与追溯

- `POST /api/packs/{packId}/delivery-checks/run` 使用 `packVersionId` 读取服务器上的版本、依赖、内容和任务书修订，并按构建规则装配归档输入。过往调用方仍可提交补充 `checks`，补充结果只能提高告警或阻断等级。
- `GET /api/packs/{packId}/delivery-checks?packVersionId=…` 返回检查时的 `inputFingerprint`。当前版本输入或实际装配文件变化时，旧结果返回 `stale`。曾只按包 ID 和版本 ID 记录的检查也需重跑。包级内容工作台检查的查询保持可用。
- 构建按同一套规则重新检查。只有其指纹相同的持久阻断检查可阻止构建。正式版本固定来源，调试草稿可在相同版本下保留多次独立输入。归档文件、版本身份、锁、应用内容/任务书修订与规范化构建参数共同参与指纹。
- `GET /api/packs/{packId}/artifacts/{artifactId}/inputs` 返回该制品的规范来源清单，包括归档内各条目相对路径、SHA-256 和字节数。对原始 JSON 计算 SHA-256 得到制品的 `sourceFingerprint`。既有记录在构建时没有保存这份清单，查询会返回 `artifact_inputs_unavailable`。


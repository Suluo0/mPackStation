# 独立资源模块统计与搜索辅助阶段报告

记录时间：2026-10-10 19:37:00，本机时区Asia/Hong_Kong，分支DEV_2610-WK2，核对HEAD `e683b07db64bce838964451e31f8267a0db4f3db`。

## 目标与进展

完整目标“按方案推进，并在方案完成后进行测试”保持active。本轮交付手册H01：`/api/packs/{packId}/catalog/stats`、`/catalog/namespaces`、`/catalog/tag-suggestions`、`/catalog/filter-counts`四个只读端点完成`httpapi→service→store`链路与正式契约，前端补`src/api/catalogMetadata.ts`的zod边界与跨语言oracle夹具。计数只读已发布查询投影（`catalog_query_entries`、`catalog_query_recipe_refs`、`catalog_query_terms`、`catalog_tag_members`），在完整指定版本上先算后分页，不读定义正文、不加载全目录、不查询兼容旧表。

本轮不新增migration、不改`catalog_generations.query_version`取值、不加依赖，因此已发布的旧generation无需重建目录即可支撑界面迁移。独立模块边界不变：MC语义由service解释，store只提供通用分组与去重计数，SQL与HTTP都不进`modules/resourcefs`。实际页面仍使用旧Provider全目录，本轮没有新增调用者，也未移除全目录；Provider切换与消费者迁移属H03—H06，仍未完成。

口径按证据固定并写明与旧行为的差异：`craftableItems`按`role='output' AND ref_kind='item'`的去重目标ID计，不按certainty过滤、不含`item_tag`与`mention`，可合成集合含未出现在物品列表里的直接输出（夹具13物品对5可合成），与`items`非包含关系、不可互相校验；标签成员只计该generation已确认成员，同一标签ID在两个registry是两个内容键；命名空间并列改为`count`降序、`ns`升序的可复现规则（旧实现随旧快照出现顺序而变），`ns=""`仅出现在非MC资源类型，`prefix`为不区分大小写子串且对无冒号资源按完整ID匹配，逐条保留旧`indexCatalog`与`matchNamespace`本身不一致的两处行为。0与不可用严格区分：未就绪409`catalog_query_not_built`、无目录409`catalog_not_built`、游标或版本冲突409`catalog_cursor_conflict`、正则超预算422且整次作废，计数失败不返回部分结果。

## 验证

九道门禁全部`exit=0`：独立模块在`GOWORK=off`下的测试与vet、固定原生匹配器测试与vet、后端无缓存完整`go test -count=1 -p 1 ./...`、`go vet ./...`、`go mod verify`、前端23个Node测试文件100项、`npm run build`。源码指纹后端侧2353、前端侧223，相对sort阶段基线（2348/219）后端新增5、前端新增4且`removed=0`，改动集合恰是本轮文件；跨语言oracle由生产前端函数重新生成（13/6/5、18条筛选例、6条标签例、5个命名空间），把`craftable`、单个条件数或单个标签成员数改成其它值会同时让Node parity与Go store oracle失败，恢复生成夹具后两侧复绿；真实HTTP响应与已提交夹具`catalog-metadata-helpers.json`逐字节一致并以`-count=2`复验。

本轮修掉一处生产UI缺陷：标签建议改为数字后`FilterBuilder`仍写`t.members.length`，界面会渲染“undefined 物品”，已改为`${t.members}`并由parity测试与构建锁定。测试只使用临时SQLite、内存HTTP recorder与普通Go/Node进程，不启动额外应用服务。

证据：`../../tests/evidence/resourcefs-2026-10-10/h01-metadata-verification.json`、`h01-metadata-frontend-verification.json`、`h01-gates-summary.txt`。契约：`../../api/catalog-metadata.md`；接力手册：`../../architecture/resourcefs-agent-playbook.md`。

## 剩余范围

下一项是H02（按需详情、图标、标签与解析状态的固定generation读取端口），随后H03统一前端请求/取消/有限缓存，H04/H05迁移物品列表、搜索、R/U与配方视图，H06才切断旧全目录主链路。四个辅助端点的真实调用者必须按已定契约名字接入，不另造接口。H01验收仍待§7.2逐条核对与用户确认：本轮固定服务实测未监听，未按当轮授权用`scripts/dev.ps1`/`dev-stop.ps1`起停共享栈，未触碰`%TEMP%\mpack-data`、未加载新schema、未导入新包、无浏览器回归、无游戏/GPU压力/分析器/强制GC；影响界面的两处改动只由Node parity与生产构建覆盖，不声称已在浏览器验证。

完整FS-00至FS-07、WK2-P01及原有未验收事项继续有效，不能把本阶段视为1.7GB或交互卡顿已修复。`pack-44a01868d84cd1248352802b`与原导入备份保留，无提交或推送，未reset/clean他人既有改动；既有前端Zod注释、混合导入与大包构建警告保持。implementation_goal=active、verification=partial、acceptance=pending、documentation=complete、context_completeness=partial。

# ADR：在已发布资源索引上执行有界正则查询

创建时间：2026-10-10 08:12:09。本机时区 Asia/Hong_Kong，分支 DEV_2610-WK2。

## 决定与模块边界

迁移工作台已有 /正则搜索到宿主的已发布 SQL 目录查询，覆盖顶层 q 与 f 文本条件；只匹配指定 generation 的 ID 和多语言名称，不加载正文、不在当前页内筛选、不静默回退全目录。通用 resourcefs 仍只声明宿主查询契约，不依赖正则组件、SQLite、HTTP 或 MC 规则。

宿主 catalogtext 使用固定原生 Go 正则引擎、UTF-16 输入与表达式、JavaScript 查询小写/空白规则，并过滤 .NET 特有分组。宿主 store 只为实际正则查询建立有限生命周期的会话，参数化 SQL 调用匹配函数；构造模块和普通查询不启动扫描。结束/失败/取消均移除会话并释放并发槽位。

沿用当前生产前端的 new RegExp(q.trim().toLowerCase().slice(1), 'i')，不另加 u/g，也不把末尾斜线当作 flags 分隔符。支持反向引用、前后向断言、局部 i/m/s 修饰；非法表达式沿用空匹配规则。默认 ignore-case 与局部修饰在不同浏览器版本中的支持范围仍需真实页面回归，不把 Node 对照视为浏览器全功能证明。

## 组件与有限兼容修补

固定 github.com/dlclark/regexp2/v2 v2.8.4，MIT，原生 Go 无额外运行时依赖。上游 commit e8c451ca75d22a6862c1e9b9f8f03175d20fcdda。宿主通过显式 replace 引入 third_party/regexp2 的 mps1 兼容快照；不是未经修改的上游组件。原始 2000 个文件共 1836801 字节，保留原测试、语料、LICENSE、ATTRIB，并保存逐文件源指纹、四个原文件的 PATCHES.diff 和本地修补说明。

跨语言回归暴露了非 u 模式 case folding、中文词边界、identity/control escape 和四种 JavaScript 行终止符差异。有限修补分别在树节点、字符集、解析器和 matcher；宿主额外改写 .NET 锚点转义，保留上游扩展模式和原始测试的行为。升级时重做源指纹、差异审查、原始完整测试及前端语义对照。此快照没有宣称完整 ECMAScript 实现。

查询默认小写使用 golang.org/x/text v0.43.0 的 cases/language，BSD-3-Clause，支持 dotted-I 展开与上下文 sigma；Caser 有状态，每次调用单独构造。两项许可副本在 internal/catalogtext。Go 标准 regexp 保留线性执行优点，但不能保持这里已存在的反向引用/断言功能；采用原生组件避免生产查询启动 JavaScript 子进程。这个决定仍需维护兼容补丁，并承担回溯引擎的执行预算成本。

体积记录只是源快照大小，不能代表二进制增量、进程净内存或完整前端性能。初始化仅注册 SQL 函数，编译按请求执行；上游超时钟会在需要超时的匹配时运行，并按其正常生命周期停止，宿主不修改全局钟周期。真实包时延和整体内存尚未验收。

## 索引路径、预算与游标

解析树只提取能证明必含的至少三个 ASCII 非空白字符作为必要子串，交给现有范围 token/gram FTS 候选；可选、分支、断言不猜测。候选仍核对原始名称的完整正则。没有可证子串则匹配 pack/generation 范围内的索引词；不读取原文或拼音当作正则文本。

全请求 500ms 上下文（排队、编译、SQL），最多 250000 次词匹配，最多两个并发正则会话；单次匹配 8192 回溯槽位、10ms 近似超时、2048 缓存输入单元。上游钟约 100ms 一次检查，不能把配置值描述为严格实时保证。超时/回溯/词预算失败映射 422/catalog_search_budget_exceeded，返回整页失败；调用方取消保留取消错误，不伪装空集合或部分成功。

复用 schema38 原始索引词，无新 migration/持久投影版本。正则游标除原有包、generation、筛选、语言、limit 外还绑定 RegexVersion 和词预算；规则变化使旧游标明确冲突。旧 generation 的名称不受新发布污染。

## 验证范围与剩余工作

显式生成的生产前端/Node v24.19.0 oracle 有 50 个物品、125 个表达式、31250 次词匹配、387 组 SQL 查询条件。包含 UTF-16、中文/多语言、sigma/long s/Kelvin/sharp s/dotted-I、换行/空白、反向引用、断言、局部修饰、非法语法、字母转义及 AND/OR 标签/命名空间条件。

另验证 241 条完整分页/去重、原始空白名称、FTS 实际查询计划、历史名称与游标隔离、SQL callback 超限恢复、并发隔离/取消/清理、病态回溯明确失败、HTTP 真路径与前端错误处理。最终完整门禁记录时间：2026-10-10 08:16:21。独立resourcefs、固定兼容组件和后端无缓存完整测试/vet及go mod verify通过；2342个模块/后端/完整组件快照、SQL、夹具、许可及依赖文件指纹稳定。前端21文件91项Node回归与生产构建通过，217个源码/测试/夹具/配置指纹稳定。125表达式31250次词匹配和387组查询对照生产前端；241结果完整分页、原始名称、历史版本/游标、FTS计划、取消/预算/并发隔离和HTTP路径通过。实际页面、整包性能和新包尚未验收。证据：../tests/evidence/resourcefs-2026-10-10/regex-final-verification.json、regex-frontend-verification.json。

实际 CatalogState/ItemGrid/Recipe 尚未统一切到分页接口；排序、计数/末尾导航、更多别名、来源/外部变化/增量发布、移动删除恢复及真实修改/Git/固定构建与新包回归仍待完成。完整 FS-00..FS-07 目标保持 active。

参考：[上游组件与超时说明](https://github.com/dlclark/regexp2)、[ECMAScript Canonicalize/词边界语义](https://tc39.es/ecma262/multipage/text-processing.html#sec-runtime-semantics-canonicalize)、[Go cases 的状态约束](https://pkg.go.dev/golang.org/x/text/cases)。本项目契约见 [catalog-resources.md](../api/catalog-resources.md)，快照审计见 ../tests/evidence/resourcefs-2026-10-10/regex-upstream-verification.json。

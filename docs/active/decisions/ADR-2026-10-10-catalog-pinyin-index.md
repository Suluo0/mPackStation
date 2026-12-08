# ADR：在发布阶段准备拼音，查询已保存的音节索引

创建时间：2026-10-10 07:16:28。本机时区：Asia/Hong_Kong。分支 DEV_2610-WK2。

状态：拼音索引阶段已实现并通过完整门禁，实际页面尚未切换，整体方案仍实施中。

## 问题与选择

现有前端 catalogSearch.ts 使用 pinyin-pro@3.29.4，实现纯 ASCII 字母查询的全拼、首字母及逐音节混合匹配，支持从名称中间开始，不跳过音节。要移到后端分页搜索，不能只对当前页转换名称，也不能只存全拼/首字母而丢掉混合规则。

采用宿主 catalogtext 适配器准备名称的拼音形态，存入已有目录 generation 的派生查询表。resourcefs 通用核心不新增拼音、MC 或数据库依赖。每次目录发布处理已有语言名称；交互查询不调用转换器，不加载所有名称，不枚举 2^n 种混合拼法。

## 依赖与替换边界

后端引入固定版本 `github.com/yngpiu/pinyin-pro-go v0.0.0-20260627161159-30549cfd9d96`，提交 30549cfd9d96f0ea7aff7cca5a575e7ed57d6b1b。它是 pinyin-pro 的纯 Go 移植，包含词组和多音语义；模块 go.mod 无外部依赖。参考 [模块文档](https://pkg.go.dev/github.com/yngpiu/pinyin-pro-go@v0.0.0-20260627161159-30549cfd9d96)，本地核对实际模块代码、go.mod 和 LICENSE，并通过两种语言的行为对照；不以 README 的准确率或性能数字代替本项目验证。

MIT 许可副本保留于 apps/server/internal/catalogtext/LICENSE.pinyin-pro-go，包含原作者和移植作者。go.sum 固定模块校验；不依赖运行时下载、Node 进程或 JavaScript VM。转换器在宿主导入时初始化固定词典/分词树，新增固定内存与启动成本；它不启动 worker、监听、服务或目录扫描。当前没有独立启动/常驻内存改善的实测结论，真实包预算仍需验收。

2026-10-10 07:22:58 补充观察：单个独立转换器进程（Go1.27.0，无强制GC、无分析器、只转一次“悦灵刷怪蛋”）在 main 入口 HeapAlloc=15,167,576 字节，转换后=15,168,960；HeapInuse=15,794,176、Sys=33,181,696。下载源码包1,579,456字节，含测试。上述进程计数含Go运行时，不是依赖净增量，也不代表实际后端、浏览器或1.7GB问题的验收。观察代码和输出保留在 tests/evidence/resourcefs-2026-10-10/pinyin-converter-observation.go.txt 与 pinyin-converter-memory.txt。

上游 GitHub 页面本轮访问返回404，而 Go 模块代理能取得固定源码并校验。该组件尚无稳定标签，因此只在 catalogtext 中使用其 Pinyin API，不暴露它的类型，不注册可变全局自定义词典；后续可替换这个适配器。更新转换器必须更新 PinyinVersion、重新发布查询投影，并通过锁定前端的回归夹具；不能将旧拼音索引继续当作新语义。

备选：仅按汉字转换的 Go 库需要另补词组与多音规则；在后端运行 Node/JS 引擎增加运行依赖和生命周期；手工移植完整词典/分词算法增加维护面。当前选择以已验证的原生组件维持既有行为，再保留明确替换点。

## 索引与查询

migration0038 增加 catalog_query_pinyin、catalog_query_pinyin_syllables 与外部内容 FTS5，并通过触发器维护增删改索引。所有记录归属真实 name term 和 generation，作用域/身份 guard 防止跨包、跨版本及把 ID 词误作显示名称。删除所属记录时级联清理，保留旧目录时保留旧拼音。

全拼/首字母子串通过编码 gram FTS 候选核对完整字符串；混合匹配通过索引音节起点及 (term_id,syllable_no) 邻接查找。每步消耗一个完整音节或一个首字母，不跳过音节。UNION 合并相同 (term,next,consumed) 状态，避免枚举指数级拼法。查询参与整个指定版本，再排序分页；不截断候选、不把当前页作为搜索范围。原文命中排序优先，拼音在后，游标保留该排序值。

query_version 包含转换器版本。升级保留原数据，不在 migration 内重建；旧查询投影返回 catalog_query_not_built，用户显式重建沿用现有目录任务。HTTP/zod 字段不变。后端尚未迁移 #标签概念、@来源、正则、组合筛选和更多别名语义，不能据此直接删除现有前端搜索。

## 验证依据

generate-pinyin-contract.mjs 从锁定前端转换器和实际 pinyinMatchName/textMatchItem 生成可复核夹具：41 个名称、883 个逐名称查询与311个查询对所有名称的完整匹配集合，覆盖多音词、繁体、数字/英文混合和名称中缀。Go 转换器与 SQL 结果分别核对；前端测试再次读取同一夹具核对生产谓词，避免双方只测试同一份 Go 实现。

另测 241 条结果的全拼/首字母/混合分页完整性、原文优先、多语言名称、禁止跳字、改名与历史版本隔离、实际 SQL 查询计划、37升级/重复打开、FTS一致性/删除级联、作用域/身份拒绝、HTTP完整/首字母/混合请求。最终完整门禁、源码摘要和真实包限制见 [实施进度](../issues/backend-project-filesystem-progress.md)。

最终验证时间：2026-10-10 07:24:35。独立模块/后端完整测试、vet、go mod verify、前端89项回归与生产构建通过，源码指纹稳定；证据见 ../tests/evidence/resourcefs-2026-10-10/pinyin-final-verification.json 和 pinyin-frontend-verification.json。

# resourcefs

模块路径：`github.com/Suluo0/mPackStation/modules/resourcefs`。目前通过同仓 `v0.0.0` 和相对 replace 开发，尚未发布可下载版本；模块可在 `GOWORK=off` 下单独验证。

独立 Go module：受约束的项目文件/归档访问，可恢复保存流程和可注册解析器的索引编排。生产持久化与检索由宿主显式实现 `Store`；模块不依赖 M Pack Station、SQL、HTTP、MC 或任务队列。

当前是分阶段实现，完整后端文件系统仍在推进。M Pack Station 已提供持久 SQL 文件 Journal、任务保护的候选解析，以及已有目录版本的 SQL 分页、中文短词/多语言名称、全拼/首字母/混合拼音、标签与组合筛选、有界正则搜索、关系与单条定义适配。拼音转换只在宿主发布阶段执行；正则引擎与语义也由宿主适配，不成为通用模块的依赖。递归监听、目录分页、删除/移动恢复、跨文件失效、更多别名、排序/总数/末尾导航、固定构建快照和实际前端按需读取仍需继续实施。

## 独立验证

在本模块目录执行：

```powershell
$env:GOWORK = 'off'
go test -p 1 ./...
go vet ./...
```

`examples/smallhost` 是非 MC 示例，测试通过临时目录完成文件保存、解析和查询。其内存 Store 仅为示例：没有生产持久性、并发能力或完整分页，不是生产回退。示例命令只接受明确指定的空测试目录，创建 `resourcefs-demo.json`，已有同名文件不会被覆盖。

## 接入规则

打开授权根，显式配置可写性、路径写入策略和字节预算；注册解析器并注入 Store，再创建 Project。查询不触发扫描。Save 返回的是文件已保存，不是索引已就绪；后台任务调用 IndexFile，Store 负责原子发布和拒绝旧输入。Close 前宿主须停止/取消相应工作。

只需要文件能力时使用 NewFileProject 并注入 Journal，不需要实现假的索引方法。它可 Read/List/Save/Recover；Query 和 IndexFile 返回 ErrNotReady。Journal 与 IndexStore 分离，完整 Store 组合两者。示例内存实现仍仅用于独立接口测试。

只接受候选解析时使用 NewParsingProject，注入 ParsingStore（Journal + ParseStore）和 Parser；接受一个文件不表示完整项目视图已发布。只读查询可使用 NewView(scope, IndexReader)，不需要打开文件根或构造可写项目。View.Query 默认每页60、最多200；ReadDefinition 必须显式给出版本和 key，适配器未提供 DefinitionReader 时返回 ErrNotReady，不偷偷读文件或构建索引。SQL、搜索策略、领域关系与版本一致性由宿主实现，模块不另建生产数据库。

`Resource` 是摘要，`ParsedResource.Definition` 是解析结果的原文，`Definition.Body` 是单条定义查询结果。正文不混入摘要分页，版本固定和光标筛选一致性属于 IndexReader 的契约。M Pack Station 的接入及HTTP契约见仓库根下 `docs/active/api/catalog-resources.md`。

`Query.Filters` 中的字段、文本和别名由宿主解释，通用 View 不写死 MC 概念或搜索语法。M Pack Station 通过 service 展开标签概念，SQL 适配器执行文字/标签/命名空间的 and/or 条件；其它宿主可使用作者、状态等自己的字段。分页版本和条件一致性遵循同一契约。实际页面、更多搜索语法与完整文件生命周期仍未完成。

Store.Prepare 必须持久化操作；Complete 必须在一个事务中完成文件版本与待索引事件登记。持久 intent 未完成时调用 Recover，遇到外部冲突保留新旧恢复字节，禁止自动回滚外部内容。操作日志清理与未决临时文件核对仍需宿主恢复适配器。

Root 的低层 PrepareWrite/ApplyWrite/FinishWrite 是接入持久日志的能力，不允许生产代码绕过 Project/持久日志直接覆盖文件。文件替换行为需要按目标平台验证；当前实现没有把 `os.Rename` 的跨平台原子性作为保证。

公开相对路径采用 `/`，拒绝穿越、符号链接、Windows ADS/设备名和内部恢复文件名。归档入口只读、验证条目与解压预算、按需读取单个条目并校验 CRC；内容指纹和句柄生命周期独立于文件名。

完整设计：`docs/active/architecture/backend-project-filesystem.md`（仓库根下）。

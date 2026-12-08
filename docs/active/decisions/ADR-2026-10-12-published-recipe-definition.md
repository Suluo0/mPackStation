# 单条配方完整定义与物品魔改读取

记录时间：2026-10-12 09:36:01（本机 Asia/Hong_Kong）。

物品魔改保留完整原生定义与自定义字段，不能编辑配方卡的小型展示投影。按固定版本分页列出相关配方，只在选中一条时读取完整定义。新增、未保存保护、同slug重试与If-Match草稿保存保留；role=all在服务端合并直接/标签/输入/输出/提及关系，去重后计数与分页。

原definition端点只读选中源定义；兼容发布的配方可能没有源定义关联，旧魔改仍可从整包payload读取。migration0046为这些配方保存不可变原生体和pack/generation/key绑定，相同SHA-256正文只存一次，绑定ID真实持久。仅无选中源定义时记录发布字节；选中定义无法读取仍报错，不用兼容字节冒充源文件。历史generation不从可变目录回填，共享库未迁移。

响应新增origin：selected_definition为该版本的选中源定义；published_recipe为发布正文绑定，SourceID/文件路径为空，revision为正文SHA-256，读取复验摘要/长度，超16MiB拒绝，损坏返回catalog_definition_integrity_failed。选中源定义revision继续指既有输入文件版本。编辑草稿记录完整源定义与generation/keyId/definitionId/revision/origin；原模组归档不会被覆盖。

删除版本/包会释放绑定，孤立正文回收仍属FS-07/H09待办。游戏应用、文件/Git/构建闭环、顶部详情/进度图标/链路递归和Provider全量读取仍未完成，真实性能与完整模块未验收。

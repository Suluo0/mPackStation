# Minecraft AI 调试启动

第一版支持 Windows 上的 Minecraft 1.21.1 + NeoForge 21.1。mPackStation「运行」面板的「AI 调试启动」复用托管启动。启动器把调试桥 JAR 临时放入选定实例，并报告 Java PID 和调试会话 ID。桥接端开始回应后，MCP 才将该会话标为就绪。

## 构建

Windows 上用已安装、与目标版本匹配的 NeoForge 21.1.247 客户端运行库构建桥接 JAR。使用 JDK 21。

    scripts/build-launcher.ps1 -AiDebugRuntimeDir <实例运行库目录> -AiDebugVersion <版本目录名> -AiDebugJavaHome <JDK21目录>

同一次构建将启动器与 mpack-ai-bridge.jar 安装到 .tools/launcher。手动开发时也可运行 launcherCore/ai-debug/build.ps1 单独构建 JAR。发布产物由包管理流程生成，调试桥由启动器临时部署。

## MCP 配置

在 MCP 客户端中添加一个 stdio 服务，命令使用 Python 3.10 或更新版本，唯一参数为 launcherCore/ai-debug/mcp_server.py 的绝对路径。启动器和 MCP 默认从 %LOCALAPPDATA%/mPackStation/ai-debug 发现用户自己的会话。如果部署时设置 MPACK_AI_DEBUG_DIR，两者使用同一个绝对路径。

| 工具 | 行为 |
| --- | --- |
| mc_sessions | 列出启动中或可连接的调试实例 |
| mc_status | 返回界面、是否在世界中，以及最近一次点击的处理结果 |
| mc_ui | 只读当前可见可用控件及 GUI 坐标。支持按文字或控件类名筛选及限制返回数量，生成 observationId。 |
| mc_observe | 需要画面时返回原生 PNG、完整 GUI 节点树、GUI 和截图尺寸及 observationId |
| mc_click | 使用 mc_ui 或 mc_observe 的 observationId 按节点 ID、GUI 坐标或截图像素坐标点击。坐标参数 space 取 gui 或 pixel。 |
| mc_inventory | 读取当前玩家背包内的物品 ID 和数量 |
| mc_give_test_item | 对启用了命令的本地单人测试世界执行一次游戏内 give |
| mc_stop | 通过游戏的关闭流程退出此调试实例 |

mc_click 的 accepted 表示游戏线程已接收动作。通过 mc_status 的 lastClick 检查执行结果，再重新观察。界面切换、树或尺寸变化后需要新观察。标准控件、模组使用的标准控件与截图坐标均可操作。定制画布可以用截图坐标操作，桥接器也可为具体模组读取其界面状态。启动失败由启动器日志和退出码报告。

调试连接使用本机回环地址、每次启动的随机凭证和 Java PID 校验。结束后启动器撤销会话并回收本次部署的桥接 JAR。

## 世界内与机器调试

世界工具面向当前连接的本地单人实例。读取服务器状态在集成服务端线程执行。图形界面的观察、悬停、点击与容器操作走客户端。方块交互使用 Minecraft 原生右键流程，机器配置动作交给各模组原有处理器。

| 工具 | 行为 |
| --- | --- |
| mc_recipes | 通过当前游戏服务端 RecipeManager 按配方类型和 ID 片段检索。返回实际生效的配方 Codec 内容。 |
| mc_item_probe | 只读查询已注册物品的默认物品栈。传入 `item`，返回所在维度、游戏时间、当前模型未按面剔除的贴图标识（`sprites`，最多 64 项）与是否使用自定义渲染。可选 `tag` 不带 `#`，从单机服务端读取标签是否存在、物品是否属于该标签、总数和按标识排序的前 256 个成员。自定义渲染、逐面模型和运行时染色仍需查看画面。 |
| mc_inspect_block | 读取已加载方块的方块状态、方块实体 NBT、各侧相邻方块和双方的物品及能量能力。 |
| mc_interact_block | 对触及范围内的某一方块面执行玩家右键，从而摆放手中方块或打开容器。 |
| mc_select_item | 用原生物品栏交换操作选取已有物品。 |
| mc_menu 和 mc_slot_click | 读机器及玩家槽位。mc_menu 的 scope 可选 machine、occupied 或 overlays 缩小返回。以容器 ID 和槽位编号走游戏原生点击包。 |
| mc_hover 和 mc_click | 移动游戏内部指针并使用左右键，从而操作依赖逐帧悬停或不同鼠标键的界面。 |
| mc_prepare_test_area 和 mc_test_pose | 在开发用单机存档准备小型测试台及定位玩家，需要该世界启用命令。 |

Mekanism 的浮动配置窗口会加入节点树。Ender IO 的 3D I/O 面板会在 mc_menu 中给出当前原生选中的方块坐标和面。对于只负责绘制的界面元素，可用同帧截图配合坐标。

常规操作先用 mc_ui 定位节点，mc_click 按 ID 或 GUI 坐标操作。读机器内容用带 scope 的 mc_menu。Ender IO 3D 面的原生命中结果可用 mc_hover 后再请求 scope=overlays 验证。需要检查实际渲染、识别没有节点或每帧命中语义的区域时，调用 mc_observe。轻量 GUI 和按范围读菜单只返回一份紧凑 JSON 文本。

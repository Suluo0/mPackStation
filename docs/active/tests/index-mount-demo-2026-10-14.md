# 轻量索引挂载Demo：实包测试结果

日期：2026-10-14。用户要求直接写小Demo验证“正文保留原JAR，只建立/挂载方便搜索的索引，能否一分钟完成”。由当前主Agent亲自实现与测试。没有修改生产解析、搜索API或数据库，没有启动/重启服务，没有迁移共享库；真实JAR与Minecraft缓存只有读取。

**本次Demo达到一分钟：首次生成、校验、保存并挂载索引5.341秒；独立进程重新校验与挂载已有索引1.931秒。** 覆盖原194模组及Minecraft，共195个JAR、1,201,575,197字节输入、360,529条`assets/`和`data/`资源定位记录。它验证轻量资源搜索路线；不等同于此前含完整目录/关系/图标发布的661.628秒工作台流程已提速。

## 真实测量

首次运行缓存无本版本索引；第二次是新进程，从磁盘读取已保存索引，不沿用前一进程的对象。

| 阶段 | 首次索引 | 独立进程复用 |
|---|---:|---:|
| 全部JAR的SHA1核对及SHA256计算 | 1.494秒 | 1.562秒 |
| ZIP目录扫描、两种语言/拼音及倒排索引生成 | 2.813秒 | 0 |
| 每JAR独立索引序列化、Sync与原子保存 | 1.008秒 | 0 |
| 已有索引解码与挂载 | 0 | 0.328秒 |
| **全部索引挂载完成** | **5.341秒** | **1.931秒** |

计时包含中文补充缓存读取、索引文件检查等少量工作，因此合计不精确等于表中分项相加。manifest读取、Go进程初始化和测试查询/正确性扫描不在挂载计时内；此次未测物理磁盘冷缓存或多轮挂载P95，OS缓存/后台负载未控制。

索引总大小169,321,696字节，约161.5MiB；没有复制资源正文、纹理/PNG或完整语言文件。末端HeapAlloc观测首次约507.5MiB、复用约342.3MiB，包括未回收分配，不是峰值或GC后存活内存。这个原型仍有压缩与内存布局优化空间，但本次没有靠忽略校验或免落盘取得一分钟。

## 索引内容与搜索验证

实现位于[Demo源码](../../../apps/server/tools/index-mount-demo/main.go)和[Demo测试](../../../apps/server/tools/index-mount-demo/main_test.go)。

- 每JAR保存独立的资源ID、类别、来源、ZIP条目路径/序号、常规`en_us/zh_cn`名称、拼音及首字母；用Unicode双字符倒排表缩小候选，再核对完整搜索文本。
- 名称只读取相关语言JSON；item/block名称按常规translation key及block fallback关联。没有读取模型/配方正文来做完整语义解析；其他locale、自定义translation key、运行时注册物品不是此次覆盖范围。
- 正文仍在原JAR；索引只持有定位。按需读正文重新核对该JAR摘要，按条目序号与路径确认后读出；输入替换后拒绝旧索引定位。
- 路径/ID、英文、中文、拼音、首字母和kind/source过滤都测试了实际查询。数据保留来源候选，未把跨模组同ID资源擅自解释成确定的游戏winner。

| 实际查询 | 命中数 | 首次/复用索引结果 |
|---|---:|---|
| `minecraft:diamond` | 74 | 一致 |
| `钻石` | 180 | 一致 |
| `diamond` | 1,710 | 一致 |
| `zuanshi` | 180 | 一致 |
| `zs` | 2,358 | 一致 |
| `recipe`且kind=recipe | 43,357 | 一致 |
| source=mekanism | 5,186 | 一致 |

另在全部360,529条真实索引记录上，独立逐字段全量扫描核对上述查询及“无结果”“指定Minecraft配方”两项，共9项，命中数与倒排搜索全部一致。不是只验证搜索有返回。

查询测了30组、每组20次，报告的是每组均摊耗时的分位，不是单次请求尾延迟P95：上述查询均摊P95约0.025至3.438毫秒（首次）、0.050至2.657毫秒（复用）。缓存命中结果有枚举来源和条目路径，不按模糊候选数冒充最终结果。

按需读取的实测样例为`assets/minecraft/models/item/diamond.json`，直接从Minecraft JAR读出102字节有效JSON并记SHA256。单位fixture还证明无效JSON/伪PNG正文不在建索引阶段读取，修改JAR后读取旧索引会拒绝。

一份owo语言文件有9个非字符串值；逐项记录unsupported并保留其余合法字符串，不丢弃整份语言文件。这些未支持值不冒充已解析的文本。

## 如何复跑

在`apps/server`执行，cache使用独立临时测试目录，不指向共享数据目录。首建与挂载分别运行新进程：

```powershell
go build -o index-mount-demo.exe ./tools/index-mount-demo
$demoIndexCache = Join-Path ([System.IO.Path]::GetTempPath()) ('mpack-index-demo-' + [guid]::NewGuid().ToString('N'))
$realManifest = 'D:/workIn/mPackStation/docs/active/tests/evidence/primary-repair-2026-10-14/real-parse-inputs.json'
./index-mount-demo.exe -manifest $realManifest -cache $demoIndexCache -mode cold -output cold.json
./index-mount-demo.exe -manifest $realManifest -cache $demoIndexCache -mode warm -output warm.json
```

普通fixture测试：`go test -count=1 -v ./tools/index-mount-demo`。真实全量扫描对照另设置`MPACK_REAL_PARSE_INPUTS`与`MPACK_INDEX_DEMO_CACHE_PATH`后运行同一测试；默认门禁跳过这个本机输入测试。

## 验证与产品状态

- 三项单位fixturePASS：索引保存/重载与独立查询对照，原正文按需读取/替换拒绝，危险归档路径拒绝。
- 真实195索引/360,529条记录/9项全量扫描对照PASS；冷/热两进程结果一致，两次挂载均≤60秒。
- 全量Go17个测试包PASS、全量vet exit 0、前端tsc/build exit 0；增加真实opt-in对照后单独运行整个Demo测试包再次PASS。
- 当前仅新增独立Demo和测试，没有接入生产路径。完整配方输入/输出关系、标签合并/覆盖、游戏动态物品、图标生成和当前API全部筛选/排序语义仍需生产接入设计；不把原型搜索结果标为完整工作台目录。

本次回答的是用户提出的轻量搜索范围。生产仍走原流程，其661.628秒结论没有被此Demo替代；一分钟轻量索引路线已有实际证据，不再停留在猜测。

证据：[cold JSON](evidence/catalog-performance-investigation-2026-10-14/index-demo-cold.json)、[warm JSON](evidence/catalog-performance-investigation-2026-10-14/index-demo-warm.json)、[真实全量对照](evidence/catalog-performance-investigation-2026-10-14/index-demo-tests-final.log)。源码、输入manifest及运行二进制摘要另见同目录`index-demo-summary.json`。

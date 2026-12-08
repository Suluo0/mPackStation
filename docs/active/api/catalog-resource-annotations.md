# 单资源多语言名称与所属标签分页

记录时间：2026-10-12 09:55:54（本机 Asia/Hong_Kong）。

`GET /api/packs/{packId}/catalog/resources/{keyId}/annotations`

必传generation和view（names/tags）；limit默认20、最大200，cursor为不透明游标。游标绑定pack、generation、key、view和limit。整个匹配数量total与页在同一只读WAL事务内取得；key在该版本不存在返回catalog_key_not_found，不能当作空注释。tags只接受item_model/item资源，过滤block标签，保留confirmed/possible事实。

响应为 `{generation,stale,completeness,keyId,view,limit,total,nextCursor,names,tags}`。names视图names为`[{locale,name,source}]`、tags=null；tags视图tags为`[{keyId,id,certainty}]`、names=null。未请求视图明确null，已请求但确实没有行则为空数组。名称按locale排序、标签按id/key排序；不自动遍历其余页，不含原始定义。

migration0047保存每条翻译实际贡献来源，不能用模型来源代替翻译来源。历史行来源为空字符串，表示未知；不从当前可变目录回填。顶部详情只在展开后读取两类注释；请求与缓存都固定版本。尚无浏览器/真实包验收，Provider和链路迁移尚未完成。

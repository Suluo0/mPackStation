import {z} from 'zod';
import {del, get, patch, post} from './http';
import {loaderLabel} from './packs';

/* 模组域:已装模组、平台搜索、版本选择、依赖解析/锁/冲突、包健康。 */

const page = <T extends z.ZodTypeAny>(item: T) => z.object({
  items: z.array(item),
  next_cursor: z.string().nullable(),
  total: z.number().int(),
});

export const modSchema = z.object({
  id: z.string(),
  canonicalModId: z.string(),
  selectionId: z.string(),
  packId: z.string(),
  source: z.string(),
  projectId: z.string().nullable(),
  versionId: z.string().nullable(),
  displayName: z.string(),
  fileName: z.string(),
  sha1: z.string().nullable(),
  status: z.string(),
  required: z.boolean(),
  /* 镜像源: 另一平台钉死的对应项目; null = 仅单平台。 */
  mirrorSource: z.string().nullable(),
  mirrorProjectId: z.string().nullable(),
  /* origin: manual=手动添加; compat-fix=兼容知识库自动加装的补丁。 */
  origin: z.string(),
  addedAt: z.iso.datetime(),
  updatedAt: z.iso.datetime(),
  /* 用户自定义分类（"优化"/"科技"…），空 = 未分类（0027）。 */
  category: z.string().default(''),
  /* 展示性增强（2026-10-04）：nameZh=社区中文名（别名表反查，可能为 null）；
     description=平台一句话描述（可能为 null）；contentKinds=解析产物精确分类
     计数（空模组判定与展开计数用）。 */
  nameZh: z.string().nullable(),
  description: z.string().nullable(),
  contentKinds: z.record(z.string(), z.number()),
});
export type Mod = z.infer<typeof modSchema>;

export const modDescriptionSchema = z.object({
  packId: z.string(), modId: z.string(), sha1: z.string(),
  description: z.string().nullable(),
  source: z.enum(['none', 'custom', 'platform', 'archive', 'builtin']),
});
export const getModDescription = (packId: string, modId: string) =>
  get(`/api/packs/${encodeURIComponent(packId)}/mods/${encodeURIComponent(modId)}/description`, modDescriptionSchema);

export const lockSchema = z.object({
  id: z.string(),
  packId: z.string(),
  schemaVersion: z.number().int(),
  snapshot: z.string(),
  sha256: z.string(),
  createdAt: z.iso.datetime(),
});
export type Lock = z.infer<typeof lockSchema>;

export const conflictSchema = z.object({
  id: z.string(),
  packId: z.string(),
  fingerprint: z.string(),
  kind: z.string(),
  severity: z.string(),
  status: z.string(),
  summary: z.string(),
  detailPath: z.string().nullable(),
  detail: z.record(z.string(), z.unknown()).nullable(),
  resolvedAt: z.iso.datetime().nullable(),
});
export type Conflict = z.infer<typeof conflictSchema>;

export const packHealthSchema = z.object({
  packId: z.string(),
  mods: z.number().int(),
  installed: z.number().int(),
  pendingErrors: z.number().int(),
  pendingWarnings: z.number().int(),
  healthy: z.boolean(),
});
export type PackHealth = z.infer<typeof packHealthSchema>;

export const projectSchema = z.object({
  id: z.string(),
  slug: z.string().optional(),
  name: z.string(),
  summary: z.string().optional(),
  iconUrl: z.string().optional(),
  downloads: z.number().optional(),
  /* 该模组声明支持的加载器（小写，如 fabric/neoforge）。后端可能拿不到 → 空数组，
     空表示「未知」而不是「一个都不支持」，所以不要拿它做否定判断。 */
  loaders: z.array(z.string()).optional(),
});
export type Project = z.infer<typeof projectSchema>;

export const modSearchSchema = z.object({
  items: z.array(projectSchema),
  next_cursor: z.string().nullable(),
  total: z.number().int(),
  /* 降级搜索结果：本包加载器搜不到东西时，后端摘掉加载器限制重搜得到的、
     明确只支持其他加载器的模组。见 modSearchAllSchema.fallback。 */
  fallback: z.array(projectSchema).optional(),
});

export const modVersionSchema = z.object({
  id: z.string(),
  projectId: z.string().optional(),
  name: z.string().optional(),
  versionNumber: z.string().optional(),
  gameVersions: z.array(z.string()).optional(),
  loaders: z.array(z.string()).optional(),
});
export type ModVersion = z.infer<typeof modVersionSchema>;

/* 双平台并行搜索:单平台失败只进 errors 映射,不阻塞另一平台。
   mirror: 同一模组在另一平台的对应项(后端已按身份表/名称配对合并)。 */
export const searchMirrorSchema = z.object({
  provider: z.string(),
  projectId: z.string(),
  slug: z.string(),
  downloads: z.number(),
});
export const searchAllItemSchema = projectSchema.extend({
  provider: z.string(),
  mirror: searchMirrorSchema.optional(),
});
export type SearchAllItem = z.infer<typeof searchAllItemSchema>;
export const modSearchAllSchema = z.object({
  items: z.array(searchAllItemSchema),
  errors: z.record(z.string(), z.string()).nullable(),
  total: z.number().int(),
  next_cursor: z.string().nullable(),
  /* 降级搜索结果。存在的意义只有一个：让界面说清「为什么按本包搜不到」——
     例如 Fabric 包里搜 Mekanism，主结果为空，这里会带上 NeoForge 版的
     Mekanism，界面据此显示「仅支持 NeoForge」。主结果非空时后端不会填充它。 */
  fallback: z.array(searchAllItemSchema).optional(),
});

/* otherLoadersText 把「该模组支持的其他加载器」拼成一句人话，供降级区说明用。
   返回空串表示这个模组没声明加载器（或只支持本包的加载器）—— 两种情况下
   调用方都不该给出「仅支持 X」这种结论。显示名复用 packs.ts 的 loaderLabel，
   不在这里另立一张表。 */
export function otherLoadersText(loaders: string[] | undefined, packLoader: string): string {
  const mine = loaderLabel(packLoader).toLowerCase();
  const others = (loaders ?? []).map(loaderLabel).filter(l => l && l.toLowerCase() !== mine);
  return others.join(' / ');
}

/* providerLabel 把平台标识（modrinth / curseforge）转成显示名。
   用户不需要知道也不该关心背后搜的是哪个平台（2026-10-04 反馈），
   界面上只在小字里用显示名，不再直接打小写标识。 */
export function providerLabel(provider: string | null | undefined): string {
  switch ((provider ?? '').toLowerCase()) {
    case 'modrinth': return 'Modrinth';
    case 'curseforge': return 'CurseForge';
    default: return provider ?? '';
  }
}

export type ModSearchQuery = Record<string, string | number | undefined>;

function qsOf(query: ModSearchQuery): string {
  const qs = new URLSearchParams();
  Object.entries(query).forEach(([k, v]) => v !== undefined && qs.set(k, String(v)));
  return qs.toString();
}

export const listMods = (packId: string) =>
  get(`/api/packs/${encodeURIComponent(packId)}/mods`, page(modSchema)).then(v => v.items);
export const listContentSources = (packId: string,signal?:AbortSignal) =>
  get(`/api/packs/${encodeURIComponent(packId)}/mods?includeBuiltin=true`, page(modSchema),{signal}).then(v => v.items);
export const modSearchSourceSchema = z.object({
  id: z.string(), packId: z.string(), namespaceIds: z.array(z.string()),
  displayName: z.string(), nameZh: z.string(), fileName: z.string(), status: z.string(), origin: z.string(),
});
export type ModSearchSource = z.infer<typeof modSearchSourceSchema>;
const modSearchSourcesSchema = z.object({items:z.array(modSearchSourceSchema)});
export const listModSearchSources = (packId: string, signal: AbortSignal) =>
  get(`/api/packs/${encodeURIComponent(packId)}/mods/search-sources`, modSearchSourcesSchema, {signal}).then(result => result.items);
export const searchMods = (packId: string, query: ModSearchQuery) =>
  get(`/api/packs/${encodeURIComponent(packId)}/mod-search?${qsOf(query)}`, modSearchSchema);
export const searchAllMods = (packId: string, query: ModSearchQuery) =>
  get(`/api/packs/${encodeURIComponent(packId)}/mod-search?${qsOf(query)}`, modSearchAllSchema);
export const listModVersions = (packId: string, provider: string, projectId: string) =>
  get(`/api/packs/${encodeURIComponent(packId)}/mod-versions?provider=${encodeURIComponent(provider)}&projectId=${encodeURIComponent(projectId)}`, page(modVersionSchema)).then(v => v.items);

/* 兼容知识库推荐: 适用于当前包的常见兼容性模组(人工核实条目)。 */
export const compatRecommendationSchema = z.object({
  name: z.string(),
  reason: z.string(),
  provider: z.string(),
  projectId: z.string(),
});
export type CompatRecommendation = z.infer<typeof compatRecommendationSchema>;
export const listModRecommendations = (packId: string) =>
  get(`/api/packs/${encodeURIComponent(packId)}/mod-recommendations`, page(compatRecommendationSchema)).then(v => v.items);

export const addMod = (packId: string, body: unknown) =>
  post(`/api/packs/${encodeURIComponent(packId)}/mods`, body, modSchema);
export const updateMod = (packId: string, modId: string, body: unknown) =>
  patch(`/api/packs/${encodeURIComponent(packId)}/mods/${encodeURIComponent(modId)}`, body, modSchema);
export const removeMod = (packId: string, modId: string) =>
  del(`/api/packs/${encodeURIComponent(packId)}/mods/${encodeURIComponent(modId)}`);

/* 依赖解析:lock 的完整快照结构由后端版本化演进,前端目前只用状态与计数。 */
export const resolvePack = (packId: string) =>
  post(`/api/packs/${encodeURIComponent(packId)}/resolve`, {}, z.object({lock: z.unknown(), status: z.string()}));
export const listLocks = (packId: string) =>
  get(`/api/packs/${encodeURIComponent(packId)}/locks`, page(lockSchema)).then(v => v.items);
export const listConflicts = (packId: string) =>
  get(`/api/packs/${encodeURIComponent(packId)}/conflicts`, page(conflictSchema)).then(v => v.items);
export const packHealth = (packId: string) =>
  get(`/api/packs/${encodeURIComponent(packId)}/health`, packHealthSchema);

/* 行级冲突处置(web2 第二步 §6.3 追加)。端点见 apps/server/internal/httpapi/routes_mods.go:140,147,
   出参 {"status":"resolved"} / {"status":"ignored"};调用方成功后必须刷新包级汇总。 */
export const resolveConflict = (packId: string, conflictId: string) =>
  post(`/api/packs/${encodeURIComponent(packId)}/conflicts/${encodeURIComponent(conflictId)}/resolve`, {}, z.object({status: z.string()}));
export const ignoreConflict = (packId: string, conflictId: string) =>
  post(`/api/packs/${encodeURIComponent(packId)}/conflicts/${encodeURIComponent(conflictId)}/ignore`, {}, z.object({status: z.string()}));

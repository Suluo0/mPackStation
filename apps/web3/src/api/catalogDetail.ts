import {z} from 'zod';
import {get} from './http';
import {catalogGenerationView} from './catalogMetadata';
import {catalogResourceSummarySchema} from './catalogQuery';

const base=(pack:string)=>`/api/packs/${encodeURIComponent(pack)}/catalog`;
const params=(query:Record<string,string|number|undefined>)=>{
  const search=new URLSearchParams();
  for(const [key,value] of Object.entries(query))if(value!==undefined&&value!=='')search.set(key,String(value));
  return search;
};

/** One key's summary at one pinned generation, with the page row's own fields. */
export const catalogResourceDetailSchema=z.object({
  ...catalogResourceSummarySchema.shape,...catalogGenerationView,locale:z.string().min(1),
  recipe:z.object({parseStatus:z.string(),diagnostics:z.array(z.string()),pattern:z.array(z.string().max(3)).max(3),
    cookingTime:z.number().nullable(),experience:z.number().nullable()}).nullable(),
  definitionState:z.object({parseStatus:z.enum(['parsed','partial','unsupported','invalid']),runtimeStatus:z.enum(['static','dynamic','unknown']),diagnostics:z.unknown(),sourceFile:z.string().optional()}).nullable(),
});

const iconVersionToken=/^[a-z0-9][a-z0-9._-]*$/;
/**
 * What one generation recorded about an inventory icon. `none` means the publisher wrote
 * no catalog_icons row for this key — the build never attempted it, so it is never an
 * error badge. `missing` is a recorded failure: it carries the renderer's own `reason`
 * and the version that tried, and must not claim any byte-level fact. `ready` carries
 * exactly the metadata the publication recorded. A status outside this set fails the
 * whole read instead of being guessed, so widening it is a deliberate contract change.
 */
export const catalogIconStatusSchema=z.object({
  status:z.enum(['ready','missing','none']),mime:z.string(),
  width:z.number().int().nonnegative().safe(),height:z.number().int().nonnegative().safe(),
  rendererVersion:z.string(),inputSha256:z.string(),reason:z.string(),
}).superRefine((icon,ctx)=>{
  const bytes=icon.mime||icon.width||icon.height||icon.inputSha256;
  if(icon.status==='ready'){
    if(!icon.mime||icon.width<1||icon.height<1||!iconVersionToken.test(icon.rendererVersion)||!/^[0-9a-f]{64}$/.test(icon.inputSha256)||icon.reason)ctx.addIssue({code:'custom',message:'ready 图标必须带齐发布时记录的元数据且不带失败原因'});
  } else if(icon.status==='missing'){
    if(!icon.reason||!iconVersionToken.test(icon.rendererVersion)||bytes)ctx.addIssue({code:'custom',message:'missing 图标必须带失败原因与尝试过的渲染器版本，且不得声称有字节'});
  } else if(bytes||icon.rendererVersion||icon.reason)ctx.addIssue({code:'custom',message:'none 图标不得携带任何事实'});
});

export const catalogNameResolutionSchema=z.object({
  id:z.string().min(1),keyId:z.string().min(1),displayName:z.string(),resolvedLocale:z.string(),icon:catalogIconStatusSchema,
});
export const catalogNamesSchema=z.object({
  ...catalogGenerationView,locale:z.string().min(1),kind:z.string().min(1),registry:z.string().min(1),
  resolved:z.array(catalogNameResolutionSchema).max(200),missing:z.array(z.string().min(1)).max(200),
});
export type CatalogResourceDetail=z.infer<typeof catalogResourceDetailSchema>;
export type CatalogIconStatus=z.infer<typeof catalogIconStatusSchema>;
export type CatalogNameResolution=z.infer<typeof catalogNameResolutionSchema>;
export type CatalogNames=z.infer<typeof catalogNamesSchema>;
export type CatalogNamesQuery={ids:string[];kind?:string;registry?:string;locale?:string;generation?:string};

/**
 * Read one published key's summary at the generation the caller already displays.
 * Omitting `generation` follows the current version; passing it pins the read, and a
 * key that version never published is a 404 rather than a lookup in a newer catalog.
 */
export function getCatalogResourceDetail(pack:string,keyId:string,query:{generation?:string;locale?:string}={},signal?:AbortSignal):Promise<CatalogResourceDetail> {
  return get(`${base(pack)}/resources/${encodeURIComponent(keyId)}?${params(query)}`,catalogResourceDetailSchema,{signal});
}

/**
 * Turn relation target ids into names and icon status inside one generation. The
 * server echoes the caller's order in `resolved` and the unmatched ids in `missing`;
 * a missing id is a fact about that version, not an empty result to cache as one.
 */
export function resolveCatalogNames(pack:string,query:CatalogNamesQuery,signal?:AbortSignal):Promise<CatalogNames> {
  const {ids,...rest}=query;
  return get(`${base(pack)}/names?${params({...rest,ids:ids.join(',')})}`,catalogNamesSchema,{signal});
}

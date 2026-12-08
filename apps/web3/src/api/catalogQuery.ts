import {z} from 'zod';
import {get} from './http';

export const catalogResourceRelationSchema=z.object({
  role:z.enum(['input','output','mention']),kind:z.string(),id:z.string(),
  slot:z.number().int(),alternative:z.number().int(),count:z.number().int().nonnegative(),
  certainty:z.enum(['confirmed','conditional','mentioned']),
});
export const catalogResourceSummarySchema=z.object({
  keyId:z.string().min(1),id:z.string().min(1),kind:z.string(),registry:z.string(),
  displayName:z.string(),resolvedLocale:z.string(),type:z.string(),availability:z.string(),
  sourceId:z.string(),sourceName:z.string(),definitionId:z.string(),definitionPath:z.string(),
  relations:z.array(catalogResourceRelationSchema).max(10000),
});
export const catalogResourcePageSchema=z.object({
  generation:z.string().min(1),stale:z.boolean(),completeness:z.enum(['complete','partial','unresolved']),
  locale:z.string(),nextCursor:z.string(),previousCursor:z.string(),
  total:z.number().int().nonnegative().safe().optional(),
  start:z.number().int().nonnegative().safe().optional(),selectionIndex:z.number().int().nonnegative().safe().optional(),resources:z.array(catalogResourceSummarySchema).max(200),
});
export const catalogResourceDefinitionSchema=z.object({
  generation:z.string().min(1),stale:z.boolean(),keyId:z.string().min(1),id:z.string(),
  kind:z.string(),registry:z.string(),definitionId:z.string().min(1),definitionPath:z.string(),
  sourceId:z.string(),revision:z.string().regex(/^[a-f0-9]{64}$/),rawText:z.string().max(16*1024*1024),
  origin:z.enum(['selected_definition','published_recipe']),
});
export type CatalogResourceSummary=z.infer<typeof catalogResourceSummarySchema>;
export type CatalogResourcePage=z.infer<typeof catalogResourcePageSchema>;
export type CatalogResourceDefinition=z.infer<typeof catalogResourceDefinitionSchema>;
export type CatalogQuery={
  kind?:string;registry?:string;q?:string;locale?:string;sourceId?:string;
  generation?:string;cursor?:string;limit?:number;relatedTo?:string;relatedRegistry?:string;
  ns?:string;f?:string;fmode?:'and'|'or';
  sort?:'def'|'id'|'name'|'type';dir?:'asc'|'desc';seek?:'last';total?:0|1;
  role?:'input'|'output'|'mention'|'all';
  parseState?:'unparsed';
  outputText?:string;
  position?:number;atKey?:string;
};
const base=(pack:string)=>`/api/packs/${encodeURIComponent(pack)}/catalog`;

/** One page only: no whole-catalog fallback or hidden pagination loop. */
export function queryCatalogResources(pack:string,query:CatalogQuery={},signal?:AbortSignal):Promise<CatalogResourcePage> {
  const params=new URLSearchParams();
  for(const [key,value] of Object.entries(query))if(value!==undefined&&value!=='')params.set(key,String(value));
  return get(`${base(pack)}/resources?${params}`,catalogResourcePageSchema,{signal});
}

/** Fetch a body only for an explicitly selected key in the displayed version. */
export function getCatalogResourceDefinition(pack:string,generation:string,keyId:string,signal?:AbortSignal):Promise<CatalogResourceDefinition> {
  const params=new URLSearchParams({generation,keyId});
  return get(`${base(pack)}/definition?${params}`,catalogResourceDefinitionSchema,{signal});
}

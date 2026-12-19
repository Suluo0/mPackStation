import {z} from 'zod';
import {get} from './http';

const count=z.number().int().nonnegative().safe();

/** Every fixed-generation read answers with this envelope; the detail contract reuses it. */
export const catalogGenerationView={
  generation:z.string().min(1),stale:z.boolean(),completeness:z.enum(['complete','partial','unresolved']),
};

export const catalogStatsSchema=z.object({
  ...catalogGenerationView,items:count,recipes:count,craftableItems:count,
});
export const catalogNamespaceListingSchema=z.object({
  ...catalogGenerationView,kind:z.string().min(1),registry:z.string().min(1),prefix:z.string(),nextCursor:z.string(),
  namespaces:z.array(z.object({ns:z.string(),count})).max(200),
});
export const catalogTagSuggestionsSchema=z.object({
  ...catalogGenerationView,registry:z.string().min(1),
  tags:z.array(z.object({keyId:z.string().min(1),id:z.string().min(1),members:count})).max(100),
});
export const catalogFilterCountResultSchema=z.object({
  ...catalogGenerationView,kind:z.string().min(1),registry:z.string().min(1),combined:count,
  conditions:z.array(z.object({value:z.string(),count})).max(16),
});
export type CatalogStats=z.infer<typeof catalogStatsSchema>;
export type CatalogNamespaceListing=z.infer<typeof catalogNamespaceListingSchema>;
export type CatalogTagSuggestions=z.infer<typeof catalogTagSuggestionsSchema>;
export type CatalogFilterCountResult=z.infer<typeof catalogFilterCountResultSchema>;
export type CatalogNamespaceQuery={kind?:string;registry?:string;prefix?:string;generation?:string;cursor?:string;limit?:number};
export type CatalogTagSuggestionQuery={registry?:string;needle?:string;generation?:string;limit?:number};
export type CatalogFilterCountQuery={kind?:string;registry?:string;generation?:string;f:string;fmode?:'and'|'or'};
const base=(pack:string)=>`/api/packs/${encodeURIComponent(pack)}/catalog`;
const params=(query:Record<string,string|number|undefined>)=>{
  const search=new URLSearchParams();
  for(const [key,value] of Object.entries(query))if(value!==undefined&&value!=='')search.set(key,String(value));
  return search;
};

/** Whole-generation totals for the current version; never a page or filtered count. */
export function getCatalogStats(pack:string,generation?:string,signal?:AbortSignal,locale?:string):Promise<CatalogStats> {
  return get(`${base(pack)}/stats?${params({generation,locale})}`,catalogStatsSchema,{signal});
}

/** One bounded namespace page, ordered by count then namespace. */
export function listCatalogNamespaces(pack:string,query:CatalogNamespaceQuery={},signal?:AbortSignal):Promise<CatalogNamespaceListing> {
  return get(`${base(pack)}/namespaces?${params(query)}`,catalogNamespaceListingSchema,{signal});
}

/** Tag ids ranked by confirmed membership, for the # autocomplete. */
export function suggestCatalogTags(pack:string,query:CatalogTagSuggestionQuery={},signal?:AbortSignal):Promise<CatalogTagSuggestions> {
  return get(`${base(pack)}/tag-suggestions?${params(query)}`,catalogTagSuggestionsSchema,{signal});
}

/** Counts for the enabled ?f= conditions plus the combined group. */
export function countCatalogFilters(pack:string,query:CatalogFilterCountQuery,signal?:AbortSignal):Promise<CatalogFilterCountResult> {
  return get(`${base(pack)}/filter-counts?${params(query)}`,catalogFilterCountResultSchema,{signal});
}

const catalogSearchCoverageSchema = z.object({current: z.boolean(), missingModSources: z.boolean()});
export function getCatalogSearchCoverage(pack: string, signal: AbortSignal) {
  return get(`${base(pack)}/search-coverage`, catalogSearchCoverageSchema, {signal, cache: 'no-store'});
}

import {z} from 'zod';
import {get, post, ApiError} from './http';
import {compactCatalogSchema} from './catalogWire';

export function catalogNeedsSearchPreparation(errorCode?: string, stale = false) {
  return stale || errorCode === 'catalog_not_built' || errorCode === 'catalog_query_not_built' || errorCode === 'catalog_stale';
}

const nameSchema = z.object({locale:z.string(),name:z.string(),key:z.string(),source:z.string()});
export const catalogItemSchema = z.object({id:z.string(),keyId:z.string().optional(),generation:z.string().optional(),displayName:z.string(),resolvedLocale:z.string(),evidence:z.string(),modelPath:z.string(),iconStatus:z.string(),iconReason:z.string(),names:z.array(nameSchema),tags:z.array(z.string())});
export const catalogBlockSchema = z.object({id:z.string(),displayName:z.string(),resolvedLocale:z.string(),evidence:z.string(),blockstatePath:z.string(),names:z.array(nameSchema),tags:z.array(z.string()),itemIds:z.array(z.string())});
export const catalogTagSchema = z.object({registry:z.enum(['item','block']),id:z.string(),displayName:z.string(),resolvedLocale:z.string(),status:z.string(),labelSource:z.string(),diagnostics:z.array(z.string()),members:z.array(z.string())});
const recipeRefSchema=z.object({role:z.enum(['input','output']),kind:z.enum(['item','item_tag']),id:z.string(),slot:z.number().int(),alternative:z.number().int(),count:z.number().int()});
export const catalogRecipeSchema=z.object({id:z.string(),type:z.string(),status:z.string(),payload:z.unknown(),diagnostics:z.array(z.string()),refs:z.array(recipeRefSchema)});
export const itemCatalogSchema=z.object({revision:z.number().int(),builtAt:z.number().int(),generation:z.string().optional(),locale:z.string(),availableLocales:z.array(z.string()),warnings:z.array(z.string()),items:z.array(catalogItemSchema),blocks:z.array(catalogBlockSchema),tags:z.array(catalogTagSchema),recipes:z.array(catalogRecipeSchema)});
export const catalogStatusSchema=z.object({sourceRevision:z.number().int(),builtRevision:z.number().int(),status:z.enum(['pending','running','succeeded','failed']),builtAt:z.number().int(),lastError:z.string(),warnings:z.array(z.string()),stale:z.boolean()});
export type ItemCatalog=z.infer<typeof itemCatalogSchema>;
export type CatalogItem=z.infer<typeof catalogItemSchema>;
export type CatalogTag=z.infer<typeof catalogTagSchema>;
export type CatalogRecipe=z.infer<typeof catalogRecipeSchema>;
export type CatalogRecipeRef=z.infer<typeof recipeRefSchema>;

const base=(packId:string)=>`/api/packs/${encodeURIComponent(packId)}/catalog`;
export const getItemCatalog=(packId:string,locale='zh_cn')=>get(`${base(packId)}?locale=${encodeURIComponent(locale)}`,itemCatalogSchema);
export const getWorkbenchCatalog=async(packId:string,locale='zh_cn',signal?:AbortSignal):Promise<ItemCatalog>=>{
  try { return await get(`${base(packId)}?view=workbench-compact&locale=${encodeURIComponent(locale)}`,compactCatalogSchema,{signal}); }
  catch(error) {
    // During a frontend/backend update the previous server may still be running.
    // An invalid-argument response gets one compatible attempt; stale,
    // missing-pack, cancellation and invalid-response errors retain their meaning.
    if (!(error instanceof ApiError) || error.status !== 400 || error.code !== 'invalid_argument') throw error;
    return get(`${base(packId)}?view=workbench&locale=${encodeURIComponent(locale)}`,itemCatalogSchema,{signal});
  }
};
export const getCatalogItem=(packId:string,itemId:string,locale='zh_cn')=>get(`${base(packId)}/items/${encodeURIComponent(itemId)}?locale=${encodeURIComponent(locale)}`,catalogItemSchema);
export const getCatalogStatus=(packId:string,signal?:AbortSignal)=>get(`${base(packId)}/status`,catalogStatusSchema,{signal});
const catalogSearchAdmissionSchema = z.object({accepted:z.literal(true), state:z.enum(['ready','pending','attempted'])});
export type CatalogSearchAdmission = z.infer<typeof catalogSearchAdmissionSchema>;
export const prepareCatalogSearch=(packId:string)=>post(`${base(packId)}/prepare-search`, undefined, catalogSearchAdmissionSchema, {signal:AbortSignal.timeout(4000)});
export const rebuildItemCatalog=(packId:string,locale='zh_cn')=>post(`${base(packId)}/rebuild?locale=${encodeURIComponent(locale)}`,{},z.object({taskId:z.string(),status:z.string()}));

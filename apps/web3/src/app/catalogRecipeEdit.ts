import type {CatalogRecipe} from '../api/catalog';
import type {CatalogResourceDefinition, CatalogResourceSummary} from '../api/catalogQuery';
import type {CatalogResourceClient} from './catalogResourceClient';

export type RecipeEditSource = {row: CatalogResourceSummary; recipe: CatalogRecipe; identity: Pick<CatalogResourceDefinition,'generation'|'keyId'|'definitionId'|'revision'|'origin'>};

/** Read exactly the selected native body. Summary/display projections must never
 * become an editable substitute that drops unknown recipe fields. */
export async function loadRecipeEditSource(client: CatalogResourceClient, generation: string, row: CatalogResourceSummary, signal: AbortSignal): Promise<RecipeEditSource> {
  const controller=new AbortController(), lifetime=AbortSignal.any([signal,controller.signal]);
  try {
    const [body,detail]=await Promise.all([
      client.definition(generation,row.keyId,lifetime).then(value=>{
        if(value.keyId!==row.keyId || value.id!==row.id || value.kind!=='recipe' || value.registry!=='recipe' || (row.definitionId && value.definitionId!==row.definitionId))throw new Error('配方定义与列表不一致，请刷新后重试。');
        return value;
      }),
      client.detail(generation,row.keyId,lifetime).then(value=>{
        if(value.keyId!==row.keyId || value.id!==row.id || value.kind!=='recipe' || value.registry!=='recipe')throw new Error('配方详情与列表不一致，请刷新后重试。');
        return value;
      }),
    ]);
    const value:unknown=JSON.parse(body.rawText);
    if(!value || typeof value!=='object' || Array.isArray(value))throw new Error('这条配方没有可编辑的对象定义。');
    return {row,recipe:{id:row.id,type:row.type,status:detail.recipe?.parseStatus ?? detail.definitionState?.parseStatus ?? 'unknown',payload:value,diagnostics:detail.recipe?.diagnostics ?? [],
      refs:detail.relations.flatMap(ref => (ref.role==='input'||ref.role==='output') && (ref.kind==='item'||ref.kind==='item_tag') && ref.certainty!=='mentioned' ? [{...ref,role:ref.role,kind:ref.kind}]:[])},
      identity:{generation:body.generation,keyId:body.keyId,definitionId:body.definitionId,revision:body.revision,origin:body.origin}};
  } catch(error){controller.abort();throw error;}
}

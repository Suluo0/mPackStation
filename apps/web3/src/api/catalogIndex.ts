import type {ItemCatalog,CatalogItem,CatalogTag,CatalogRecipe} from './catalog';

export type CatalogIndex = {
  itemById:Map<string,CatalogItem>;
  tagById:Map<string,CatalogTag>;
  recipesByOutput:Map<string,CatalogRecipe[]>;
  recipesByInput:Map<string,CatalogRecipe[]>;
  unstructuredByMention:Map<string,CatalogRecipe[]>;
  namespaces:{ns:string;count:number}[];
};
export type CatalogSnapshot={catalog:ItemCatalog;index:CatalogIndex};
const NS_RE=/^([^:]+):/;
const ID_IN_JSON_RE=/"[a-z0-9_.-]+:[a-z0-9_.\/-]+"/g;

export function indexCatalog(catalog:ItemCatalog|null):CatalogIndex {
  const itemById=new Map<string,CatalogItem>(),tagById=new Map<string,CatalogTag>();
  const recipesByOutput=new Map<string,CatalogRecipe[]>(),recipesByInput=new Map<string,CatalogRecipe[]>();
  const unstructuredByMention=new Map<string,CatalogRecipe[]>(),nsCount=new Map<string,number>();
  const add=(bucket:Map<string,CatalogRecipe[]>,id:string,recipe:CatalogRecipe)=>{
    const previous=bucket.get(id);if(previous)previous.push(recipe);else bucket.set(id,[recipe]);
  };
  for(const item of catalog?.items??[]) {
    itemById.set(item.id,item);
    const ns=NS_RE.exec(item.id)?.[1]??'(无命名空间)';
    nsCount.set(ns,(nsCount.get(ns)??0)+1);
  }
  for(const tag of catalog?.tags??[])tagById.set(tag.id,tag);
  for(const recipe of catalog?.recipes??[]) {
    const inputs=new Set<string>(),outputs=new Set<string>();
    for(const ref of recipe.refs) {
      const seen=ref.role==='output'?outputs:inputs;
      if(seen.has(ref.id))continue;
      seen.add(ref.id);
      add(ref.role==='output'?recipesByOutput:recipesByInput,ref.id,recipe);
    }
    if(recipe.status==='parsed')continue;
    const seen=new Set<string>();
    for(const match of JSON.stringify(recipe.payload)?.matchAll(ID_IN_JSON_RE)??[]) {
      const id=match[0].slice(1,-1);
      if(seen.has(id))continue;
      seen.add(id);add(unstructuredByMention,id,recipe);
    }
  }
  const namespaces=[...nsCount].map(([ns,count])=>({ns,count})).sort((a,b)=>b.count-a.count);
  return {itemById,tagById,recipesByOutput,recipesByInput,unstructuredByMention,namespaces};
}

/** Craftable item kinds = distinct IDs referenced as an item output by any recipe. */
export function craftableItemCount(catalog:ItemCatalog|null):number {
  const outputs=new Set<string>();
  for(const recipe of catalog?.recipes??[])for(const ref of recipe.refs)if(ref.role==='output'&&ref.kind==='item')outputs.add(ref.id);
  return outputs.size;
}

/** Tag suggestions ranked by member count; ties keep the tag ID order. */
export function tagSuggestions(tags:CatalogTag[],needle:string,limit=20):{id:string;members:number}[] {
  const q=needle.trim().toLowerCase();
  return [...tags].filter(tag=>!q||tag.id.toLowerCase().includes(q))
    .sort((a,b)=>b.members.length-a.members.length||a.id.localeCompare(b.id))
    .slice(0,limit).map(tag=>({id:tag.id,members:tag.members.length}));
}

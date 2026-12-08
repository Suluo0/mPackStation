// Explicitly generated cross-language oracle for the metadata helpers the
// workbench used to compute in the browser. Generation is not a production
// build/runtime dependency; every number comes from real production functions.
import {build} from 'esbuild';
import {writeFile} from 'node:fs/promises';
import {fileURLToPath} from 'node:url';
const appRoot=fileURLToPath(new URL('../',import.meta.url));
const bundle=async(entry)=>{
  const compiled=await build({entryPoints:[appRoot+entry],bundle:true,write:false,platform:'node',format:'esm'});
  return import(`data:text/javascript;base64,${Buffer.from(compiled.outputFiles[0].text).toString('base64')}`);
};
const search=await bundle('src/app/catalogSearch.ts');
const index=await bundle('src/api/catalogIndex.ts');
const rows=[
  ['minecraft:bamboo','竹子',['minecraft:axes']],
  ['minecraft:stick','木棍',['minecraft:tools']],
  ['minecraft:chest','箱子',['minecraft:storage']],
  ['minecraft:iron_ingot','铁锭',['c:ingots']],
  ['demo:door','竹门',['demo:doors','minecraft:storage']],
  ['demo:hinge','铰链',['demo:doors']],
  ['demo:wrench','扳手',['demo:tools_wire','minecraft:tools']],
  ['appliedenergistics2:terminal','终端',['ae2:machines']],
  ['appliedenergistics2:cable','线缆',['ae2:machines']],
  ['legacy:brick','旧砖',[]],
  ['legacy:mortar','砂浆',[]],
  ['reference:alloy','参考合金',['demo:tools_wire']],
  ['reference:plate','参考板',['c:ingots','demo:doors']],
].map(([id,displayName,tags])=>({id,displayName,tags,iconStatus:'missing',names:[{locale:'zh_cn',name:displayName},{locale:'en_us',name:id.split(':').pop()}]}));
const tagDefs=[
  ['minecraft:axes',['minecraft:bamboo']],
  ['minecraft:tools',['minecraft:stick','demo:wrench']],
  ['minecraft:storage',['minecraft:chest','demo:door']],
  ['c:ingots',['minecraft:iron_ingot','reference:plate']],
  ['demo:doors',['demo:door','demo:hinge','reference:plate']],
  ['demo:tools_wire',['demo:wrench','reference:alloy']],
  ['ae2:machines',['appliedenergistics2:terminal','appliedenergistics2:cable']],
].map(([id,members])=>({id,registry:'item',status:'resolved',members}));
const ref=(role,kind,id,count,slot=0,alternative=0)=>({role,kind,id,count,slot,alternative});
const recipes=[
  {id:'demo:door_recipe',status:'parsed',refs:[ref('output','item','demo:door',1),ref('input','item','minecraft:stick',4)]},
  {id:'minecraft:stick_recipe',status:'parsed',refs:[ref('output','item','minecraft:stick',2),ref('input','item','minecraft:bamboo',1)]},
  {id:'c:ingots_recipe',status:'partial',refs:[ref('output','item','minecraft:iron_ingot',1),ref('input','item_tag','c:ingots',1)]},
  {id:'ae2:terminal_recipe',status:'unsupported',refs:[ref('output','item_tag','ae2:machines',1),ref('input','item','reference:alloy',1)]},
  {id:'demo:dup_recipe',status:'parsed',refs:[ref('output','item','demo:hinge',1),ref('output','item','demo:hinge',2,1)]},
  /* Direct output that is neither in the item list nor a tag member. The old
     client counted it as craftable, so the endpoint must keep counting it. */
  {id:'demo:ghost_recipe',status:'parsed',refs:[ref('output','item','demo:ghost',1),ref('input','item','minecraft:stick',1)]},
].map(recipe=>({...recipe,source:'demo',path:`data/demo/recipe/${recipe.id.replace(':','_')}.json`,payload:{},diagnostics:[]}));
const catalog={items:rows,tags:tagDefs,recipes};
const concepts=text=>{
  const q=text.trim().toLowerCase();
  if(search.TAG_CONCEPTS[q])return search.TAG_CONCEPTS[q];
  if(q.length>=3)for(const [name,tags] of Object.entries(search.TAG_CONCEPTS))if(search.levenshtein(q,name)<=1)return tags;
  return [];
};
const countWhere=(conds,mode)=>search.applyFilter(rows,conds,mode).map(row=>row.id).sort();
const filterSets=['#tools:1','#tools:0','#doors:1','@legacy:1','竹:1','zmen:1','#tools:1,@legacy:1','#doors:1,竹:1','#tools:1,@legacy:1,竹:1','@mine:1,#tools:1'];
const filterCases=[];
for(const f of filterSets)for(const fmode of ['and','or']){
  const parsed=search.parseFilterSpec(f,fmode);
  const enabled=parsed.conds.filter(cond=>cond.on);
  if(!enabled.length)continue;
  const asFilter=cond=>{
    const kind=search.condKind(cond.value),text=search.condQuery(cond.value);
    return {field:kind==='ns'?'namespace':kind,text,aliases:kind==='tag'?concepts(text):[]};
  };
  filterCases.push({
    wire:{f,fmode},
    query:{kind:'item_model',registry:'item',locale:'zh_cn',filterMode:fmode,filters:parsed.conds.filter(cond=>cond.on).map(asFilter)},
    conditions:enabled.map(cond=>{
      const filter=asFilter(cond);
      return {field:filter.field,value:filter.text,aliases:filter.aliases,count:countWhere([{...cond,on:true}],'and').length};
    }),
    combined:countWhere(parsed.conds,fmode).length,
  });
}
const tagNeedles=['','door','tools','ingot','minecraft','不存在'];
const hintNeedles=['mine','LEGAC','legacy','ae','reference','no_such','ingot','门'];
const output={
  source:'production catalogIndex.ts:indexCatalog/craftableItemCount/tagSuggestions + catalogSearch.ts:matchNamespace/applyFilter/parseFilterSpec',
  budgets:{namespaceLimit:200,tagLimit:20,conditionLimit:16},
  catalog,
  stats:{items:catalog.items.length,recipes:catalog.recipes.length,craftable:index.craftableItemCount(catalog)},
  namespaces:index.indexCatalog(catalog).namespaces,
  tagCases:tagNeedles.map(needle=>({needle,suggestions:index.tagSuggestions(tagDefs,needle,20)})),
  namespaceHints:hintNeedles.map(needle=>({needle,hit:search.matchNamespace(rows,needle)})),
  filterCases,
};
await writeFile(new URL('../../server/internal/store/testdata/frontend-metadata.json',import.meta.url),JSON.stringify(output)+'\n');
process.stdout.write(JSON.stringify({items:rows.length,tags:tagDefs.length,recipes:recipes.length,namespaces:output.namespaces.length,tagCases:output.tagCases.length,filterCases:filterCases.length})+'\n');

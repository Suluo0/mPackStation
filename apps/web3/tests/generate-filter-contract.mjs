// Explicitly generated cross-language oracle for the existing workbench
// predicates. Generation is not a production build/runtime dependency.
import {build} from 'esbuild';
import {writeFile} from 'node:fs/promises';
import {fileURLToPath} from 'node:url';
const appRoot=fileURLToPath(new URL('../',import.meta.url));
const compiled=await build({entryPoints:[appRoot+'src/app/catalogSearch.ts'],bundle:true,write:false,platform:'node',format:'esm'});
const search=await import(`data:text/javascript;base64,${Buffer.from(compiled.outputFiles[0].text).toString('base64')}`);
const items=[
  {id:'minecraft:wooden_pickaxe',displayName:'木镐',tags:['minecraft:pickaxes']},
  {id:'minecraft:iron_sword',displayName:'铁剑',tags:['minecraft:swords']},
  {id:'minecraft:diamond_helmet',displayName:'钻石头盔',tags:['minecraft:head_armor']},
  {id:'minecraft:stone',displayName:'石头',tags:[]},
  {id:'demo:tool_steel',displayName:'工具钢锭',tags:[]},
  {id:'demo:wrench',displayName:'扳手',tags:['demo:tools_wire','minecraft:pickaxes']},
  {id:'demo:axe',displayName:'斧',tags:['minecraft:axes']},
  {id:'ae2:terminal',displayName:'终端',tags:['demo:machines']},
  {id:'ae2:door',displayName:'竹门',tags:['demo:doors']},
  {id:'appliedenergistics2:door',displayName:'竹门',tags:['demo:doors']},
  {id:'demo:ae2_door',displayName:'模型门',tags:['demo:doors']},
  {id:'minecraft:copper_ingot',displayName:'铜锭',tags:['c:ingots','c:ingots/copper']},
  {id:'mekanism:ingot_tin',displayName:'锡锭',tags:['c:ingots','c:ingots/tin']},
  {id:'demo:foo_bar',displayName:'精炼锭',tags:['demo:tools_wire']},
].map(item=>({...item,names:[{locale:'en_us',name:item.id==='ae2:door'?'Bamboo Door':item.displayName}],iconStatus:'missing'}));
const concepts=text=>{
  const q=text.trim().toLowerCase();
  if(search.TAG_CONCEPTS[q])return search.TAG_CONCEPTS[q];
  if(q.length>=3)for(const [name,tags] of Object.entries(search.TAG_CONCEPTS))if(search.levenshtein(q,name)<=1)return tags;
  return [];
};
const rankTag=(item,q)=>{
  const needle=q.trim().toLowerCase(),aliases=concepts(needle);let rank=99;
  for(const tag of item.tags){const id=tag.toLowerCase(),segment=id.split(':').pop();if(aliases.includes(tag))rank=Math.min(rank,0);else if(segment===needle)rank=Math.min(rank,1);else if(segment.startsWith(needle))rank=Math.min(rank,2);else if(id.includes(needle))rank=Math.min(rank,3);}
  return rank;
};
const queries=['','#tools','#tool','#toosl','#工具','#剑','#armor','#盔甲','#c:ingots','#ingots','#doors','#tools_wire','#不存在','#','# 工具','@ae','@AE2','@applied','@demo','@ae2:','@ ae','@','竹门','zmen','iron','BAMBOO','通用'];
const filterSets=['','#tools:1','#tools:1,@ae:1','#tools:0,@ae:1','#tools:1,@demo:1','#doors:1,zmen:1','#tools:1,木:1','iron:1,zmen:1','@ ae:1','bad,#:1,@:1','c:ingots:1','#tools:1,#doors:1'];
const cases=[];
for(const q of queries)for(const f of filterSets)for(const fmode of ['and','or'])for(const ns of ['', 'ae2']){
  const parsed=search.parseFilterSpec(f,fmode);let filtered=search.applyFilter(items,parsed.conds,parsed.mode);
  if(ns)filtered=filtered.filter(item=>item.id.startsWith(`${ns}:`));
  const raw=q.trim();
  if(raw)filtered=filtered.filter(item=>raw.startsWith('#')?search.tagMatchItem(item,raw.slice(1)):raw.startsWith('@')?item.id.split(':')[0].toLowerCase().startsWith(raw.slice(1).toLowerCase()):search.textMatchItem(item,raw));
  const filters=parsed.conds.filter(cond=>cond.on).map(cond=>({field:search.condKind(cond.value)==='ns'?'namespace':search.condKind(cond.value),text:search.condQuery(cond.value),aliases:search.condKind(cond.value)==='tag'?concepts(search.condQuery(cond.value)):[]}));
  cases.push({wire:{q,f,fmode,ns},query:{text:q,namespace:ns,filterMode:fmode,aliases:raw.startsWith('#')?concepts(raw.slice(1)):[],filters},matches:filtered.map(item=>item.id).sort()});
}
const tagCases=queries.filter(q=>q.startsWith('#')&&q.length>1).map(q=>({q,aliases:concepts(q.slice(1)),matches:search.searchCatalogByTag(items,q.slice(1)).map(hit=>({id:hit.item.id,score:hit.score}))}));
const output={source:'production catalogSearch.ts:applyFilter/tagMatchItem/textMatchItem/parseFilterSpec',concepts:search.TAG_CONCEPTS,items,cases,tagCases};
await writeFile(new URL('../../server/internal/store/testdata/frontend-filters.json',import.meta.url),JSON.stringify(output)+'\n');
process.stdout.write(JSON.stringify({items:items.length,queries:cases.length,tagQueries:tagCases.length})+'\n');

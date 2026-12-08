import type {CatalogNameResolution} from '../api/catalogDetail';
import type {CatalogResourceClient} from './catalogResourceClient';

/** Resolve a bounded set of visible references; never enumerate the catalog. */
export async function readVisibleNames(client:CatalogResourceClient,generation:string,ids:string[],signal:AbortSignal):Promise<Map<string,CatalogNameResolution>>{
  const unique=[...new Set(ids)];
  if(unique.length>800)throw new Error('当前展示的物品较多，请缩小展示范围后读取名称。');
  const controller=new AbortController(),lifetime=AbortSignal.any([signal,controller.signal]);
  try{
    const batches=Array.from({length:Math.ceil(unique.length/200)},(_,index)=>unique.slice(index*200,index*200+200));
    const pages=await Promise.all(batches.map(batch=>client.names(generation,batch,'item_model',lifetime)));
    return new Map(pages.flatMap(page=>page.resolved).map(name=>[name.id,name]));
  }catch(error){controller.abort();throw error;}
}

/** JSON references shown by the progress UI. Budget/depth failure stays explicit. */
export function visibleReferenceIds(icons:string[],values:unknown[]):string[]{
  const found=new Set(icons.filter(id=>/^[a-z0-9_.-]+:[a-z0-9_./-]+$/.test(id)));
  const pending=values.map(value=>({value,depth:0}));let nodes=0;
  while(pending.length){
    const {value,depth}=pending.pop()!;
    if(++nodes>10000)throw new Error('当前展示的条件较多，请缩小展示范围后读取名称。');
    if(depth>16)continue;
    if(typeof value==='string'&&/^[a-z0-9_.-]+:[a-z0-9_./-]+$/.test(value))found.add(value);
    else if(value&&typeof value==='object'){
      const children=Object.values(value);
      if(pending.length+children.length>10000)throw new Error('当前展示的条件较多，请缩小展示范围后读取名称。');
      for(const child of children)pending.push({value:child,depth:depth+1});
    }
  }
  return [...found];
}

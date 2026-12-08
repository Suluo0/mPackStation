import type {CatalogRecipe} from './catalog';
import type {CatalogSnapshot} from './catalogIndex';

/** Internal worker transport, after schema validation and mention indexing. */
export type CatalogDefinitions={bytes:ArrayBuffer;offsets:ArrayBuffer};

export function packCatalogDefinitions(snapshot:CatalogSnapshot):CatalogDefinitions {
  const encoder=new TextEncoder(),recipes=snapshot.catalog.recipes;
  const offsets=new Uint32Array(recipes.length+1),chunks:Uint8Array[]=[];
  let size=0;
  for(let i=0;i<recipes.length;i++) {
    const json=JSON.stringify(recipes[i].payload);
    const chunk=json===undefined?new Uint8Array():encoder.encode(json);
    size+=chunk.byteLength;
    if(size>0xffffffff)throw new Error('目录定义过大，无法读取。');
    chunks.push(chunk);offsets[i+1]=size;
    // The indexes share these same recipe objects. Neither object graph crosses
    // the worker boundary; refs, diagnostics and all definition bytes survive.
    recipes[i].payload=undefined;
  }
  const bytes=new Uint8Array(size);
  for(let i=0;i<chunks.length;i++)bytes.set(chunks[i],offsets[i]);
  return {bytes:bytes.buffer,offsets:offsets.buffer};
}

export function attachCatalogDefinitions(snapshot:CatalogSnapshot,store:CatalogDefinitions):void {
  const recipes=snapshot.catalog.recipes;
  if(!(store?.bytes instanceof ArrayBuffer) || !(store.offsets instanceof ArrayBuffer)
    || store.offsets.byteLength!==(recipes.length+1)*4)throw new Error('目录定义无法读取，请重试。');
  const offsets=new Uint32Array(store.offsets),bytes=new Uint8Array(store.bytes);
  if(offsets[0]!==0 || offsets[recipes.length]!==bytes.length
    || recipes.some((recipe,i)=>recipe.payload!==undefined || offsets[i+1]<offsets[i]
      || offsets[i+1]>bytes.length))throw new Error('目录定义无法读取，请重试。');
  const decoder=new TextDecoder('utf-8',{fatal:true});
  // Two accessors per snapshot, not two closures per recipe. The weak map
  // stores only ordinal numbers and never holds a recipe or decoded payload.
  const positions=new WeakMap<CatalogRecipe,number>();
  const assign=(recipe:CatalogRecipe,value:unknown)=>{
    Object.defineProperty(recipe,'payload',{value,writable:true,enumerable:true,configurable:true});
    positions.delete(recipe);
  };
  function read(this:CatalogRecipe):unknown {
    const i=positions.get(this);
    if(i===undefined)throw new Error('目录定义无法读取，请重试。');
    const value=offsets[i]===offsets[i+1]?undefined:JSON.parse(decoder.decode(bytes.subarray(offsets[i],offsets[i+1])));
    // Memoize on the original recipe, without eviction. Existing readers,
    // deep mutations and explicitly assigned payloads retain their identity.
    assign(this,value);
    return value;
  }
  function write(this:CatalogRecipe,value:unknown):void {assign(this,value);}
  recipes.forEach((recipe,i)=>{
    positions.set(recipe,i);
    Object.defineProperty(recipe,'payload',{
      enumerable:true,configurable:true,get:read,set:write,
    });
  });
}

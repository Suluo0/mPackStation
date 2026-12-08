import test from 'node:test';
import assert from 'node:assert/strict';
import {build} from 'esbuild';
const root=new URL('../',import.meta.url).pathname.replace(/^\/(\w:)/,'$1');
const bundle=await build({stdin:{contents:"export * from './src/app/catalogResourceClient';export * from './src/app/catalogRecipeEdit';export * from './src/editor/itemRecipeDraft';",resolveDir:root},bundle:true,write:false,platform:'node',format:'esm'});
const api=await import('data:text/javascript;base64,'+Buffer.from(bundle.outputFiles[0].text).toString('base64'));
const row={keyId:'key-one',id:'demo:one',kind:'recipe',registry:'recipe',displayName:'demo:one',resolvedLocale:'',type:'custom:machine',availability:'unsupported',sourceId:'',sourceName:'',definitionId:'',definitionPath:'',relations:[]};
const native={type:'custom:machine',custom:{preserve:[1,2]},ingredients:[{tag:'demo:metals'}],result:{id:'demo:target',components:{'demo:custom':9}}};
const body={generation:'g1',stale:false,...row,definitionId:'body-binding',revision:'a'.repeat(64),origin:'published_recipe',rawText:JSON.stringify(native)};
const detail={generation:'g1',stale:false,completeness:'complete',locale:'zh_cn',...row,recipe:{parseStatus:'unsupported',pattern:[],cookingTime:null,experience:null,diagnostics:[]},definitionState:null};
async function fixture(run,respond){
 const oldFetch=globalThis.fetch,oldWindow=globalThis.window,requests=[];globalThis.window={setTimeout,clearTimeout};
 globalThis.fetch=async(input,options)=>{const url=new URL(input,'http://127.0.0.1');requests.push({url,signal:options.signal});return new Response(JSON.stringify(respond?await respond(url,options.signal):url.pathname.endsWith('/definition')?body:detail));};
 const client=new api.CatalogResourceClient('pack','zh_cn');
 try{await run(client,requests);}finally{client.dispose();globalThis.fetch=oldFetch;globalThis.window=oldWindow;}
}
test('only the selected complete native body is editable; display summaries never replace custom fields',async()=>{
 await fixture(async(client,requests)=>{
  const source=await api.loadRecipeEditSource(client,'g1',row,new AbortController().signal);
  assert.deepEqual(source.recipe.payload,native);assert.equal(source.recipe.status,'unsupported');
  assert.equal(requests.length,2);assert.equal(requests.filter(r=>r.url.pathname.endsWith('/definition')).length,1);
  assert.ok(requests.every(r=>r.url.searchParams.get('generation')==='g1'&&!r.url.searchParams.has('view')));
  const changed=structuredClone(source.recipe.payload);changed.custom.preserve.push(3);
  const saved=api.recipeDraftPayload('demo:target',changed,source.recipe,source.row.id,source.identity);
  assert.deepEqual(saved.metadata.recipeEdit.source.definition,native);
  assert.equal(saved.metadata.recipeEdit.source.identity.definitionId,'body-binding');
  assert.equal(saved.metadata.recipeEdit.source.identity.origin,'published_recipe');
  assert.deepEqual(saved.metadata.recipeEdit.definition.custom.preserve,[1,2,3]);
 });
});
test('a mismatched body cancels a held sibling immediately instead of waiting for read timeout',async()=>{
 let aborted=false;
 await fixture(async(client,requests)=>{
  await assert.rejects(api.loadRecipeEditSource(client,'g1',row,new AbortController().signal),/定义与列表/);
  await new Promise(resolve=>setImmediate(resolve));assert.equal(aborted,true);assert.equal(requests.length,2);
 },async(url,signal)=>{
  if(url.pathname.endsWith('/definition'))return {...body,id:'demo:wrong'};
  await new Promise((resolve,reject)=>signal.addEventListener('abort',()=>{aborted=true;reject(signal.reason);},{once:true}));
 });
});
test('cancelled definition loading cannot replace the next selected edit',async()=>{
 await fixture(async(client,requests)=>{
  const controller=new AbortController(),read=api.loadRecipeEditSource(client,'g1',row,controller.signal);
  const rejected=assert.rejects(read,error=>error.name==='AbortError');controller.abort();await rejected;
  await new Promise(resolve=>setImmediate(resolve));assert.ok(requests.every(request=>request.signal.aborted));
 },async(url,signal)=>await new Promise((resolve,reject)=>signal.addEventListener('abort',()=>reject(signal.reason),{once:true})));
});

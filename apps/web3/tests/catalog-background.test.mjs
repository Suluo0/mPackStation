import test from 'node:test';
import assert from 'node:assert/strict';
import {build} from 'esbuild';
import {mkdtemp,writeFile,unlink,rmdir} from 'node:fs/promises';
import {tmpdir} from 'node:os';
import {join} from 'node:path';
import {pathToFileURL} from 'node:url';
const compiled=await build({stdin:{contents:`export {decodeCatalog} from './src/api/catalogDecode'; export {decodeCatalogInBackground} from './src/api/catalogBackground'; export {getWorkbenchSnapshot} from './src/api/catalogSnapshot'; export {packCatalogDefinitions,attachCatalogDefinitions} from './src/api/catalogDefinitions'; export {buildRecipeView} from './src/editor/recipeView'; export {expandChain} from './src/chain/expand';`,resolveDir:new URL('../',import.meta.url).pathname.replace(/^\/(\w:)/,'$1'),loader:'ts'},bundle:true,write:false,platform:'node',format:'esm'});
const directory=await mkdtemp(join(tmpdir(),'mpack-background-')),file=join(directory,'background.mjs');
let api;
try {await writeFile(file,compiled.outputFiles[0].text);api=await import(pathToFileURL(file).href);}
finally {await unlink(file);await rmdir(directory);}
const item={id:'demo:metal',displayName:'金属',resolvedLocale:'zh_cn',evidence:'model',modelPath:'',iconStatus:'missing',iconReason:'fixture',names:[],tags:['demo:metals']};
const recipe={id:'demo:recipe',type:'minecraft:crafting_shaped',status:'parsed',payload:{pattern:['##'],custom:{preserved:true}},diagnostics:[],refs:[{role:'input',kind:'item',id:item.id,slot:0,alternative:0,count:1},{role:'input',kind:'item',id:item.id,slot:1,alternative:0,count:1},{role:'input',kind:'item_tag',id:'demo:metals',slot:2,alternative:0,count:1},{role:'output',kind:'item',id:item.id,slot:0,alternative:0,count:2}]};
const blind={id:'demo:blind',type:'demo:machine',status:'unsupported',payload:{input:item.id,again:item.id,tag:'demo:metals'},diagnostics:[],refs:[]};
const catalog={revision:1,builtAt:1,locale:'zh_cn',availableLocales:['zh_cn'],warnings:[],items:[item],blocks:[],tags:[],recipes:[recipe,blind]};
const wire={version:1,revision:1,builtAt:1,locale:'zh_cn',availableLocales:['zh_cn'],warnings:[],strings:[],items:[],tags:[],recipes:[]};
const buffer=value=>new TextEncoder().encode(JSON.stringify(value)).buffer;
class FakeWorker extends EventTarget {
  terminated=0;posted=[];
  postMessage(message,transfers){this.posted.push({message,transfers});this.onPost?.();}
  terminate(){this.terminated++;}
  reply(data){this.dispatchEvent(new MessageEvent('message',{data}));}
}
const withTransport=async(run)=>{
  const oldFetch=globalThis.fetch,oldWindow=globalThis.window;
  globalThis.window={setTimeout,clearTimeout};
  try{await run();}finally{globalThis.fetch=oldFetch;globalThis.window=oldWindow;}
};

test('decoded indexes reuse canonical objects and retain every raw ref and payload',()=>{
  const snapshot=api.decodeCatalog(buffer(catalog),'workbench');
  assert.deepEqual(snapshot.catalog,catalog);
  assert.equal(snapshot.index.itemById.get(item.id),snapshot.catalog.items[0]);
  assert.equal(snapshot.index.recipesByInput.get(item.id).length,1);
  assert.equal(snapshot.index.recipesByInput.get(item.id)[0],snapshot.catalog.recipes[0]);
  assert.equal(snapshot.index.recipesByOutput.get(item.id)[0],snapshot.catalog.recipes[0]);
  assert.equal(snapshot.index.recipesByInput.get('demo:metals')[0],snapshot.catalog.recipes[0]);
  assert.equal(snapshot.index.unstructuredByMention.get(item.id).length,1);
  assert.equal(snapshot.index.unstructuredByMention.get('demo:metals')[0],snapshot.catalog.recipes[1]);
  assert.deepEqual(snapshot.index.namespaces,[{ns:'demo',count:1}]);
  const clone=structuredClone(snapshot);
  assert.equal(clone.index.itemById.get(item.id),clone.catalog.items[0]);
  assert.equal(clone.index.recipesByInput.get(item.id)[0],clone.catalog.recipes[0]);
});
test('background decode enforces compact version, dictionary references and response structure',()=>{
  assert.deepEqual(api.decodeCatalog(buffer(wire),'compact').catalog.items,[]);
  for(const bad of [{...wire,version:2},{...wire,items:[[0,0,0,0,0,0,0,[],[]]]},{...wire,recipes:[{id:'bad'}]}])
    assert.throws(()=>api.decodeCatalog(buffer(bad),'compact'),/接口数据结构不符合约定/);
  assert.throws(()=>api.decodeCatalog(new TextEncoder().encode('{broken').buffer,'compact'),/目录数据无法读取/);
});
test('successful worker response transfers the input and terminates exactly once',async()=>{
  const worker=new FakeWorker(),input=buffer(catalog);
  const pending=api.decodeCatalogInBackground(input,'workbench',new AbortController().signal,()=>worker);
  assert.deepEqual(worker.posted[0].transfers,[input]);
  const snapshot=api.decodeCatalog(input,'workbench');
  worker.reply({type:'catalog-decoded',result:'success',snapshot});
  assert.equal(await pending,snapshot);assert.equal(worker.terminated,1);
  worker.reply({type:'catalog-decoded',result:'error',message:'late'});
  assert.equal(worker.terminated,1);
});
test('scope cancellation rejects old work, removes listeners and ignores a late result',async()=>{
  const worker=new FakeWorker(),scope=new AbortController();
  const pending=api.decodeCatalogInBackground(buffer(catalog),'workbench',scope.signal,()=>worker);
  scope.abort(new DOMException('scope changed','AbortError'));
  await assert.rejects(pending,error=>error.name==='AbortError');
  worker.reply({type:'catalog-decoded',result:'success',snapshot:api.decodeCatalog(buffer(catalog),'workbench')});
  assert.equal(worker.terminated,1);
});
test('already-cancelled and cancellation-during-start paths cannot leave a worker alive',async()=>{
  const scope=new AbortController();scope.abort();let created=0;
  await assert.rejects(api.decodeCatalogInBackground(buffer(wire),'compact',scope.signal,()=>{created++;return new FakeWorker();}),error=>error.name==='AbortError');
  assert.equal(created,0);
  const another=new AbortController(),worker=new FakeWorker();
  await assert.rejects(api.decodeCatalogInBackground(buffer(wire),'compact',another.signal,()=>{another.abort();return worker;}),error=>error.name==='AbortError');
  assert.equal(worker.terminated,1);assert.equal(worker.posted.length,0);
});
test('worker validation failure, startup error and unreadable messages never publish data',async()=>{
  for(const event of ['validation','error','messageerror','invalid']) {
    const worker=new FakeWorker();
    const pending=api.decodeCatalogInBackground(buffer(wire),'compact',new AbortController().signal,()=>worker);
    if(event==='validation')worker.reply({type:'catalog-decoded',result:'error',message:'接口数据结构不符合约定'});
    else if(event==='invalid')worker.reply({type:'catalog-decoded',result:'success',snapshot:{catalog,index:{}}});
    else worker.dispatchEvent(new Event(event));
    await assert.rejects(pending,/目录处理失败|接口数据结构不符合约定/);
    assert.equal(worker.terminated,1);
  }
  await assert.rejects(api.decodeCatalogInBackground(buffer(wire),'compact',new AbortController().signal,()=>{throw new Error('start');}),/无法开始读取目录/);
});
test('HTTP snapshot read preserves encoded scope and only the unsupported-view compatibility fallback',async()=>withTransport(async()=>{
  const urls=[];
  globalThis.fetch=async url=>{urls.push(url);return urls.length===1?new Response(JSON.stringify({error:{code:'invalid_argument',message:'unsupported view'}}),{status:400}):new Response(JSON.stringify(catalog));};
  const snapshot=await api.getWorkbenchSnapshot('p /中文');
  assert.equal(snapshot.index.itemById.get(item.id),snapshot.catalog.items[0]);
  assert.equal(urls.length,2);assert.match(urls[0],/p%20%2F%E4%B8%AD%E6%96%87\/catalog\?view=workbench-compact&locale=zh_cn/);assert.match(urls[1],/view=workbench&/);
  urls.length=0;
  globalThis.fetch=async url=>{urls.push(url);return new Response(JSON.stringify({error:{code:'catalog_stale',message:'stale'}}),{status:409});};
  await assert.rejects(api.getWorkbenchSnapshot('p'),error=>error.code==='catalog_stale');
  assert.equal(urls.length,1);
}));
test('HTTP deadline covers background work after the response body has finished',async()=>withTransport(async()=>{
  const oldWorker=globalThis.Worker;let deadline,cleared=0;
  const worker=new FakeWorker();
  globalThis.Worker=class {constructor(){return worker;}};
  globalThis.window={setTimeout:fn=>{deadline=fn;return 1;},clearTimeout:()=>cleared++};
  globalThis.fetch=async()=>new Response(JSON.stringify(wire));
  try {
    let posted;const started=new Promise(resolve=>{posted=resolve;});worker.onPost=posted;
    const pending=api.getWorkbenchSnapshot('p');
    // Wait for the actual body read to hand off the decode job.
    await Promise.race([started,pending.then(()=>{throw new Error('Worker completed before its job was posted');})]);
    deadline();
    await assert.rejects(pending,error=>error.name==='TimeoutError'&&error.message==='读取超时，请重试。');
    assert.equal(worker.terminated,1);assert.equal(cleared,1);
  }finally{globalThis.Worker=oldWorker;}
}));

test('definition transfer removes raw graphs, keeps indexes, and hydrates only the accessed recipe',()=>{
  const snapshot=api.decodeCatalog(buffer(catalog),'workbench'),definitions=api.packCatalogDefinitions(snapshot);
  assert.ok(definitions.bytes.byteLength>0);
  assert.ok(snapshot.catalog.recipes.every(r=>r.payload===undefined));
  const packet=structuredClone({snapshot,definitions},{transfer:[definitions.bytes,definitions.offsets]});
  assert.equal(definitions.bytes.byteLength,0);assert.equal(definitions.offsets.byteLength,0);
  api.attachCatalogDefinitions(packet.snapshot,packet.definitions);
  const [parsed,unsupported]=packet.snapshot.catalog.recipes;
  assert.equal(typeof Object.getOwnPropertyDescriptor(parsed,'payload').get,'function');
  assert.equal(typeof Object.getOwnPropertyDescriptor(unsupported,'payload').get,'function');
  assert.equal(Object.getOwnPropertyDescriptor(parsed,'payload').get,Object.getOwnPropertyDescriptor(unsupported,'payload').get);
  assert.equal(Object.getOwnPropertyDescriptor(parsed,'payload').set,Object.getOwnPropertyDescriptor(unsupported,'payload').set);
  assert.equal(packet.snapshot.index.recipesByInput.get(item.id)[0],parsed);
  assert.equal(packet.snapshot.index.unstructuredByMention.get(item.id)[0],unsupported);
  assert.deepEqual(parsed.payload,recipe.payload);
  assert.equal(Object.getOwnPropertyDescriptor(parsed,'payload').get,undefined);
  assert.equal(typeof Object.getOwnPropertyDescriptor(unsupported,'payload').get,'function');
  assert.deepEqual(packet.snapshot.catalog,catalog);
});
test('definition decoding preserves identity and deep mutations after hundreds of other reads and assignment',()=>{
  const many={...catalog,recipes:Array.from({length:300},(_,i)=>({...recipe,id:`demo:r${i}`}))};
  const snapshot=api.decodeCatalog(buffer(many),'workbench');
  api.attachCatalogDefinitions(snapshot,api.packCatalogDefinitions(snapshot));
  const first=snapshot.catalog.recipes[0],payload=first.payload;
  payload.custom.preserved='edited';
  for(const rec of snapshot.catalog.recipes.slice(1))void rec.payload;
  assert.equal(first.payload,payload);assert.equal(first.payload.custom.preserved,'edited');
  const replacement={new:true};first.payload=replacement;assert.equal(first.payload,replacement);
  const fresh=api.decodeCatalog(buffer(catalog),'workbench');api.attachCatalogDefinitions(fresh,api.packCatalogDefinitions(fresh));
  fresh.catalog.recipes[1].payload=replacement;
  assert.equal(fresh.catalog.recipes[1].payload,replacement);
  assert.equal(Object.getOwnPropertyDescriptor(fresh.catalog.recipes[1],'payload').get,undefined);
});
test('empty, primitive, Unicode and nested JSON definitions remain lossless; omitted definitions retain schema rejection',()=>{
  const values=[null,true,false,0,-1.25,'','竹门 🐉 "引号" \\ 路径',[1,'中文',null],JSON.parse('{"empty":{},"list":[],"nested":{"text":"剧情"},"__proto__":"own key"}')];
  const original={...catalog,recipes:values.map((payload,i)=>({...recipe,id:`demo:v${i}`,payload}))};
  const snapshot=api.decodeCatalog(buffer(original),'workbench');
  api.attachCatalogDefinitions(snapshot,api.packCatalogDefinitions(snapshot));
  assert.deepEqual(snapshot.catalog.recipes.map(r=>r.payload),values);
  assert.equal(JSON.stringify(snapshot.catalog),JSON.stringify(api.decodeCatalog(buffer(original),'workbench').catalog));
  const empty=api.decodeCatalog(buffer({...catalog,recipes:[]}),'workbench');
  api.attachCatalogDefinitions(empty,api.packCatalogDefinitions(empty));assert.equal(empty.catalog.recipes.length,0);
  assert.throws(()=>api.decodeCatalog(buffer({...catalog,recipes:[{...recipe,payload:undefined}]}),'workbench'),/接口数据结构不符合约定/);
});
test('malformed definition offsets reject before any getters are installed or catalog is published',async()=>{
  for(const damage of [
    d=>({...d,bytes:{}}),d=>({...d,offsets:new ArrayBuffer(3)}),
    d=>({...d,offsets:new Uint32Array([1,1,d.bytes.byteLength]).buffer}),
    d=>({...d,offsets:new Uint32Array([0,d.bytes.byteLength+1,d.bytes.byteLength]).buffer}),
    d=>({...d,offsets:new Uint32Array([0,0,0]).buffer}),
  ]) {
    const snapshot=api.decodeCatalog(buffer(catalog),'workbench'),definitions=damage(api.packCatalogDefinitions(snapshot));
    const worker=new FakeWorker(),pending=api.decodeCatalogInBackground(buffer(catalog),'workbench',new AbortController().signal,()=>worker);
    worker.reply({type:'catalog-decoded',result:'success',snapshot,definitions});
    await assert.rejects(pending,/目录定义无法读取/);assert.equal(worker.terminated,1);
    assert.ok(snapshot.catalog.recipes.every(r=>Object.getOwnPropertyDescriptor(r,'payload').get===undefined));
  }
  const snapshot=api.decodeCatalog(buffer(catalog),'workbench'),definitions=api.packCatalogDefinitions(snapshot);
  snapshot.catalog.recipes[1].payload={unexpected:true};
  assert.throws(()=>api.attachCatalogDefinitions(snapshot,definitions),/目录定义无法读取/);
  assert.equal(Object.getOwnPropertyDescriptor(snapshot.catalog.recipes[0],'payload').get,undefined);
});
test('lazy definitions produce the same visible recipe slots and full chain as the original definitions',()=>{
  const before=api.decodeCatalog(buffer(catalog),'workbench'),after=api.decodeCatalog(buffer(catalog),'workbench');
  api.attachCatalogDefinitions(after,api.packCatalogDefinitions(after));
  const context=s=>({itemById:s.index.itemById,tagById:s.index.tagById});
  assert.deepEqual(api.buildRecipeView(after.catalog.recipes[0],context(after)),api.buildRecipeView(before.catalog.recipes[0],context(before)));
  const ctx=s=>({items:s.catalog.items,tags:s.catalog.tags,recipes:s.catalog.recipes});
  assert.deepEqual(api.expandChain(ctx(after),item.id),api.expandChain(ctx(before),item.id));
});
test('inline fallback and Worker definition packets have the same lazy payload contract',async()=>{
  const inline=await api.decodeCatalogInBackground(buffer(catalog),'workbench',new AbortController().signal,undefined);
  assert.equal(typeof Object.getOwnPropertyDescriptor(inline.catalog.recipes[0],'payload').get,'function');
  const worker=new FakeWorker(),pending=api.decodeCatalogInBackground(buffer(catalog),'workbench',new AbortController().signal,()=>worker);
  const snapshot=api.decodeCatalog(buffer(catalog),'workbench'),definitions=api.packCatalogDefinitions(snapshot);
  worker.reply({type:'catalog-decoded',result:'success',snapshot,definitions});
  const threaded=await pending;
  assert.equal(typeof Object.getOwnPropertyDescriptor(threaded.catalog.recipes[1],'payload').get,'function');
  assert.deepEqual(threaded.catalog,inline.catalog);assert.equal(worker.terminated,1);
});
test('production worker posts both definition buffers as transfers and retains validated mention indexes',async()=>{
  const compiledWorker=await build({entryPoints:[new URL('../src/api/catalogDecode.worker.ts',import.meta.url).pathname.replace(/^\/(\w:)/,'$1')],bundle:true,write:false,platform:'browser',format:'iife'});
  const posted=[],thread={postMessage:(reply,transfer)=>posted.push({reply,transfer})};
  new Function('globalThis',compiledWorker.outputFiles[0].text)(thread);
  thread.onmessage({data:{type:'decode-catalog',format:'workbench',buffer:buffer(catalog)}});
  assert.equal(posted.length,1);const {reply,transfer}=posted[0];
  assert.equal(reply.result,'success');assert.deepEqual(transfer,[reply.definitions.bytes,reply.definitions.offsets]);
  assert.ok(reply.snapshot.catalog.recipes.every(r=>r.payload===undefined));
  assert.equal(reply.snapshot.index.unstructuredByMention.get(item.id)[0],reply.snapshot.catalog.recipes[1]);
  const cloned=structuredClone(reply,{transfer});
  assert.equal(reply.definitions.bytes.byteLength,0);assert.equal(reply.definitions.offsets.byteLength,0);
  api.attachCatalogDefinitions(cloned.snapshot,cloned.definitions);
  assert.deepEqual(cloned.snapshot.catalog,catalog);
  thread.onmessage({data:{type:'decode-catalog',format:'bad',buffer:buffer(catalog)}});
  assert.equal(posted[1].reply.result,'error');assert.equal(posted[1].transfer,undefined);
});

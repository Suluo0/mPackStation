import test from 'node:test';
import assert from 'node:assert/strict';
import {readFile} from 'node:fs/promises';
import {build} from 'esbuild';

const compiled=await build({entryPoints:[new URL('../src/api/catalogQuery.ts',import.meta.url).pathname.replace(/^\/(\w:)/,'$1')],bundle:true,write:false,platform:'node',format:'esm'});
const api=await import(`data:text/javascript;base64,${Buffer.from(compiled.outputFiles[0].text).toString('base64')}`);
const readFixture=async name=>JSON.parse((await readFile(new URL(`../src/api/fixtures/catalog-query-${name}.json`,import.meta.url),'utf8')).replace(/^\uFEFF/,''));
const page=await readFixture('page'),definition=await readFixture('definition');

test('real HTTP fixtures separate one-page summaries from original definition text',()=>{
  const result=api.catalogResourcePageSchema.parse(page);
  assert.equal(result.resources[0].id,'demo:sticks');
  assert.equal(result.resources[0].relations[0].role,'input');
  assert.equal(result.resources[0].relations[1].count,1);
  assert.equal(result.previousCursor,'');assert.equal(result.total,1);
  for(const total of [-1,1.2,Number.MAX_SAFE_INTEGER+1])assert.equal(api.catalogResourcePageSchema.safeParse({...page,total}).success,false);
  assert.equal(Object.hasOwn(result.resources[0],'rawText'),false);
  const body=api.catalogResourceDefinitionSchema.parse(definition);
  assert.equal(JSON.parse(body.rawText).custom.future_field,'保持');
  assert.equal(body.generation,result.generation);
  assert.equal(body.keyId,result.resources[0].keyId);
  assert.equal(api.catalogResourcePageSchema.safeParse({...page,resources:Array(201).fill(page.resources[0])}).success,false);
  assert.equal(api.catalogResourceDefinitionSchema.safeParse({...definition,revision:''}).success,false);
});

test('reads exactly one page, encodes scope and filters, and keeps the supplied generation',async()=>{
  const oldFetch=globalThis.fetch,oldWindow=globalThis.window;globalThis.window={setTimeout,clearTimeout};
  const requests=[];globalThis.fetch=async(url,options)=>{requests.push({url,options});return new Response(JSON.stringify({...page,nextCursor:'another-page'}));};
  try {
    const result=await api.queryCatalogResources('包 /一',{q:'通用',limit:30,generation:page.generation,relatedTo:'minecraft:bamboo',role:'input',cursor:'a+/=',ns:'minecraft',f:'#tools:1,@mine:1',fmode:'or',sort:'name',dir:'desc',total:1});
    assert.equal(requests.length,1);assert.equal(result.nextCursor,'another-page');
    const url=new URL(requests[0].url,'http://127.0.0.1');
    assert.equal(url.pathname,'/api/packs/%E5%8C%85%20%2F%E4%B8%80/catalog/resources');
    assert.equal(url.searchParams.get('q'),'通用');assert.equal(url.searchParams.get('generation'),page.generation);
    assert.equal(url.searchParams.get('cursor'),'a+/=');assert.equal(url.searchParams.get('role'),'input');
    assert.equal(url.searchParams.get('ns'),'minecraft');assert.equal(url.searchParams.get('f'),'#tools:1,@mine:1');assert.equal(url.searchParams.get('fmode'),'or');
    assert.equal(url.searchParams.has('view'),false);
    assert.equal(url.searchParams.get('sort'),'name');assert.equal(url.searchParams.get('dir'),'desc');assert.equal(url.searchParams.get('total'),'1');
  } finally {globalThis.fetch=oldFetch;globalThis.window=oldWindow;}
});

test('body reads require an explicit generation/key and retain malformed or custom source text',async()=>{
  const oldFetch=globalThis.fetch,oldWindow=globalThis.window;globalThis.window={setTimeout,clearTimeout};let requested;
  globalThis.fetch=async url=>{requested=url;return new Response(JSON.stringify({...definition,rawText:'{"custom":'}));};
  try {
    const result=await api.getCatalogResourceDefinition('pack',definition.generation,definition.keyId);
    assert.equal(result.rawText,'{"custom":');
    const url=new URL(requested,'http://127.0.0.1');assert.equal(url.pathname,'/api/packs/pack/catalog/definition');
    assert.equal(url.searchParams.get('generation'),definition.generation);assert.equal(url.searchParams.get('keyId'),definition.keyId);
  } finally {globalThis.fetch=oldFetch;globalThis.window=oldWindow;}
});

test('cursor/unready errors cause no whole-catalog retry or hidden fallback',async()=>{
  const oldFetch=globalThis.fetch,oldWindow=globalThis.window;globalThis.window={setTimeout,clearTimeout};let calls=0;
  try {
    for(const [code,status] of [['catalog_cursor_conflict',409],['catalog_query_not_built',409],['catalog_search_budget_exceeded',422]]) {
      calls=0;globalThis.fetch=async()=>{calls++;return new Response(JSON.stringify({error:{code,message:'需要重新读取'}}),{status});};
      await assert.rejects(api.queryCatalogResources('pack'),error=>error.status===status&&error.code===code);assert.equal(calls,1);
    }
  } finally {globalThis.fetch=oldFetch;globalThis.window=oldWindow;}
});

test('switching scope cancels the in-flight page request and does not fetch the next page',async()=>{
  const oldFetch=globalThis.fetch,oldWindow=globalThis.window;globalThis.window={setTimeout,clearTimeout};const controller=new AbortController();let calls=0;
  globalThis.fetch=async(_url,{signal})=>{calls++;return new Promise((_resolve,reject)=>{if(signal.aborted)reject(signal.reason);else signal.addEventListener('abort',()=>reject(signal.reason),{once:true});});};
  try {
    const pending=api.queryCatalogResources('first',{},controller.signal);controller.abort(new DOMException('项目已切换','AbortError'));
    await assert.rejects(pending,error=>error.name==='AbortError');assert.equal(calls,1);
  } finally {globalThis.fetch=oldFetch;globalThis.window=oldWindow;}
});

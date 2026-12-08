import test from 'node:test';
import assert from 'node:assert/strict';
import {build} from 'esbuild';
import {mkdtemp, writeFile, rm} from 'node:fs/promises';
import {tmpdir} from 'node:os';
import {join} from 'node:path';
import {pathToFileURL} from 'node:url';

const compiled = await build({entryPoints: [new URL('../src/api/catalog.ts', import.meta.url).pathname.replace(/^\/(\w:)/, '$1')], bundle: true, write: false, platform: 'node', format: 'esm'});
const dir = await mkdtemp(join(tmpdir(), 'mpack-catalog-loading-'));
let api;
try {
  const file = join(dir, 'catalog.mjs');
  await writeFile(file, compiled.outputFiles[0].text);
  api = await import(pathToFileURL(file).href);
} finally { await rm(dir, {recursive: true, force: true}); }
const fixture = {revision: 1, builtAt: 1, locale: 'zh_cn', availableLocales: ['zh_cn', 'en_us', 'fr_fr'], warnings: [], items: [], blocks: [], tags: [], recipes: []};
const wire = {version:1,revision:1,builtAt:1,locale:'zh_cn',availableLocales:fixture.availableLocales,warnings:[],strings:[],items:[],tags:[],recipes:[]};

test('workspace reads request the bounded translation projection and still validate the response', async () => {
  const oldFetch = globalThis.fetch, oldWindow = globalThis.window;
  globalThis.window = {setTimeout, clearTimeout};
  try {
    let requested;
    globalThis.fetch = async url => { requested = url; return new Response(JSON.stringify(wire)); };
    assert.deepEqual(await api.getWorkbenchCatalog('pack /中文', 'fr_fr'), {...fixture});
    assert.equal(requested, '/api/packs/pack%20%2F%E4%B8%AD%E6%96%87/catalog?view=workbench-compact&locale=fr_fr');
    globalThis.fetch = async () => new Response(JSON.stringify({...wire, items: [{id: 'incomplete'}]}));
    await assert.rejects(api.getWorkbenchCatalog('pack'), /接口数据结构不符合约定/);
  } finally { globalThis.fetch = oldFetch; globalThis.window = oldWindow; }
});

test('compact transport preserves names, tags, raw definitions and all reference roles and quantities', async()=>{
  const oldFetch=globalThis.fetch,oldWindow=globalThis.window;
  globalThis.window={setTimeout,clearTimeout};
  const strings=['demo:iron','铁锭','zh_cn','model','models/iron.json','ready','','Iron','en_us','item.demo.iron','demo','demo:metal','#demo:metal','resolved','id','demo:recipe','minecraft:crafting_shaped','parsed'];
  const payload={pattern:['##'],key:{'#':{tag:'demo:metal'}},result:{id:'demo:iron',count:2},custom:{untouched:true}};
  const body={...wire,strings,items:[[0,1,2,3,4,5,6,[[2,1,9,10],[8,7,9,10]],[11]]],tags:[[11,12,6,13,14,[],[0]]],recipes:[[15,16,17,payload,[],[[0,1,11,0,0,1],[0,0,0,1,1,3],[1,0,0,0,0,2]]]]};
  try {
    globalThis.fetch=async()=>new Response(JSON.stringify(body));
    const c=await api.getWorkbenchCatalog('p');
    assert.equal(c.items[0].names[1].name,'Iron');
    assert.deepEqual(c.items[0].tags,['demo:metal']);
    assert.deepEqual(c.tags[0].members,['demo:iron']);
    assert.deepEqual(c.recipes[0].payload,payload);
    assert.deepEqual(c.recipes[0].refs,[{role:'input',kind:'item_tag',id:'demo:metal',slot:0,alternative:0,count:1},{role:'input',kind:'item',id:'demo:iron',slot:1,alternative:1,count:3},{role:'output',kind:'item',id:'demo:iron',slot:0,alternative:0,count:2}]);
    for (const bad of [{...body,version:2},{...body,strings:[]},{...body,recipes:[[15,16,17,payload,[],[[2,0,0,0,0,1]]]]}]) {
      globalThis.fetch=async()=>new Response(JSON.stringify(bad));
      await assert.rejects(api.getWorkbenchCatalog('p'),/接口数据结构不符合约定/);
    }
  } finally {globalThis.fetch=oldFetch;globalThis.window=oldWindow;}
});

test('only an unsupported view falls back during a frontend/backend update',async()=>{
  const oldFetch=globalThis.fetch,oldWindow=globalThis.window;
  globalThis.window={setTimeout,clearTimeout};
  try {
    const paths=[];
    globalThis.fetch=async url=>{paths.push(url);return paths.length===1?new Response(JSON.stringify({error:{code:'invalid_argument',message:'unsupported view'}}),{status:400}):new Response(JSON.stringify(fixture));};
    assert.deepEqual(await api.getWorkbenchCatalog('p'),fixture);
    assert.equal(paths.length,2); assert.match(paths[1],/view=workbench&/);
    paths.length=0;
    globalThis.fetch=async url=>{paths.push(url);return new Response(JSON.stringify({error:{code:'catalog_stale',message:'stale'}}),{status:409});};
    await assert.rejects(api.getWorkbenchCatalog('p'),e=>e.code==='catalog_stale');
    assert.equal(paths.length,1);
  } finally {globalThis.fetch=oldFetch;globalThis.window=oldWindow;}
});

test('switching catalog scope aborts an in-flight read, including an already aborted scope', async () => {
  const oldFetch = globalThis.fetch, oldWindow = globalThis.window;
  globalThis.window = {setTimeout, clearTimeout};
  try {
    let signal;
    globalThis.fetch = async (_url, options) => {
      signal = options.signal;
      if (signal.aborted) throw new DOMException('Aborted', 'AbortError');
      return new Promise((_resolve, reject) => signal.addEventListener('abort', () => reject(new DOMException('Aborted', 'AbortError')), {once: true}));
    };
    const scope = new AbortController();
    const pending = api.getWorkbenchCatalog('old-pack', 'zh_cn', scope.signal);
    scope.abort();
    await assert.rejects(pending, error => error.name === 'AbortError');
    assert.equal(signal.aborted, true);
    await assert.rejects(api.getWorkbenchCatalog('old-pack', 'zh_cn', scope.signal), error => error.name === 'AbortError');
  } finally { globalThis.fetch = oldFetch; globalThis.window = oldWindow; }
});

test('a read deadline is distinct from scope cancellation and never falls back or rebuilds', async () => {
  const oldFetch=globalThis.fetch,oldWindow=globalThis.window;
  try {
    for (const phase of ['headers','body']) {
      let deadline,cleared=0,calls=0;
      globalThis.window={setTimeout:fn=>{deadline=fn;return 1;},clearTimeout:()=>cleared++};
      globalThis.fetch=async(_url,{signal})=>{
        calls++;
        const aborted=()=>new DOMException('Body read aborted','AbortError');
        if(phase==='headers')return new Promise((_resolve,reject)=>signal.addEventListener('abort',()=>reject(signal.reason),{once:true}));
        return {ok:true,json:async()=>{
          if(signal.aborted)throw aborted();
          return new Promise((_resolve,reject)=>signal.addEventListener('abort',()=>reject(aborted()),{once:true}));
        }};
      };
      const pending=api.getWorkbenchCatalog('fixture');
      deadline();
      await assert.rejects(pending,error=>error.name==='TimeoutError'&&error.message==='读取超时，请重试。');
      assert.equal(calls,1);
      assert.equal(cleared,1);
    }
  } finally {globalThis.fetch=oldFetch;globalThis.window=oldWindow;}
});

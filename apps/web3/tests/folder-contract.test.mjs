import test from 'node:test';
import assert from 'node:assert/strict';
import {build} from 'esbuild';
import {mkdtemp,writeFile,rm,readFile} from 'node:fs/promises';
import {tmpdir} from 'node:os';
import {join,resolve} from 'node:path';
import {pathToFileURL} from 'node:url';

const compiled=await build({entryPoints:[new URL('../src/api/folders.ts',import.meta.url).pathname.replace(/^\/(\w:)/,'$1')],bundle:true,write:false,platform:'node',format:'esm'});
const tempRoot=resolve(tmpdir());
const dir=await mkdtemp(join(tempRoot,'mpack-folder-contract-'));
let api;
try {const file=join(dir,'folders.mjs');await writeFile(file,compiled.outputFiles[0].text);api=await import(pathToFileURL(file).href);}
finally {assert.ok(resolve(dir).startsWith(tempRoot+'/') || resolve(dir).startsWith(tempRoot+'\\'));await rm(dir,{recursive:true,force:true});}
const fixture=JSON.parse(await readFile(new URL('../src/api/fixtures/workbench-folder.json',import.meta.url),'utf8'));

test('folder contract preserves stable identity, parent and mod membership keys',()=>{
  assert.deepEqual(api.workbenchFolderSchema.parse(fixture),fixture);
  assert.deepEqual(api.workbenchFolderSchema.parse({...fixture,parentId:'wdir-parent'}),{...fixture,parentId:'wdir-parent'});
  for(const value of [{...fixture,parentId:''},{...fixture,area:'unknown'},{...fixture,categoryKey:undefined},{...fixture,area:'items'}]) {
    assert.equal(api.workbenchFolderSchema.safeParse(value).success,false);
  }
  assert.equal(api.workbenchFolderSchema.safeParse({id:'wdir-item',area:'items',parentId:null,name:'空目录'}).success,true);
});

test('folder API scopes and encodes each mutation, and keeps empty list responses',async()=>{
  const oldFetch=globalThis.fetch,oldWindow=globalThis.window;
  globalThis.window={setTimeout,clearTimeout};
  const calls=[];
  try {
    globalThis.fetch=async(url,options={})=>{
      calls.push({url,method:options.method??'GET',body:options.body?JSON.parse(options.body):null});
      if(options.method==='DELETE') return new Response(null,{status:204});
      if(!options.method) return new Response(JSON.stringify({items:[],total:0,next_cursor:null}));
      return new Response(JSON.stringify(fixture));
    };
    assert.deepEqual(await api.listWorkbenchFolders('pack /中文'),[]);
    await api.createWorkbenchFolder('pack /中文','mods','parent /','科技');
    await api.renameWorkbenchFolder('pack /中文','folder /','机器');
    await api.deleteEmptyWorkbenchFolder('pack /中文','folder /');
    assert.deepEqual(calls.map(c=>c.method),['GET','POST','PATCH','DELETE']);
    assert.ok(calls.every(c=>c.url.startsWith('/api/packs/pack%20%2F%E4%B8%AD%E6%96%87/folders')));
    assert.deepEqual(calls[1].body,{area:'mods',parentId:'parent /',name:'科技'});
    assert.deepEqual(calls[2].body,{name:'机器'});
    assert.ok(calls[2].url.endsWith('/folder%20%2F'));
  } finally {globalThis.fetch=oldFetch;globalThis.window=oldWindow;}
});

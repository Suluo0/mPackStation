import test from 'node:test';
import assert from 'node:assert/strict';
import {build} from 'esbuild';
import {mkdtemp, writeFile, readFile, rm} from 'node:fs/promises';
import {tmpdir} from 'node:os';
import {join} from 'node:path';
import {pathToFileURL} from 'node:url';

const compiled = await build({entryPoints:[new URL('../src/api/mods.ts',import.meta.url).pathname.replace(/^\/(\w:)/,'$1')],bundle:true,write:false,platform:'node',format:'esm'});
const dir=await mkdtemp(join(tmpdir(),'mpack-description-contract-'));
let api;
try {const path=join(dir,'description.mjs');await writeFile(path,compiled.outputFiles[0].text);api=await import(pathToFileURL(path).href);}
finally {await rm(dir,{recursive:true,force:true});}
const fixture=JSON.parse(await readFile(new URL('../src/api/fixtures/mod-description.json',import.meta.url),'utf8'));
test('description accepts a declared summary or explicit absence and rejects an unknown source',()=>{
  assert.equal(api.modDescriptionSchema.parse(fixture).description,'中文工具简介。');
  assert.equal(api.modDescriptionSchema.parse({...fixture,description:null,source:'none'}).description,null);
  assert.equal(api.modDescriptionSchema.safeParse({...fixture,source:'guessed'}).success,false);
});
test('expanded member read is scoped and preserves unreadable-file errors',async()=>{
  const oldFetch=globalThis.fetch,oldWindow=globalThis.window;
  globalThis.window={setTimeout,clearTimeout};
  try {
    let url;
    globalThis.fetch=async value=>{url=value;return new Response(JSON.stringify(fixture));};
    await api.getModDescription('pack /中文','mod /中文');
    assert.equal(url,'/api/packs/pack%20%2F%E4%B8%AD%E6%96%87/mods/mod%20%2F%E4%B8%AD%E6%96%87/description');
    globalThis.fetch=async()=>new Response(JSON.stringify({error:{code:'mod_description_unavailable',message:'无法读取简介'}}),{status:422});
    await assert.rejects(api.getModDescription('pack','mod'),error=>error.status===422&&error.code==='mod_description_unavailable');
  } finally {globalThis.fetch=oldFetch;globalThis.window=oldWindow;}
});

import test from 'node:test';
import assert from 'node:assert/strict';
import {build} from 'esbuild';
import {mkdtemp,writeFile,readFile,rm} from 'node:fs/promises';
import {tmpdir} from 'node:os';
import {resolve,join} from 'node:path';
import {fileURLToPath,pathToFileURL} from 'node:url';

const directory=await mkdtemp(join(tmpdir(),'mpack-file-access-'));
const compiled=await build({entryPoints:[fileURLToPath(new URL('../src/app/projectFileAccess.ts',import.meta.url))],bundle:true,write:false,platform:'node',format:'esm'});
let access;
try {const file=join(directory,'access.mjs');await writeFile(file,compiled.outputFiles[0].text);access=await import(pathToFileURL(file).href);}
finally {assert.ok(resolve(directory).startsWith(resolve(tmpdir())+'\\')||resolve(directory).startsWith(resolve(tmpdir())+'/'));await rm(directory,{recursive:true,force:true});}
const wire=JSON.parse(await readFile(new URL('../src/api/fixtures/project-files.json',import.meta.url),'utf8'));
const unregistered=wire.find(r=>r.name==='unregistered-list').body.items[0];
const registered=wire.find(r=>r.name==='register-existing').body;
const response=body=>new Response(JSON.stringify(body));
async function mocked(run,fetcher){
  const oldFetch=globalThis.fetch,oldWindow=globalThis.window;globalThis.fetch=fetcher;globalThis.window={setTimeout,clearTimeout};
  try {return await run();}finally{globalThis.fetch=oldFetch;globalThis.window=oldWindow;}
}
test('selected unregistered entry is admitted once; known identity requires no new observation',async()=>{
  const calls=[];
  await mocked(async()=>{
    const actual=await access.ensureProjectFileIdentity('pack',null,unregistered,'operation',new AbortController().signal);
    assert.deepEqual(actual,registered.items[0]);
    assert.equal(await access.ensureProjectFileIdentity('pack',null,actual,'unused',new AbortController().signal),actual);
    assert.equal(calls.length,1);assert.ok(calls[0].url.endsWith('/project-files/register'));
    assert.deepEqual(JSON.parse(calls[0].options.body),{directoryId:null,names:[unregistered.name]});
  },async(url,options)=>{calls.push({url,options});return response(registered);});
});
test('wrong-path receipt and cancelled scope cannot become a selected file',async()=>{
  await mocked(async()=>assert.rejects(access.ensureProjectFileIdentity('pack',null,unregistered,'operation',new AbortController().signal),/发生变化/),async()=>response({...registered,items:[{...registered.items[0],path:'other.txt'}]}));
  const before=new AbortController();before.abort(new DOMException('pack changed','AbortError'));let calls=0;
  await mocked(async()=>assert.rejects(access.ensureProjectFileIdentity('pack',null,unregistered,'operation',before.signal),{name:'AbortError'}),async()=>{calls++;return response(registered);});assert.equal(calls,0);
  const after=new AbortController();
  await mocked(async()=>assert.rejects(access.ensureProjectFileIdentity('pack',null,unregistered,'operation',after.signal),{name:'AbortError'}),async()=>{after.abort(new DOMException('pack changed','AbortError'));return response(registered);});
});

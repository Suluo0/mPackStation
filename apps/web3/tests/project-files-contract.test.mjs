import test from 'node:test';
import assert from 'node:assert/strict';
import {build} from 'esbuild';
import {mkdtemp,writeFile,readFile,rm} from 'node:fs/promises';
import {tmpdir} from 'node:os';
import {join,resolve} from 'node:path';
import {pathToFileURL,fileURLToPath} from 'node:url';

const dir=await mkdtemp(join(tmpdir(),'mpack-project-file-contract-'));
const compiled=await build({entryPoints:[fileURLToPath(new URL('../src/api/projectFiles.ts',import.meta.url))],bundle:true,write:false,platform:'node',format:'esm'});
let api;
try {const file=join(dir,'projectFiles.mjs');await writeFile(file,compiled.outputFiles[0].text);api=await import(pathToFileURL(file).href);}
finally {assert.ok(resolve(dir).startsWith(resolve(tmpdir())+'\\')||resolve(dir).startsWith(resolve(tmpdir())+'/'));await rm(dir,{recursive:true,force:true});}
const responses=JSON.parse(await readFile(new URL('../src/api/fixtures/project-files.json',import.meta.url),'utf8'));
const fixture=name=>{const row=responses.find(row=>row.name===name);assert.ok(row,name);return row;};
const respond=row=>new Response(row.bodyBase64!==undefined?Buffer.from(row.bodyBase64,'base64'):row.body===undefined?null:JSON.stringify(row.body),{status:row.status,headers:row.headers});
async function mocked(run,fetcher) {
  const oldFetch=globalThis.fetch,oldWindow=globalThis.window;
  globalThis.window={setTimeout,clearTimeout};globalThis.fetch=fetcher;
  try {return await run();}finally{globalThis.fetch=oldFetch;globalThis.window=oldWindow;}
}
const pack='pack /中文',entry=fixture('create-file').body.entryId,revision=fixture('create-file').body.revision;

test('actual Go route responses preserve null unregistered identities and native file/directory shapes',()=>{
  for(const name of ['unregistered-list','child-list']) assert.deepEqual(api.projectFilePageSchema.parse(fixture(name).body),fixture(name).body);
  for(const name of ['create-directory','create-file','replay-create','save','move']) assert.deepEqual(api.projectFileWriteSchema.parse(fixture(name).body),fixture(name).body);
  assert.equal(fixture('replay-create').body.reused,true);
  const raw=fixture('unregistered-list').body.items[0];assert.equal(raw.entryId,null);assert.equal(raw.revision,null);
  assert.equal(api.projectFileEntrySchema.safeParse({...raw,kind:'directory',size:3}).success,false);
  assert.equal(api.projectFileWriteSchema.safeParse({...raw,reused:false}).success,false);
  assert.equal(api.projectFilePageSchema.safeParse({...fixture('child-list').body,items:Array(101).fill(raw)}).success,false);
});

test('directory reads stay one page, encode scope and forward cancellation without HTTP cache',async()=>{
  const calls=[],controller=new AbortController();
  await mocked(async()=>{
    const page=await api.listProjectFiles(pack,{directoryId:'directory /',cursor:'竹门.json',limit:2,signal:controller.signal});
    assert.equal(page.items.length,1);assert.equal(calls.length,1);
    const request=calls[0];assert.equal(request.options.cache,'no-store');assert.ok(request.options.signal instanceof AbortSignal);
    const url=new URL(request.url,'http://localhost');assert.ok(url.pathname.includes('pack%20%2F%E4%B8%AD%E6%96%87'));
    assert.equal(url.searchParams.get('directoryId'),'directory /');assert.equal(url.searchParams.get('cursor'),'竹门.json');assert.equal(url.searchParams.get('limit'),'2');
    await assert.rejects(api.listProjectFiles(pack,{limit:101}));assert.equal(calls.length,1);
  },async(url,options)=>{calls.push({url,options});return respond(fixture('unregistered-list'));});
});

test('content remains binary and conditional 304 preserves the known version instead of an empty file',async()=>{
  const queue=['content','not-modified'],calls=[];
  await mocked(async()=>{
    const bytes=await api.readProjectFile(pack,entry,{expectedRevision:revision});
    assert.equal(bytes.notModified,false);assert.deepEqual(Buffer.from(bytes.bytes),Buffer.from(fixture('content').bodyBase64,'base64'));
    const unchanged=await api.readProjectFile(pack,entry,{ifNoneMatch:revision});
    assert.deepEqual(unchanged,{notModified:true,revision});
    assert.equal(calls[0].headers['If-Match'],`"${revision}"`);assert.equal(calls[1].headers['If-None-Match'],`"${revision}"`);
  },async(_url,options)=>{calls.push(options);return respond(fixture(queue.shift()));});
  await mocked(async()=>assert.rejects(api.readProjectFile(pack,entry,{ifNoneMatch:'0'.repeat(64)}),/不一致/),async()=>respond(fixture('not-modified')));
});

test('body budgets cancel oversized streams even without Content-Length; cancelled reads return no partial bytes',async()=>{
  let cancelled=false;
  await mocked(async()=>assert.rejects(api.readProjectFile(pack,entry,{maxBytes:3}),/大小限制/),async()=>new Response(new ReadableStream({
    start(c){c.enqueue(new Uint8Array(2));c.enqueue(new Uint8Array(2));},cancel(){cancelled=true;}
  }),{headers:{ETag:`"${revision}"`}}));assert.equal(cancelled,true);
  const controller=new AbortController();let streamCancelled=false;
  await mocked(async()=>{
    const pending=api.readProjectFile(pack,entry,{signal:controller.signal});
    await new Promise(r=>setImmediate(r));controller.abort(new DOMException('scope changed','AbortError'));
    await assert.rejects(pending,{name:'AbortError'});
  },async()=>new Response(new ReadableStream({start(c){c.enqueue(new Uint8Array([1]));},cancel(){streamCancelled=true;}}),{headers:{ETag:`"${revision}"`}}));
  assert.equal(streamCancelled,true);
});

test('writes keep caller-owned operation keys, quoted versions, binary encoding, and 204 acknowledgements',async()=>{
  const calls=[],queue=['create-directory','create-file','save','move','delete'];
  await mocked(async()=>{
    await api.createProjectFile(pack,{kind:'directory',name:'config'},{idempotencyKey:'same-key'});
    const content=Uint8Array.from([0,255,128,65]);
    await api.createProjectFile(pack,{kind:'file',name:'a.bin',content},{idempotencyKey:'file-key'});
    await api.saveProjectFile(pack,entry,revision,content,{idempotencyKey:'save-key'});
    await api.moveProjectFile(pack,entry,revision,{name:'b.bin',parentDirectoryId:'dir /'},{idempotencyKey:'move-key'});
    await api.deleteProjectFile(pack,entry,revision,{idempotencyKey:'delete-key'});
    assert.deepEqual(calls.map(c=>c.options.method),['POST','POST','PUT','POST','DELETE']);
    assert.equal(JSON.parse(calls[1].options.body).contentBase64,Buffer.from(content).toString('base64'));
    for(const i of [2,3,4])assert.equal(calls[i].options.headers['If-Match'],`"${revision}"`);
    assert.equal(calls[0].options.headers['Idempotency-Key'],'same-key');
    assert.equal(calls[4].options.body,undefined);assert.ok(calls[3].url.endsWith('/move'));
    assert.deepEqual(JSON.parse(calls[3].options.body),{name:'b.bin',parentDirectoryId:'dir /'});
    await assert.rejects(api.saveProjectFile(pack,entry,'12',content,{idempotencyKey:'bad'}));
    assert.throws(()=>api.createProjectFile(pack,{kind:'file',name:'huge',content:new Uint8Array(6*1024*1024)},{idempotencyKey:'huge'}),/大小限制/);
    assert.equal(calls.length,5);
  },async(url,options)=>{calls.push({url,options});return respond(fixture(queue.shift()));});
  await mocked(async()=>assert.rejects(api.deleteProjectFile(pack,entry,revision,{idempotencyKey:'delete'}),/有效确认/),async()=>new Response('{}',{status:200}));
});

test('real error envelopes preserve status/code; uncertain writes never auto-retry',async()=>{
  for(const [name,code,status] of [['missing-expectation','invalid_argument',400],['gone','project_file_gone',410]]) {
    let calls=0;
    await mocked(async()=>assert.rejects(api.getProjectFile(pack,entry),e=>e.status===status&&e.code===code),async()=>{calls++;return respond(fixture(name));});
    assert.equal(calls,1);
  }
  let calls=0;
  await mocked(async()=>assert.rejects(api.saveProjectFile(pack,entry,revision,new Uint8Array(),{idempotencyKey:'retain-me'}),/network/),async()=>{calls++;throw new Error('network');});
  assert.equal(calls,1);
});

test('change cursors follow increasing durable sequence while total retains pending-count semantics',async()=>{
  const wire=fixture('changes');assert.equal(wire.body.items.length,1);
  await mocked(async()=>assert.deepEqual(await api.listProjectFileChanges(pack,{limit:1}),wire.body),async()=>respond(wire));
  await mocked(async()=>assert.rejects(api.listProjectFileChanges(pack,{cursor:String(wire.body.items[0].sequence),limit:1}),/序列无效/),async()=>respond(wire));
  // No pending entries is compatible with historical indexed/superseded rows.
  const historical={...wire.body,total:0,items:wire.body.items.map(r=>({...r,status:'indexed'}))};
  await mocked(async()=>assert.equal((await api.listProjectFileChanges(pack,{limit:1})).total,0),async()=>new Response(JSON.stringify(historical)));
});

test('an already cancelled mutation does not submit and deadline aborts the original request only',async()=>{
  const controller=new AbortController();controller.abort(new DOMException('cancelled','AbortError'));let calls=0;
  await mocked(async()=>assert.rejects(api.deleteProjectFile(pack,entry,revision,{idempotencyKey:'cancel',signal:controller.signal}),{name:'AbortError'}),async()=>{calls++;return respond(fixture('delete'));});
  assert.equal(calls,0);
  await mocked(async()=>{
    globalThis.window.setTimeout=callback=>setTimeout(callback,5);
    await assert.rejects(api.deleteProjectFile(pack,entry,revision,{idempotencyKey:'timeout'}),{name:'TimeoutError'});
  },async(_url,options)=>{calls++;return new Promise((_resolve,reject)=>options.signal.addEventListener('abort',()=>reject(options.signal.reason),{once:true}));});
  assert.equal(calls,1);
});

test('registration uses real backend observations, keeps stable identities and rejects hidden recursive batches',async()=>{
  const calls=[],queue=['register-existing','register-replay'];
  await mocked(async()=>{
    const result=await api.registerProjectFiles(pack,['existing.txt'],{directoryId:null,idempotencyKey:'register-existing'});
    assert.deepEqual(result,fixture('register-existing').body);assert.ok(result.items[0].entryId);
    const replay=await api.registerProjectFiles(pack,['existing.txt'],{directoryId:null,idempotencyKey:'register-existing'});
    assert.equal(replay.reused,true);assert.equal(replay.items[0].entryId,result.items[0].entryId);
    assert.throws(()=>api.registerProjectFiles(pack,['dir/child'],{idempotencyKey:'bad'}));
    assert.throws(()=>api.registerProjectFiles(pack,['a','A'],{idempotencyKey:'bad'}),/重复/);
    assert.throws(()=>api.registerProjectFiles(pack,Array.from({length:21},(_,i)=>`file${i}`),{idempotencyKey:'bad'}));
    assert.equal(calls.length,2);assert.ok(calls[0].url.endsWith('/project-files/register'));
    assert.deepEqual(JSON.parse(calls[0].options.body),{directoryId:null,names:['existing.txt']});
    assert.equal(calls[0].options.headers['Idempotency-Key'],calls[1].options.headers['Idempotency-Key']);
  },async(url,options)=>{calls.push({url,options});return respond(fixture(queue.shift()));});
});

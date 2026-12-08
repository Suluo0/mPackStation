import test from 'node:test';
import assert from 'node:assert/strict';
import {build} from 'esbuild';
import {readFile} from 'node:fs/promises';
const root=new URL('../',import.meta.url).pathname.replace(/^\/(\w:)/,'$1');
const bundle=await build({stdin:{contents:"export * from './src/app/catalogResourceClient';export * from './src/api/catalogAnnotations';export * from './src/app/catalogNamesRead';",resolveDir:root},bundle:true,write:false,platform:'node',format:'esm'});
const api=await import('data:text/javascript;base64,'+Buffer.from(bundle.outputFiles[0].text).toString('base64'));
const fixture=JSON.parse(await readFile(new URL('../src/api/fixtures/catalog-annotations.json',import.meta.url),'utf8'));
test('recorded real annotation bodies distinguish empty and unrequested views and retain complete totals',()=>{
 const names=api.catalogAnnotationPageSchema.parse(fixture.names),tags=api.catalogAnnotationPageSchema.parse(fixture.tags);
 assert.ok(names.total>=names.names.length);assert.equal(names.tags,null);assert.equal(tags.names,null);assert.ok(tags.tags.length);
 assert.equal(api.catalogAnnotationPageSchema.safeParse({...names,names:null}).success,false);
 assert.equal(api.catalogAnnotationPageSchema.safeParse({...names,tags:[]}).success,false);
 assert.equal(api.catalogAnnotationPageSchema.safeParse({...names,total:-1}).success,false);
});
test('annotation requests pin the key/view/cursor/version and mismatched responses never land',async()=>{
 const oldFetch=globalThis.fetch,oldWindow=globalThis.window;const requests=[];globalThis.window={setTimeout,clearTimeout};let wrong=false;
 globalThis.fetch=async input=>{const url=new URL(input,'http://127.0.0.1');requests.push(url);return Response.json({...fixture.names,generation:'g1',keyId:wrong?'other':'key-one'});};
 const client=new api.CatalogResourceClient('pack','zh_cn');
 try{
  await client.annotations({generation:'g1',keyId:'key-one',view:'names',limit:1,cursor:'next'});
  assert.equal(requests.length,1);assert.equal(requests[0].searchParams.get('generation'),'g1');assert.equal(requests[0].searchParams.get('cursor'),'next');
  wrong=true;await assert.rejects(client.annotations({generation:'g1',keyId:'key-one',view:'names',limit:1,cursor:'other'}),/不一致/);
  wrong=false;await client.annotations({generation:'g1',keyId:'key-one',view:'names',limit:1,cursor:'other'});assert.equal(requests.length,3,'bad annotation identity is not retained as a cached success');
 }finally{client.dispose();globalThis.fetch=oldFetch;globalThis.window=oldWindow;}
});
test('visible name batches stay finite and never enumerate the catalog',async()=>{
 const calls=[];
 const client={names:async(g,ids,kind,signal)=>{calls.push({g,ids,kind,signal});return {resolved:ids.map(id=>({id,displayName:id})),missing:[]};}};
 const ids=Array.from({length:450},(_,i)=>`demo:item_${i}`);
 const result=await api.readVisibleNames(client,'g1',[...ids,ids[0]],new AbortController().signal);
 assert.equal(result.size,450);assert.deepEqual(calls.map(c=>c.ids.length),[200,200,50]);assert.ok(calls.every(c=>c.g==='g1'));
 await assert.rejects(api.readVisibleNames(client,'g1',Array.from({length:801},(_,i)=>`demo:${i}`),new AbortController().signal),/较多/);
 assert.equal(calls.length,3);
 assert.deepEqual(api.visibleReferenceIds(['demo:a'],[{item:'demo:b',text:'not an id',items:['demo:a','demo:c']}]),['demo:a','demo:c','demo:b']);
});

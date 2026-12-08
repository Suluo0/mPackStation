import test from 'node:test';
import assert from 'node:assert/strict';
import {build} from 'esbuild';
const bundle=await build({stdin:{contents:`export * from './src/editor/itemRecipeDraft';export * from './src/api/itemRecipeDraft';`,resolveDir:new URL('../',import.meta.url).pathname.replace(/^\/(\w:)/,'$1'),loader:'ts'},bundle:true,write:false,platform:'node',format:'esm'});
const api=await import('data:text/javascript;base64,'+Buffer.from(bundle.outputFiles[0].text).toString('base64'));
const recipe=(id,payload={type:'minecraft:crafting_shaped'})=>({id,type:payload.type,status:'parsed',payload,diagnostics:[],refs:[]});

test('item editing collects direct, tag, bidirectional and unresolved relations once without dropping evidence',()=>{
  const direct=recipe('demo:direct'),tag=recipe('demo:tag'),blind=recipe('demo:blind');
  const result=api.itemRecipes('demo:iron',['demo:metals'],new Map([['demo:iron',[direct]],['demo:metals',[tag]]]),new Map([['demo:iron',[direct]]]),new Map([['demo:iron',[blind]],['demo:metals',[blind]]]));
  assert.deepEqual(result.map(entry=>entry.recipe.id),['demo:direct','demo:tag','demo:blind']);
  assert.equal(result[0].output,true);assert.equal(result[0].input,true);assert.equal(result[0].recipe,direct);
  assert.equal(result[1].viaTag,'demo:metals');assert.equal(result[2].unresolved,true);
});
test('related selection never reads lazy definitions for the entire collection',()=>{
  let reads=0;const recipes=Array.from({length:2000},(_,i)=>({...recipe(`demo:${i}`),get payload(){reads++;return {type:'custom:machine'};}}));
  assert.equal(api.itemRecipes('demo:iron',[],new Map([['demo:iron',recipes]]),new Map(),new Map()).length,2000);
  assert.equal(reads,0);
});
test('replacement draft retains the native pattern, alternatives, components and custom fields without changing the source',()=>{
  const original={type:'minecraft:crafting_shaped',pattern:['AB',' A'],key:{A:[{item:'demo:a'},{tag:'demo:tag'}],B:{item:'demo:b'}},result:{id:'demo:iron',count:3,components:{'demo:x':17}},'neoforge:conditions':[{type:'neoforge:mod_loaded',modid:'demo'}],custom:{preserve:[1,2]}};
  const source=recipe('demo:original',original),definition=structuredClone(original);definition.result.count=9;
  const payload=api.recipeDraftPayload('demo:iron',definition,source,'demo:original');
  assert.equal(payload.metadata.recipeEdit.definition,definition);assert.equal(payload.metadata.recipeEdit.source.definition,original);
  assert.equal(payload.metadata.recipeEdit.target,'demo:original');assert.equal(payload.metadata.recipeEdit.operation,'replace');
  assert.deepEqual(payload.input.key,original.key);assert.deepEqual(payload.input['neoforge:conditions'],original['neoforge:conditions']);
  assert.equal(payload.output.count,9);assert.equal(original.result.count,3);
  assert.deepEqual(Object.keys(payload).sort(),['input','metadata','output','schema_version','type']);
});
test('new item draft keeps its explicit output and stable target; invalid JSON is never saved as a recipe',()=>{
  const definition=api.newItemRecipe('demo:iron');assert.deepEqual(definition.result,{id:'demo:iron',count:1});
  const payload=api.recipeDraftPayload('demo:iron',definition,null,'mpackstation:custom/fixed');
  assert.equal(payload.metadata.recipeEdit.operation,'create');assert.equal(payload.metadata.recipeEdit.target,'mpackstation:custom/fixed');
  assert.equal('source' in payload.metadata.recipeEdit,false);
  for(const text of ['{','null','[]','{}','{"type":4}','{"type":" "}'])assert.throws(()=>api.readRecipeDefinition(text));
  assert.deepEqual(api.readRecipeDefinition(JSON.stringify(definition)),definition);
});

const timestamp='2026-10-09T00:00:00Z';
const doc={id:'doc-1',packId:'包 A',kind:'recipe',slug:'fixed',title:'魔改铁锭',activeRevisionId:null,createdAt:timestamp,updatedAt:timestamp};
const revision=(n,payload)=>({id:`revision-${n}`,documentId:doc.id,state:'draft',sourceRevisionId:null,revision:n,payload,createdAt:timestamp});
async function fixture(run){
  const nativeFetch=globalThis.fetch,nativeWindow=globalThis.window;let documents=[],current=null,lost=false;const calls=[];
  globalThis.window={setTimeout,clearTimeout};
  globalThis.fetch=async(input,options)=>{
    const url=new URL(String(input),'http://127.0.0.1'),method=options?.method??'GET',body=options?.body?JSON.parse(options.body):null;
    calls.push({path:url.pathname,method,body,ifMatch:options?.headers?.['If-Match']});
    if(method==='GET'&&url.pathname.endsWith('/content'))return Response.json({items:documents,next_cursor:null,total:documents.length});
    if(method==='POST'){
      documents=[doc];current=revision(1,body.payload);
      if(lost){lost=false;throw new Error('lost create response');}
      return Response.json({document:doc,revision:current},{status:201});
    }
    if(method==='GET')return Response.json({document:doc,revision:current});
    if(method==='PUT'){
      assert.equal(options.headers['If-Match'],`"${current.revision}"`);
      current=revision(current.revision+1,body.payload);return Response.json(current);
    }
    throw new Error('Unexpected request');
  };
  try{await run({calls,loseCreate:()=>{lost=true;},existing:(number,payload)=>{documents=[doc];current=revision(number,payload);}});}
  finally{globalThis.fetch=nativeFetch;globalThis.window=nativeWindow;}
}
test('first item save writes once with encoded pack scope and reads the actual saved revision',()=>fixture(async({calls})=>{
  const result=await api.saveItemRecipeDraft('包 A','fixed','魔改铁锭',{schema_version:1});
  assert.equal(result.document.id,'doc-1');assert.equal(result.revision.revision,1);
  assert.equal(calls.filter(call=>call.method==='POST').length,1);
  assert.ok(calls.every(call=>call.path.startsWith('/api/packs/%E5%8C%85%20A/content')));
}));
test('retry after a lost create response reuses the same slug and cannot create a second document',()=>fixture(async({calls,loseCreate})=>{
  loseCreate();await assert.rejects(()=>api.saveItemRecipeDraft('包 A','fixed','魔改铁锭',{schema_version:1}),/lost create/);
  const result=await api.saveItemRecipeDraft('包 A','fixed','魔改铁锭',{schema_version:1,type:'changed'});
  assert.equal(result.revision.revision,2);assert.equal(calls.filter(call=>call.method==='POST').length,1);
  assert.equal(calls.filter(call=>call.method==='PUT').length,1);
}));
test('saved draft edits use If-Match and reject a changed revision without overwriting it',()=>fixture(async({calls,existing})=>{
  existing(2,{schema_version:1,type:'external'});
  await assert.rejects(()=>api.saveItemRecipeDraft('包 A','fixed','魔改铁锭',{schema_version:1},1),/其他操作修改/);
  assert.equal(calls.filter(call=>call.method!=='GET').length,0);
  const result=await api.saveItemRecipeDraft('包 A','fixed','魔改铁锭',{schema_version:1},2);
  assert.equal(result.revision.revision,3);assert.equal(calls.at(-1).ifMatch,'"2"');
}));

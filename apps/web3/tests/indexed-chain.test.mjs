import test from 'node:test';
import assert from 'node:assert/strict';
import {build} from 'esbuild';
const root=new URL('../',import.meta.url).pathname.replace(/^\/(\w:)/,'$1');
const bundled=await build({stdin:{contents:"export * from './src/chain/indexedExpand';export * from './src/chain/catalogChainLookup';",resolveDir:root},bundle:true,write:false,platform:'node',format:'esm'});
const api=await import('data:text/javascript;base64,'+Buffer.from(bundled.outputFiles[0].text).toString('base64'));
const item=(id,qty=1)=>({kind:'item',id,qty,unit:'item'});
const edge=(id,inputs,outputs)=>({id,type:'demo:machine',parsed:true,inputs,outputs,tick:{mode:'unknown',source:'unknown',confidence:'assumed'},energy:0});
const signal=()=>new AbortController().signal;

test('requested output count drives quantities instead of the largest coproduct',async()=>{
 const lookup={choose:async id=>id==='demo:target'?edge('recipe',[item('demo:ore',3)],[item('demo:target',2),item('demo:byproduct',20)]):null,member:async()=>null};
 const chain=await api.expandIndexedChain(lookup,'demo:target',5,signal());
 assert.equal(chain.root.via.cycles,3);assert.equal(chain.root.children[0].need,9);
 assert.equal(chain.root.children[0].leaf,'no-recipe');
});
test('candidate preference uses target yield, then parsed evidence and deterministic identity',()=>{
 const a=edge('a',[],[item('demo:target',1),item('other',99)]),b=edge('b',[],[item('demo:target',3)]);
 assert.equal(api.preferChoice(a,b,'demo:target'),false);
 assert.equal(api.preferChoice({...a,parsed:true},{...b,parsed:false},'demo:target'),true);
 assert.equal(api.preferChoice(edge('a',[],[item('demo:target')]),edge('b',[],[item('demo:target')]),'demo:target'),true);
});
test('path cycles, unresolved tag membership and node budget remain explicit without reading descendants',async()=>{
 let calls=0;
 const lookup={choose:async id=>{calls++;return edge(id,[item(id)],[item(id)]);},member:async()=>null};
 const cycle=await api.expandIndexedChain(lookup,'demo:cycle',1,signal());assert.equal(cycle.root.children[0].leaf,'cycle');assert.equal(calls,1);
 const tag=await api.expandIndexedChain({choose:async()=>edge('tag',[{...item('demo:tag'),kind:'item_tag'}],[item('demo:target')]),member:async()=>null},'demo:target',1,signal());assert.equal(tag.root.children[0].leaf,'tag-unresolvable');
 calls=0;const capped=await api.expandIndexedChain(lookup,'demo:cycle',1,signal(),{maxNodes:1});assert.equal(capped.nodes,1);assert.equal(capped.root.leaf,'cap');assert.equal(calls,1);
});
test('cancellation stops expansion and cannot publish a partly completed chain',async()=>{
 const controller=new AbortController();
 const reading=api.expandIndexedChain({choose:async()=>{controller.abort();return edge('one',[item('demo:b')],[item('demo:a')]);},member:async()=>null},'demo:a',1,controller.signal);
 await assert.rejects(reading,error=>error.name==='AbortError');
});

function readerFixture(total=101){
 const calls=[];
 const row=i=>({keyId:`key-${i}`,id:`demo:r_${i}`,kind:'recipe',registry:'recipe',type:'minecraft:crafting_shapeless',definitionId:''});
 const relations=i=>[{role:'input',kind:'item',id:'demo:ore',slot:0,alternative:0,count:2,certainty:'confirmed'},{role:'input',kind:'item',id:'demo:other',slot:0,alternative:1,count:50,certainty:'confirmed'},{role:'output',kind:'item',id:'demo:target',slot:0,alternative:0,count:i===100?4:1,certainty:'confirmed'}];
 return {calls,client:{
  page:async(q,s)=>{calls.push({view:'page',q,s});const start=q.cursor?100:0,end=Math.min(total,start+100);return {generation:'g1',total,resources:Array.from({length:end-start},(_,i)=>row(start+i)),nextCursor:end<total?'next':'',previousCursor:''};},
  detail:async(g,key,s)=>{calls.push({view:'detail',g,key,s});const i=Number(key.split('-')[1]);return {...row(i),recipe:{parseStatus:'parsed'},relations:relations(i)};},
  definition:async(g,key,s)=>{calls.push({view:'definition',g,key,s});return {...row(Number(key.split('-')[1])),rawText:'{"duration":40,"energy":10}'};},
  names:async()=>({resolved:[],missing:[]}),tagMembers:async()=>{throw new Error('unexpected tag read');},
 }};
}
test('indexed lookup checks every matching page before choosing; no whole catalog or payload collection remains',async()=>{
 const {client,calls}=readerFixture();const lookup=api.catalogChainLookup(client,'g1');const chosen=await lookup.choose('demo:target',signal());
 assert.equal(chosen.id,'demo:r_100');assert.equal(chosen.inputs.length,1,'one alternative per slot');assert.equal(chosen.inputs[0].id,'demo:ore');assert.equal(chosen.tick.ticksPerCycle,40);assert.equal(chosen.energy,10);
 assert.equal(calls.filter(c=>c.view==='page').length,2);assert.ok(calls.filter(c=>c.view==='page').every(c=>c.q.generation==='g1'&&c.q.limit===100&&c.q.relatedTo==='demo:target'));
 const before=calls.length;await lookup.choose('demo:target',signal());assert.equal(calls.length,before,'compact chosen edge reused');assert.equal('payload' in chosen,false);
});
test('candidate budget fails explicitly instead of selecting the best from a truncated first page',async()=>{
 const {client,calls}=readerFixture(3000);await assert.rejects(api.catalogChainLookup(client,'g1').choose('demo:target',signal()),/预算/);
 assert.equal(calls.length,1);
});

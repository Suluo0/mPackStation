import test from 'node:test';
import assert from 'node:assert/strict';
import {build} from 'esbuild';
const compiled=await build({entryPoints:[new URL('../src/app/urlPatchQueue.ts',import.meta.url).pathname.replace(/^\/(\w:)/,'$1')],bundle:true,write:false,platform:'node',format:'esm'});
const {UrlPatchQueue}=await import(`data:text/javascript;base64,${Buffer.from(compiled.outputFiles[0].text).toString('base64')}`);
const position=(key,search,pathname='/workbench',hash='#items')=>({key,search,pathname,hash});
const initial=position('initial','?pack=fixture&q=竹门&view=table&f=tag%3Aminecraft%3Aplanks%3Aon');
const read=search=>Object.fromEntries(new URLSearchParams(search));

test('clear search and select an item before a commit preserve both user actions and filters',()=>{
  const queue=new UrlPatchQueue(initial);
  queue.patch({q:null});
  const final=read(queue.patch({item:'minecraft:iron_ingot',mode:'graph'}));
  assert.deepEqual(final,{pack:'fixture',view:'table',f:'tag:minecraft:planks:on',item:'minecraft:iron_ingot',mode:'graph'});
});
test('an intermediate navigation acknowledgment retains newer typing and dock selection',()=>{
  const queue=new UrlPatchQueue(initial);
  const first=queue.patch({q:'铁'});
  queue.patch({q:'铁锭'});
  queue.observe(position('first',first),'REPLACE');
  assert.equal(read(queue.patch({dock:'1',dtab:'run'})).q,'铁锭');
});
test('latest acknowledgment and repeated identical targets retain subsequent edits',()=>{
  const queue=new UrlPatchQueue(initial);
  queue.patch({q:'铁'});
  const final=queue.patch({q:'铁锭'});
  queue.patch({q:'铁锭'});
  queue.observe(position('final',final),'PUSH');
  queue.observe(position('same',final),'PUSH');
  assert.equal(read(queue.patch({item:'minecraft:iron_ingot'})).q,'铁锭');
});
test('history POP takes precedence even when it matches a pending intermediate search',()=>{
  const queue=new UrlPatchQueue(initial);
  const first=queue.patch({q:'铁'});
  queue.patch({q:'铁锭'});
  queue.observe(position('history',first),'POP');
  assert.equal(read(queue.patch({dock:'1'})).q,'铁');
});
test('external project/path/hash navigation discards pending work from the previous page',()=>{
  for(const destination of [position('external','?pack=other&q=外部'),position('path',initial.search,'/other'),position('hash',initial.search,'/workbench','#other')]){
    const queue=new UrlPatchQueue(initial);
    queue.patch({q:'旧输入',item:'minecraft:iron_ingot'});
    queue.observe(destination,'PUSH');
    const actual=read(queue.patch({dock:'1'}));
    assert.deepEqual(actual,{...read(destination.search),dock:'1'});
  }
});
test('empty and null values remove keys; Unicode and punctuation survive navigation encoding',()=>{
  const queue=new UrlPatchQueue(initial);
  const search=queue.patch({pack:null,q:'',view:'',item:'namespace:带 空格/#?&'});
  assert.deepEqual(read(search),{f:'tag:minecraft:planks:on',item:'namespace:带 空格/#?&'});
  assert.equal(queue.patch({f:null,item:null}),'');
});
test('two router instances cannot carry search or project changes into each other',()=>{
  const first=new UrlPatchQueue(initial),second=new UrlPatchQueue(position('second','?pack=second&q=铜锭'));
  first.patch({q:null});
  assert.equal(read(second.patch({dock:'1'})).q,'铜锭');
  assert.equal(read(first.patch({item:'minecraft:iron_ingot'})).q,undefined);
});

test('readiness waits for the newest patch and clears on history navigation',()=>{
  const queue=new UrlPatchQueue(initial);
  assert.equal(queue.isPending(),false);
  const first=queue.patch({q:null}),last=queue.patch({item:'minecraft:iron_ingot'});
  assert.equal(queue.isPending(),true);
  queue.observe(position('first',first),'REPLACE');
  assert.equal(queue.isPending(),true);
  queue.observe(position('last',last),'REPLACE');
  assert.equal(queue.isPending(),false);
  queue.patch({q:'待提交'});
  queue.observe(position('history',initial.search),'POP');
  assert.equal(queue.isPending(),false);
});

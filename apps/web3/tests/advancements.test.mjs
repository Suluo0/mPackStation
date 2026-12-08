import test from 'node:test';
import assert from 'node:assert/strict';
import {build} from 'esbuild';
const compiled=await build({stdin:{contents:`export * from './src/editor/advancementModel';export * from './src/api/advancements';`,resolveDir:new URL('../',import.meta.url).pathname.replace(/^\/(\w:)/,'$1'),loader:'ts'},bundle:true,write:false,platform:'node',format:'esm'});
const api=await import('data:text/javascript;base64,'+Buffer.from(compiled.outputFiles[0].text).toString('base64'));
const row=(key,payload)=>({id:key,kind:'advancement',path:`data/demo/advancement/${key.split(':')[1]}.json`,key,payload,isDynamic:false});
const language=new Map([['demo.title','来硬的'],['demo.description','获得一块铁锭'],['demo.formatted','%2$s / %s / %%']]);
const definition={parent:'demo:root',display:{title:{translate:'demo.title'},description:{translate:'demo.description'},icon:{id:'minecraft:iron_ingot'},frame:'goal'},criteria:{iron:{trigger:'minecraft:inventory_changed',conditions:{items:[{items:'minecraft:iron_ingot'}]}},other:{trigger:'demo:custom',conditions:{preserve:{x:[1,2]}}}}};
test('advancement names, old/new item icons, hidden flags and unknown conditions retain the actual definition',()=>{
  const item=row('demo:iron',definition),node=api.advancement(item,language);
  assert.equal(node.title,'来硬的');assert.equal(node.description,'获得一块铁锭');assert.equal(node.icon,'minecraft:iron_ingot');assert.equal(node.parent,'demo:root');assert.equal(node.source,item);
  assert.equal(node.category,'game');assert.deepEqual(node.groups,[['iron'],['other']]);
  assert.equal(node.criteria.get('other').conditions,definition.criteria.other.conditions);assert.equal(node.criteria.get('other').label,'模组条件：demo:custom');
  const old=api.advancement(row('demo:old',{...definition,display:{...definition.display,icon:{item:'minecraft:stone'},hidden:true}}),language);
  assert.equal(old.icon,'minecraft:stone');assert.equal(old.hidden,true);
});
test('explicit requirements preserve AND-of-OR groups; malformed and missing references never imply completion',()=>{
  const node=api.advancement(row('demo:iron',{...definition,requirements:[['iron','other']]}),language);
  assert.deepEqual(node.groups,[['iron','other']]);assert.deepEqual(node.issues,[]);
  for(const requirements of [[],[[]],['iron'],[['iron',null]],false]){
    const bad=api.advancement(row('demo:bad',{...definition,requirements}),language);
    assert.deepEqual(bad.groups,[]);assert.ok(bad.issues.length);
  }
  assert.ok(api.advancement(row('demo:bad',{...definition,requirements:[['unknown']]}),language).issues.some(issue=>issue.includes('未定义')));
  assert.ok(api.advancement(row('demo:bad',null),language).issues.length);
});
test('recipe unlocks, invisible advancements and visible game goals stay distinct without discarding entries',()=>{
  assert.equal(api.advancement(row('demo:unlock',{criteria:definition.criteria,rewards:{recipes:['demo:iron']}}),language).category,'recipe');
  assert.equal(api.advancement(row('demo:hidden',{criteria:definition.criteria}),language).category,'hidden');
  assert.equal(api.advancement(row('demo:visible',{...definition,rewards:{recipes:['demo:iron']}}),language).category,'game');
});
test('text components honor translation fallback, arguments, extras and plain text without executing component actions',()=>{
  assert.equal(api.componentText([{text:'前缀 '},{translate:'demo.title',extra:[{text:'！'}]}],language),'前缀 来硬的！');
  assert.equal(api.componentText({translate:'missing',fallback:'备用文字'},language),'备用文字');
  assert.match(api.componentText({translate:'missing'},language),/缺少译文/);
  assert.equal(api.componentText({translate:'demo.formatted',with:[{text:'甲'},'乙']},language),'乙 / 甲 / %');
  assert.equal(api.componentText({text:'<script>',clickEvent:{action:'run_command',value:'/stop'}},language),'<script>');
});
test('parent chains are navigation relationships; cycles and external parents terminate without dropping nodes',()=>{
  const make=(id,parent)=>api.advancement(row(id,{...definition,parent,display:{title:id}}),language);
  const nodes=[make('demo:c','demo:b'),make('demo:b','demo:a'),make('demo:a',''),make('demo:x','outside:root'),make('demo:cycle1','demo:cycle2'),make('demo:cycle2','demo:cycle1')],byId=new Map(nodes.map(n=>[n.id,n]));
  assert.deepEqual(api.ancestry('demo:c',byId).nodes.map(n=>n.id),['demo:a','demo:b','demo:c']);
  assert.equal(api.ancestry('demo:x',byId).missing,'outside:root');assert.equal(api.ancestry('demo:cycle1',byId).cycle,true);
  const rows=api.advancementRows(nodes);assert.equal(rows.length,nodes.length);assert.equal(new Set(rows.map(r=>r.node.id)).size,nodes.length);
  assert.equal(rows.find(r=>r.node.id==='demo:c').depth,2);
  assert.deepEqual(byId.get('demo:c').groups,[['iron'],['other']]);
});
test('condition resource names use catalog/real language text and leave unknown identifiers intact',()=>{
  const names=new Map([['entity.minecraft.pig','猪'],['biome.minecraft.badlands','恶地']]);
  assert.equal(api.resourceName('minecraft:iron_ingot',names,new Map([['minecraft:iron_ingot',{displayName:'铁锭'}]])),'铁锭');
  assert.equal(api.resourceName('minecraft:pig',names,new Map()),'猪');assert.equal(api.resourceName('minecraft:badlands',names,new Map()),'恶地');
  assert.equal(api.resourceName('custom:missing',names,new Map()),'custom:missing');
});
const transport=async(run)=>{const fetch=globalThis.fetch,window=globalThis.window;globalThis.window={setTimeout,clearTimeout};try{await run();}finally{globalThis.fetch=fetch;globalThis.window=window;}};
const page=(items,next_cursor=null,total=items.length)=>new Response(JSON.stringify({items,next_cursor,total,run:null}));
test('selected source pagination reads beyond 1000 entries with encoded scope and rejects a stalled cursor',async()=>transport(async()=>{
  const urls=[];globalThis.fetch=async url=>{urls.push(url);const start=Number(new URL(url,'http://test').searchParams.get('cursor')??0),end=Math.min(start+200,1399);return page(Array.from({length:end-start},(_,i)=>row(`demo:${start+i}`,definition)),end<1399?String(end):null,1399);};
  const progress=[],items=await api.readSourceContent('包 /','来源 /','advancement',new AbortController().signal,(...counts)=>progress.push(counts));
  assert.equal(items.length,1399);assert.equal(items.at(-1).key,'demo:1398');assert.match(urls[0],/%E5%8C%85%20%2F\/mods\/%E6%9D%A5%E6%BA%90%20%2F\/content/);assert.equal(urls.length,7);assert.ok(urls.every(url=>url.includes('limit=200')));assert.deepEqual(progress[0],[200,1399]);assert.deepEqual(progress.at(-1),[1399,1399]);
  globalThis.fetch=async()=>page([row('demo:1',definition)],'same',2);
  await assert.rejects(api.readSourceContent('p','m','advancement',new AbortController().signal),/分页没有继续前进/);
}));
test('source cancellation prevents a second page and propagates the request signal',async()=>transport(async()=>{
  const scope=new AbortController();let calls=0;
  globalThis.fetch=async(_url,options)=>{calls++;assert.ok(options.signal);scope.abort(new DOMException('scope changed','AbortError'));return page([row('demo:1',definition)],'next',2);};
  await assert.rejects(api.readSourceContent('p','m','advancement',scope.signal),error=>error.name==='AbortError');assert.equal(calls,1);
}));
const mod=(id,origin)=>({id,canonicalModId:id,selectionId:id,packId:'p',source:'builtin',projectId:null,versionId:null,displayName:id,fileName:'',sha1:null,status:'installed',required:true,mirrorSource:null,mirrorProjectId:null,origin,addedAt:'2026-10-09T00:00:00Z',updatedAt:'2026-10-09T00:00:00Z',nameZh:null,description:null,contentKinds:{}});
const lang=(name,payload)=>({id:name,kind:'lang',path:`assets/demo/lang/${name}.json`,key:`demo:${name}`,payload,isDynamic:false});
test('language resources use English fallback, selected locale and source overrides; failure remains explicit',async()=>transport(async()=>{
  globalThis.fetch=async url=>url.includes('includeBuiltin')?new Response(JSON.stringify({items:[mod('vanilla','builtin'),mod('mod','manual')],next_cursor:null,total:2})):page(url.includes('/vanilla/')?[lang('en_us',{title:'English',onlyEnglish:'fallback'}),lang('zh_cn',{title:'原版中文',localeWins:'保留中文'}),lang('fr_fr',{title:'ignored'})]:[lang('zh_cn',{title:'模组中文'}),lang('en_us',{localeWins:'do not overwrite Chinese'})]);
  const result=await api.readAdvancementLanguages('p','mod','zh_cn',new AbortController().signal);
  assert.equal(result.language.get('title'),'模组中文');assert.equal(result.language.get('onlyEnglish'),'fallback');assert.deepEqual(result.warnings,[]);
  assert.equal(result.language.get('localeWins'),'保留中文');
  globalThis.fetch=async url=>url.includes('includeBuiltin')?new Response(JSON.stringify({items:[mod('vanilla','builtin')],next_cursor:null,total:1})):new Response(JSON.stringify({error:{code:'unavailable',message:'offline'}}),{status:503});
  const failed=await api.readAdvancementLanguages('p','mod','zh_cn',new AbortController().signal);assert.equal(failed.language.size,0);assert.ok(failed.warnings.length);
}));

test('cross-source parents use an exact scoped fetch and reject unrelated rows',async()=>transport(async()=>{
  const signal=new AbortController().signal;
  globalThis.fetch=async(url,options)=>{
    const params=new URL(url,'http://fixture').searchParams;
    assert.equal(params.get('key'),'outside:root');
    assert.equal(params.get('from'),'current source');
    assert.match(url,/包|%E5%8C%85/);
    assert.ok(options.signal);
    return new Response(JSON.stringify({sources:[{sourceId:'other',sourceName:'External source',item:row('outside:root',definition)}],hasMore:false}));
  };
  const external=await api.locateAdvancementSources('包','outside:root','current source',signal);
  assert.equal(external.sources[0].sourceId,'other');
  assert.equal(api.advancement(external.sources[0].item,language).criteria.get('other').custom,true);
  assert.equal(api.CONDITION_FIELDS.target_entity,'目标生物');
  globalThis.fetch=async()=>new Response(JSON.stringify({sources:[{sourceId:'other',sourceName:'External source',item:row('outside:unrelated',definition)}],hasMore:false}));
  await assert.rejects(api.locateAdvancementSources('包','outside:root','current source',signal),/查询条件不一致/);
}));

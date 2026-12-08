import {StrictMode,useState} from 'react';
import {createRoot} from 'react-dom/client';
import {MemoryRouter} from './fixtureRouter';
import {ModeIndex} from '../editor/ModeIndex';
import {Ctx,type CatalogState} from '../app/CatalogState';
import {useUrlPatch} from '../app/url';
import type {ModContentItem} from '../api/modContent';
import '../styles/tokens.css';import '../styles/themes.css';import '../styles/base.css';import '../editor/editor.css';

const nativeFetch=window.fetch;
let fail=false,hold=false;const reads:{method:string;path:string;aborted:boolean}[]=[];
const row=(key:string,payload:unknown):ModContentItem=>({id:key,kind:'advancement',path:`data/demo/advancement/${key.split(':')[1]}.json`,key,payload,isDynamic:false});
const criteria={iron:{trigger:'minecraft:inventory_changed',conditions:{items:[{items:'minecraft:iron_ingot'}]}},stone:{trigger:'demo:custom',conditions:{custom_value:17}}};
const nodes=[row('demo:root',{display:{title:'原料入门',description:'从收集材料开始',icon:{id:'minecraft:stone'}},criteria:{...criteria}}),
  row('demo:iron',{parent:'demo:root',display:{title:{translate:'adv.iron'},description:{translate:'adv.iron.desc'},icon:{item:'minecraft:iron_ingot'},frame:'goal'},criteria,requirements:[['iron','stone']],rewards:{experience:10}}),
  ...Array.from({length:130},(_,i)=>row(`demo:step${i}`,{parent:'demo:root',display:{title:`测试进度 ${i}`,description:'达成条件保留',icon:{id:'minecraft:stone'}},criteria:{iron:criteria.iron}})),
  row('demo:recipes/tool',{criteria:{iron:criteria.iron},rewards:{recipes:['demo:tool']}}),row('demo:hidden',{parent:'outside:root',criteria:{iron:criteria.iron}}),
  row('demo:loop1',{parent:'demo:loop2',display:{title:'循环进度甲'},criteria}),row('demo:loop2',{parent:'demo:loop1',display:{title:'循环进度乙'},criteria}),
  row('demo:bad',{display:{title:'定义有误'},criteria,requirements:[['missing']]})];
const source={id:'source',canonicalModId:'demo',selectionId:'source',packId:'fixture',source:'builtin',projectId:null,versionId:null,displayName:'来源',fileName:'',sha1:null,status:'installed',required:true,mirrorSource:null,mirrorProjectId:null,origin:'builtin',addedAt:'2026-10-09T00:00:00Z',updatedAt:'2026-10-09T00:00:00Z',nameZh:null,description:null,contentKinds:{advancement:nodes.length}};
window.fetch=async(input,options)=>{
  if(options?.signal?.aborted)throw options.signal.reason;
  const url=new URL(String(input),location.origin),record={method:options?.method??'GET',path:url.pathname+url.search,aborted:false};reads.push(record);
  if(hold&&url.pathname.includes('/content')&&url.searchParams.get('kind')==='advancement') {
    await new Promise<void>((resolve,reject)=>{const timer=window.setTimeout(resolve,60000);options?.signal?.addEventListener('abort',()=>{record.aborted=true;clearTimeout(timer);reject(options.signal?.reason);},{once:true});});
  }
  if(url.pathname.endsWith('/mods'))return new Response(JSON.stringify({items:[source],next_cursor:null,total:1}));
  if(url.pathname.endsWith('/content')) {
    if(fail&&url.searchParams.get('kind')==='advancement')return new Response(JSON.stringify({error:{code:'unavailable',message:'测试读取失败'}}),{status:503});
    const all=url.searchParams.get('kind')==='lang'?[{id:'lang',kind:'lang',path:'assets/demo/lang/zh_cn.json',key:'demo:zh_cn',payload:{'adv.iron':'来硬的','adv.iron.desc':'获得铁锭或满足模组条件'},isDynamic:false}]:url.pathname.includes('/other/')?[row('other:root',{display:{title:'另一个项目'},criteria})]:nodes;
    const start=Number(url.searchParams.get('cursor')??0),end=Math.min(start+70,all.length);
    return new Response(JSON.stringify({items:all.slice(start,end),next_cursor:end<all.length?String(end):null,total:all.length,run:null}));
  }
  throw new Error(`Unexpected fixture request: ${url.pathname}`);
};
const base:CatalogState={packId:'fixture',resourceClient:null,catalog:null,status:null,locale:'zh_cn',setLocale:()=>{},itemById:new Map([['minecraft:iron_ingot',{id:'minecraft:iron_ingot',displayName:'铁锭',resolvedLocale:'zh_cn',evidence:'model',modelPath:'',iconStatus:'missing',iconReason:'fixture',names:[],tags:[]}]]),tagById:new Map(),recipesByInput:new Map(),recipesByOutput:new Map(),unstructuredByMention:new Map(),namespaces:[],reload:async()=>{},rebuild:async()=>{},refreshing:false,error:null};
function Fixture(){const patch=useUrlPatch(),[version,setVersion]=useState(0);return <div style={{height:'100vh',display:'flex',flexDirection:'column'}}>
  <div style={{padding:10,display:'flex',flexWrap:'wrap',gap:8,flex:'none',maxHeight:160,overflow:'auto'}}><button onClick={()=>{fail=true;setVersion(v=>v+1);}}>启用读取失败</button><button onClick={()=>{fail=false;hold=false;setVersion(v=>v+1);}}>恢复读取</button><button onClick={()=>{hold=true;setVersion(v=>v+1);}}>挂起读取</button><button onClick={()=>{hold=false;fail=false;patch({pack:'other',src:'other',ns:'other'});setVersion(v=>v+1);}}>切换项目</button><button onClick={()=>setVersion(v=>v+1)}>记录读取</button><output style={{fontSize:10,maxHeight:38,overflow:'auto',flexBasis:'100%',minWidth:0}} aria-label="读取验证">{JSON.stringify({version,reads})}</output></div>
  <Ctx.Provider value={base}><main className="editor"><ModeIndex/></main></Ctx.Provider>
  </div>;}
const root=createRoot(document.getElementById('root')!);root.render(<StrictMode><MemoryRouter initialEntries={['/?pack=fixture&src=source&ns=demo&type=advancement']}><Fixture/></MemoryRouter></StrictMode>);
if(import.meta.hot)import.meta.hot.dispose(()=>{root.unmount();window.fetch=nativeFetch;});

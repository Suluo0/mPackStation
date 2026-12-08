import {StrictMode,useState} from 'react';
import {createRoot} from 'react-dom/client';
import {MemoryRouter} from './fixtureRouter';
import {ModeEdit} from '../editor/ModeEdit';
import {EditorHeader} from '../editor/EditorHeader';
import {useHotkeys} from '../app/useHotkeys';
import {useItemContextMenu} from '../app/itemContextMenu';
import {useUrlPatch,useUrlState} from '../app/url';
import {Ctx,type CatalogState} from '../app/CatalogState';
import type {CatalogRecipe} from '../api/catalog';
import '../styles/tokens.css';import '../styles/themes.css';import '../styles/base.css';import '../editor/editor.css';

const nativeFetch=window.fetch,stamp='2026-10-09T00:00:00Z';
let fail=false,hold=false,resolveHold:(()=>void)|null=null;
const calls:{method:string;path:string;body:unknown}[]=[];
const documents:Record<string,unknown>[]=[];const revisions=new Map<string,Record<string,unknown>>();
window.fetch=async(input,options)=>{
  const path=new URL(String(input),location.origin).pathname,method=options?.method??'GET',body=options?.body?JSON.parse(String(options.body)):null;calls.push({method,path,body});
  if(hold&&method!=='GET')await new Promise<void>(resolve=>{resolveHold=resolve;});
  if(fail&&method!=='GET'){fail=false;return Response.json({error:{code:'unavailable',message:'测试保存失败'}},{status:503});}
  if(method==='GET'&&path.endsWith('/catalog/recipe-override')) {
    return Response.json({path:'kubejs/server_scripts/fixture.js',canSave:false,entry:null,definition:''});
  }
  if(path.endsWith('/content')) {
    if(method==='GET')return Response.json({items:documents,next_cursor:null,total:documents.length});
    const id=`doc-${documents.length+1}`,doc={id,packId:'fixture',kind:body.kind,slug:body.slug,title:body.title,activeRevisionId:null,createdAt:stamp,updatedAt:stamp};
    const rev={id:`revision-${id}-1`,documentId:id,state:'draft',sourceRevisionId:null,revision:1,payload:body.payload,createdAt:stamp};documents.push(doc);revisions.set(id,rev);return Response.json({document:doc,revision:rev},{status:201});
  }
  if(path.endsWith('/draft')){
    const id=path.split('/').at(-2)!,old=revisions.get(id)!;
    const rev={...old,id:`revision-${id}-${Number(old.revision)+1}`,revision:Number(old.revision)+1,payload:body.payload};revisions.set(id,rev);return Response.json(rev);
  }
  const id=path.split('/').at(-1)!;return Response.json({document:documents.find(d=>d.id===id),revision:revisions.get(id)??null});
};
const item=(id:string,displayName:string)=>({id,displayName,resolvedLocale:'zh_cn',evidence:'model',modelPath:'',iconStatus:'missing',iconReason:'fixture',names:[],tags:[]});
const iron=item('demo:iron','铁锭'),wood=item('demo:wood','木板');
const recipes:CatalogRecipe[]=Array.from({length:65},(_,i)=>({id:`demo:recipe_${i}`,type:'minecraft:crafting_shaped',status:'parsed',diagnostics:[],payload:{type:'minecraft:crafting_shaped',pattern:['WW','WW'],key:{W:{item:'demo:wood'}},result:{id:'demo:iron',count:i+1},custom:{retain:true}},refs:[...[0,1,3,4].map(slot=>({role:'input' as const,kind:'item' as const,id:'demo:wood',slot,alternative:0,count:1})),{role:'output',kind:'item',id:'demo:iron',slot:0,alternative:0,count:i+1}]}));
const blind:CatalogRecipe={id:'demo:custom',type:'demo:machine',status:'unsupported',diagnostics:[],refs:[],payload:{type:'demo:machine',custom:{input:'demo:iron',retain:17}}};
const base:CatalogState={packId:'fixture',resourceClient:null,catalog:{revision:1,builtAt:1,locale:'zh_cn',availableLocales:['zh_cn'],warnings:[],items:[iron,wood],blocks:[],tags:[],recipes:[...recipes,blind]},status:null,locale:'zh_cn',setLocale:()=>{},itemById:new Map([[iron.id,iron],[wood.id,wood]]),tagById:new Map(),recipesByOutput:new Map([[iron.id,recipes]]),recipesByInput:new Map([[wood.id,recipes]]),unstructuredByMention:new Map([[iron.id,[blind]]]),namespaces:[],reload:async()=>{},rebuild:async()=>{},refreshing:false,error:null};
function Fixture(){const patch=useUrlPatch(),state=useUrlState(),menu=useItemContextMenu();useHotkeys();const [record,setRecord]=useState(0);return <div style={{height:'100vh',display:'flex',flexDirection:'column'}}>
  <div style={{padding:8,display:'flex',flexWrap:'wrap',gap:8,maxHeight:130,overflow:'auto',flex:'none'}}><button onClick={()=>{fail=true;}}>下一次保存失败</button><button onClick={()=>{hold=true;}}>挂起保存</button><button onClick={()=>{hold=false;resolveHold?.();resolveHold=null;}}>完成保存</button><button onClick={()=>patch({pack:'other',item:wood.id,doc:null})}>切换项目</button><button onClick={()=>setRecord(n=>n+1)}>记录请求</button><button onContextMenu={e=>menu.open(e,iron.id)}>铁锭右键</button><output style={{fontSize:10,maxHeight:30,overflow:'auto',flexBasis:'100%',minWidth:0}} aria-label="编辑验证">{JSON.stringify({record,mode:state.mode,item:state.item,doc:state.doc,pack:state.packId,documents,calls})}</output></div>
  <main className="editor"><EditorHeader/>{state.mode==='edit'?<ModeEdit/>:<p>物品已选中，点击魔改或按E。</p>}</main>{menu.menu}
  </div>;}
const root=createRoot(document.getElementById('root')!);root.render(<StrictMode><MemoryRouter initialEntries={['/?pack=fixture&item=demo:iron&doc=old&mode=index']}><Ctx.Provider value={base}><Fixture/></Ctx.Provider></MemoryRouter></StrictMode>);
if(import.meta.hot)import.meta.hot.dispose(()=>{root.unmount();window.fetch=nativeFetch;});

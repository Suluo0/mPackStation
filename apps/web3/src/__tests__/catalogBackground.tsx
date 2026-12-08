import {StrictMode,useSyncExternalStore} from 'react';
import {createRoot} from 'react-dom/client';
import {MemoryRouter} from './fixtureRouter';
import {CatalogProvider} from '../app/CatalogContext';
import {useCatalog} from '../app/CatalogState';
import {Ctx as PackCtx,type PackSummary} from '../app/PackSummaryState';
import {useUrlPatch} from '../app/url';
import {ModeIndex} from '../editor/ModeIndex';
import {ModeGraph} from '../editor/ModeGraph';
import {useUrlState} from '../app/url';
import {compactFixture} from './compactCatalogFixture';
import type {ItemCatalog} from '../api/catalog';
import '../styles/tokens.css';import '../styles/themes.css';import '../styles/base.css';import '../editor/editor.css';

const nativeWorker=window.Worker,nativeFetch=window.fetch;
let hold=false,invalid=false,held:Worker|null=null;
let stats={created:0,terminated:0,active:0,transfers:[] as {before:number;after:number}[]};
const listeners=new Set<()=>void>();
const emit=()=>listeners.forEach(listener=>listener());
class ObservedWorker extends nativeWorker {
  private closed=false;
  constructor(url:string|URL,options?:WorkerOptions) {
    super(hold?new URL('./catalogHeld.worker.ts',import.meta.url):url,options);
    if(hold)held=this;
    stats={...stats,created:stats.created+1,active:stats.active+1};emit();
  }
  postMessage(message:unknown,transfer:Transferable[]):void;
  postMessage(message:unknown,options?:StructuredSerializeOptions):void;
  postMessage(message:unknown,transfer:Transferable[]|StructuredSerializeOptions=[]) {
    const buffer=(message as {buffer?:ArrayBuffer})?.buffer;
    const before=buffer?.byteLength;
    if(Array.isArray(transfer))super.postMessage(message,transfer);
    else super.postMessage(message,transfer);
    if(before!==undefined){stats={...stats,transfers:[...stats.transfers.slice(-9),{before,after:buffer!.byteLength}]};emit();}
  }
  terminate() {
    if(!this.closed){this.closed=true;stats={...stats,terminated:stats.terminated+1,active:stats.active-1};emit();}
    if(held===this)held=null;
    super.terminate();
  }
}
window.Worker=ObservedWorker;
const catalog=(other:boolean):ItemCatalog=>({revision:1,builtAt:1,locale:'zh_cn',availableLocales:['zh_cn'],warnings:[],blocks:[],tags:[],
  items:Array.from({length:other?1:100},(_,i)=>({id:other?'other:copper':i===0?'demo:metal':`demo:item_${i}`,displayName:other?'铜锭':i===0?'金属':`物品 ${i}`,resolvedLocale:'zh_cn',evidence:'model',modelPath:'',iconStatus:'missing',iconReason:'fixture',names:[],tags:[]})),
  recipes:other?[]:[{id:'demo:recipe',type:'minecraft:crafting_shaped',status:'parsed',payload:{pattern:['##'],custom:{preserved:true}},diagnostics:[],refs:[{role:'input',kind:'item',id:'demo:metal',slot:0,alternative:0,count:1},{role:'input',kind:'item',id:'demo:metal',slot:1,alternative:0,count:1},{role:'output',kind:'item',id:'demo:metal',slot:0,alternative:0,count:2}]}]});
window.fetch=async(input,options)=>{
  if(options?.signal?.aborted)throw options.signal.reason;
  const url=new URL(String(input),location.origin);
  if(url.pathname.endsWith('/catalog/status'))return new Response(JSON.stringify({sourceRevision:1,builtRevision:1,status:'succeeded',builtAt:1,lastError:'',warnings:[],stale:false}));
  if(url.pathname.endsWith('/catalog')){
    const wire=compactFixture(catalog(url.pathname.includes('fixture-b')));
    return new Response(JSON.stringify(invalid?{...wire,version:2}:wire));
  }
  throw new Error(`Unexpected fixture request: ${url.pathname}`);
};
const summary:PackSummary={packId:'fixture-a',anchorPackId:'fixture-a',pack:null,health:null,locks:[],pendingConflicts:[],tasks:[],score:100,alertCount:0,loading:false,error:null,refresh:()=>{}};
function Fixture() {
  const state=useCatalog(),patch=useUrlPatch(),{mode}=useUrlState();
  const observed=useSyncExternalStore(listener=>{listeners.add(listener);return()=>{listeners.delete(listener);};},()=>stats);
  const first=state.catalog?.items[0],recipe=state.catalog?.recipes[0];
  return <main style={{padding:20}}><h1>目录后台读取回归</h1><p>100个占位物品；所有读取由夹具提供。</p>
    <button onClick={()=>{hold=false;invalid=false;void state.reload();}}>后台重读</button>
    <button onClick={()=>{hold=false;invalid=true;void state.reload();}}>验证无效目录</button>
    <button onClick={()=>{hold=true;invalid=false;void state.reload();}}>挂起后台读取</button>
    <button onClick={()=>held?.postMessage({type:'release'})}>释放后台读取</button>
    <button onClick={()=>{hold=false;invalid=false;patch({pack:'fixture-b',item:null,mode:null});}}>切换另一项目</button>
    <button onClick={()=>patch({mode:'graph',item:'demo:metal'})}>查看配方</button>
    <output aria-label="后台读取验证">{JSON.stringify(observed)}</output>
    <output aria-label="目录索引验证">{JSON.stringify({pack:state.packId,items:state.catalog?.items.length??0,refreshing:state.refreshing,error:state.error,canonicalItem:!!first&&state.itemById.get(first.id)===first,canonicalRecipe:!!recipe&&state.recipesByInput.get('demo:metal')?.[0]===recipe,inputCopies:state.recipesByInput.get('demo:metal')?.length??0,rawRefs:recipe?.refs.length??0,payload:recipe?.payload})}</output>
    <div className="editor" style={{height:350,marginTop:16}}>{mode==='graph'?<ModeGraph/>:<ModeIndex/>}</div>
  </main>;
}
const root=createRoot(document.getElementById('root')!);
root.render(<StrictMode><MemoryRouter initialEntries={['/?pack=fixture-a']}><PackCtx.Provider value={summary}><CatalogProvider><Fixture/></CatalogProvider></PackCtx.Provider></MemoryRouter></StrictMode>);
if(import.meta.hot)import.meta.hot.dispose(()=>{root.unmount();window.Worker=nativeWorker;window.fetch=nativeFetch;});

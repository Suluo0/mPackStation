import {useState} from 'react';
import {createRoot} from 'react-dom/client';
import {MemoryRouter} from './fixtureRouter';
import {CatalogProvider} from '../app/CatalogContext';
import {Ctx as PackCtx,type PackSummary} from '../app/PackSummaryState';
import {useCatalog} from '../app/CatalogState';
import {useUrlPatch,useUrlState} from '../app/url';
import {ModeIndex} from '../editor/ModeIndex';
import {ModeGraph} from '../editor/ModeGraph';
import {compactFixture} from './compactCatalogFixture';
import type {ItemCatalog} from '../api/catalog';
import '../styles/tokens.css';
import '../styles/themes.css';
import '../styles/base.css';
import '../ui/ui.css';
import '../editor/editor.css';

const catalog:ItemCatalog={revision:1,builtAt:1,locale:'zh_cn',availableLocales:['zh_cn'],warnings:[],blocks:[],tags:[],items:[
  {id:'minecraft:bamboo_door',displayName:'竹门',resolvedLocale:'zh_cn',evidence:'fixture',modelPath:'',iconStatus:'missing',iconReason:'fixture',names:[],tags:[]}
],recipes:[{id:'minecraft:bamboo_door',type:'minecraft:crafting_shapeless',status:'parsed',payload:{},diagnostics:[],refs:[{role:'output',kind:'item',id:'minecraft:bamboo_door',slot:0,alternative:0,count:3}]}]};
let fail=true,stale=false;
const calls:string[]=[];
// Closed fixture: every call is handled here, never forwarded to shared data.
window.fetch=async(input,options)=>{
  const path=new URL(String(input),window.location.href).pathname;
  const method=options?.method??'GET';calls.push(`${method} ${path}`);
  if(options?.signal?.aborted)throw new DOMException('Aborted','AbortError');
  if(method!=='GET')throw new Error('夹具拒绝重建及其它写请求');
  if(path.endsWith('/catalog/status'))return new Response(JSON.stringify({sourceRevision:stale?2:1,builtRevision:1,status:'succeeded',builtAt:1,lastError:'',warnings:[],stale}));
  if(path.endsWith('/catalog')){
    if(fail)throw new DOMException('读取超时，请重试。','TimeoutError');
    return new Response(JSON.stringify(compactFixture(catalog)));
  }
  throw new Error(`Unexpected fixture request: ${method} ${path}`);
};
const summary:PackSummary={packId:'fixture-recovery',anchorPackId:'fixture-recovery',pack:null,health:null,locks:[],pendingConflicts:[],tasks:[],score:0,alertCount:0,loading:false,error:null,refresh:()=>{}};
function Fixture(){
  const {mode}=useUrlState();const patch=useUrlPatch();const {reload}=useCatalog();
  const [,render]=useState(0);
  const configure=(failed:boolean,outdated:boolean)=>{fail=failed;stale=outdated;render(n=>n+1);};
  return <div style={{height:'100vh',display:'flex',flexDirection:'column'}}>
    <div style={{padding:10}}>
      <span>目录恢复夹具 · 不读取真实项目</span>
      <button onClick={()=>configure(false,false)}>允许读取</button>
      <button onClick={()=>{configure(true,false);void reload();}}>刷新失败</button>
      <button onClick={()=>{configure(true,true);void reload();}}>目录过期</button>
      <button onClick={()=>patch({mode:'graph',item:'minecraft:bamboo_door'})}>关系页</button>
      <button onClick={()=>patch({mode:null})}>索引页</button>
    </div>
    <main className="editor">{mode==='graph'?<ModeGraph/>:<ModeIndex/>}</main>
    <output aria-label="目录请求记录">{JSON.stringify(calls)}</output>
  </div>;
}
const root=createRoot(document.getElementById('root')!);
root.render(<MemoryRouter initialEntries={['/?pack=fixture-recovery']}><PackCtx.Provider value={summary}><CatalogProvider><Fixture/></CatalogProvider></PackCtx.Provider></MemoryRouter>);
if(import.meta.hot)import.meta.hot.dispose(()=>root.unmount());

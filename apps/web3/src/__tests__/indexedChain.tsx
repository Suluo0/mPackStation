import {StrictMode,useState} from 'react';
import {createRoot} from 'react-dom/client';
import {MemoryRouter} from './fixtureRouter';
import {CatalogProvider} from '../app/CatalogContext';
import {Ctx as PackSummaryContext, type PackSummary} from '../app/PackSummaryState';
import {ModeChain} from '../editor/ModeChain';
import {useCatalog} from '../app/CatalogState';
import {useFocus} from '../app/url';
import '../styles/tokens.css';import '../styles/themes.css';import '../styles/base.css';import '../ui/ui.css';import '../editor/editor.css';

const original=window.fetch,requests:string[]=[];
let fail=false;
const envelope={generation:'fixture-chain-1',stale:false,completeness:'complete'};
const icon={status:'none',mime:'',width:0,height:0,rendererVersion:'',inputSha256:'',reason:''};
const row=(i:number)=>({keyId:`recipe-${i}`,id:`demo:recipe_${i}`,kind:'recipe',registry:'recipe',displayName:`demo:recipe_${i}`,resolvedLocale:'',type:'minecraft:crafting_shapeless',availability:'available',sourceId:'',sourceName:'Fixture',definitionId:'',definitionPath:'',relations:[
 {role:'input',kind:'item',id:'demo:ore',slot:0,alternative:0,count:3,certainty:'confirmed'},
 {role:'output',kind:'item',id:'demo:target',slot:0,alternative:0,count:i===100?2:1,certainty:'confirmed'},
 {role:'output',kind:'item',id:'demo:coproduct',slot:1,alternative:0,count:20,certainty:'confirmed'},
]});
window.fetch=async(input,options)=>{
 const url=new URL(String(input),location.origin);requests.push(url.pathname+url.search);if(requests.length>600)requests.shift();
 if(options?.signal?.aborted)throw options.signal.reason;
 if((options?.method??'GET')!=='GET')throw new Error('夹具拒绝写入');
 if(fail)return Response.json({error:{code:'fixture_failure',message:'读取失败夹具'}},{status:503});
 if(url.pathname.endsWith('/stats'))return Response.json({...envelope,items:50000,recipes:101,craftableItems:40000});
 if(url.pathname.endsWith('/status'))return Response.json({sourceRevision:1,builtRevision:1,status:'succeeded',builtAt:1,lastError:'',warnings:[],stale:false});
 if(url.pathname.endsWith('/resources')){
  const total=url.searchParams.get('relatedTo')==='demo:target'?101:0,start=url.searchParams.get('cursor')?100:0;
  const end=Math.min(total,start+100);return Response.json({...envelope,locale:'zh_cn',total,nextCursor:end<total?'next':'',previousCursor:'',resources:Array.from({length:end-start},(_,n)=>row(start+n))});
 }
 if(url.pathname.endsWith('/definition')){const r=row(Number(url.searchParams.get('keyId')!.split('-')[1]));return Response.json({...envelope,...r,definitionId:`body-${r.keyId}`,revision:'a'.repeat(64),origin:'published_recipe',rawText:'{"type":"minecraft:crafting_shapeless","duration":40,"energy":10}'});}
 if(url.pathname.includes('/resources/recipe-')){const r=row(Number(url.pathname.split('recipe-')[1]));return Response.json({...envelope,...r,locale:'zh_cn',recipe:{parseStatus:'parsed',pattern:[],diagnostics:[],cookingTime:null,experience:null},definitionState:null});}
 if(url.pathname.endsWith('/names'))return Response.json({...envelope,locale:'zh_cn',kind:'item_model',registry:'item',missing:[],resolved:(url.searchParams.get('ids')??'').split(',').filter(Boolean).map(id=>({id,keyId:`item-${id}`,displayName:id==='demo:target'?'目标物品':'原料',resolvedLocale:'zh_cn',icon}))});
 throw new Error(`不允许的整包/其它读取：${url.pathname}`);
};
function Fixture(){
 const [,setFocus]=useFocus(),{summary,reload}=useCatalog(),[record,setRecord]=useState('');
 return <main className="editor" style={{height:'100vh'}}><div style={{padding:10}}>
  <button onClick={()=>setFocus({kind:'item',id:'demo:target'})}>查看目标链路</button>
  <button onClick={()=>{fail=true;void reload();}}>读取失败</button>
  <button onClick={()=>{fail=false;void reload();}}>恢复读取</button>
  <button onClick={()=>void reload()}>重读统计</button>
  <button onClick={()=>setRecord(JSON.stringify({requests,summary,wholeReads:requests.filter(path=>/\/catalog\?/.test(path)).length}))}>记录请求</button>
 </div><output style={{maxHeight:150,overflow:'auto'}}>{record}</output><ModeChain/></main>;
}
const root=createRoot(document.getElementById('root')!);
const summary: PackSummary = {
  packId: 'fixture-chain', anchorPackId: 'fixture-chain', pack: null, health: null,
  locks: [], pendingConflicts: [], tasks: [], score: 0, alertCount: 0,
  loading: false, error: null, refresh: () => {},
};
root.render(
  <StrictMode>
    <MemoryRouter initialEntries={['/?pack=fixture-chain&mode=chain&item=demo:target']}>
      <PackSummaryContext.Provider value={summary}>
        <CatalogProvider><Fixture/></CatalogProvider>
      </PackSummaryContext.Provider>
    </MemoryRouter>
  </StrictMode>,
);
if(import.meta.hot)import.meta.hot.dispose(()=>{root.unmount();window.fetch=original;});

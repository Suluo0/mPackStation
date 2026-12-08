import {StrictMode,useEffect,useState,useSyncExternalStore} from 'react';
import {createRoot} from 'react-dom/client';
import {BrowserRouter} from './fixtureRouter';
import {AppFrame} from '../app/AppFrame';
import {ThemeProvider} from '../app/ThemeContext';
import {getHoverTarget} from '../app/hoverTarget';
import {initTheme} from '../app/theme';
import '../styles/tokens.css';
import '../styles/themes.css';
import '../styles/base.css';
import '../app/frame.css';
import '../ui/ui.css';

type Sample = {key:string;itemId:string;direction:'in'|'out';domReadyMs:number|null;nextFrameMs:number|null;result:'updated'|'timeout'|'superseded'};
type ReadSample = {path:string;headersMs:number;status:number|null;error:string|null};
type HeapSample={at:string;usedJSHeapBytes:number|null;totalJSHeapBytes:number|null;heapLimitBytes:number|null;gridTiles:number;mode:string|null;itemId:string|null};
type DecodeSample={id:number;bytes:number;detachedBytes:number;processingMs:number|null;items:number|null;recipes:number|null;tags:number|null;canonicalItem:boolean|null;canonicalRecipe:boolean|null;terminated:boolean;definitionBytes:number|null;definitionCount:number|null;clonedPayloads:number|null};
let decodes:DecodeSample[]=[];
const decodeListeners=new Set<()=>void>();
const nativeWorker=window.Worker;
let nextDecodeId=0;
class ReadWorker extends nativeWorker {
  private readonly decodeId=++nextDecodeId;
  private readonly start=performance.now();
  constructor(url:string|URL,options?:WorkerOptions) {
    super(url,options);
    decodes=[...decodes.slice(-9),{id:this.decodeId,bytes:0,detachedBytes:0,processingMs:null,items:null,recipes:null,tags:null,canonicalItem:null,canonicalRecipe:null,terminated:false,definitionBytes:null,definitionCount:null,clonedPayloads:null}];
    this.addEventListener('message',event=>{
      const snapshot=event.data?.type==='catalog-decoded'&&event.data?.result==='success'?event.data.snapshot:null;
      if(!snapshot)return;
      const item=snapshot.catalog.items[0],recipe=snapshot.catalog.recipes.find((r:{refs:{role:string}[]})=>r.refs.some(ref=>ref.role==='input'));
      const input=recipe?.refs.find((ref:{role:string})=>ref.role==='input');
      const definitions=event.data.definitions;
      this.update({processingMs:performance.now()-this.start,items:snapshot.catalog.items.length,recipes:snapshot.catalog.recipes.length,tags:snapshot.catalog.tags.length,
        definitionBytes:definitions?.bytes?.byteLength??null,definitionCount:definitions?.offsets?definitions.offsets.byteLength/4-1:null,clonedPayloads:snapshot.catalog.recipes.filter((r:{payload:unknown})=>r.payload!==undefined).length,
        canonicalItem:!!item&&snapshot.index.itemById.get(item.id)===item,
        canonicalRecipe:!!input&&snapshot.index.recipesByInput.get(input.id)?.includes(recipe)});
    });
  }
  private update(patch:Partial<DecodeSample>){decodes=decodes.map(sample=>sample.id===this.decodeId?{...sample,...patch}:sample);decodeListeners.forEach(listener=>listener());}
  postMessage(message:unknown,transfer:Transferable[]):void;
  postMessage(message:unknown,options?:StructuredSerializeOptions):void;
  postMessage(message:unknown,transfer:Transferable[]|StructuredSerializeOptions=[]) {
    const buffer=(message as {buffer?:ArrayBuffer})?.buffer,bytes=buffer?.byteLength;
    if(Array.isArray(transfer))super.postMessage(message,transfer);else super.postMessage(message,transfer);
    if(bytes!==undefined)this.update({bytes,detachedBytes:buffer!.byteLength});
  }
  terminate(){this.update({terminated:true});super.terminate();}
}
window.Worker=ReadWorker;
let reads:ReadSample[]=[];
const readListeners=new Set<()=>void>();
const originalFetch=window.fetch;
window.fetch=async(...args:Parameters<typeof fetch>)=>{
  const start=performance.now();
  const path=new URL(typeof args[0]==='string'?args[0]:args[0] instanceof URL?args[0].href:args[0].url,window.location.href).pathname;
  const observe=(status:number|null,error:string|null)=>{
    if(!path.startsWith('/api/'))return;
    reads=[...reads.slice(-39),{path,headersMs:performance.now()-start,status,error}];
    readListeners.forEach(listener=>listener());
  };
  try {const response=await originalFetch(...args);observe(response.status,null);return response;}
  catch(error){observe(null,error instanceof Error?error.name:String(error));throw error;}
};
const subscribeReads=(listener:()=>void)=>{readListeners.add(listener);return()=>{readListeners.delete(listener);};};
const readSnapshot=()=>reads;

// Development-only observation of the actual AppFrame. Reads the existing pack
// through its normal adapters; does not synthesize input, invoke mutations,
// copy the catalog, profile the GPU, or retain an unbounded history.
function KeyTiming() {
  const [samples,setSamples] = useState<Sample[]>([]);
  const [heapSamples,setHeapSamples]=useState<HeapSample[]>([]);
  const observedReads=useSyncExternalStore(subscribeReads,readSnapshot);
  const observedDecodes=useSyncExternalStore(listener=>{decodeListeners.add(listener);return()=>{decodeListeners.delete(listener);};},()=>decodes);
  useEffect(()=>{
    const sample=()=>{
      // This optional Chromium statistic can be coarse and excludes images,
      // GPU allocations and total process memory. Absence is never shown as 0.
      const heap=(performance as Performance&{memory?:{usedJSHeapSize:number;totalJSHeapSize:number;jsHeapSizeLimit:number}}).memory;
      const numberOrNull=(value:unknown)=>typeof value==='number'&&Number.isFinite(value)&&value>=0?value:null;
      const params=new URLSearchParams(window.location.search);
      const entry:HeapSample={at:new Date().toISOString(),usedJSHeapBytes:numberOrNull(heap?.usedJSHeapSize),totalJSHeapBytes:numberOrNull(heap?.totalJSHeapSize),heapLimitBytes:numberOrNull(heap?.jsHeapSizeLimit),gridTiles:document.querySelectorAll('main .ig-tile').length,mode:params.get('mode'),itemId:params.get('item')};
      setHeapSamples(old=>[...old.slice(-39),entry]);
    };
    sample();
    const timer=window.setInterval(sample,5000);
    return()=>window.clearInterval(timer);
  },[]);
  useEffect(()=>{
    let frame=0;
    let pending:(Omit<Sample,'domReadyMs'|'nextFrameMs'|'result'>&{start:number})|null=null;
    const record=(result:Sample['result'],domReadyMs:number|null,nextFrameMs:number|null)=>{
      if (!pending) return;
      const {key,itemId,direction}=pending;
      pending=null;
      setSamples(old=>[...old.slice(-19),{key,itemId,direction,domReadyMs,nextFrameMs,result}]);
    };
    const onKey=(event:KeyboardEvent)=>{
      const key=event.key.toLowerCase();
      const el=event.target as HTMLElement|null;
      if ((key!=='r'&&key!=='u')||event.repeat||event.ctrlKey||event.metaKey||event.altKey) return;
      if(el&&(el.matches('input,textarea,select')||el.isContentEditable))return;
      const params=new URLSearchParams(window.location.search);
      const itemId=getHoverTarget()??params.get('item');
      if(!params.get('pack')||!itemId)return;
      const direction=key==='u'?'in':'out';
      if(params.get('mode')==='graph'&&params.get('item')===itemId&&(params.get('rd')==='in'?'in':'out')===direction)return;
      if(pending)record('superseded',null,null);
      cancelAnimationFrame(frame);
      pending={key,itemId,direction,start:performance.now()};
      const check=()=>{
        if(!pending)return;
        const now=performance.now();
        const focus=document.querySelector('main .rg-focus-id')?.textContent;
        const position=document.querySelector('main .rg-pos')?.textContent?.trim();
        const expected=direction==='in'?'作为原料':'作为产物';
        if(focus===itemId&&position?.startsWith(expected)){
          const domReadyMs=now-pending.start;
          frame=requestAnimationFrame(()=>record('updated',domReadyMs,pending?performance.now()-pending.start:null));
        } else if(now-pending.start>=2000)record('timeout',null,null);
        else frame=requestAnimationFrame(check);
      };
      frame=requestAnimationFrame(check);
    };
    window.addEventListener('keydown',onKey,true);
    return()=>{window.removeEventListener('keydown',onKey,true);cancelAnimationFrame(frame);};
  },[]);
  return <aside style={{position:'fixed',bottom:25,right:10,maxWidth:400,maxHeight:100,overflow:'auto',zIndex:1000,background:'var(--bg)',border:'1px solid var(--border)',padding:8,pointerEvents:'none',fontSize:11}}>
    <div>开发验证：按键到内容更新／下一帧；不代表内存或精确绘制耗时</div>
    <output aria-label="工作台按键响应样本">{JSON.stringify(samples)}</output>
    <output aria-label="读取响应样本" style={{display:'block'}}>{JSON.stringify(observedReads)}</output>
    <div>可选JS堆指标，可能粗化；不含图像、显卡及进程总内存</div>
    <output aria-label="浏览器堆内存样本" style={{display:'block'}}>{JSON.stringify(heapSamples)}</output>
    <div>后台读取：处理包含线程启动与结果交付；不是点击或内存验收</div>
    <output aria-label="后台目录处理样本" style={{display:'block'}}>{JSON.stringify(observedDecodes)}</output>
  </aside>;
}
initTheme();
const root=createRoot(document.getElementById('root')!);
root.render(<StrictMode><ThemeProvider><BrowserRouter><AppFrame/><KeyTiming/></BrowserRouter></ThemeProvider></StrictMode>);
if(import.meta.hot)import.meta.hot.dispose(()=>{root.unmount();window.fetch=originalFetch;window.Worker=nativeWorker;});

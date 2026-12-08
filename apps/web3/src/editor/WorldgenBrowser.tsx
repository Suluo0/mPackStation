import {useEffect,useState} from 'react';
import {listModContent,type ModContentItem} from '../api/modContent';
import {readAdvancementLanguages} from '../api/advancements';
import {useCatalog} from '../app/CatalogState';
import {useUrlPatch,useUrlState} from '../app/url';
import type {Languages} from './advancementModel';
import {describeWorldgen} from './worldgenModel';

export function WorldgenBrowser({modId,ns}:{modId:string;ns:string|null}) {
  const {packId}=useUrlState(),patch=useUrlPatch(),{locale}=useCatalog();
  const scope=JSON.stringify([packId,modId,locale]);
  const [language,setLanguage]=useState<{scope:string;values:Languages;warning:string}>({scope:'',values:new Map(),warning:''});
  const [cursor,setCursor]=useState<{scope:string;index:number;history:string[]}>({scope:'',index:0,history:['']});
  const [retry,setRetry]=useState(0);
  const currentCursor=cursor.scope===scope?cursor:{scope,index:0,history:['']};
  const position=currentCursor.history[currentCursor.index];
  const [result,setResult]=useState<{scope:string;cursor:string;rows:ModContentItem[];next:string|null;total:number;error:string}|null>(null);
  const current=result?.scope===scope&&result.cursor===position?result:null;
  const [selected,setSelected]=useState<{scope:string;cursor:string;id:string}|null>(null);

  useEffect(()=>{
    if(!packId)return;
    const controller=new AbortController(),signal=controller.signal;
    void readAdvancementLanguages(packId,modId,locale,signal).then(data=>{
      if(!signal.aborted)setLanguage({scope,values:data.language,warning:data.warnings.join(' ')});
    }).catch(error=>{
      if(!signal.aborted)setLanguage({scope,values:new Map(),warning:error instanceof Error?error.message:String(error)});
    });
    return()=>controller.abort();
  },[packId,modId,locale,scope,retry]);
  useEffect(()=>{
    if(!packId)return;
    const controller=new AbortController(),signal=controller.signal;
    void listModContent(packId,modId,{kind:'worldgen',limit:60,cursor:position||undefined,signal}).then(data=>{
      if(!signal.aborted)setResult({scope,cursor:position,rows:data.items,next:data.next_cursor,total:data.total,error:''});
    }).catch(error=>{
      if(!signal.aborted)setResult({scope,cursor:position,rows:[],next:null,total:0,error:error instanceof Error?error.message:String(error)});
    });
    return()=>controller.abort();
  },[packId,modId,scope,position,retry]);
  const dictionary=language.scope===scope?language.values:new Map<string,string>();
  const entries=current?.rows.map(row=>({row,detail:describeWorldgen(row,dictionary)}))??[];
  const selectedId=selected?.scope===scope&&selected.cursor===position?selected.id:'';
  const focus=entries.find(entry=>entry.row.id===selectedId)??entries[0];

  return <>
    <div className="ed-toolbar av-toolbar">
      <span className="title">群系与地形</span><span className="sub">{ns??'当前来源'}{current?` · ${current.total} 项`:''}</span><span className="grow"/>
      <button type="button" className="p-btn" onClick={()=>patch({type:null,src:null,ns:null})}>物品目录</button>
    </div>
    {language.scope===scope&&language.warning&&<div className="av-notice" role="status">{language.warning}</div>}
    {!current&&<div className="av-notice" role="status">正在读取群系与地形…</div>}
    {current?.error&&<div className="av-notice" role="alert">{current.error} <button className="p-btn" onClick={()=>{setResult(null);setRetry(value=>value+1);}}>重试</button></div>}
    {current&&!current.error&&!entries.length&&<div className="ed-placeholder">这个来源没有已解析的地形资源。</div>}
    {!!entries.length&&<div className="av-workspace">
      <nav className="av-list" aria-label="群系与地形目录">
        {entries.map(({row,detail})=><button type="button" className={`av-row${row.id===focus?.row.id?' on':''}`} aria-current={row.id===focus?.row.id?'true':undefined}
          key={row.id} onClick={()=>setSelected({scope,cursor:position,id:row.id})}>
          <span><strong>{detail.name}</strong><small>{detail.category} · {row.key}</small></span>
        </button>)}
        <div className="av-pages">
          <button className="p-btn" disabled={currentCursor.index===0} onClick={()=>setCursor({...currentCursor,index:currentCursor.index-1})}>上一页</button>
          <span className="sub">第 {currentCursor.index+1} 页</span>
          <button className="p-btn" disabled={!current?.next} onClick={()=>{
            if(current?.next)setCursor({scope,index:currentCursor.index+1,history:[...currentCursor.history.slice(0,currentCursor.index+1),current.next]});
          }}>下一页</button>
        </div>
      </nav>
      {focus&&<section className="av-detail" aria-label="群系与地形详情" key={focus.row.id}>
        <header className="av-heading"><div><h1>{focus.detail.name}</h1><p>{focus.detail.category} · {focus.row.key}</p></div></header>
        <section className="av-section"><h2>已读取属性</h2>
          {focus.row.parseError?<p role="alert">这份资源的定义未完整解析。</p>:
            focus.detail.facts.length?<dl className="av-values">{focus.detail.facts.map(fact=><div key={fact.label}><dt>{fact.label}</dt><dd>{fact.value}</dd></div>)}</dl>:
            <p>这份资源还没有可显示的属性。</p>}
        </section>
        <details className="av-section"><summary>完整定义与来源</summary><p>{focus.row.path}</p><pre>{JSON.stringify(focus.row.payload,null,2)}</pre></details>
      </section>}
    </div>}
  </>;
}


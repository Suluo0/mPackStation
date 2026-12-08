import {createContext,useContext,useEffect,useMemo,useState,type ReactNode} from 'react';
import {locateAdvancementSources,readAdvancementLanguages,readSourceContent} from '../api/advancements';
import type {ModContentItem} from '../api/modContent';
import {useCatalog} from '../app/CatalogState';
import {useCatalogRead} from '../app/useCatalogRead';
import {readVisibleNames,visibleReferenceIds} from '../app/catalogNamesRead';
import {PublishedItemIcon} from '../app/PublishedItemIcon';
import type {CatalogNameResolution} from '../api/catalogDetail';
import {useUrlPatch,useUrlState} from '../app/url';
import {advancement,advancementRows,ancestry,CONDITION_FIELDS,object,resourceName,type Advancement,type Languages} from './advancementModel';
import './advancements.css';

type Snapshot={scope:string;items:ModContentItem[];language:Languages;warnings:string[]};
const PAGE=60;
const AdvancementNames=createContext<{packId:string|null;generation:string;names:Map<string,CatalogNameResolution>}>({packId:null,generation:'',names:new Map()});

export function AdvancementBrowser({modId,ns}:{modId:string;ns:string|null}) {
  const {packId,advancementKey}=useUrlState(),patch=useUrlPatch(),{locale}=useCatalog();
  const scope=JSON.stringify([packId,modId,locale]);
  const [snapshot,setSnapshot]=useState<Snapshot|null>(null),[request,setRequest]=useState({scope:'',loading:false,loaded:0,total:0,error:''});
  const [revision,reload]=useState(0),[query,setQuery]=useState(''),[category,setCategory]=useState('game'),[page,setPage]=useState(0),[selected,setSelected]=useState('');
  useEffect(()=>{setQuery('');setCategory('game');setPage(0);setSelected('');},[scope]);
  useEffect(()=>{
    if(!packId)return;const controller=new AbortController(),signal=controller.signal;let alive=true;
    setRequest({scope,loading:true,loaded:0,total:0,error:''});
    const progress=(loaded:number,total:number)=>{if(alive&&!signal.aborted)setRequest(old=>({...old,loaded,total}));};
    void Promise.all([readSourceContent(packId,modId,'advancement',signal,progress),readAdvancementLanguages(packId,modId,locale,signal)])
      .then(([items,languages])=>{if(alive&&!signal.aborted){setSnapshot({scope,items,...languages});setRequest({scope,loading:false,loaded:items.length,total:items.length,error:''});}})
      .catch(error=>{if(alive&&!signal.aborted)setRequest(old=>({...old,loading:false,error:error instanceof Error?error.message:String(error)}));});
    return()=>{alive=false;controller.abort();};
  },[scope,packId,modId,locale,revision]);
  const current=snapshot?.scope===scope?snapshot:null;
  const nodes=useMemo(()=>current?.items.map(item=>advancement(item,current.language))??[],[current]);
  const byId=useMemo(()=>new Map(nodes.map(node=>[node.id,node])),[nodes]);
  const rows=useMemo(()=>advancementRows(nodes.filter(node=>(category==='all'||node.category===category)&&(!query.trim()||`${node.title} ${node.description} ${node.id}`.toLowerCase().includes(query.trim().toLowerCase())))),[nodes,category,query]);
  const focus=rows.find(row=>row.node.id===selected)?.node||rows[0]?.node;
  const active=request.scope===scope?request:null;
  const lastPage=Math.max(0,Math.ceil(rows.length/PAGE)-1),visiblePage=Math.min(page,lastPage);
  const version=useCatalogRead(['advancement-name-version',scope],(client,signal)=>client.getTotals(signal),!!packId,0);
  const generation=version.value?.generation??'';
  const references=useMemo(()=>{
    try{return {ids:visibleReferenceIds([...rows.slice(visiblePage*PAGE,(visiblePage+1)*PAGE).map(row=>row.node.icon),...(focus?[focus.icon]:[])],focus?[...focus.criteria.values()].map(criterion=>criterion.conditions).concat([focus.rewards]):[]),error:''};}
    catch(error){return {ids:[],error:error instanceof Error?error.message:String(error)};}
  },[rows,visiblePage,focus]);
  const labels=useCatalogRead(['advancement-visible-names',generation,references.ids],(client,signal)=>readVisibleNames(client,generation,references.ids,signal),!!generation&&!!references.ids.length,0);
  const open=(node:Advancement)=>{
    const targetCategory=category==='all'?category:node.category,retainQuery=rows.some(row=>row.node.id===node.id);
    const targetRows=targetCategory===category&&retainQuery?rows:advancementRows(nodes.filter(n=>targetCategory==='all'||n.category===targetCategory));
    setSelected(node.id);setPage(Math.floor(Math.max(0,targetRows.findIndex(row=>row.node.id===node.id))/PAGE));
    if(!retainQuery)setQuery('');setCategory(targetCategory);
  };
  useEffect(()=>{
    if(!advancementKey)return;
    const exact=nodes.find(node=>node.id===advancementKey);
    if(exact)open(exact);
  },[scope,advancementKey,nodes]);
  const choose=(node:Advancement)=>{open(node);if(advancementKey)patch({aid:null});};
  const linkedNodeMissing=!!(advancementKey&&current&&!byId.has(advancementKey));
  return <AdvancementNames.Provider value={{packId,generation,names:labels.value??new Map()}}>
    <div className="ed-toolbar av-toolbar">
      <span className="title">进度</span><span className="sub">{ns??'当前来源'}</span>
      {(version.error||labels.error||references.error)&&<span role="alert">物品名称暂时无法完整读取：{version.error??labels.error??references.error}</span>}
      <input className="p-input" aria-label="搜索进度" placeholder="搜索名称、说明或进度 ID" value={query} onChange={e=>{setQuery(e.target.value);setPage(0);if(advancementKey)patch({aid:null});}}/>
      <select className="p-input" aria-label="进度种类" value={category} onChange={e=>{setCategory(e.target.value);setPage(0);setSelected('');if(advancementKey)patch({aid:null});}}>
        <option value="game">游戏进度</option><option value="recipe">配方解锁</option><option value="hidden">隐藏条件</option><option value="all">全部进度</option>
      </select>
      <span className="sub">{current?`${rows.length} 条 / 全部 ${nodes.length} 条`:''}</span><span className="grow"/>
      <button className="p-btn" disabled={active?.loading} onClick={()=>reload(v=>v+1)}>重新读取</button>
      <button className="p-btn" onClick={()=>patch({type:null,src:null,ns:null,aid:null})}>物品目录</button>
    </div>
    {linkedNodeMissing&&<div className="av-notice" role="alert">此来源没有链接中的进度 {advancementKey}。</div>}
    {active?.loading&&<div className="av-notice" role="status">正在读取进度…{active.total>0&&` ${active.loaded} / ${active.total}`}</div>}
    {active?.error&&<div className="av-notice" role="alert">{active.error}{current&&' 仍可浏览已载入的进度。'}</div>}
    {current?.warnings.map(warning=><div className="av-notice" role="status" key={warning}>{warning}</div>)}
    <div className="av-workspace">
      <nav className="av-list" aria-label="进度目录">
        {rows.slice(visiblePage*PAGE,(visiblePage+1)*PAGE).map(({node,depth})=><button type="button" className={`av-row${node.id===focus?.id?' on':''}`} key={node.source.id}
          style={{paddingInlineStart:`${12+Math.min(depth,8)*14}px`}} aria-current={node.id===focus?.id?'true':undefined} onClick={()=>choose(node)} title={node.id}>
          <AdvancementIcon node={node}/><span><strong>{node.title}</strong><small>{node.description||node.id}</small></span>
        </button>)}
        {lastPage>0&&<div className="av-pages"><button className="p-btn" disabled={visiblePage===0} aria-label="上一页进度" onClick={()=>setPage(visiblePage-1)}>上一页</button><span className="sub">{visiblePage+1} / {lastPage+1}</span><button className="p-btn" disabled={visiblePage===lastPage} aria-label="下一页进度" onClick={()=>setPage(visiblePage+1)}>下一页</button></div>}
        {current&&!rows.length&&<div className="p-empty">{query?'没有匹配的进度。':'这个来源没有这类进度。'}</div>}
      </nav>
      <section className="av-detail" aria-label="进度详情">
        {focus&&current&&!linkedNodeMissing?<AdvancementDetail key={`${scope}:${focus.id}`} node={focus} nodes={nodes} byId={byId} language={current.language} onOpen={choose} sourceId={modId}/>:<div className="ed-placeholder">{active?.loading?'进度载入后可查看名称、关系和达成条件。':active?.error?'读取失败，请重新读取。':'选择一条进度，查看它的达成条件。'}</div>}
      </section>
    </div>
  </AdvancementNames.Provider>;
}

function AdvancementIcon({node}:{node:Advancement}) {
  const {packId,generation,names}=useContext(AdvancementNames),item=names.get(node.icon);
  return <span className={`av-icon av-${node.frame}`} aria-hidden="true">{item&&packId?<PublishedItemIcon pack={packId} generation={generation} item={item} className=""/>:node.title.slice(0,1)}</span>;
}

function ConditionValue({value,language,depth=0}:{value:unknown;language:Languages;depth?:number}):ReactNode {
  const {names}=useContext(AdvancementNames);
  if(depth>16)return <span>嵌套条件较深，请查看完整定义。</span>;
  if(Array.isArray(value))return <ul className="av-values">{value.map((part,i)=><li key={i}><ConditionValue value={part} language={language} depth={depth+1}/></li>)}</ul>;
  const record=object(value);
  if(record)return <dl className="av-values">{Object.entries(record).map(([key,part])=><div key={key}><dt>{CONDITION_FIELDS[key]??key}</dt><dd><ConditionValue value={part} language={language} depth={depth+1}/></dd></div>)}</dl>;
  if(typeof value==='string')return <span title={value}>{resourceName(value,language,names)}</span>;
  return <span>{value===null?'未指定':typeof value==='boolean'?value?'是':'否':String(value)}</span>;
}

function hasVisibleConditions(value:unknown):boolean {
  if(Array.isArray(value))return value.length>0;
  const fields=object(value);
  return fields?Object.keys(fields).length>0:value!=null;
}

function AdvancementDetail({node,nodes,byId,language,onOpen,sourceId}:{node:Advancement;nodes:Advancement[];byId:Map<string,Advancement>;language:Languages;onOpen:(node:Advancement)=>void;sourceId:string}) {
  const trail=ancestry(node.id,byId),children=nodes.filter(n=>n.parent===node.id),[groupCap,setGroupCap]=useState(12),[childCap,setChildCap]=useState(PAGE),[raw,setRaw]=useState(false);
  return <>
    <header className="av-heading"><AdvancementIcon node={node}/><div><h1>{node.title}</h1><p>{node.description||'这条进度没有提供说明。'}</p><span className="sub">{node.category==='recipe'?'配方解锁':node.category==='hidden'?'隐藏条件':({task:'普通进度',goal:'目标',challenge:'挑战'}[node.frame]??node.frame)}{node.hidden?' · 在游戏中隐藏':''}</span></div></header>
    <div className="av-section"><h2>进度关系</h2><p className="sub">连线表示目录关系；达成条件见下方。</p>
      {trail.cycle&&<p role="alert">上级关系存在循环，请检查完整定义。</p>}
      {trail.missing&&<CrossSourceParent key={trail.missing} name={trail.missing} sourceId={sourceId}/>}
      <div className="av-trail" aria-label="上级关系">{trail.nodes.map((ancestor,i)=><span key={ancestor.id}>{i>0&&<span aria-hidden="true"> → </span>}<button className="p-btn" disabled={ancestor.id===node.id} onClick={()=>onOpen(ancestor)}>{ancestor.title}</button></span>)}</div>
      {children.length>0&&<><h3>后续分支（{children.length}）</h3><div className="av-children">{children.slice(0,childCap).map(child=><button className="p-btn" key={child.source.id} onClick={()=>onOpen(child)}>{child.title}</button>)}</div>{children.length>childCap&&<button className="p-btn" onClick={()=>setChildCap(v=>v+PAGE)}>显示更多分支</button>}</>}
    </div>
    <div className="av-section"><h2>达成条件</h2><p>{node.groups.length?`同时满足以下 ${node.groups.length} 组；每组中满足任意一项即可。`:'无法确定完整达成条件。'}</p>
      {node.issues.map(issue=><p role="alert" className="av-warning" key={issue}>{issue}</p>)}
      {node.groups.slice(0,groupCap).map((group,i)=><section className="av-condition" key={i}><h3>第 {i+1} 组{group.length>1?' · 满足任意一项':''}</h3>
        {group.map((id,j)=>{const criterion=node.criteria.get(id);return <div className="av-alternative" key={`${id}:${j}`}><strong>{criterion?.label??`缺少条件：${id}`}</strong>
          {criterion?.custom&&<p className="sub">字段取自模组定义。实际触发规则由该模组决定。</p>}{criterion&&hasVisibleConditions(criterion.conditions)&&<ConditionValue value={criterion.conditions} language={language}/>}</div>;})}
      </section>)}
      {node.groups.length>groupCap&&<button className="p-btn" onClick={()=>setGroupCap(v=>v+12)}>显示更多条件组（还有 {node.groups.length-groupCap} 组）</button>}
    </div>
    {Object.keys(node.rewards).length>0&&<div className="av-section"><h2>完成奖励</h2><dl className="av-values">{Object.entries(node.rewards).map(([key,value])=><div key={key}><dt>{{experience:'经验',recipes:'解锁配方',loot:'战利品',function:'执行游戏函数'}[key]??key}</dt><dd><ConditionValue value={value} language={language}/></dd></div>)}</dl></div>}
    <details className="av-section" onToggle={e=>setRaw(e.currentTarget.open)}><summary>完整定义与来源</summary>{raw&&<><dl className="av-values"><div><dt>进度 ID</dt><dd>{node.id}</dd></div><div><dt>来源文件</dt><dd>{node.source.path}</dd></div></dl><pre>{JSON.stringify(node.source.payload,null,2)}</pre></>}</details>
  </>;
}

function CrossSourceParent({name,sourceId}:{name:string;sourceId:string}) {
  const {packId}=useUrlState(),patch=useUrlPatch();
  const [revision,retry]=useState(0);
  const [result,setResult]=useState<Awaited<ReturnType<typeof locateAdvancementSources>>|null>(null);
  const [error,setError]=useState('');
  useEffect(()=>{
    if(!packId)return;
    const controller=new AbortController(),signal=controller.signal;
    void locateAdvancementSources(packId,name,sourceId,signal)
      .then(found=>{if(!signal.aborted)setResult(found);})
      .catch(error=>{if(!signal.aborted)setError(error instanceof Error?error.message:String(error));});
    return()=>controller.abort();
  },[packId,name,sourceId,revision]);
  if(error)return <p role="alert">读取其它来源失败：{error} <button className="p-btn" onClick={()=>{setError('');retry(value=>value+1);}}>重试</button></p>;
  if(!result)return <p role="status" className="sub">正在查找上级进度 {name}…</p>;
  if(!result.sources.length)return <p className="sub">已解析的其它来源中未找到上级 {name}。</p>;
  return <div className="av-trail">
    <span className="sub">其它来源的上级 {name}</span>
    {result.sources.map(src=><button type="button" className="p-btn" key={src.item.id}
      onClick={()=>patch({mode:'index',type:'advancement',src:src.sourceId,ns:src.item.key.split(':')[0],aid:src.item.key})}>
      {src.sourceName}
    </button>)}
    {result.hasMore&&<span className="sub">还有其它来源提供同一进度。</span>}
  </div>;
}

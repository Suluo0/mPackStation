import {useEffect,useRef,useState} from 'react';
import {useCatalog} from '../app/CatalogState';
import {useCatalogRead} from '../app/useCatalogRead';
import {useCatalogResourceWindow} from '../app/useCatalogWindow';
import {loadRecipeEditSource,type RecipeEditSource} from '../app/catalogRecipeEdit';
import {useUrlPatch} from '../app/url';
import {publishContentRestored} from '../app/contentEvents';
import {saveItemRecipeDraft} from '../api/itemRecipeDraft';
import type {CatalogResourceSummary} from '../api/catalogQuery';
import {newItemRecipe,readRecipeDefinition,recipeDraftPayload} from './itemRecipeDraft';
import {PublishedRecipeCard} from './PublishedRecipeCard';
import './itemRecipeEditor.css';

type Editing={key:string;source:RecipeEditSource|null;slug:string;text:string;initialText:string;savedText:string|null;doc:string|null;revision:number|null};
export function ItemRecipeEditor({packId,itemId}:{packId:string;itemId:string}) {
  const {resourceClient}=useCatalog(),patch=useUrlPatch();
  const version=useCatalogRead(['edit-version',itemId],(client,signal)=>client.getTotals(signal),resourceClient?.pack===packId,0);
  const generation=version.value?.generation??'';
  const names=useCatalogRead(['edit-name',generation,itemId],(client,signal)=>client.names(generation,[itemId],'item_model',signal),!!generation,0);
  const name=names.value?.resolved[0]?.displayName??itemId;
  const [query,setQuery]=useState(''),[direction,setDirection]=useState<'input'|'output'|'mention'|'all'>('output');
  const value=useCatalogResourceWindow({generation,kind:'recipe',registry:'recipe',relatedTo:itemId,relatedRegistry:'item',role:direction,q:query.trim(),sort:'def'},!!generation);
  const state=value.state;
  const rows=state?.items.slice(state.visibleStart-state.start,state.visibleStart-state.start+20)??[];
  const [editing,setEditing]=useState<Editing|null>(null),[pending,setPending]=useState<CatalogResourceSummary|'new'|null>(null);
  const [busy,setBusy]=useState(false),[opening,setOpening]=useState(false),[error,setError]=useState(''),[notice,setNotice]=useState(''),[inspected,setInspected]=useState<string|null>(null);
  const alive=useRef(true),saving=useRef(false),load=useRef<AbortController|null>(null);
  useEffect(()=>{alive.current=true;return()=>{alive.current=false;load.current?.abort();};},[]);
  const dirty=!!editing&&editing.text!==editing.savedText;
  const modified=!!editing&&editing.text!==(editing.savedText??editing.initialText);
  const begin=async(entry:CatalogResourceSummary|'new')=>{
    load.current?.abort();const controller=new AbortController();load.current=controller;
    setOpening(true);setError('');setNotice('');
    try {
      if(entry!=='new'&&(!resourceClient||!generation))throw new Error('配方尚未准备，请稍后重试。');
      const source=entry==='new'?null:await loadRecipeEditSource(resourceClient!,generation,entry,controller.signal);
      controller.signal.throwIfAborted();if(!alive.current)return;
      const definition=source?.recipe.payload??newItemRecipe(itemId),slug=`recipe-${crypto.randomUUID()}`,text=JSON.stringify(definition,null,2);
      setEditing({key:source?.row.keyId??slug,source,slug,text,initialText:text,savedText:null,doc:null,revision:null});setPending(null);setInspected(null);
    } catch(e){if(!controller.signal.aborted&&alive.current)setError(e instanceof Error?e.message:String(e));}
    finally{if(load.current===controller&&alive.current)setOpening(false);}
  };
  const choose=(entry:CatalogResourceSummary|'new')=>{
    if(saving.current||entry!=='new'&&editing?.key===entry.keyId&&editing.source?.identity.generation===generation)return;
    load.current?.abort();setOpening(false);
    if(modified)setPending(entry);else void begin(entry);
  };
  const save=async()=>{
    if(!editing||saving.current)return;
    saving.current=true;setBusy(true);setError('');setNotice('');const captured=editing;
    try {
      const definition=readRecipeDefinition(captured.text);
      const payload=recipeDraftPayload(itemId,definition,captured.source?.recipe??null,captured.source?.row.id??`mpackstation:custom/${captured.slug}`,captured.source?.identity);
      const result=await saveItemRecipeDraft(packId,captured.slug,`魔改 ${name}`,payload,captured.revision);
      publishContentRestored(packId,[`content/${result.document.id}.json`]);
      if(alive.current){setEditing(old=>old?.key===captured.key?{...old,savedText:captured.text,doc:result.document.id,revision:result.revision.revision}:old);setNotice('草稿已保存。');}
    } catch(e){if(alive.current)setError(e instanceof Error?e.message:String(e));}
    finally{saving.current=false;if(alive.current)setBusy(false);}
  };
  return <div className="ire">
    <div className="ed-toolbar ire-toolbar"><span className="title">魔改 · {name}</span><span className="grow"/><button className="p-btn" onClick={()=>patch({mode:'graph',doc:null})}>查看物品关系</button></div>
    {(version.error||names.error)&&<div className="p-empty" role="alert">{version.error??names.error}</div>}
    <div className="ire-workspace"><nav className="ire-list" aria-label="相关配方"><div className="ire-controls">
      <label className="q-field">选择要修改的配方<input className="p-input" aria-label="搜索相关配方" placeholder="搜索配方 ID" value={query} onChange={e=>setQuery(e.target.value)}/></label>
      <select className="p-input" aria-label="配方与物品关系" value={direction} onChange={e=>setDirection(e.target.value as typeof direction)}><option value="output">合成它</option><option value="input">用它合成</option><option value="mention">相关配方 · 暂无预览</option><option value="all">全部相关配方</option></select>
      <button className="p-btn" disabled={busy} onClick={()=>choose('new')}>为这个物品新增配方</button>
    </div>
    {state?.loading&&<div className="p-empty" role="status">正在查询相关配方…</div>}
    {state?.error&&<div className="p-empty" role="alert">{state.error}<button className="p-btn" onClick={()=>void value.window?.retry().catch(()=>{})}>重试</button></div>}
    {rows.map(row=><button className={`ire-row${editing?.key===row.keyId?' on':''}`} aria-current={editing?.key===row.keyId?'true':undefined} disabled={busy} key={row.keyId} onClick={()=>choose(row)}><strong>{row.id}</strong><small>{direction==='output'?'合成它':direction==='input'?'用它合成':direction==='mention'?'暂无法确认关系':'相关配方'}</small></button>)}
    {state?.generation&&state.total===0&&<p className="p-empty">没有找到这类配方，可为这个物品新增配方。</p>}
    {state?.generation&&<div className="ire-controls ire-pages"><button className="p-btn" aria-label="上一页相关配方" disabled={!!state.loading||state.visibleStart===0} onClick={()=>void value.window?.showPreviousPage().catch(()=>{})}>上一页</button><span>{state.total?`${state.visibleStart+1}—${state.visibleStart+rows.length} / ${state.total}`:'0'}</span><button className="p-btn" aria-label="下一页相关配方" disabled={!!state.loading||state.visibleStart+rows.length>=state.total} onClick={()=>void value.window?.showNextPage().catch(()=>{})}>下一页</button></div>}
    </nav><section className="ire-detail" aria-label="物品配方编辑">
      {pending&&<div className="ire-confirm" role="alert"><p>当前配方有未保存的编辑，切换会丢弃这些编辑。</p><button className="p-btn" onClick={()=>setPending(null)}>继续编辑</button><button className="p-btn" onClick={()=>void begin(pending)}>丢弃并切换</button></div>}
      {error&&<p className="ire-error" role="alert">{error}</p>}{notice&&<p role="status">{notice}</p>}{opening&&<p role="status">正在读取完整配方定义…</p>}
      {!editing?<div className="ed-placeholder">已选中 {name}。选择一条相关配方，或为它新增配方。</div>:<>
        <header className="ire-heading"><h2>{editing.source?'修改相关配方':'新增配方'}</h2><p>{editing.source?.row.id??`产物：${name}`}</p></header>
        {editing.source&&<div className="ire-source"><h3>原配方</h3><PublishedRecipeCard key={`${editing.source.identity.generation}:${editing.source.row.keyId}`} packId={packId} generation={editing.source.identity.generation} row={editing.source.row} onDrill={setInspected}/>{inspected&&<p>{inspected}</p>}</div>}
        <label className="q-field ire-definition">配方定义<textarea className="p-input" aria-label="配方定义" spellCheck={false} disabled={busy||opening} value={editing.text} onChange={e=>{setEditing({...editing,text:e.target.value});setNotice('');}}/></label>
        <div className="ire-actions"><button className="p-btn primary" disabled={busy||opening||!dirty} onClick={()=>void save()}>{busy?'保存中…':dirty?'保存草稿':'已保存'}</button>{editing.doc&&<button className="p-btn" disabled={busy||dirty} onClick={()=>patch({doc:editing.doc})}>打开已保存文档</button>}</div>
        <p className="ire-hint">草稿保留完整配方定义。应用到游戏的能力尚未接通，保存后不会改变游戏中的配方。</p>
      </>}
    </section></div>
  </div>;
}

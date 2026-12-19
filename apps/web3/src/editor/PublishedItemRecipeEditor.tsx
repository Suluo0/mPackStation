import {useEffect,useRef,useState} from 'react';
import {noteIndexSearchActivity} from '../api/indexActivity';
import {useCatalog} from '../app/CatalogState';
import {useCatalogRead} from '../app/useCatalogRead';
import {useCatalogResourceWindow} from '../app/useCatalogWindow';
import {loadRecipeEditSource,type RecipeEditSource} from '../app/catalogRecipeEdit';
import {useUrlPatch} from '../app/url';
import {publishContentRestored} from '../app/contentEvents';
import {saveItemRecipeDraft} from '../api/itemRecipeDraft';
import {getRecipeOverride,putRecipeOverride,type RecipeOverride} from '../api/recipeOverride';
import {deleteProjectFile} from '../api/projectFiles';
import type {CatalogResourceSummary} from '../api/catalogQuery';
import {newItemRecipe,readRecipeDefinition,recipeDraftPayload} from './itemRecipeDraft';
import {PublishedRecipeCard} from './PublishedRecipeCard';
import './itemRecipeEditor.css';

type Editing={key:string;source:RecipeEditSource|null;slug:string;text:string;initialText:string;savedText:string|null;doc:string|null;revision:number|null;override:RecipeOverride;target:string};
export function ItemRecipeEditor({packId,itemId}:{packId:string;itemId:string}) {
  const {resourceClient,rebuild,refreshing,followPublication}=useCatalog(),patch=useUrlPatch();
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
  const [removeConfirm,setRemoveConfirm]=useState(false);
  const mutation=useRef<{action:string;key:string}|null>(null);
  const mutationKey=(action:string)=>{
    if(mutation.current?.action!==action)mutation.current={action,key:crypto.randomUUID()};
    return mutation.current.key;
  };
  const dirty=!!editing&&editing.text!==editing.savedText;
  const modified=!!editing&&editing.text!==(editing.savedText??editing.initialText);
  const begin=async(entry:CatalogResourceSummary|'new')=>{
    load.current?.abort();const controller=new AbortController();load.current=controller;
    setOpening(true);setError('');setNotice('');
    try {
      if(entry!=='new'&&(!resourceClient||!generation))throw new Error('配方尚未准备，请稍后重试。');
      const source=entry==='new'?null:await loadRecipeEditSource(resourceClient!,generation,entry,controller.signal);
      const slug='recipe-'+crypto.randomUUID();
      const target=source?.row.id??('mpackstation:custom/'+slug);
      const override=await getRecipeOverride(packId,target,controller.signal);
      controller.signal.throwIfAborted();if(!alive.current)return;
      const definition=source?.recipe.payload??newItemRecipe(itemId);
      const text=override.entry?override.definition:JSON.stringify(definition,null,2);
      setEditing({key:source?.row.keyId??slug,source,slug,target,override,text,initialText:text,savedText:override.entry?text:null,doc:null,revision:null});
      mutation.current=null;setPending(null);setInspected(null);setRemoveConfirm(false);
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
      if(captured.override.canSave){
        const identity=captured.source?.identity;
        const override=await putRecipeOverride(packId,captured.target,mutationKey(JSON.stringify(['save',captured.target,captured.override.entry?.revision,captured.text])),{
          generation:identity?.generation,keyId:identity?.keyId,definitionId:identity?.definitionId,
          revision:captured.override.entry?.revision??undefined,definition:captured.text,
        });
        mutation.current=null;
        if(alive.current){
          setEditing(old=>old?.key===captured.key?{...old,override,savedText:captured.text}:old);
          followPublication?.(generation);
          setNotice('项目配方已保存，目录将自动更新。');
        }
        return;
      }
      const payload=recipeDraftPayload(itemId,definition,captured.source?.recipe??null,captured.target,captured.source?.identity);
      const result=await saveItemRecipeDraft(packId,captured.slug,`魔改 ${name}`,payload,captured.revision);
      publishContentRestored(packId,[`content/${result.document.id}.json`]);
      if(alive.current){setEditing(old=>old?.key===captured.key?{...old,savedText:captured.text,doc:result.document.id,revision:result.revision.revision}:old);setNotice('草稿已保存。');}
    } catch(e){if(alive.current)setError(e instanceof Error?e.message:String(e));}
    finally{saving.current=false;if(alive.current)setBusy(false);}
  };
  const remove=async()=>{
    const entry=editing?.override.entry;
    if(!entry?.entryId||!entry.revision||saving.current)return;
    saving.current=true;setBusy(true);setError('');setNotice('');
    try{
      await deleteProjectFile(packId,entry.entryId,entry.revision,{idempotencyKey:mutationKey(JSON.stringify(['remove',entry.entryId,entry.revision]))});
      mutation.current=null;
      if(alive.current){followPublication?.(generation);setEditing(null);setRemoveConfirm(false);setNotice('项目配方覆盖已移除，目录将自动更新。');}
    }catch(e){if(alive.current)setError(e instanceof Error?e.message:String(e));}
    finally{saving.current=false;if(alive.current)setBusy(false);}
  };
  const refreshCatalog=async()=>{
    setError('');
    try{
      if(editing?.override.entry){
        const state=await getRecipeOverride(packId,editing.target);
        if(state.entry&&!state.entry.indexed){
          if(alive.current)setNotice('配方正在解析，稍后再刷新目录。');
          return;
        }
      }
      await rebuild();
    }
    catch(e){if(alive.current)setError(e instanceof Error?e.message:String(e));}
  };
  // The draft pins its save identity. Its preview follows the newly
  // published row, including after an overlay is added or removed.
  const preview = generation && editing?.source && (generation===editing.source.identity.generation
    ? editing.source.row
    : state?.generation===generation && rows.find(r=>r.keyId===editing.key));
  return <div className="ire">
    <div className="ed-toolbar ire-toolbar"><span className="title">魔改 · {name}</span><span className="grow"/><button className="p-btn" onClick={()=>patch({mode:'graph',doc:null})}>查看物品关系</button></div>
    {(version.error||names.error)&&<div className="p-empty" role="alert">{version.error??names.error}</div>}
    <div className="ire-workspace"><nav className="ire-list" aria-label="相关配方"><div className="ire-controls">
      <label className="q-field">选择要修改的配方<input className="p-input" aria-label="搜索相关配方" placeholder="搜索配方 ID" value={query} onChange={e=>{if(e.target.value.trim())noteIndexSearchActivity();setQuery(e.target.value);}}/></label>
      <select className="p-input" aria-label="配方与物品关系" value={direction} onChange={e=>setDirection(e.target.value as typeof direction)}><option value="output">合成它</option><option value="input">用它合成</option><option value="mention">相关配方 · 暂无预览</option><option value="all">全部相关配方</option></select>
      <button className="p-btn" disabled={busy} onClick={()=>choose('new')}>为这个物品新增配方</button>
    </div>
    {state?.loading&&<div className="p-empty" role="status">正在查询相关配方…</div>}
    {state?.error&&<div className="p-empty" role="alert">{state.error}<button className="p-btn" onClick={()=>void value.window?.retry().catch(()=>{})}>重试</button></div>}
    {rows.map(row=><button className={`ire-row${editing?.key===row.keyId?' on':''}`} aria-current={editing?.key===row.keyId?'true':undefined} disabled={busy} key={row.keyId} onClick={()=>choose(row)}><strong>{row.id}</strong><small>{direction==='output'?'合成它':direction==='input'?'用它合成':direction==='mention'?'暂无法确认关系':'相关配方'}</small></button>)}
    {state?.generation&&state.total===0&&<p className="p-empty">没有找到这类配方，可为这个物品新增配方。</p>}
    {state?.generation&&<div className="ire-controls ire-pages"><button className="p-btn" aria-label="上一页相关配方" disabled={!!state.loading||state.visibleStart===0} onClick={()=>void value.window?.showPreviousPage().catch(()=>{})}>上一页</button><span>{state.total?`${state.visibleStart+1}—${state.visibleStart+rows.length} / ${state.total}`:'0'}</span><button className="p-btn" aria-label="下一页相关配方" disabled={!!state.loading||state.visibleStart+rows.length>=state.total} onClick={()=>void value.window?.showNextPage().catch(()=>{})}>下一页</button></div>}
    </nav><section className="ire-detail" aria-label="物品配方编辑">
      <button className="p-btn" disabled={busy||refreshing} onClick={()=>void refreshCatalog()}>{refreshing?'正在刷新目录…':'刷新配方目录'}</button>
      {pending&&<div className="ire-confirm" role="alert"><p>当前配方有未保存的编辑，切换会丢弃这些编辑。</p><button className="p-btn" onClick={()=>setPending(null)}>继续编辑</button><button className="p-btn" onClick={()=>void begin(pending)}>丢弃并切换</button></div>}
      {error&&<p className="ire-error" role="alert">{error}</p>}{notice&&<p role="status">{notice}</p>}{opening&&<p role="status">正在读取完整配方定义…</p>}
      {!editing?<div className="ed-placeholder">已选中 {name}。选择一条相关配方，或为它新增配方。</div>:<>
        <header className="ire-heading"><h2>{editing.source?'修改相关配方':'新增配方'}</h2><p>{editing.source?.row.id??`产物：${name}`}</p></header>
        {preview&&<div className="ire-source"><h3>目录中的配方</h3><PublishedRecipeCard key={`${generation}:${preview.keyId}`} packId={packId} generation={generation} row={preview} onDrill={setInspected}/>{inspected&&<p>{inspected}</p>}</div>}
        <label className="q-field ire-definition">配方定义<textarea className="p-input" aria-label="配方定义" spellCheck={false} disabled={busy||opening} value={editing.text} onChange={e=>{setEditing({...editing,text:e.target.value});setNotice('');}}/></label>
        <div className="ire-actions"><button className="p-btn primary" disabled={busy||opening||!dirty} onClick={()=>void save()}>{busy?'保存中…':dirty?(editing.override.canSave?'保存项目配方':'保存草稿'):'已保存'}</button>{editing.doc&&<button className="p-btn" disabled={busy||dirty} onClick={()=>patch({doc:editing.doc})}>打开已保存文档</button>}{editing.override.entry&&<button className="p-btn" disabled={busy||opening} onClick={()=>setRemoveConfirm(true)}>移除项目覆盖</button>}</div>
        {!editing.override.canSave&&<p className="ire-hint">保存项目配方需要 Minecraft 1.21.1、NeoForge 21.1 和已启用的 KubeJS 2101。</p>}
        {removeConfirm&&<div className="ire-confirm"><p>移除这条配方的项目覆盖文件？</p><button className="p-btn" disabled={busy} onClick={()=>setRemoveConfirm(false)}>保留</button><button className="p-btn" disabled={busy} onClick={()=>void remove()}>移除</button></div>}
      </>}
    </section></div>
  </div>;
}

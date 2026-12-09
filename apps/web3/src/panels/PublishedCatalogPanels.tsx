import {useState} from 'react';
import type {CatalogResourceSummary} from '../api/catalogQuery';
import {useCatalogResourceWindow} from '../app/useCatalogWindow';
import {useCatalogRead} from '../app/useCatalogRead';
import {useCatalog} from '../app/CatalogState';
import {useItemContextMenu} from '../app/itemContextMenu';
import {useFocus, useUrlState} from '../app/url';
import {PublishedItemIcon} from '../app/PublishedItemIcon';
import {ItemQuickView} from '../editor/ItemGrid';
import {PublishedRecipeCard} from '../editor/PublishedRecipeCard';
import {machineOf} from '../editor/recipeView';
import {noteIndexSearchActivity} from '../api/indexActivity';
import {catalogNeedsSearchPreparation} from '../api/catalog';
import {SearchInput} from '../ui/SearchInput';
import {useContextMenu} from '../ui/useContextMenu';
import {useCopyText} from '../ui/useCopyText';
import {ModRecipeSearch} from './ModRecipeSearch';

type Window = ReturnType<typeof useCatalogResourceWindow>;
function activeRows(value: Window) {
  const state = value.state;
  return state ? state.items.slice(state.visibleStart-state.start,state.visibleStart-state.start+20) : [];
}
function WindowControls({value}: {value: Window}) {
  const {state,window} = value;
  return <>
    {state?.loading && <div className="p-empty" role="status">正在查询…</div>}
    {state?.error && <div className="p-empty" role="alert">{state.error} <button className="p-btn" onClick={() => void window?.retry().catch(() => {})}>重试</button></div>}
    {state?.generation && state.completeness!=='complete' && <div className="p-empty">部分内容尚未解析，以下结果可能不完整。</div>}
    {state?.generation && <div className="p-empty">
      {state.total ? `第 ${state.visibleStart+1}—${state.visibleStart+activeRows(value).length} 条 / 共 ${state.total} 条 ` : '没有匹配的内容。'}
      <button className="p-btn" disabled={!!state.loading || state.visibleStart===0} onClick={() => void window?.showPreviousPage().catch(() => {})}>上一页</button>
      <button className="p-btn" disabled={!!state.loading || state.visibleStart+activeRows(value).length>=state.total} onClick={() => void window?.showNextPage().catch(() => {})}>下一页</button>
    </div>}
  </>;
}

export function ItemsPanel() {
  const {packId} = useUrlState();
  const menu = useItemContextMenu();
  const [q,setQ] = useState('');
  const value = useCatalogResourceWindow({q:q.trim(),kind:'item_model',registry:'item',sort:'def'});
  const state = value.state, rows = activeRows(value);
  const icons = useCatalogRead(['sidebar-icons',state?.generation,rows.map(row => row.id)],
    (client,signal) => client.names(state!.generation,rows.map(row => row.id),'item_model',signal),!!state?.generation && !!rows.length,0);
  const names = new Map(icons.value?.resolved.map(name => [name.keyId,name]) ?? []);
  const {reload} = useCatalog();
  if (!packId) return null;
  return <div className="tp-body"><div className="p-section">
    <div className="p-title">物品 <span className="count">{state?.generation ? state.total : '…'}</span></div>
    <SearchInput value={q} onChange={next => {if(next.trim())noteIndexSearchActivity();setQ(next);}} onSubmit={() => undefined} placeholder="物品 ID / 名称…" busy={!!state?.loading}/>
    {(menu.error || icons.error) && <div className="p-empty" role="alert">{menu.error ?? icons.error}</div>}
    {state?.stale && <div className="p-empty">内容已更新。<button className="p-btn" onClick={() => void reload()}>刷新</button></div>}
    {rows.map(row => <div key={row.keyId} className="p-row click" onContextMenu={e => menu.open(e,row.id,row.displayName)}
      onClick={() => menu.setFocus({kind:'item',id:row.id},{mode:'index',patch:{ns:row.id.split(':')[0],src:null,type:null,q:null}})} title={row.id}>
      {names.has(row.keyId) && <PublishedItemIcon pack={packId} generation={state!.generation} item={names.get(row.keyId)!}/>}
      <span className="grow">{row.displayName}</span><span className="sub">{row.id.split(':')[0]}</span>
    </div>)}<WindowControls value={value}/>
  </div>{menu.menu}
    {menu.quick && <ItemQuickView packId={packId} itemId={menu.quick.id} anchor={menu.quick} onClose={() => menu.setQuick(null)} onOpenGraph={(id,rd,recipeKey) => menu.gotoLens(id,{mode:'graph',rd:rd==='in'?'in':null,recipeKey})}/>}
  </div>;
}

function output(row: CatalogResourceSummary) {return row.relations.find(ref => ref.role==='output' && ref.certainty!=='mentioned');}
export function RecipesPanel() {
  const {packId} = useUrlState();
  const [q,setQ] = useState('');
  const [selected,setSelected] = useState<{scope:string; row:CatalogResourceSummary} | null>(null);
  const value = useCatalogResourceWindow({kind:'recipe',registry:'recipe',outputText:q.trim(),sort:'def'});
  const state = value.state, rows = activeRows(value);
  const ids = [...new Set(rows.flatMap(row => {const ref=output(row);return ref?.kind==='item'?[ref.id]:[];}))];
  const names = useCatalogRead(['recipe-sidebar-names',state?.generation,ids],(client,signal) => client.names(state!.generation,ids,'item_model',signal),!!state?.generation && !!ids.length,0);
  const resolved = new Map(names.value?.resolved.map(name => [name.id,name]) ?? []);
  const [,setFocus] = useFocus();
  const menu = useContextMenu(), clipboard = useCopyText();
  const {reload} = useCatalog();
  if (!packId) return null;
  const current = selected?.scope===value.scope ? selected.row : null;
  const cold = catalogNeedsSearchPreparation(state?.errorCode, state?.stale);
  return <div className="tp-body"><div className="p-section">
    <div className="p-title">目录配方 <span className="count">{state?.generation ? state.total : '…'}</span></div>
    <SearchInput value={q} onChange={next => {if(next.trim())noteIndexSearchActivity();setQ(next);}} onSubmit={() => undefined} placeholder="模组名或产物 ID / 名称…" busy={!!state?.loading}/>
    <ModRecipeSearch query={q} archiveFallback={cold} semanticSearch={cold || !!state?.generation && !state.error} generation={state?.generation || undefined}/>
    {(clipboard.error || names.error) && <div className="p-empty" role="alert">{clipboard.error ?? names.error}</div>}
    {state?.stale && <div className="p-empty">内容已更新。<button className="p-btn" onClick={() => void reload()}>刷新</button></div>}
    {rows.map(row => {
      const ref=output(row), name=ref?.kind==='item'?resolved.get(ref.id):undefined;
      return <div key={row.keyId} className="p-row click" title={row.id} onClick={() => setSelected({scope:value.scope,row})}
        onContextMenu={e => menu.open(e,[
          {label:'复制配方 ID',icon:'copy',action:() => {void clipboard.copy(row.id);}},
          {label:'复制产物 ID',icon:'copy',disabled:!ref,action:() => {if(ref)void clipboard.copy(ref.id);}},
          {label:'查看产物配方',icon:'search',disabled:ref?.kind!=='item',action:() => {if(ref?.kind==='item')setFocus({kind:'item',id:ref.id},{mode:'graph',patch:{rd:null,r:null,rkey:row.keyId,rpath:null}});}},
        ])}>
        {name && <PublishedItemIcon pack={packId} generation={state!.generation} item={name}/>}
        <span className="grow">{name?.displayName ?? (ref ? `${ref.kind==='item_tag'?'#':''}${ref.id}` : '暂无法预览产物')}{ref?.certainty==='conditional'?'（待确认）':''}</span>
        <span className="sub">{machineOf(row.type)}</span>
      </div>;
    })}<WindowControls value={value}/>
    {current && state?.generation && <div><button className="p-btn" onClick={() => setSelected(null)}>关闭预览</button><PublishedRecipeCard key={`${state.generation}:${current.keyId}`} packId={packId} generation={state.generation} row={current} onDrill={id => setFocus({kind:'item',id},{mode:'graph',patch:{rd:null,r:null,rkey:null,rpath:null}})}/></div>}
  </div>{menu.menu}</div>;
}

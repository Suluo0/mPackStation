import {commandShortcutLabel} from '../app/shortcutLabels';
import {useCallback, useContext, useEffect, useRef, useState} from 'react';
import type {CatalogResourceSummary} from '../api/catalogQuery';
import {catalogNeedsSearchPreparation} from '../api/catalog';
import {isQualifiedRecipeItem} from '../api/archive';
import {getCatalogSearchCoverage} from '../api/catalogMetadata';
import {ArchiveRecipeDisclosure} from '../panels/ArchiveRecipeRelations';
import {useFocus, useUrlPatch, useUrlState} from '../app/url';
import {useCatalog} from '../app/CatalogState';
import {useCatalogRead} from '../app/useCatalogRead';
import {useRecipeWindow} from '../app/useRecipeWindow';
import {PublishedItemIcon} from '../app/PublishedItemIcon';
import {PublishedRecipeCard} from './PublishedRecipeCard';
import {machineOf} from './recipeView';
import {UrlPendingContext} from '../app/urlPatchContext';

type RecipeWindow = ReturnType<typeof useRecipeWindow>;
function pageRows(value: RecipeWindow) {
  const state = value.state;
  return state ? state.items.slice(state.visibleStart - state.start, state.visibleStart - state.start + 20) : [];
}

export function ModeGraph() {
  const {packId, rd, rv, r, rkey, rpath} = useUrlState();
  const [focus, setFocus] = useFocus();
  const patch = useUrlPatch();
  const navigation = useContext(UrlPendingContext);
  const settling = useRef(new Set<() => void>());
  const {reload, status} = useCatalog();
  const id = focus?.kind === 'item' ? focus.id : null;
  const qualified = !!id && isQualifiedRecipeItem(id);
  const version = useCatalogRead(['graph-version', id], (client, signal) => client.getTotals(signal), !!id, 0);
  const generation = version.value?.generation ?? '';
  const [otherOpen, setOtherOpen] = useState(false);
  const outputs = useRecipeWindow(id, 'output', generation);
  const inputs = useRecipeWindow(id, 'input', generation);
  const mentions = useRecipeWindow(id, 'mention', generation);
  const other = useRecipeWindow(id, 'mention', generation, true, otherOpen);
  const active = rd === 'in' ? inputs : outputs;
  const rawNeeded = catalogNeedsSearchPreparation(version.errorCode, version.value?.stale || active.state?.stale || status?.stale);
  const coverage = useCatalogRead(['recipe-source-coverage', status?.sourceRevision, generation],
    (client, signal) => getCatalogSearchCoverage(client.pack, signal), qualified && !!generation && !rawNeeded, 0);
  const showOriginalRecipes = rawNeeded || !!coverage.value && (!coverage.value.current || coverage.value.missingModSources);
  const state = active.state;
  const partialZero = !!state?.generation && !state.loading && !state.error && state.total === 0 &&
    (state.completeness !== 'complete' || (version.value && version.value.completeness !== 'complete'));
  const trail = rpath.split(',').filter(Boolean).slice(-12);
  const ids = [...new Set([...(id ? [id] : []), ...trail])];
  const labels = useCatalogRead(['graph-labels', generation, ids],
    (client, signal) => client.names(generation, ids, 'item_model', signal), !!generation && !!id, 0);
  const names = new Map(labels.value?.resolved.map(name => [name.id, name]) ?? []);
  const scope = active.scope;
  const currentScope = useRef(scope); currentScope.current = scope;
  const byKey = rkey ? state?.items.findIndex(resource => resource.keyId === rkey) ?? -1 : -1;
  const ordinal = state?.total ? Math.min(Math.max(0, Number.isFinite(r) ? Math.floor(r) : 0), state.total - 1) : 0;
  const position = state && byKey >= 0 ? state.start + byKey : ordinal;
  const row = rkey && byKey < 0 ? undefined : state?.items[position - state.start];
  const intent = useRef({scope, index: position, sequence: 0, pending: false});
  if (intent.current.scope !== scope) intent.current = {scope, index: position, sequence: intent.current.sequence + 1, pending: false};
  useEffect(() => {
    currentScope.current = scope;
    return () => {
      currentScope.current = '';
      for (const cancel of settling.current) cancel();
    };
  }, [scope]);
  useEffect(() => {if (!intent.current.pending) intent.current.index = position;}, [position]);
  useEffect(() => {setOtherOpen(false);}, [id, generation]);

  useEffect(() => {
    if (!active.window || !state?.generation || !state.total || row || state.loading || state.error || intent.current.pending) return;
    if (rkey) {
      void active.window.itemByKey(rkey).catch(() => {});
    } else {
      void active.window.itemAt(position).catch(() => {});
    }
  }, [active.window, state, position, row, rkey]);

  const goTo = useCallback(async (index: number) => {
    if (!active.window || !state?.total) return;
    const at = (index + state.total) % state.total;
    const targetScope = scope, sequence = ++intent.current.sequence;
    intent.current.index = at;
    intent.current.pending = true;
    try {
      const selected = await active.window.itemAt(at);
      if (selected && currentScope.current === targetScope && sequence === intent.current.sequence) {
        patch({r: at ? String(at) : null, rkey: selected.keyId});
        await new Promise<void>(resolve => {
          let unsubscribe = () => {};
          const finish = () => { unsubscribe(); settling.current.delete(finish); resolve(); };
          settling.current.add(finish);
          unsubscribe = navigation.whenSettled(finish);
        });
      }
    } catch { /* Window retains error and retry direction. */ }
    finally { if (currentScope.current === targetScope && sequence === intent.current.sequence) intent.current.pending = false; }
  }, [active.window, state?.total, scope, patch, navigation]);
  const drill = useCallback((next: string) => {
    if (!id || next === id) return;
    setFocus({kind: 'item', id: next}, {patch: {rpath: [...trail, id].slice(-12).join(','), r: null, rkey: null}});
  }, [id, rpath, setFocus]);
  const up = useCallback(() => {
    const previous = trail[trail.length - 1];
    if (previous) setFocus({kind: 'item', id: previous}, {patch: {rpath: trail.slice(0, -1).join(',') || null, r: null, rkey: null}});
  }, [rpath, setFocus]);
  useEffect(() => {
    const key = (e: KeyboardEvent) => {
      const element = e.target as HTMLElement | null;
      if (element && (['INPUT', 'TEXTAREA', 'SELECT'].includes(element.tagName) || element.isContentEditable)) return;
      if (e.ctrlKey || e.metaKey || e.altKey) return;
      if (e.key === 'Backspace' && trail.length) {e.preventDefault(); up();}
      if (rv === 'canvas' && state?.total && (e.key === 'ArrowRight' || e.key === 'ArrowLeft')) {
        e.preventDefault(); void goTo(intent.current.index + (e.key === 'ArrowRight' ? 1 : -1));
      }
    };
    window.addEventListener('keydown', key); return () => window.removeEventListener('keydown', key);
  }, [goTo, up, rv, trail.length, state?.total]);

  if (!packId) return null;
  if (!id) return <div className="ed-placeholder">先在索引里选一个物品，或按 {commandShortcutLabel} 搜索。<button className="p-btn" onClick={() => patch({mode: 'index'})}>去索引</button></div>;
  const name = names.get(id);
  const render = (resource: CatalogResourceSummary, fixedGeneration: string, main = false) => <PublishedRecipeCard
    key={`${fixedGeneration}:${resource.keyId}`} packId={packId} generation={fixedGeneration} row={resource} onDrill={drill} main={main}
    page={main && state?.total ? {index: position, total: state.total, onPrev: () => void goTo(position - 1), onNext: () => void goTo(position + 1)} : undefined}/>;
  const notice = (value: RecipeWindow) => <>
    {value.state?.loading && <div className="p-empty" role="status">正在查询配方…</div>}
    {value.state?.error && <div className="p-empty" role="alert">{value.state.error} <button className="p-btn" onClick={() => void value.window?.retry().catch(() => {})}>重试</button></div>}
    {value.state?.stale && <div className="p-empty">内容已更新，当前保留已打开的配方。<button className="p-btn" onClick={() => void reload()}>刷新</button></div>}
    {value.state?.generation && value.state.completeness !== 'complete' && <div className="p-empty">部分内容尚未解析，以下结果可能不完整。</div>}
  </>;
  const more = (value: RecipeWindow) => <div className="p-empty">
    {!!value.state?.total && `第 ${value.state.visibleStart + 1}—${value.state.visibleStart + pageRows(value).length} 条 / 共 ${value.state.total} 条 `}
    <button className="p-btn" disabled={!value.state?.generation || !!value.state.loading || value.state.visibleStart === 0} onClick={() => void value.window?.showPreviousPage().catch(() => {})}>上一页</button>
    <button className="p-btn" disabled={!value.state?.generation || !!value.state.loading || value.state.visibleStart + pageRows(value).length >= value.state.total} onClick={() => void value.window?.showNextPage().catch(() => {})}>下一页</button>
  </div>;
  const section = (title: string, value: RecipeWindow) => <section className="rg-col"><div className="p-title">{title} <span className="count">{value.state?.generation ? value.state.total : '…'}</span></div>{notice(value)}
    <div className="rg-cards">{pageRows(value).map(resource => render(resource, value.state!.generation))}</div>
    {value.state?.generation && value.state.total === 0 && <div className="p-empty">目录中没有此类配方。</div>}{more(value)}</section>;
  return <>
    <div className="ed-toolbar">
      <span className="title">关系</span>{name && <PublishedItemIcon pack={packId} generation={generation} item={name} className="rg-focus-icon"/>}
      <span className="rg-focus-name">{name?.displayName ?? id.split(':').pop()}</span><span className="rg-focus-id">{id}</span><span className="grow"/>
      <div className="view-switch" role="group" aria-label="关系方向">
        <button className={`p-btn${rd === 'out' ? ' on-view' : ''}`} onClick={() => patch({rd: null, r: null, rkey: null})}>作为产物 {outputs.state?.generation ? outputs.state.total : '…'} <kbd>R</kbd></button>
        <button className={`p-btn${rd === 'in' ? ' on-view' : ''}`} onClick={() => patch({rd: 'in', r: null, rkey: null})}>作为原料 {inputs.state?.generation ? inputs.state.total : '…'} <kbd>U</kbd></button>
      </div>
      <div className="view-switch" role="group" aria-label="关系视图"><button className={`p-btn${rv === 'canvas' ? ' on-view' : ''}`} onClick={() => patch({rv: null})}>画布</button><button className={`p-btn${rv === 'list' ? ' on-view' : ''}`} onClick={() => patch({rv: 'list'})}>清单</button></div>
    </div>
    <div className="ed-scroll">
      {version.loading && <div className="p-empty" role="status">正在查询物品关系…</div>}
      {version.error && <div className="p-empty" role="alert">{version.error} <button className="p-btn" onClick={() => void reload()}>重试</button></div>}
      {labels.error && <div className="p-empty" role="alert">{labels.error}</div>}
      <div className="rg-crumbs">{[...trail, id].map((entry, index) => <button className="p-btn" key={`${entry}:${index}`} onClick={() => setFocus({kind: 'item', id: entry}, {patch: {rpath: trail.slice(0, index).join(',') || null, r: null, rkey: null}})}>{names.get(entry)?.displayName ?? entry.split(':').pop()}</button>)}
        {!!trail.length && <button className="p-btn" onClick={up}>↰ 返回上层</button>}</div>
      {qualified && (generation || showOriginalRecipes) && <ArchiveRecipeDisclosure key={JSON.stringify([packId,id,rd,status?.sourceRevision])}
        pack={packId} item={id} role={rd === 'in' ? 'input' : 'output'} autoOpen={Boolean(showOriginalRecipes || partialZero)}/>}
      {generation && <h3 className="p-title">目录配方</h3>}
      {rv === 'canvas' ? <>
        {notice(active)}
        {row && <div className="rg-cols"><div className="rg-main">{render(row, generation, true)}<div className="rg-pos">第 {position + 1} / {state!.total} 条 · ← → 换配方 · 点材料继续查看</div></div>
          <aside className="rg-side"><div className="p-title">其他配方</div>{state!.items.filter(resource => resource.keyId !== row.keyId).slice(0, 12).map(resource => <button className="p-btn" key={resource.keyId} onClick={() => void goTo(state!.start + state!.items.indexOf(resource))}>{machineOf(resource.type)} · {resource.id}</button>)}</aside></div>}
        {state?.generation && !state.loading && !state.error && state.total === 0 && <div className="p-empty">{rkey
          ? '此目录已无法定位链接中的配方。'
          : `此目录没有以它为${rd === 'in' ? '原料' : '产物'}的配方。`}</div>}
        {state?.generation && state.total > 0 && !row && !state.loading && !state.error && <div className="p-empty">这个位置尚未加载。<button className="p-btn" onClick={() => void goTo(0)}>查看第一条</button><button className="p-btn" onClick={() => void goTo(state.total - 1)}>查看最后一条</button></div>}
      </> : <div className="rg-cols list">{section('作为产物', outputs)}{section('作为原料', inputs)}</div>}
      {!!mentions.state?.total && <section className="rg-block"><div className="p-empty">以下配方提及此物品，暂无法确认它的材料或产物关系。</div>{section('相关配方 · 暂无完整预览', mentions)}</section>}
      {mentions.state?.error && notice(mentions)}
      <details className="rg-block" open={otherOpen} onToggle={e => setOtherOpen(e.currentTarget.open)}><summary className="p-title">其他配方</summary>
        {otherOpen && section('特殊及暂未支持的配方', other)}</details>
    </div>
  </>;
}

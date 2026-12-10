import {useEffect, useMemo, useRef} from 'react';
import {useCatalogRead} from '../app/useCatalogRead';
import {readRecipeCards, readRecipePage, type RecipeRenderData} from '../app/catalogRecipeRead';
import {PublishedItemIcon} from '../app/PublishedItemIcon';
import {buildRecipeView, type IngredientSlot} from './recipeView';
import {hoverProps} from '../app/hoverTarget';
import {useCatalog} from '../app/CatalogState';
import {catalogNeedsSearchPreparation} from '../api/catalog';
import {isQualifiedRecipeItem} from '../api/archive';
import {ArchiveRecipeDisclosure} from '../panels/ArchiveRecipeRelations';
import {getCatalogSearchCoverage} from '../api/catalogMetadata';

export function ItemQuickView({packId, itemId, anchor, onClose, onOpenGraph}: {
  packId: string; itemId: string; anchor: {x: number; y: number};
  onClose: () => void; onOpenGraph: (id: string, rd: 'out' | 'in', recipeKey?: string) => void;
}) {
  const box = useRef<HTMLDivElement>(null);
  const close = useRef(onClose); close.current = onClose;
  const {resourceClient, reload, status} = useCatalog();
  const totals = useCatalogRead(['quick-version', itemId], (client, signal) => client.getTotals(signal), resourceClient?.pack === packId, 0);
  const generation = totals.value?.generation ?? '';
  const rawNeeded = catalogNeedsSearchPreparation(totals.errorCode, totals.value?.stale || status?.stale);
  const coverage = useCatalogRead(['recipe-source-coverage', status?.sourceRevision, generation],
    (client, signal) => getCatalogSearchCoverage(client.pack, signal), !!generation && !rawNeeded, 0);
  const showOriginalRecipes = rawNeeded || !!coverage.value && (!coverage.value.current || coverage.value.missingModSources);
  const name = useCatalogRead(['quick-name', generation, itemId], (client, signal) => client.names(generation, [itemId], 'item_model', signal), !!generation, 0);
  useEffect(() => {
    const down = (e: MouseEvent) => {
      const target = e.target;
      if (target instanceof Element && target.closest('.archive-browser')) return;
      if (box.current && target instanceof Node && !box.current.contains(target)) close.current();
    };
    const key = (e: KeyboardEvent) => {if (e.key === 'Escape') close.current();};
    document.addEventListener('mousedown', down); document.addEventListener('keydown', key);
    return () => {document.removeEventListener('mousedown', down); document.removeEventListener('keydown', key);};
  }, [itemId]);
  const item = name.value?.resolved[0];
  const top = Math.min(anchor.y + 8, Math.max(8, window.innerHeight - 470));
  const left = Math.min(Math.max(anchor.x - 240, 8), Math.max(8, window.innerWidth - 560));
  return <div className="qv" ref={box} style={{top, left}} {...hoverProps()}>
    <div className="qv-head">
      {item && <PublishedItemIcon pack={packId} generation={generation} item={item} className="ss-icon"/>}
      <span className="qv-title">{item?.displayName ?? itemId.split(':').pop()}</span>
      <span className="qv-id" title={itemId}>{itemId}</span><span style={{flex: 1}}/>
      <button type="button" className="p-btn" onClick={() => onOpenGraph(itemId, 'out')}>看合成 <kbd>R</kbd></button>
      <button type="button" className="p-btn" onClick={() => onOpenGraph(itemId, 'in')}>看用途 <kbd>U</kbd></button>
      <button type="button" className="ctx-clear" aria-label="关闭" onClick={onClose}>✕</button>
    </div>
    <div className="qv-body">
      {showOriginalRecipes && <div className="p-empty">可通过看合成或看用途查看原包配方。</div>}
      {totals.error && !showOriginalRecipes && <div className="p-empty" role="alert">{totals.error} <button className="p-btn" onClick={() => void reload()}>重试</button></div>}
      {name.error && <div className="p-empty" role="alert">{name.error}</div>}
      {totals.loading && <div className="p-empty" role="status">正在查询物品…</div>}
      {totals.value && totals.value.completeness !== 'complete' && <div className="p-empty">部分内容尚未解析，查询结果可能不完整。</div>}
      {generation && <>
        <QuickRecipes key={`${generation}:${itemId}:out`} packId={packId} itemId={itemId} generation={generation} role="output" onOpenGraph={onOpenGraph}/>
        <QuickRecipes key={`${generation}:${itemId}:in`} packId={packId} itemId={itemId} generation={generation} role="input" onOpenGraph={onOpenGraph}/>
        <QuickMentions key={`${generation}:${itemId}:mention`} itemId={itemId} generation={generation}/>
      </>}
    </div>
  </div>;
}

function QuickRecipes({packId, itemId, generation, role, onOpenGraph}: {packId: string; itemId: string; generation: string;
  role: 'input' | 'output'; onOpenGraph: (id: string, rd: 'out' | 'in', recipeKey?: string) => void}) {
  const {reload, status} = useCatalog();
  const page = useCatalogRead(['quick-page', generation, itemId, role], (client, signal) => readRecipePage(client, generation, itemId, role, '', signal), true, 0);
  const rows = page.value?.resources;
  const cards = useCatalogRead(['quick-cards', generation, rows?.map(row => row.keyId)],
    (client, signal) => readRecipeCards(client, generation, rows!, signal), !!rows?.length, 0);
  const direction = role === 'input' ? 'in' : 'out';
  return <>
    <div className="p-title">{role === 'input' ? '目录配方 · 作为原料' : '目录配方 · 作为产物'} <span className="count">{page.value?.total ?? '…'}</span></div>
    {(page.loading || cards.loading) && <div className="p-empty" role="status">正在查询配方…</div>}
    {(page.error || cards.error) && <div className="p-empty" role="alert">{page.error ?? cards.error} <button className="p-btn" onClick={() => void reload()}>重试</button></div>}
    {page.value?.stale && <div className="p-empty">内容已更新。<button className="p-btn" onClick={() => void reload()}>刷新配方</button></div>}
    {page.value?.total === 0 && <div className="p-empty">此目录没有以它为{role === 'input' ? '原料' : '产物'}的配方。</div>}
    {cards.value && <QuickRows packId={packId} data={cards.value} onOpen={recipeKey => onOpenGraph(itemId, direction, recipeKey)}/>}
    {isQualifiedRecipeItem(itemId) && <ArchiveRecipeDisclosure
      key={JSON.stringify([packId,itemId,role,status?.sourceRevision])} pack={packId} item={itemId} role={role}/>}
    {!!page.value?.nextCursor && <button className="p-btn" onClick={() => onOpenGraph(itemId, direction)}>查看全部 {page.value.total} 条{role === 'input' ? '用途' : '合成'}</button>}
  </>;
}

function QuickRows({packId, data, onOpen}: {packId: string; data: RecipeRenderData; onOpen: (recipeKey: string) => void}) {
  const views = useMemo(() => data.recipes.map(recipe => buildRecipeView(recipe, data)), [data]);
  return <>{views.map((view, index) => {
    const outputId = view.output?.candidates[0];
    const output = outputId ? data.names.get(outputId) : undefined;
    const inputs = view.kind === 'grid' ? view.grid.filter((s): s is IngredientSlot => !!s) : view.inputs;
    return <button type="button" className="qv-row" key={view.id} onClick={() => onOpen(data.details[index].keyId)} title={`${view.machine}\n${view.id}\n点击查看材料与产物`}>
      <span className="qv-out">{output && <PublishedItemIcon pack={packId} generation={data.generation} item={output} className=""/>}</span>
      <span className="qv-text"><span className="qv-name">{output?.displayName ?? outputId?.split(':').pop() ?? view.outputNote ?? '暂无法预览产物'}{view.output && view.output.count > 1 ? ` ×${view.output.count}` : ''}</span>
        <span className="qv-sub">{view.machine}{view.unparsed ? ' · 暂无完整预览' : ''}</span></span>
      <span className="qv-ing">{inputs.slice(0, 4).map(slot => {
        const candidate = data.names.get(slot.candidates[0]);
        return <span className="qv-ing-cell" key={slot.key} title={slot.tagId ? `任意 #${slot.tagId}` : candidate?.displayName ?? slot.id} data-hover-item={slot.candidates[0]}>
          {candidate ? <PublishedItemIcon pack={packId} generation={data.generation} item={candidate} className=""/> : <span className="qv-ing-ph">?</span>}
          {slot.count > 1 && <span className="qv-n">{slot.count}</span>}
        </span>;
      })}{inputs.length > 4 && <span className="qv-more">+{inputs.length - 4}</span>}</span>
    </button>;
  })}</>;
}

function QuickMentions({itemId, generation}: {itemId: string; generation: string}) {
  const read = useCatalogRead(['quick-mentions', generation, itemId], (client, signal) => readRecipePage(client, generation, itemId, 'mention', '', signal), true, 0);
  if (read.error) return <div className="p-empty" role="alert">相关配方暂时无法查询：{read.error}</div>;
  if (!read.value?.total) return null;
  return <div className="p-empty">还有 {read.value.total} 条配方提及此物品，暂无法确认它的材料或产物关系。</div>;
}

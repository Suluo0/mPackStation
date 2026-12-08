import {useEffect, useState} from 'react';
import type {CatalogResourceSummary} from '../api/catalogQuery';
import {useCatalogRead} from '../app/useCatalogRead';
import {readRecipeCards} from '../app/catalogRecipeRead';
import {buildRecipeView} from './recipeView';
import {RecipeCard, type RecipeCursor} from './RecipeCard';

/** Only a mounted card asks for its small display facts; the recipe body is separate. */
export function PublishedRecipeCard({packId, generation, row, onDrill, main, page}: {
  packId: string; generation: string; row: CatalogResourceSummary; onDrill: (id: string) => void;
  main?: boolean; page?: {index: number; total: number; onPrev: () => void; onNext: () => void};
}) {
  const [retry, setRetry] = useState(0);
  const [cursor, setCursor] = useState<RecipeCursor>({sel: null, cycle: {}});
  const read = useCatalogRead(['recipe-card', generation, row.keyId, retry],
    (client, signal) => readRecipeCards(client, generation, [row], signal), true, 0);
  useEffect(() => {
    if (!main || !read.value) return;
    const data = read.value;
    const view = buildRecipeView(data.recipes[0], data);
    const key = (e: KeyboardEvent) => {
      const element = e.target as HTMLElement | null;
      if (e.ctrlKey || e.metaKey || e.altKey || (element && (['INPUT', 'TEXTAREA', 'SELECT'].includes(element.tagName) || element.isContentEditable))) return;
      if (e.key !== '[' && e.key !== ']') return;
      const slots = (view.kind === 'grid' ? view.grid.filter(slot => !!slot) : view.inputs).filter(slot => slot.candidates.length > 1);
      const slot = slots.find(value => value.key === cursor.sel) ?? slots[0];
      if (!slot) return;
      e.preventDefault();
      setCursor(cur => ({sel: slot.key, cycle: {...cur.cycle, [slot.key]: ((cur.cycle[slot.key] ?? 0) + (e.key === ']' ? 1 : -1) + slot.candidates.length) % slot.candidates.length}}));
    };
    window.addEventListener('keydown', key);
    return () => window.removeEventListener('keydown', key);
  }, [main, read.value, cursor.sel]);
  if (read.error) return <div className="p-empty" role="alert">{read.error} <button className="p-btn" onClick={() => setRetry(n => n + 1)}>重试</button></div>;
  if (!read.value) return <div className="p-empty" role="status">正在读取配方…</div>;
  const data = read.value;
  const view = buildRecipeView(data.recipes[0], data);
  const tags = [...data.tags];
  const definition = data.details[0];
  const source = definition.definitionState?.sourceFile ||
    (definition.sourceName !== definition.sourceId ? definition.sourceName : '');
  const runtime = definition.definitionState?.runtimeStatus;
  const scope = runtime === 'static' ? '静态配方' : runtime === 'dynamic' ? '动态配方' : '配方状态不明';
  const verification = runtime === 'dynamic' ? '需在游戏内确认' : '游戏内生效情况未验证';
  return <>
    <div className="p-empty">
      {scope} · {source ? `来源：${source}` : '来源未记录'} · {verification}
    </div>
    <RecipeCard packId={packId} view={view} itemById={data.itemById} cursor={cursor} main={main} page={page} catalogGeneration={generation}
      published={{generation, names: data.names, tags: data.tags}}
      onDrill={onDrill} onCycle={(slot, step) => setCursor(cur => ({sel: slot.key,
        cycle: {...cur.cycle, [slot.key]: (((cur.cycle[slot.key] ?? 0) + step) % Math.max(1, slot.candidates.length) + slot.candidates.length) % Math.max(1, slot.candidates.length)}}))}/>
    {(data.missingItems.length > 0 || data.missingTags.length > 0) && <div className="p-empty">部分材料在此目录中没有名称或候选信息，已保留材料标识。</div>}
    {tags.filter(([, value]) => !!value.nextCursor).map(([id, value]) => <PublishedTagCandidates key={id} generation={generation} tagId={id} tagKeyId={value.tagKeyId} onDrill={onDrill}/>)}
  </>;
}

function PublishedTagCandidates({generation, tagId, tagKeyId, onDrill}: {generation: string; tagId: string; tagKeyId: string; onDrill: (id: string) => void}) {
  const [open, setOpen] = useState(false);
  const [cursor, setCursor] = useState('');
  const [history, setHistory] = useState<string[]>([]);
  const read = useCatalogRead(['tag-candidates', generation, tagKeyId, cursor],
    (client, signal) => client.tagMembers({generation, tagKeyId, cursor, limit: 32, total: 1}, signal), open);
  return <details onToggle={e => setOpen(e.currentTarget.open)}>
    <summary className="p-empty">查看 #{tagId.split(':').pop()} 的全部候选</summary>
    {read.loading && <div className="p-empty">正在读取候选…</div>}
    {read.error && <div className="p-empty" role="alert">{read.error}</div>}
    {read.value && <>
      <div className="p-empty">共 {read.value.total} 种候选 · 当前页 {read.value.members.length} 种</div>
      {read.value.members.map(member => <button type="button" className="p-btn" key={member.keyId} disabled={member.certainty !== 'confirmed'} onClick={() => onDrill(member.id)}>{member.displayName}{member.certainty === 'possible' ? '（待确认）' : ''}</button>)}
      <div><button className="p-btn" disabled={!history.length} onClick={() => {setCursor(history[history.length - 1]); setHistory(history.slice(0, -1));}}>上一页</button>
        <button className="p-btn" disabled={!read.value.nextCursor} onClick={() => {setHistory([...history, cursor]); setCursor(read.value!.nextCursor);}}>下一页</button></div>
    </>}
  </details>;
}

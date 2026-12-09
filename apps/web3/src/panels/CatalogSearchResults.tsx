import {useCatalogSearch} from '../app/useCatalogSearch';
import {useCatalogRead} from '../app/useCatalogRead';
import {PublishedItemIcon} from '../app/PublishedItemIcon';
import {useFocus, useUrlPatch, useUrlState} from '../app/url';
import {catalogNeedsSearchPreparation} from '../api/catalog';
import {ModRecipeSearch} from './ModRecipeSearch';
import type {CatalogSearchResult} from '../app/catalogResourceClient';

/* A ranked preview page with full matching totals, fixed-version names and icons. */
export function CatalogSearchResults({q, offerModSearch}: {q: string; offerModSearch?: boolean}) {
  const isTag = q.trim().startsWith('#'), tagQ = isTag ? q.trim().slice(1) : '';
  const {result, loading, error, errorCode} = useCatalogSearch(q, 30, !!q.trim() && (!isTag || !!tagQ), true);
  const hints = useCatalogRead(['searchTags', tagQ], (client, signal) => client.suggestions(`#${tagQ}`, signal), isTag && !!tagQ && result?.total === 0);
  const cold = catalogNeedsSearchPreparation(errorCode, result?.stale);
  return <>
    {offerModSearch && <ModRecipeSearch query={q} archiveFallback={cold} semanticSearch={cold || !!result} generation={result?.generation}/>}
    <CatalogSearchResultsView q={q} result={result} loading={loading} error={error} hints={hints}/>
  </>;
}

/** Presentation also caps rows; it never infers whole-query totals from the page size. */
export function CatalogSearchResultsView({q, result, loading = false, error = null, hints = {}}: {
  q: string; result?: CatalogSearchResult; loading?: boolean; error?: string | null;
  hints?: {value?: {value: string; label: string}[]; loading?: boolean; error?: string | null};
}) {
  const {packId} = useUrlState();
  const patch = useUrlPatch();
  const [focus, setFocus] = useFocus();
  const isTag = q.trim().startsWith('#'), tagQ = isTag ? q.trim().slice(1) : '';
  const hits = result?.hits.slice(0, 30) ?? [];
  const showAll = () => patch({mode: 'index', q, ns: null, type: null, src: null, f: null, fmode: null, fs: null});
  return <>
    <div className="ss-head"><span>{isTag ? '标签命中' : '命中'} {result?.total ?? (loading ? '…' : '—')}</span></div>
    <div className="ss-body">
      {loading && <div className="p-empty" role="status">正在查找物品…</div>}
      {error && <div className="p-empty" role="alert">{error}</div>}
      {hits.map(item => <div key={item.keyId} className={`p-row click${focus?.kind === 'item' && focus.id === item.id ? ' on' : ''}`}
        onClick={() => setFocus({kind: 'item', id: item.id})} title={isTag ? `${item.id} · ${q}` : item.id}>
        {packId && result && <PublishedItemIcon pack={packId} generation={result.generation} item={item} className="ss-icon"/>}
        <span className="grow">{item.displayName}</span><span className="mono">{isTag ? item.id.split(':').pop() : item.id}</span>
      </div>)}
      {result && (result.total ?? 0) > hits.length && <button type="button" className="p-btn" onClick={showAll}>查看全部 {result.total} 个物品</button>}
      {!loading && !error && result && !hits.length && <>
        <div className="p-empty">没有找到匹配「{q}」的物品。{isTag ? '可以试试相关标签：' : '标签试试 #tools。'}</div>
        {hints.loading && <div className="p-empty" role="status">正在查找相关标签…</div>}
        {hints.error && <div className="p-empty" role="alert">{hints.error}</div>}
        {hints.value?.map(hint => <div key={hint.value} className="p-row click" onClick={() => patch({q: hint.value})}>
          <span className="grow mono">{hint.value}</span><span className="sub">{hint.label}</span>
        </div>)}
      </>}
      {!q.trim() && <div className="p-empty">输入关键词；支持 ID、中文、英文、拼音、来源缩写和 #标签。</div>}
      {isTag && !tagQ && <div className="p-empty"># 后跟标签或概念词，如 #tools、#pickaxes。</div>}
    </div>
  </>;
}

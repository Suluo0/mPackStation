import {useEffect, useState} from 'react';
import {searchArchiveContent, type ArchiveSearch} from '../api/archive';
import type {ModSearchSource} from '../api/mods';
import {ArchiveFileDialog} from './ArchiveBrowser';
import {useCatalog} from '../app/CatalogState';
import {prepareCatalogSearch, type CatalogSearchAdmission} from '../api/catalog';

type SearchHit = ArchiveSearch['items'][number];

/** The server deduplicates durable work. Keep individual keystrokes and simultaneous search panes from resubmitting it. */
const requested = new Map<string, Promise<CatalogSearchAdmission>>();
function requestCatalog(pack: string, key: string) {
  const existing = requested.get(key);
  if (existing) return existing;
  const pending = prepareCatalogSearch(pack).catch(reason => {
    if (requested.get(key) === pending) requested.delete(key);
    throw reason;
  });
  requested.set(key, pending);
  if (requested.size > 64) {
    const oldest = requested.keys().next().value;
    if (oldest !== undefined) requested.delete(oldest);
  }
  return pending;
}

export function ArchiveSearchFallback({pack, query, sources, cold, semanticSearch, generation}: {
  pack: string; query: string; sources: ModSearchSource[]; cold: boolean; semanticSearch: boolean; generation?: string;
}) {
  const {status, refreshing} = useCatalog();
  const revision = status?.sourceRevision;
  const key = JSON.stringify([pack, revision, generation]);
  const [admission, setAdmission] = useState<{key: string; state: CatalogSearchAdmission['state']}>();
  const coverage = semanticSearch && admission?.key === key ? admission.state : undefined;
  const missingCoverage = coverage === 'pending' || coverage === 'attempted';
  const enabled = cold || missingCoverage;
  const [result, setResult] = useState<ArchiveSearch>();
  const [error, setError] = useState('');
  const [retry, setRetry] = useState(0);
  const [selection, setSelection] = useState<SearchHit>();
  useEffect(() => {
    if (!enabled) return;
    const controller = new AbortController();
    let next: ReturnType<typeof setTimeout>;
    setResult(undefined);
    setError('');
    const load = async (poll: boolean) => {
      try {
        const snapshot = await searchArchiveContent(pack, undefined, query, controller.signal, poll);
        if (controller.signal.aborted) return;
        setResult(snapshot);
        if (!snapshot.complete && snapshot.pending.length) {
          next = setTimeout(() => void load(true), 1250);
        }
      } catch (reason) {
        if (!controller.signal.aborted) setError(reason instanceof Error ? reason.message : String(reason));
      }
    };
    next = setTimeout(() => void load(false), 260);
    return () => {clearTimeout(next); controller.abort();};
  }, [enabled, pack, query, retry]);
  useEffect(() => {
    if (!semanticSearch || (revision === undefined && refreshing)) return;
    let cancelled = false;
    const useAdmission = () => {
      void requestCatalog(pack, key).then(result => {
        if (!cancelled) setAdmission({key, state: result.state});
      }, () => {});
    };
    const cached = requested.has(key);
    const timer = setTimeout(useAdmission, cached ? 0 : 650);
    return () => {cancelled = true;clearTimeout(timer);};
  }, [semanticSearch, pack, key, query, revision, refreshing, retry]);

  const sourceNames = new Map(sources.map(mod => [mod.id, mod.nameZh || mod.displayName]));
  const failures = Object.keys(result?.failed ?? {}).length;
  const incomplete = result && (!result.complete || failures > 0);
  return <>
    {enabled && <section aria-label="整包原文件搜索结果">
      <div className="ss-head"><span>原文件</span></div>
      {missingCoverage && <p className="p-empty" role="status">
        {coverage === 'pending' ? '物品目录还在补齐，现有目录结果可先使用。' : '物品目录尚未覆盖所有模组，可先查看原文件。'}
      </p>}
      {!result && !error && <p className="p-empty" role="status">正在查找原文件…</p>}
      {incomplete && <p className="p-empty" role="status">
        {result.pending.length ? `已就绪 ${result.ready.length} 个来源，${result.pending.length} 个来源仍在准备。` : '当前只显示可读取来源的结果。'}
        {failures > 0 && ` ${failures} 个来源读取失败。`}
      </p>}
      {error && <p className="p-empty" role="alert">{error} <button type="button" className="p-btn" onClick={() => setRetry(n => n + 1)}>重试查找原文件</button></p>}
      {result?.items.map(hit => <button type="button" className="p-row click archive-file"
        key={JSON.stringify([hit.source, hit.path])} title={hit.path} onClick={() => setSelection(hit)}>
        <span className="grow">{hit.nameZh || hit.nameEn || hit.id || hit.path}</span>
        {sourceNames.has(hit.source) && <span className="sub">{sourceNames.get(hit.source)}</span>}
      </button>)}
      {result?.complete && !failures && !result.items.length && <p className="p-empty">没有找到匹配的原文件。</p>}
      {result && result.total > result.items.length && <p className="p-empty">还有更多匹配，请缩小搜索范围。</p>}
    </section>}
    {selection && <ArchiveFileDialog key={JSON.stringify([selection.source, selection.path, selection.revision])}
      pack={pack} source={selection.source} path={selection.path} revision={selection.revision}
      recipe={selection.kind === 'recipe'} onClose={() => setSelection(undefined)}/>}
  </>;
}

import {useCallback, useEffect, useMemo, useRef, useState, type ReactNode} from 'react';
import {Ctx, type CatalogState} from './CatalogState';
import {
  getCatalogStatus, rebuildItemCatalog,
} from '../api/catalog';
import {indexCatalog} from '../api/catalogIndex';
import {getCatalogStats, type CatalogStats} from '../api/catalogMetadata';
import {useUrlState} from './url';
import {SERVICE_RECONNECTED} from './serviceConnection';
import {contentChangedEvent, type DeletedContent} from './contentEvents';
import {useContentTaskRefresh} from './contentTaskRefresh';
import {CatalogResourceClient} from './catalogResourceClient';
import {readCatalogSummary} from './catalogSummaryRead';

const EMPTY_INDEX=indexCatalog(null);

export function CatalogProvider({children}: {children: ReactNode}) {
  const {packId} = useUrlState();
  const [locale, setLocale] = useState('zh_cn');
  const scope = `${packId ?? ''}:${locale}`;
  const resourceClient = useMemo(() => packId ? new CatalogResourceClient(packId, locale) : null, [packId, locale]);
  useEffect(() => () => resourceClient?.dispose(), [resourceClient]);
  const [data, setData] = useState<{scope: string; summary: CatalogStats | null; status: CatalogState['status']; error: string | null}>({
    scope, summary: null, status: null, error: null,
  });
  const summary = data.scope === scope ? data.summary : null;
  const catalog = null;
  const status = data.scope === scope ? data.status : null;
  const error = data.scope === scope ? data.error : null;
  const [refreshing, setRefreshing] = useState(false);
  const request = useRef(0);
  const controller = useRef<AbortController | null>(null);

  const load = useCallback(async () => {
    resourceClient?.invalidate();
    const id = ++request.current;
    controller.current?.abort();
    if (!packId) {
      setData({scope, summary: null, status: null, error: null});
      setRefreshing(false);
      return;
    }
    setRefreshing(true);
    const pending = new AbortController();
    controller.current = pending;
    const [c, s] = await readCatalogSummary(resourceClient!,pending.signal);
    if (id !== request.current) return;
    const reason = c.status === 'rejected' ? c.reason : s.status === 'rejected' ? s.reason : null;
    setData(previous => ({
      scope,
      summary: c.status === 'fulfilled' ? c.value : previous.scope === scope ? previous.summary : null,
      status: s.status === 'fulfilled' ? s.value : previous.scope === scope ? previous.status : null,
      error: reason ? reason instanceof Error ? reason.message : String(reason) : null,
    }));
    setRefreshing(false);
  }, [packId, locale, scope, resourceClient]);

  useContentTaskRefresh(packId, load);

  // A fast local edit can finish between two task notifications. Subscribe
  // at provider scope so changing panels cannot strand an old relation page.
  const publication = useRef<AbortController | null>(null);
  useEffect(() => () => publication.current?.abort(), [scope]);
  const followPublication = useCallback((previous: string) => {
    if (!packId) return;
    publication.current?.abort();
    const pending = new AbortController();
    publication.current = pending;
    const {signal} = pending;
    void (async () => {
      for (const delay of [0, 70, 90, 120, 150, 250, 500, 1000, 2000]) {
        if (delay) await new Promise(resolve => window.setTimeout(resolve, delay));
        if (signal.aborted) return;
        try {
          const next = await getCatalogStats(packId, undefined, signal, locale);
          if (signal.aborted) return;
          if (!next.stale && next.generation !== previous) break;
        } catch { /* the previous selection can be retired before publication */ }
      }
      if (!signal.aborted) await load();
    })();
  }, [packId, locale, load]);

  useEffect(() => {
    void load();
    const reload = () => void load();
    const changed = (event: Event) => {
      const detail = (event as CustomEvent<DeletedContent>).detail;
      if (detail.packId !== packId || !detail.manifest) return;
      ++request.current;
      setData({scope, summary: null, status: null, error: null});
      void load();
    };
    window.addEventListener(SERVICE_RECONNECTED, reload);
    window.addEventListener(contentChangedEvent, changed);
    return () => { ++request.current; controller.current?.abort(); window.removeEventListener(SERVICE_RECONNECTED, reload); window.removeEventListener(contentChangedEvent, changed); };
  }, [load, packId, scope]);

  /* 重建/解析进行中时轮询 status，落到终态后自动重载目录。
     放在 context 而不是页面：切态切页都不能丢进度（设计文档 §5-6）。 */
  useEffect(() => {
    if (!packId) return;
    const busy = status?.status === 'pending' || status?.status === 'running';
    if (!busy) return;
    let active = true;
    let pending = false;
    let polling: AbortController | null = null;
    const t = window.setInterval(async () => {
      if (pending) return;
      pending = true;
      polling = new AbortController();
      try {
        const s = await getCatalogStatus(packId,polling.signal);
        if (!active) return;
        setData(previous => previous.scope === scope ? {...previous, status: s} : previous);
        if (s.status === 'succeeded' || s.status === 'failed') await load();
      } catch { /* 下一轮再试 */ }
      finally { pending = false; }
    }, 3000);
    return () => { active = false; polling?.abort(); window.clearInterval(t); };
  }, [packId, status?.status, load, scope]);

  const derived=EMPTY_INDEX;

  const value = useMemo<CatalogState>(() => ({
    packId, resourceClient, catalog, summary, status, locale, setLocale, ...derived,
    reload: load, followPublication,
    rebuild: async () => {
      if (!packId) return;
      await rebuildItemCatalog(packId, locale);
      await load();   // 触发一次 status 拉取，让轮询接管
    },
    refreshing, error,
  }), [packId, resourceClient, catalog, summary, status, locale, derived, load, followPublication, refreshing, error]);

  return <Ctx.Provider value={value}>{children}</Ctx.Provider>;
}

import {useEffect, useState, useSyncExternalStore} from 'react';
import {ApiError} from '../api/http';
import {useCatalog} from './CatalogState';
import type {CatalogSearchResult} from './catalogResourceClient';

const noSubscribe = () => () => {};
const noRevision = () => 0;

/** Only the active input may publish hits. Blur, scope changes and new input cancel its waiter. */
export function useCatalogSearch(query: string, limit: number, enabled = true, withTotal = false) {
  const {resourceClient} = useCatalog();
  const revision = useSyncExternalStore(resourceClient?.subscribe ?? noSubscribe, resourceClient?.getRevision ?? noRevision, resourceClient?.getRevision ?? noRevision);
  const text = query.trim();
  const scope = JSON.stringify([resourceClient?.scope, revision, text, limit, enabled, withTotal]);
  const [data, setData] = useState<{scope: string; result?: CatalogSearchResult; error?: string; errorCode?: string}>({scope: ''});
  useEffect(() => {
    if (!resourceClient || !enabled) return;
    const controller = new AbortController();
    const timer = window.setTimeout(() => {
      void resourceClient.search(text, limit, controller.signal, withTotal).then(result => {
        if (!controller.signal.aborted) setData({scope, result});
      }, error => {
        if (!controller.signal.aborted) setData({scope, error: error instanceof Error ? error.message : String(error), errorCode: error instanceof ApiError ? error.code : undefined});
      });
    }, 120);
    return () => { window.clearTimeout(timer); controller.abort(); };
  }, [resourceClient, text, limit, enabled, scope, withTotal]);
  const current = enabled && resourceClient && data.scope === scope ? data : null;
  return {
    result: current?.result,
    error: current?.error ?? null,
    errorCode: current?.errorCode,
    loading: enabled && !!resourceClient && !current?.result && !current?.error,
  };
}

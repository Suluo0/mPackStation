import {useEffect, useLayoutEffect, useRef, useState, useSyncExternalStore} from 'react';
import {useCatalog} from './CatalogState';
import {ApiError} from '../api/http';
import type {CatalogResourceClient} from './catalogResourceClient';

const noSubscribe = () => () => {};
const noRevision = () => 0;
/** A small metadata read; keyParts must cover all arguments used by the loader. */
export function useCatalogRead<T>(keyParts: unknown, loader: (client: CatalogResourceClient, signal: AbortSignal) => Promise<T>, enabled = true, delayMs = 120) {
  const {resourceClient} = useCatalog();
  const revision = useSyncExternalStore(resourceClient?.subscribe ?? noSubscribe, resourceClient?.getRevision ?? noRevision, resourceClient?.getRevision ?? noRevision);
  const scope = JSON.stringify([resourceClient?.scope, revision, keyParts, enabled]);
  const load = useRef(loader);
  useLayoutEffect(() => { load.current = loader; });
  const [data, setData] = useState<{scope: string; value?: T; error?: string; errorCode?: string}>({scope: ''});
  useEffect(() => {
    if (!resourceClient || !enabled) return;
    const controller = new AbortController();
    const timer = window.setTimeout(() => {
      void load.current(resourceClient, controller.signal).then(value => {
        if (!controller.signal.aborted) setData({scope, value});
      }, error => {
        if (!controller.signal.aborted) setData({scope, error: error instanceof Error ? error.message : String(error), errorCode: error instanceof ApiError ? error.code : undefined});
      });
    }, delayMs);
    return () => { window.clearTimeout(timer); controller.abort(); };
  }, [resourceClient, enabled, scope, delayMs]);
  const current = enabled && resourceClient && data.scope === scope ? data : null;
  return {value: current?.value, error: current?.error ?? null, errorCode: current?.errorCode, loading: enabled && !!resourceClient && current?.value === undefined && !current?.error};
}

import {useEffect, useMemo, useSyncExternalStore} from 'react';
import type {CatalogQuery, CatalogResourceSummary, CatalogResourcePage} from '../api/catalogQuery';
import type {CatalogItemPage, CatalogListItem, CatalogResourceClient} from './catalogResourceClient';
import {useCatalog} from './CatalogState';
import {CatalogItemWindow, type CatalogWindowState} from './catalogItemWindow';

type WindowPage<T> = Omit<CatalogResourcePage, 'resources'> & {items: T[]};
type Reader<T> = (client: CatalogResourceClient, query: CatalogQuery & {generation: string}, signal?: AbortSignal) => Promise<WindowPage<T>>;
const noSubscribe = () => () => {};
const noRevision = () => 0;
const noState = () => null;
const items: Reader<CatalogListItem> = (client, query, signal): Promise<CatalogItemPage> => client.itemPage(query, signal, true);
const resources: Reader<CatalogResourceSummary> = async (client, query, signal) => {
  const page = await client.page(query, signal);
  return {...page, items: page.resources};
};

function useWindow<T extends CatalogResourceSummary>(query: CatalogQuery, reader: Reader<T>, pageSize: number, enabled: boolean, delay: number) {
  const {resourceClient} = useCatalog();
  const revision = useSyncExternalStore(resourceClient?.subscribe ?? noSubscribe, resourceClient?.getRevision ?? noRevision, resourceClient?.getRevision ?? noRevision);
  const queryKey = JSON.stringify(query);
  const window = useMemo(() => {
    if (!resourceClient || !enabled) return null;
    const fixed: CatalogQuery = JSON.parse(queryKey);
    return new CatalogItemWindow<T>({
      getTotals: signal => resourceClient.getTotals(signal, fixed.generation),
      itemPage: (request, signal) => reader(resourceClient, request, signal),
    }, fixed, pageSize);
  }, [resourceClient, revision, queryKey, reader, pageSize, enabled]);
  useEffect(() => {
    if (!window) return;
    const timer = globalThis.setTimeout(() => {void window.open().catch(() => {});}, delay);
    return () => {globalThis.clearTimeout(timer); window.dispose();};
  }, [window, delay]);
  const state = useSyncExternalStore<CatalogWindowState<T> | null>(window?.subscribe ?? noSubscribe, window?.getSnapshot ?? noState, window?.getSnapshot ?? noState);
  return {window, state, scope: JSON.stringify([resourceClient?.scope, revision, queryKey, enabled])};
}

export function useCatalogItemWindow(query: CatalogQuery) {return useWindow(query, items, 200, true, 120);}
export function useCatalogResourceWindow(query: CatalogQuery, enabled = true, immediate = false) {return useWindow(query, resources, 20, enabled, immediate ? 0 : 120);}

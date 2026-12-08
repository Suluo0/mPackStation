import {getCatalogStatus} from '../api/catalog';
import type {CatalogResourceClient} from './catalogResourceClient';

/** Bootstrap/reload requests are metadata only; pages and bodies have owners. */
export function readCatalogSummary(client:CatalogResourceClient,signal:AbortSignal){
  return Promise.allSettled([client.getTotals(signal),getCatalogStatus(client.pack,signal)]);
}

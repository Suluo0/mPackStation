import {getCatalogStats, listCatalogNamespaces, suggestCatalogTags, countCatalogFilters,
  type CatalogStats, type CatalogNamespaceListing, type CatalogTagSuggestions, type CatalogFilterCountResult} from '../api/catalogMetadata';
import {queryCatalogResources, getCatalogResourceDefinition, type CatalogQuery, type CatalogResourcePage, type CatalogResourceDefinition} from '../api/catalogQuery';
import {resolveCatalogNames, getCatalogResourceDetail, type CatalogNames, type CatalogResourceDetail} from '../api/catalogDetail';
import {listCatalogTagMembers, type CatalogTagMemberPage, type CatalogTagMemberQuery} from '../api/catalogTagMembers';
import {getCatalogAnnotations,type CatalogAnnotationQuery,type CatalogAnnotationPage} from '../api/catalogAnnotations';
import {CatalogGenerationConflict, CatalogRequestStore, catalogDefaultBudget} from './catalogRequestStore';

type Request = {view: 'stats'; generation?: string} | {view: 'page'; query: CatalogQuery} |
  {view: 'names'; generation: string; ids: string[]; kind?: string} |
  {view: 'detail'; generation: string; keyId: string} |
  {view: 'definition'; generation: string; keyId: string} |
  {view: 'annotations'; query: CatalogAnnotationQuery} |
  {view: 'members'; query: CatalogTagMemberQuery & {generation: string}} |
  {view: 'namespaces'; generation: string; prefix: string; limit: number} |
  {view: 'tags'; generation: string; needle: string; limit: number} |
  {view: 'counts'; generation: string; f: string; fmode: 'and' | 'or'};
type Answer = CatalogStats | CatalogResourcePage | CatalogNames | CatalogNamespaceListing | CatalogTagSuggestions | CatalogFilterCountResult | CatalogResourceDetail | CatalogTagMemberPage | CatalogResourceDefinition | CatalogAnnotationPage;
export type CatalogSearchResult = {generation: string; hits: CatalogNames['resolved']; stale: boolean; total?: number};
export type CatalogListItem = CatalogResourcePage['resources'][number] & {icon?: CatalogNames['resolved'][number]['icon']};
export type CatalogItemPage = Omit<CatalogResourcePage, 'resources'> & {items: CatalogListItem[]};

/** A pack/locale owner for bounded reads. Reload cancels the old session and drops its cache. */
export class CatalogResourceClient {
  private lifetime = new AbortController();
  private cache: CatalogRequestStore;
  private revision = 0;
  private listeners = new Set<() => void>();
  readonly scope: string;

  constructor(readonly pack: string, readonly locale: string) {
    this.scope = JSON.stringify([pack, locale]);
    this.cache = this.createCache();
  }

  private createCache(): CatalogRequestStore {
    return new CatalogRequestStore(catalogDefaultBudget, async (key, signal) => {
      const [, , request] = JSON.parse(key) as [string, string, Request];
      let answer: Answer;
      let generation: string | undefined;
      switch (request.view) {
        case 'stats': generation = request.generation; answer = await getCatalogStats(this.pack, generation, signal, this.locale); break;
        case 'page':
          generation = request.query.generation;
          answer = await queryCatalogResources(this.pack, {...request.query, locale: this.locale}, signal);
          break;
        case 'names':
          generation = request.generation;
          answer = await resolveCatalogNames(this.pack, {ids: request.ids, generation, locale: this.locale, kind: request.kind ?? 'item_model', registry: 'item'}, signal);
          {
            const expected=new Set(request.ids),actual=[...answer.resolved.map(row=>row.id),...answer.missing];
            if(answer.kind!==(request.kind??'item_model')||answer.registry!=='item'||actual.length!==expected.size||new Set(actual).size!==actual.length||actual.some(id=>!expected.has(id)))throw new Error('物品名称与请求范围不一致，请刷新后重试。');
          }
          break;
        case 'detail':
          generation = request.generation;
          answer = await getCatalogResourceDetail(this.pack, request.keyId, {generation, locale: this.locale}, signal);
          break;
        case 'definition':
          generation = request.generation;
          answer = await getCatalogResourceDefinition(this.pack,generation,request.keyId,signal);
          break;
        case 'annotations':
          generation=request.query.generation;
          answer=await getCatalogAnnotations(this.pack,request.query,signal);
          if(answer.keyId!==request.query.keyId||answer.view!==request.query.view||answer.limit!==(request.query.limit??20))throw new Error('物品详情与当前选择不一致，请刷新后重试。');
          break;
        case 'members':
          generation = request.query.generation;
          answer = await listCatalogTagMembers(this.pack, {...request.query, locale: this.locale}, signal);
          break;
        case 'namespaces':
          generation = request.generation;
          answer = await listCatalogNamespaces(this.pack, {generation, kind: 'item_model', registry: 'item', prefix: request.prefix, limit: request.limit}, signal);
          break;
        case 'tags':
          generation = request.generation;
          answer = await suggestCatalogTags(this.pack, {generation, registry: 'item', needle: request.needle, limit: request.limit}, signal);
          break;
        case 'counts':
          generation = request.generation;
          answer = await countCatalogFilters(this.pack, {generation, kind: 'item_model', registry: 'item', f: request.f, fmode: request.fmode}, signal);
          break;
      }
      if (generation && answer.generation !== generation) throw new CatalogGenerationConflict([generation, answer.generation]);
      return answer;
    });
  }

  private read<T>(request: Request, signal?: AbortSignal): Promise<T> {
    // JSON arrays preserve segment boundaries; sorted query keys merge equivalent reads.
    const canonical = request.view === 'page'
      ? {...request, query: Object.fromEntries(Object.entries(request.query).filter(([, v]) => v !== undefined).sort(([a], [b]) => a.localeCompare(b)))}
      : request;
    const key = JSON.stringify([this.pack, this.locale, canonical]);
    return this.cache.read<T>(key, {signal: signal ? AbortSignal.any([signal, this.lifetime.signal]) : this.lifetime.signal});
  }

  async search(text: string, limit: number, signal?: AbortSignal, withTotal = false): Promise<CatalogSearchResult> {
    if (!Number.isInteger(limit) || limit < 1 || limit > 200) throw new RangeError('Search limit must be 1–200');
    signal = signal ? AbortSignal.any([signal, this.lifetime.signal]) : this.lifetime.signal;
    const stats = await this.read<CatalogStats>({view: 'stats'}, signal);
    const page = await this.read<CatalogResourcePage>({view: 'page', query: {
      kind: 'item_model', registry: 'item', q: text.trim(), limit, generation: stats.generation, ...(withTotal ? {total: 1 as const} : {}),
    }}, signal);
    if (page.resources.length > limit) throw new Error('返回的物品数量超出请求范围，请刷新后重试。');
    if (withTotal && page.total === undefined) throw new Error('无法读取完整的匹配数量，请刷新后重试。');
    if (!page.resources.length) return {generation: page.generation, hits: [], stale: page.stale, total: page.total};
    const names = await this.read<CatalogNames>({view: 'names', generation: page.generation, ids: page.resources.map(row => row.id)}, signal);
    if (names.missing.length) throw new Error('部分物品信息无法读取，请刷新后重试。');
    return {generation: page.generation, hits: names.resolved, stale: page.stale || names.stale, total: page.total};
  }

  getTotals(signal?: AbortSignal, generation?: string): Promise<CatalogStats> {
    return this.read<CatalogStats>({view: 'stats', ...(generation ? {generation} : {})}, signal);
  }

  page(query: CatalogQuery & {generation: string}, signal?: AbortSignal): Promise<CatalogResourcePage> {
    if (!query.generation) return Promise.reject(new Error('内容尚未准备，请刷新后重试。'));
    return this.read({view: 'page', query}, signal);
  }

  detail(generation: string, keyId: string, signal?: AbortSignal): Promise<CatalogResourceDetail> {
    if (!generation) return Promise.reject(new Error('内容尚未准备，请刷新后重试。'));
    return this.read({view: 'detail', generation, keyId}, signal);
  }

  definition(generation: string,keyId: string,signal?: AbortSignal): Promise<CatalogResourceDefinition> {
    if(!generation)return Promise.reject(new Error('内容尚未准备，请刷新后重试。'));
    return this.read({view:'definition',generation,keyId},signal);
  }

  annotations(query:CatalogAnnotationQuery,signal?:AbortSignal):Promise<CatalogAnnotationPage>{
    if(!query.generation)return Promise.reject(new Error('内容尚未准备，请刷新后重试。'));
    return this.read<CatalogAnnotationPage>({view:'annotations',query},signal);
  }

  names(generation: string, ids: string[], kind = 'item_model', signal?: AbortSignal): Promise<CatalogNames> {
    if (!generation) return Promise.reject(new Error('内容尚未准备，请刷新后重试。'));
    if (!ids.length || ids.length > 200) throw new RangeError('Name batch must be 1–200');
    return this.read({view: 'names', generation, ids, kind}, signal);
  }

  tagMembers(query: CatalogTagMemberQuery & {generation: string}, signal?: AbortSignal): Promise<CatalogTagMemberPage> {
    if (!query.generation) return Promise.reject(new Error('内容尚未准备，请刷新后重试。'));
    return this.read({view: 'members', query}, signal);
  }

  async namespaceCount(ns: string, signal?: AbortSignal): Promise<number> {
    signal = signal ? AbortSignal.any([signal, this.lifetime.signal]) : this.lifetime.signal;
    const totals = await this.getTotals(signal);
    const page = await this.read<CatalogResourcePage>({view: 'page', query: {kind: 'item_model', registry: 'item', ns, generation: totals.generation, total: 1, limit: 1}}, signal);
    if (page.total === undefined) throw new Error('无法读取物品数量。');
    return page.total;
  }

  async filterCounts(f: string, fmode: 'and' | 'or', signal?: AbortSignal): Promise<CatalogFilterCountResult> {
    signal = signal ? AbortSignal.any([signal, this.lifetime.signal]) : this.lifetime.signal;
    const totals = await this.getTotals(signal);
    return this.read({view: 'counts', generation: totals.generation, f, fmode}, signal);
  }

  async suggestions(prefix: string, signal?: AbortSignal): Promise<{value: string; label: string}[]> {
    signal = signal ? AbortSignal.any([signal, this.lifetime.signal]) : this.lifetime.signal;
    const totals = await this.getTotals(signal);
    const out: {value: string; label: string}[] = [];
    if (!prefix || prefix.startsWith('@')) {
      const page = await this.read<CatalogNamespaceListing>({view: 'namespaces', generation: totals.generation, prefix: prefix.slice(1), limit: 12}, signal);
      out.push(...page.namespaces.map(n => ({value: `@${n.ns}`, label: `来源：${n.ns}（${n.count} 物品）`})));
    }
    if (!prefix || prefix.startsWith('#')) {
      const tags = await this.read<CatalogTagSuggestions>({view: 'tags', generation: totals.generation, needle: prefix.slice(1), limit: 20}, signal);
      out.push(...tags.tags.map(t => ({value: `#${t.id}`, label: `标签：${t.id}（${t.members} 物品）`})));
    }
    return out;
  }

  async itemPage(query: CatalogQuery & {generation: string}, signal?: AbortSignal, deferIcons = false): Promise<CatalogItemPage> {
    if (!query.generation) throw new Error('内容尚未准备，请刷新后重试。');
    signal = signal ? AbortSignal.any([signal, this.lifetime.signal]) : this.lifetime.signal;
    const page = await this.read<CatalogResourcePage>({view: 'page', query: {...query, kind: 'item_model', registry: 'item'}}, signal);
    if (page.resources.length > (query.limit ?? 50)) throw new Error('返回的物品数量超出请求范围，请刷新后重试。');
    // PagedItemList already has display names in the summaries. Its
    // viewport observer resolves icon states separately, after first paint.
    if (deferIcons) return {...page, items: page.resources};
    if (!page.resources.length) return {...page, items: []};
    const names = await this.read<CatalogNames>({view: 'names', generation: page.generation, ids: page.resources.map(row => row.id)}, signal);
    const resolved = new Map(names.resolved.map(row => [row.keyId, row]));
    const items = page.resources.map(row => {
      const name = resolved.get(row.keyId);
      if (!name || name.id !== row.id) throw new Error('部分物品信息无法读取，请刷新后重试。');
      return {...row, icon: name.icon};
    });
    return {...page, stale: page.stale || names.stale, items};
  }

  invalidate(): void {
    this.lifetime.abort();
    this.cache.evict();
    this.lifetime = new AbortController();
    this.cache = this.createCache();
    this.revision++;
    for (const listener of this.listeners) listener();
  }

  dispose(): void {
    this.lifetime.abort();
    this.cache.evict();
  }

  stats() { return this.cache.stats(); }

  getRevision = (): number => this.revision;
  subscribe = (listener: () => void): (() => void) => {
    this.listeners.add(listener);
    return () => { this.listeners.delete(listener); };
  };
}

export function publishedIconUrl(pack: string, generation: string, keyId: string): string {
  return `/api/packs/${encodeURIComponent(pack)}/catalog/resources/${encodeURIComponent(keyId)}/icon?${new URLSearchParams({generation})}`;
}

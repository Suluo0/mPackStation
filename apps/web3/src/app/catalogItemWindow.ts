import type {CatalogQuery, CatalogResourcePage, CatalogResourceSummary} from '../api/catalogQuery';
import {ApiError} from '../api/http';
import type {CatalogStats} from '../api/catalogMetadata';
import type {CatalogListItem} from './catalogResourceClient';

export const catalogWindowPageSize = 200;
export const catalogWindowMaxPages = 3;
export type CatalogWindowState<T = CatalogListItem> = {
  items: T[]; start: number; visibleStart: number; total: number; generation: string;
  totals: CatalogStats | null; hasPrevious: boolean; hasNext: boolean; retainedPages: number;
  loading: 'first' | 'last' | 'next' | 'previous' | 'locate' | null; error: string | null; errorCode?: string;
  stale: boolean; completeness: 'complete' | 'partial' | 'unresolved';
  position: 'first' | 'last' | null;
};
type ResourcePage<T> = Omit<CatalogResourcePage, 'resources'> & {items: T[]};
type Page<T> = {start: number; data: ResourcePage<T>};
type RecipeLocation = {position: number; atKey?: never} | {atKey: string; position?: never};
type Direction = NonNullable<CatalogWindowState['loading']>;
const empty = <T,>(): CatalogWindowState<T> => ({items: [], start: 0, visibleStart: 0, total: 0, generation: '', totals: null,
  hasPrevious: false, hasNext: false, retainedPages: 0, loading: null, error: null, stale: false, completeness: 'unresolved', position: null});
export type CatalogWindowReader<T = CatalogListItem> = {
  getTotals(signal?: AbortSignal): Promise<CatalogStats>;
  itemPage(query: CatalogQuery & {generation: string}, signal?: AbortSignal): Promise<ResourcePage<T>>;
};

/** Cursor window; retains at most three adjacent pages and never scans pages to seek the end. */
export class CatalogItemWindow<T extends CatalogResourceSummary = CatalogListItem> {
  private state = empty<T>();
  private pages: Page<T>[] = [];
  private listeners = new Set<() => void>();
  private lifetime = new AbortController();
  private epoch = 0;
  private pending: Promise<void> | null = null;
  private failed: Direction = 'first';
  private lastLocation?: RecipeLocation;

  constructor(private readonly reader: CatalogWindowReader<T>, private readonly query: CatalogQuery, private readonly pageSize = catalogWindowPageSize) {
    if (!Number.isInteger(pageSize) || pageSize < 1 || pageSize > 200) throw new RangeError('Page size must be 1–200');
  }
  getSnapshot = (): CatalogWindowState<T> => this.state;
  subscribe = (listener: () => void): (() => void) => {
    this.listeners.add(listener);
    return () => { this.listeners.delete(listener); };
  };
  private publish(next: CatalogWindowState<T>): void { this.state = next; for (const listener of this.listeners) listener(); }

  open(last = false): Promise<void> {
    const totals = this.state.totals;
    this.lifetime.abort();
    this.lifetime = new AbortController();
    this.epoch++;
    this.pages = [];
    this.pending = null;
    this.publish({...empty<T>(), totals});
    return this.run(last ? 'last' : 'first');
  }
  next = (): Promise<void> => this.more('next');
  previous = (): Promise<void> => this.more('previous');
  showNextPage = (): Promise<void> => this.showPage('next');
  showPreviousPage = (): Promise<void> => this.showPage('previous');
  retry = (): Promise<void> => {
    if (this.failed === 'locate' && this.lastLocation) return this.run('locate', this.lastLocation);
    if (this.failed === 'previous' || this.failed === 'next') return this.more(this.failed);
    return this.open(this.failed === 'last');
  };

  async itemByKey(atKey: string): Promise<T | undefined> {
    if (this.pending) await this.pending;
    if (this.lifetime.signal.aborted) return;
    const known = this.state.items.find(item => item.keyId === atKey);
    if (known) return known;
    await this.run('locate', {atKey});
    return this.state.items.find(item => item.keyId === atKey);
  }

  private showPage(direction: 'next' | 'previous'): Promise<void> {
    const at = this.pages.findIndex(page => page.start === this.state.visibleStart);
    const page = this.pages[at + (direction === 'next' ? 1 : -1)];
    if (at >= 0 && page) {
      this.publish({...this.state, visibleStart: page.start});
      return Promise.resolve();
    }
    return this.more(direction);
  }

  private more(direction: 'next' | 'previous'): Promise<void> {
    if (this.pending) return this.pending;
    if (this.lifetime.signal.aborted) return Promise.reject(this.lifetime.signal.reason);
    if (!(direction === 'next' ? this.state.hasNext : this.state.hasPrevious)) return Promise.resolve();
    return this.run(direction);
  }

  private run(direction: Direction, location?: RecipeLocation): Promise<void> {
    const epoch = this.epoch, signal = this.lifetime.signal;
    if (location) this.lastLocation = location;
    this.publish({...this.state, loading: direction, error: null, errorCode: undefined});
    const promise = (async () => {
      try {
        const totals = this.state.totals ?? await this.reader.getTotals(signal);
        if (signal.aborted || epoch !== this.epoch) return;
        const adjacent = direction === 'previous' ? this.pages[0] : this.pages[this.pages.length - 1];
        if ((direction === 'next' || direction === 'previous') && !adjacent) throw new Error('物品列表尚未加载。');
        const cursor = direction === 'next' ? adjacent?.data.nextCursor : direction === 'previous' ? adjacent?.data.previousCursor : undefined;
        const data = await this.reader.itemPage({...this.query, sort: this.query.sort ?? 'def', generation: totals.generation,
          cursor, seek: direction === 'last' ? 'last' : undefined, total: 1, limit: this.pageSize, ...location}, signal);
        if (signal.aborted || epoch !== this.epoch) return;
        if (data.generation !== totals.generation || data.total === undefined) throw new Error('物品列表已变化，请刷新后重试。');
        if (data.items.length > this.pageSize || (cursor && !data.items.length)) throw new Error('无法继续读取列表，请刷新后重试。');
        if (adjacent && data.total !== this.state.total) throw new Error('物品数量已变化，请刷新后重试。');
        if (location && (data.start === undefined || data.selectionIndex === undefined ||
          data.selectionIndex < data.start || data.selectionIndex >= data.start + data.items.length ||
          (location.position !== undefined && data.selectionIndex !== location.position) ||
          (location.atKey && data.items[data.selectionIndex - data.start]?.keyId !== location.atKey))) {
          throw new Error('该配方无法在当前目录版本中定位。');
        }
        const start = location ? data.start! : direction === 'last' ? data.total - data.items.length : direction === 'previous'
          ? adjacent!.start - data.items.length : direction === 'next' ? adjacent!.start + adjacent!.data.items.length : 0;
        const page = {start, data};
        const all = location ? [page] : direction === 'previous' ? [page, ...this.pages] : [...this.pages, page];
        const pages = direction === 'previous' ? all.slice(0, catalogWindowMaxPages) : all.slice(-catalogWindowMaxPages);
        const items = pages.flatMap(p => p.data.items);
        if (start < 0 || start + data.items.length > data.total || new Set(items.map(item => item.keyId)).size !== items.length) {
          throw new Error('物品分页出现不一致，请刷新后重试。');
        }
        this.pages = pages;
        this.publish({...this.state, items, start: pages[0].start, visibleStart: start, total: data.total, generation: data.generation, totals,
          hasPrevious: !!pages[0].data.previousCursor, hasNext: !!pages[pages.length - 1].data.nextCursor,
          retainedPages: pages.length, stale: pages.some(p => p.data.stale) || totals.stale, completeness: data.completeness,
          position: direction === 'first' || direction === 'last' ? direction : null});
      } catch (error) {
        if (!signal.aborted && epoch === this.epoch) {
          this.failed = direction;
          this.publish({...this.state, error: error instanceof Error ? error.message : String(error), errorCode: error instanceof ApiError ? error.code : undefined});
        }
        throw error;
      } finally {
        if (epoch === this.epoch) { this.pending = null; this.publish({...this.state, loading: null}); }
      }
    })();
    this.pending = promise;
    return promise;
  }

  /** Resolve a keyboard destination globally, rather than clamping to the loaded page. */
  async itemAt(index: number): Promise<T | undefined> {
    let epoch = this.epoch;
    if (this.pending) await this.pending;
    if (epoch !== this.epoch || this.lifetime.signal.aborted) return;
    index = Math.min(this.state.total - 1, Math.max(0, index));
    if (index < 0) return;
    if ((index === 0 && this.state.start > 0) || (index === this.state.total - 1 && index >= this.state.start + this.state.items.length)) {
      const seek = this.open(index !== 0);
      epoch = this.epoch;
      await seek;
    }
    else if (this.query.relatedTo && (index < this.state.start - this.pageSize ||
      index >= this.state.start + this.state.items.length + this.pageSize)) {
      await this.run('locate', {position: index});
    } else {
      while (index < this.state.start || index >= this.state.start + this.state.items.length) {
        const before = this.state.start;
        const count = this.state.items.length;
        await (index < before ? this.previous() : this.next());
        if (epoch !== this.epoch || this.lifetime.signal.aborted) return;
        if (before === this.state.start && count === this.state.items.length) throw new Error('无法定位到下一段物品。');
      }
    }
    if (epoch !== this.epoch || this.lifetime.signal.aborted) return;
    return this.state.items[index - this.state.start];
  }

  dispose(): void { this.epoch++; this.lifetime.abort(); this.pending = null; this.pages = []; this.publish(empty<T>()); }
}

export type CatalogCacheScope = { pack: string; generation: string; locale: string; view: string; parts?: Record<string, string | number | undefined> };

/* Length-prefixing every segment keeps a pack name that contains the separator from
   forging a key that belongs to another pack, locale or view. */
const segment = (value: string) => `${value.length}:${value}`;

/**
 * Build the cache key for one bounded catalog read. The key carries pack, the
 * generation the caller already displays, locale and the view plus its complete
 * pagination/filter parts, so two reads that differ in anything the server answers
 * with can never share an entry.
 */
export function catalogCacheKey(scope: CatalogCacheScope): string {
  const parts = Object.entries(scope.parts ?? {})
    .filter(([, value]) => value !== undefined && value !== '')
    .sort(([left], [right]) => (left < right ? -1 : left > right ? 1 : 0))
    .map(([key, value]) => segment(`${key}=${value}`))
    .join('|');
  return [segment(scope.pack), segment(scope.generation), segment(scope.locale), segment(scope.view), segment(parts)].join('|');
}

/** A read whose scope moved on while it was in flight; its answer must not land. */
export class CatalogStaleError extends Error {
  constructor(public readonly scope: string) {
    super('请求所属范围已改变，本次响应已丢弃。');
    this.name = 'CatalogStaleError';
  }
}

/** Every waiter released the read, so the underlying request is cancelled. */
export class CatalogReleasedError extends Error {
  constructor() {
    super('没有订阅者仍在等待本次读取。');
    this.name = 'CatalogReleasedError';
  }
}

/** Two reads in one group answered with different generations after the pinned retry. */
export class CatalogGenerationConflict extends Error {
  constructor(public readonly observed: string[]) {
    super('目录版本在一次加载内发生变化，已按同一版本重读仍不一致。');
    this.name = 'CatalogGenerationConflict';
  }
}

/** maxBytes measures UTF-8 string/JSON payload size, not JavaScript heap usage. */
export type CatalogBudget = { maxEntries: number; maxBytes: number; ttlMs: number };

/* Defaults are derived from the shipped server budgets rather than guessed: a page
   answers at most 200 rows and a batch name read at most 200 ids, so one entry is in
   the tens of kilobytes. 240 entries would already exceed 8MiB, which makes the byte
   budget the one that binds and keeps the entry cap as a fan-out guard only. A
   generation-pinned entry never changes. Expired entries are pruned on cache
   activity; owners evict on scope teardown. These limits bound retained payload,
   not the browser process or the expanded JavaScript object heap. */
export const catalogDefaultBudget: CatalogBudget = {maxEntries: 240, maxBytes: 8 * 1024 * 1024, ttlMs: 600000};

export type CatalogReadOptions = { scope?: string; signal?: AbortSignal };
export type CatalogResult<T> = { state: 'pending' } | { state: 'value'; value: T } | { state: 'error'; error: unknown };

type Entry = { value: unknown; bytes: number; storedAt: number };
type Flight = { controller: AbortController; waiters: number; cancelled: boolean; promise: Promise<unknown> };

/**
 * One place that merges identical concurrent reads, cancels what nobody waits for
 * any more, refuses answers that came from a superseded scope, and bounds the cache
 * by entries, bytes and age at the same time. It is deliberately framework-free: a
 * React binding can subscribe to it without the cache depending on React.
 */
export class CatalogRequestStore {
  private readonly cache = new Map<string, Entry>();
  private readonly flights = new Map<string, Flight>();
  private readonly scopeSeq = new Map<string, number>();
  private cached = 0;
  private readonly clock: () => number;
  private readonly measure: (value: unknown) => number;

  constructor(
    private readonly budget: CatalogBudget,
    private readonly load: (key: string, signal: AbortSignal) => Promise<unknown>,
    options: { now?: () => number; measure?: (value: unknown) => number } = {},
  ) {
    if (!Number.isInteger(budget.maxEntries) || budget.maxEntries < 1) throw new Error('maxEntries must be a positive integer');
    if (!Number.isFinite(budget.maxBytes) || budget.maxBytes < 0) throw new Error('maxBytes must be a non-negative number');
    if (!Number.isFinite(budget.ttlMs) || budget.ttlMs < 0) throw new Error('ttlMs must be a non-negative number');
    this.clock = options.now ?? ((): number => Date.now());
    const encoder = new TextEncoder();
    this.measure = options.measure ?? ((value: unknown): number => {
      const serialized = typeof value === 'string' ? value : JSON.stringify(value);
      if (serialized === undefined) throw new TypeError('Catalog cache values must be JSON serializable');
      return encoder.encode(serialized).byteLength;
    });
  }

  /** Everything the budgets currently hold, exposed so a caller can log pressure. */
  stats(): { entries: number; bytes: number; inFlight: number } {
    this.pruneExpired();
    return {entries: this.cache.size, bytes: this.cached, inFlight: this.flights.size};
  }

  /** Number of waiters on one key; zero after every release, including cancelled ones. */
  waiters(key: string): number {
    return this.flights.get(key)?.waiters ?? 0;
  }

  /**
   * Mark a scope as superseded: late answers started under it are refused to their
   * callers. The transport is not cancelled here, because the same key may have a
   * subscriber that does not care about this scope; that request is cancelled by the
   * last waiter leaving instead, which is the only point where nobody needs it.
   */
  bumpScope(scope: string): void {
    this.scopeSeq.set(scope, (this.scopeSeq.get(scope) ?? 0) + 1);
  }

  /** Drop cached answers without cancelling anything in flight. */
  evict(prefix = ''): void {
    for (const key of [...this.cache.keys()]) if (key.startsWith(prefix)) this.drop(key);
  }

  private drop(key: string): void {
    const entry = this.cache.get(key);
    if (!entry) return;
    this.cache.delete(key);
    this.cached -= entry.bytes;
  }

  private fresh(key: string): Entry | undefined {
    this.pruneExpired();
    const entry = this.cache.get(key);
    if (!entry) return undefined;
    if (this.clock() - entry.storedAt >= this.budget.ttlMs) {
      this.drop(key);
      return undefined;
    }
    // Re-inserting on a hit is what makes the eviction order recency rather than age.
    this.cache.delete(key);
    this.cache.set(key, entry);
    return entry;
  }

  private remember(key: string, value: unknown): void {
    this.pruneExpired();
    const bytes = this.measure(value);
    if (!Number.isFinite(bytes) || bytes < 0) throw new TypeError('Cache measurement must be a finite non-negative byte count');
    this.drop(key);
    // A single answer larger than the whole byte budget is still returned to its
    // caller; it is only never kept, because caching it would evict everything else.
    if (bytes > this.budget.maxBytes) return;
    this.cache.set(key, {value, bytes, storedAt: this.clock()});
    this.cached += bytes;
    this.trim(key);
  }

  private pruneExpired(): void {
    const now = this.clock();
    for (const [key, entry] of this.cache) {
      if (now - entry.storedAt >= this.budget.ttlMs) this.drop(key);
    }
  }

  private trim(justStored: string): void {
    const oldest = (): string | undefined => {
      for (const key of this.cache.keys()) if (key !== justStored) return key;
      return undefined;
    };
    while (this.cache.size > this.budget.maxEntries) {
      const key = oldest();
      if (key === undefined) break;
      this.drop(key);
    }
    while (this.cached > this.budget.maxBytes) {
      const key = oldest();
      if (key === undefined) break;
      this.drop(key);
    }
  }

  private start(key: string): Flight {
    const flight: Flight = {controller: new AbortController(), waiters: 0, cancelled: false, promise: Promise.resolve(undefined)};
    // A rejected shared promise must count as handled even when the last waiter has
    // already been released, otherwise an aborted load would crash the process.
    flight.promise = (async (): Promise<unknown> => {
      try {
        const value = await this.load(key, flight.controller.signal);
        // An answer to a request we already told the transport to stop may be a
        // truncated body, and nobody is left who asked for it, so it is never kept.
        if (!flight.cancelled) this.remember(key, value);
        return value;
      } finally {
        if (this.flights.get(key) === flight) this.flights.delete(key);
      }
    })();
    flight.promise.catch(() => undefined);
    this.flights.set(key, flight);
    return flight;
  }

  private abortReason(signal: AbortSignal): Error {
    return signal.reason instanceof Error ? signal.reason : new DOMException('Aborted', 'AbortError');
  }

  /** Race the shared answer against this caller's own cancellation, then detach. */
  private wait(flight: Flight, signal?: AbortSignal): Promise<unknown> {
    if (!signal) return flight.promise;
    return new Promise((resolve, reject) => {
      const stop = (): void => reject(this.abortReason(signal));
      if (signal.aborted) {
        stop();
        return;
      }
      signal.addEventListener('abort', stop, {once: true});
      const detach = (): void => signal.removeEventListener('abort', stop);
      flight.promise.then((value) => {
        detach();
        resolve(value);
      }, (error: unknown) => {
        detach();
        reject(error);
      });
    });
  }

  /**
   * Read one key, merging with any in-flight read of the same key. The underlying
   * request is only cancelled when the last waiter is gone, so one component
   * unmounting cannot take the answer away from the others.
   */
  async read<T>(key: string, options: CatalogReadOptions = {}): Promise<T> {
    if (options.signal?.aborted) throw this.abortReason(options.signal);
    const scope = options.scope ?? '';
    const seq = this.scopeSeq.get(scope) ?? 0;
    const hit = this.fresh(key);
    if (hit) return hit.value as T;
    const flight = this.flights.get(key) ?? this.start(key);
    flight.waiters += 1;
    try {
      const value = (await this.wait(flight, options.signal)) as T;
      // A caller whose own scope moved on must not paint this answer, even though the
      // shared request kept running for anybody who still wants it.
      if ((this.scopeSeq.get(scope) ?? 0) !== seq) throw new CatalogStaleError(scope);
      return value;
    } finally {
      flight.waiters -= 1;
      if (flight.waiters === 0 && this.flights.get(key) === flight) {
        this.flights.delete(key);
        flight.cancelled = true;
        flight.controller.abort(new CatalogReleasedError());
      }
    }
  }

  /**
   * Load several keys that will be displayed together. If they observe different
   * generations, every key is re-read pinned to the generation observed last, and a
   * second disagreement is reported instead of splicing two versions into one screen.
   */
  async readGroup<T>(
    keys: string[],
    pin: (key: string, generation: string) => string,
    generationOf: (value: T) => string,
    options: CatalogReadOptions = {},
  ): Promise<{generation: string; values: T[]}> {
    const values = await Promise.all(keys.map((key) => this.read<T>(key, options)));
    const seen = (rows: T[]): string[] => [...new Set(rows.map(generationOf))];
    const before = seen(values);
    if (before.length <= 1) return {generation: before[0] ?? '', values};
    // The last answer reflects the catalog that finished publishing, so every key is
    // asked again under that one generation rather than showing a spliced screen.
    const generation = before[before.length - 1];
    const retried = await Promise.all(keys.map((key) => this.read<T>(pin(key, generation), options)));
    const after = seen(retried);
    if (after.length > 1) throw new CatalogGenerationConflict(after);
    return {generation, values: retried};
  }

  /**
   * Deliver one key to a caller that cannot await it. The returned function releases
   * the subscription and cancels the request when nobody else is waiting; a cached
   * answer is delivered synchronously so a re-render does not flash a pending state.
   */
  observe<T>(key: string, listener: (result: CatalogResult<T>) => void, options: CatalogReadOptions = {}): () => void {
    let open = true;
    const release = new AbortController();
    const forward = (result: CatalogResult<T>): void => {
      if (open) listener(result);
    };
    const hit = this.fresh(key);
    if (hit) {
      forward({state: 'value', value: hit.value as T});
      return (): void => {
        open = false;
      };
    }
    // Zero results arrive through the same value channel as any other answer, so a
    // caller never reads an empty page as "still loading" or as "failed".
    forward({state: 'pending'});
    void this.read<T>(key, {...options, signal: chainSignals(options.signal, release)}).then(
      (value) => forward({state: 'value', value}),
      (error) => forward({state: 'error', error}),
    );
    return (): void => {
      open = false;
      release.abort(new CatalogReleasedError());
    };
  }
}

/** Make the store's own controller follow an outer signal, so cancelling the caller
    also releases this subscription's waiter slot. The listener is one-shot and drops
    itself when the outer signal fires. */
function chainSignals(outer: AbortSignal | undefined, inner: AbortController): AbortSignal {
  if (!outer) return inner.signal;
  if (outer.aborted) return outer;
  outer.addEventListener('abort', () => inner.abort(outer.reason), {once: true});
  return inner.signal;
}

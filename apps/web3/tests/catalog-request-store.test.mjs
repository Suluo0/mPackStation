import test from 'node:test';
import assert from 'node:assert/strict';
import {build} from 'esbuild';

const appRoot = new URL('../', import.meta.url).pathname.replace(/^\/(\w:)/, '$1');
const compiled = await build({entryPoints: [`${appRoot}src/app/catalogRequestStore.ts`], bundle: true, write: false, platform: 'node', format: 'esm'});
const store = await import(`data:text/javascript;base64,${Buffer.from(compiled.outputFiles[0].text).toString('base64')}`);
const {CatalogRequestStore, catalogCacheKey, CatalogStaleError, CatalogReleasedError, CatalogGenerationConflict, catalogDefaultBudget} = store;

const key = (over = {}) => catalogCacheKey({pack: 'pack-1', generation: 'gen-1', locale: 'zh_cn', view: 'resources', ...over});
const deferred = () => {
  let resolve, reject;
  const promise = new Promise((res, rej) => {
    resolve = res;
    reject = rej;
  });
  return {promise, resolve, reject};
};
const settle = async () => {
  for (let i = 0; i < 3; i++) await new Promise((resolve) => setImmediate(resolve));
};

test('default budget counts UTF-8 payload bytes for strings and JSON objects', async () => {
  for (const value of ['汉汉', {name: '竹门😀'}]) {
    let calls = 0;
    const size = Buffer.byteLength(typeof value === 'string' ? value : JSON.stringify(value), 'utf8');
    const cache = new CatalogRequestStore({maxEntries: 4, maxBytes: size - 1, ttlMs: 60000}, async () => {
      calls++;
      return value;
    });
    assert.deepEqual(await cache.read(key()), value);
    assert.equal(cache.stats().bytes, 0, 'oversized Unicode payload must not be retained');
    await cache.read(key());
    assert.equal(calls, 2);
    const exact = new CatalogRequestStore({maxEntries: 4, maxBytes: size, ttlMs: 60000}, async () => value);
    await exact.read(key());
    assert.equal(exact.stats().bytes, size, 'exact boundary accepts the measured payload');
  }
});

test('activity prunes all expired entries, including keys nobody reads again', async () => {
  let now = 0;
  const cache = new CatalogRequestStore({maxEntries: 4, maxBytes: 1000, ttlMs: 10}, async () => '汉', {now: () => now});
  await cache.read(key({view: 'old'}));
  now = 11;
  assert.deepEqual(cache.stats(), {entries: 0, bytes: 0, inFlight: 0});
  await cache.read(key({view: 'new'}));
  assert.deepEqual(cache.stats(), {entries: 1, bytes: 3, inFlight: 0});
});

test('a cache key separates every part the server answers differently', () => {
  const base = key();
  assert.notEqual(base, key({pack: 'pack-2'}));
  assert.notEqual(base, key({generation: 'gen-2'}));
  assert.notEqual(base, key({locale: 'en_us'}));
  assert.notEqual(base, key({view: 'names'}));
  assert.notEqual(base, key({parts: {limit: 50}}));
  assert.equal(key({parts: {limit: 50, cursor: 'c1'}}), key({parts: {cursor: 'c1', limit: 50}}), 'part order must not change the key');
  assert.notEqual(key({parts: {limit: 50}}), key({parts: {limit: 51}}));
  // A pack name is user-chosen, so it must not splice a separator and borrow the
  // cached answer of another pack, generation or view.
  assert.notEqual(key({pack: 'p|2:xx|1:gen-2'}), key({pack: 'p', generation: 'xx|1:gen-2'}));
  assert.notEqual(key({parts: {a: '1', b: '2'}}), key({parts: {ab: '12'}}));
});

test('concurrent reads of one key merge and a settled key is served from cache', async () => {
  const gate = deferred();
  const asked = [];
  // Bytes are counted by an injected constant so a budget assertion states one exact
  // number instead of depending on how a fixture happens to serialise.
  const cache = new CatalogRequestStore({maxEntries: 4, maxBytes: 4096, ttlMs: 60000}, (k) => {
    asked.push(k);
    return gate.promise;
  }, {measure: () => 7});
  const three = Promise.all([cache.read(key()), cache.read(key()), cache.read(key())]);
  assert.equal(asked.length, 1, 'three concurrent readers start one request');
  assert.equal(cache.stats().inFlight, 1, 'the shared request still occupies its slot while unresolved');
  gate.resolve({members: []});
  assert.deepEqual(await three, Array(3).fill({members: []}));
  assert.deepEqual(cache.stats(), {entries: 1, bytes: 7, inFlight: 0});
  assert.deepEqual(await cache.read(key()), {members: []});
  assert.equal(asked.length, 1, 'a cached key is not re-requested');
});

test('one caller cancelling does not take the answer away from the others', async () => {
  const gate = deferred();
  let abortReason;
  const cache = new CatalogRequestStore({maxEntries: 4, maxBytes: 4096, ttlMs: 60000}, (_key, signal) => {
    signal.addEventListener('abort', () => {
      abortReason = signal.reason;
    }, {once: true});
    return gate.promise;
  });
  const controller = new AbortController();
  const first = cache.read(key(), {signal: controller.signal});
  const second = cache.read(key());
  controller.abort(new DOMException('gone', 'AbortError'));
  await assert.rejects(first, (error) => error.name === 'AbortError');
  assert.equal(abortReason, undefined, 'a shared request stays alive while somebody still waits for it');
  gate.resolve({generation: 'gen-1'});
  assert.deepEqual(await second, {generation: 'gen-1'});
  assert.equal(cache.stats().inFlight, 0);
});

test('the last waiter leaving cancels the request and frees the in-flight slot', async () => {
  const gate = deferred();
  let reason;
  const cache = new CatalogRequestStore({maxEntries: 4, maxBytes: 4096, ttlMs: 60000}, (_key, signal) => {
    signal.addEventListener('abort', () => {
      reason = signal.reason;
    }, {once: true});
    return gate.promise;
  });
  const a = new AbortController();
  const b = new AbortController();
  const first = cache.read(key(), {signal: a.signal});
  const second = cache.read(key(), {signal: b.signal});
  assert.equal(cache.waiters(key()), 2);
  a.abort(new DOMException('x', 'AbortError'));
  await assert.rejects(first);
  assert.equal(reason, undefined, 'one of two waiters is not a reason to cancel');
  b.abort(new DOMException('y', 'AbortError'));
  await assert.rejects(second);
  assert.ok(reason instanceof CatalogReleasedError, 'the shared request is cancelled once nobody waits');
  assert.equal(cache.stats().inFlight, 0, 'a cancelled read must not hold the slot forever');
  gate.resolve({late: true});
  await settle();
  assert.deepEqual(cache.stats(), {entries: 0, bytes: 0, inFlight: 0}, 'an answer nobody asked for is not cached');
});

test('a failed load is not cached and frees its slot', async () => {
  let calls = 0;
  const cache = new CatalogRequestStore({maxEntries: 4, maxBytes: 4096, ttlMs: 60000}, async () => {
    calls++;
    throw new Error('413 catalog_query_too_large');
  });
  const both = await Promise.allSettled([cache.read(key()), cache.read(key())]);
  assert.deepEqual(both.map((row) => row.status), ['rejected', 'rejected']);
  assert.equal(calls, 1, 'both waiters share one failing request');
  assert.deepEqual(cache.stats(), {entries: 0, bytes: 0, inFlight: 0});
  await assert.rejects(cache.read(key()), /413/);
  assert.equal(calls, 2, 'a retry really asks again instead of replaying a cached failure');
});

test('a superseded scope refuses its late answer while other readers keep theirs', async () => {
  const gate = deferred();
  const cache = new CatalogRequestStore({maxEntries: 4, maxBytes: 4096, ttlMs: 60000}, () => gate.promise, {measure: () => 5});
  const scope = 'pack-1|zh_cn';
  const stale = cache.read(key(), {scope});
  // This reader never names a scope, so the moving of pack-1|zh_cn is not its problem.
  const other = cache.read(key());
  cache.bumpScope(scope);
  gate.resolve({generation: 'gen-2'});
  await assert.rejects(stale, (error) => error instanceof CatalogStaleError && error.scope === scope);
  assert.deepEqual(await other, {generation: 'gen-2'});
  assert.deepEqual(cache.stats(), {entries: 1, bytes: 5, inFlight: 0});
  assert.equal(cache.waiters(key()), 0, 'a scope bump leaves no waiter behind');
});

test('an entry over the entry budget evicts the least recently used answer', async () => {
  const asked = [];
  const cache = new CatalogRequestStore({maxEntries: 2, maxBytes: 1_000_000, ttlMs: 60000}, async (k) => {
    asked.push(k);
    return {k};
  }, {measure: () => 3});
  await cache.read(key({view: 'a'}));
  await cache.read(key({view: 'b'}));
  await cache.read(key({view: 'a'}));
  assert.equal(asked.length, 2, 'touching a keeps it, so the eviction order is recency not age');
  await cache.read(key({view: 'c'}));
  assert.deepEqual(cache.stats(), {entries: 2, bytes: 6, inFlight: 0});
  await cache.read(key({view: 'b'}));
  assert.equal(asked.length, 4, 'the untouched answer is the one that left the cache');
  assert.deepEqual(asked, [key({view: 'a'}), key({view: 'b'}), key({view: 'c'}), key({view: 'b'})]);
});

test('the byte budget binds before the entry budget and an oversized answer is only returned', async () => {
  const asked = [];
  const cache = new CatalogRequestStore({maxEntries: 50, maxBytes: 25, ttlMs: 60000}, async (k) => {
    asked.push(k);
    return {k};
  }, {measure: () => 10});
  await cache.read(key({view: 'a'}));
  await cache.read(key({view: 'b'}));
  assert.deepEqual(cache.stats(), {entries: 2, bytes: 20, inFlight: 0});
  const value = await cache.read(key({view: 'c'}));
  assert.deepEqual(value, {k: key({view: 'c'})}, 'the answer still reaches its caller');
  assert.deepEqual(cache.stats(), {entries: 2, bytes: 20, inFlight: 0}, 'the oldest of three no longer fits');
  await cache.read(key({view: 'a'}));
  assert.equal(asked.length, 4, 'the page that was pushed out by the byte budget is re-read');
  let calls = 0;
  const huge = new CatalogRequestStore({maxEntries: 50, maxBytes: 5, ttlMs: 60000}, async () => {
    calls++;
    return {k: 'x'};
  }, {measure: () => 10});
  assert.deepEqual(await huge.read(key({view: 'z'})), {k: 'x'}, 'the oversized answer still reaches its caller');
  assert.deepEqual(await huge.read(key({view: 'z'})), {k: 'x'});
  assert.equal(calls, 2, 'a single value larger than the whole byte budget is never kept');
  assert.deepEqual(huge.stats(), {entries: 0, bytes: 0, inFlight: 0});
});

test('age expires an answer even when the entry count never moved', async () => {
  let clock = 1000;
  let calls = 0;
  const cache = new CatalogRequestStore({maxEntries: 8, maxBytes: 1_000_000, ttlMs: 500}, async () => ({n: ++calls}), {now: () => clock, measure: () => 4});
  assert.deepEqual(await cache.read(key()), {n: 1});
  clock += 499;
  assert.deepEqual(await cache.read(key()), {n: 1}, 'still inside the age budget');
  clock += 2;
  assert.deepEqual(await cache.read(key()), {n: 2}, 'past the age budget the answer is re-read');
  assert.deepEqual(cache.stats(), {entries: 1, bytes: 4, inFlight: 0});
});

test('evict drops cached answers by scope prefix and leaves running requests alone', async () => {
  const gate = deferred();
  const cold = key();
  const running = key({view: 'names'});
  const cache = new CatalogRequestStore({maxEntries: 8, maxBytes: 4096, ttlMs: 60000}, (k) => (k === cold ? Promise.resolve({generation: 'gen-1'}) : gate.promise), {measure: () => 6});
  assert.deepEqual(await cache.read(cold), {generation: 'gen-1'});
  assert.deepEqual(cache.stats(), {entries: 1, bytes: 6, inFlight: 0});
  const pending = cache.read(running);
  cache.evict(cold);
  assert.deepEqual(cache.stats(), {entries: 0, bytes: 0, inFlight: 1}, 'a rebuild invalidates answers without cancelling the read in flight');
  gate.resolve({generation: 'gen-2'});
  assert.deepEqual(await pending, {generation: 'gen-2'});
  assert.deepEqual(cache.stats(), {entries: 1, bytes: 6, inFlight: 0}, 'the answer that was already running is still worth keeping');
});

test('observe keeps pending apart from an empty result', async () => {
  const gate = deferred();
  const cache = new CatalogRequestStore({maxEntries: 4, maxBytes: 4096, ttlMs: 60000}, () => gate.promise);
  const seen = [];
  const release = cache.observe(key(), (result) => seen.push(result));
  assert.deepEqual(seen, [{state: 'pending'}], 'a cold read announces pending before anything else');
  gate.resolve({members: [], total: 0});
  await settle();
  assert.equal(seen.length, 2);
  assert.equal(seen[1].state, 'value');
  assert.deepEqual(seen[1].value, {members: [], total: 0}, 'zero results arrive as a value, not as pending or an error');
  release();
  const warm = [];
  cache.observe(key(), (result) => warm.push(result));
  assert.deepEqual(warm, [{state: 'value', value: {members: [], total: 0}}], 'a cached answer never flashes pending');
});

test('observe delivers errors and releases its slot on unsubscribe', async () => {
  const gate = deferred();
  let aborted = false;
  const cache = new CatalogRequestStore({maxEntries: 4, maxBytes: 4096, ttlMs: 60000}, (_key, signal) => {
    signal.addEventListener('abort', () => {
      aborted = true;
    }, {once: true});
    return gate.promise;
  });
  const first = [];
  const second = [];
  const releaseFirst = cache.observe(key(), (result) => first.push(result.state));
  cache.observe(key(), (result) => second.push(result.state));
  releaseFirst();
  assert.equal(aborted, false, 'the remaining subscriber keeps the shared request alive');
  assert.deepEqual(first, ['pending'], 'a released subscriber is never handed a late answer');
  gate.resolve({generation: 'gen-1'});
  await settle();
  assert.deepEqual(second, ['pending', 'value']);
  assert.equal(cache.stats().inFlight, 0);
  const failing = new CatalogRequestStore({maxEntries: 4, maxBytes: 4096, ttlMs: 60000}, async () => {
    throw new Error('409 catalog_not_built');
  });
  const states = [];
  failing.observe(key({view: 'names'}), (result) => states.push(result.state));
  await settle();
  assert.deepEqual(states, ['pending', 'error']);
});

test('a group that observed two generations is re-read pinned to one and never spliced', async () => {
  const asked = [];
  const cache = new CatalogRequestStore({maxEntries: 20, maxBytes: 100_000, ttlMs: 60000}, async (k) => {
    asked.push(k);
    if (k.includes('|pin:')) return {generation: 'gen-2'};
    return {generation: k.includes('demo:a') ? 'gen-1' : 'gen-2'};
  });
  const cold = (id) => key({parts: {target: id}});
  const pin = (k, generation) => `${k}|pin:${generation}`;
  const group = await cache.readGroup([cold('demo:a'), cold('demo:b')], pin, (value) => value.generation);
  assert.equal(group.generation, 'gen-2');
  assert.deepEqual(group.values, [{generation: 'gen-2'}, {generation: 'gen-2'}]);
  assert.deepEqual(asked, [cold('demo:a'), cold('demo:b'), pin(cold('demo:a'), 'gen-2'), pin(cold('demo:b'), 'gen-2')]);
});

test('a group that agrees on one generation is read exactly once per key', async () => {
  const asked = [];
  const cache = new CatalogRequestStore({maxEntries: 20, maxBytes: 100_000, ttlMs: 60000}, async (k) => {
    asked.push(k);
    return {generation: 'gen-7', items: []};
  });
  const group = await cache.readGroup([key({view: 'a'}), key({view: 'b'})], (k, g) => `${k}|pin:${g}`, (value) => value.generation);
  assert.equal(group.generation, 'gen-7');
  assert.equal(asked.length, 2, 'no retry happens when the versions already match');
});

test('a group that stays inconsistent reports a conflict instead of mixing versions', async () => {
  const cache = new CatalogRequestStore({maxEntries: 20, maxBytes: 100_000, ttlMs: 60000}, async (k) => {
    const pinned = k.includes('|pin:');
    if (k.includes('demo:a')) return {generation: pinned ? 'gen-2' : 'gen-1'};
    return {generation: pinned ? 'gen-3' : 'gen-2'};
  });
  const cold = (id) => key({parts: {target: id}});
  await assert.rejects(
    cache.readGroup([cold('demo:a'), cold('demo:b')], (k, generation) => `${k}|pin:${generation}`, (value) => value.generation),
    (error) => error instanceof CatalogGenerationConflict && error.observed.length === 2,
  );
});

test('the shipped budget is the documented one and nonsense is refused', () => {
  assert.deepEqual(catalogDefaultBudget, {maxEntries: 240, maxBytes: 8 * 1024 * 1024, ttlMs: 600000});
  assert.throws(() => new CatalogRequestStore({maxEntries: 0, maxBytes: 10, ttlMs: 10}, async () => 1), /positive integer/);
  assert.throws(() => new CatalogRequestStore({maxEntries: 2, maxBytes: -1, ttlMs: 10}, async () => 1), /non-negative/);
  assert.throws(() => new CatalogRequestStore({maxEntries: 2, maxBytes: 10, ttlMs: Number.NaN}, async () => 1), /non-negative/);
});

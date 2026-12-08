import test from 'node:test';
import assert from 'node:assert/strict';
import {build} from 'esbuild';

const root = new URL('../', import.meta.url).pathname.replace(/^\/(\w:)/, '$1');
const compiled = await build({entryPoints: [`${root}src/app/catalogItemWindow.ts`], bundle: true, write: false, platform: 'node', format: 'esm'});
const {CatalogItemWindow, catalogWindowPageSize, catalogWindowMaxPages} = await import(`data:text/javascript;base64,${Buffer.from(compiled.outputFiles[0].text).toString('base64')}`);
const icon = {status: 'none', mime: '', width: 0, height: 0, rendererVersion: '', inputSha256: '', reason: ''};
const row = n => ({keyId: `key-${n}`, id: `mc:item_${n}`, displayName: `物品${n}`, icon});
const deferred = () => { let resolve; const promise = new Promise(r => { resolve = r; }); return {promise, resolve}; };
function fixture(count = 2517) {
  const calls = [];
  const totals = {generation: 'g1', items: count + 100, recipes: 8000, craftableItems: 1200, stale: false, completeness: 'complete'};
  const page = query => {
    let start = query.seek === 'last' ? Math.max(0, count - query.limit) : 0;
    let length = query.limit;
    const selectionIndex = query.position ?? (query.atKey ? Number(query.atKey.replace(/^key-/, '')) : undefined);
    if (selectionIndex !== undefined) {
      if (!Number.isInteger(selectionIndex) || selectionIndex >= count) throw new Error('No such recipe key in this published generation');
      start = selectionIndex - selectionIndex % query.limit;
    }
    if (query.cursor) {
      const [direction, anchor] = query.cursor.split(':');
      const at = Number(anchor);
      start = direction === 'next' ? at : Math.max(0, at - query.limit);
      if (direction === 'previous') length = at - start;
    }
    const end = Math.min(count, start + length);
    return {generation: 'g1', stale: false, completeness: 'complete', locale: 'zh_cn', total: count,
      ...(selectionIndex === undefined ? {} : {start, selectionIndex}),
      nextCursor: end < count ? `next:${end}` : '', previousCursor: start > 0 ? `previous:${start}` : '',
      items: Array.from({length: end - start}, (_, i) => row(start + i))};
  };
  const reader = {getTotals: async signal => { calls.push({type: 'stats', signal}); return totals; },
    itemPage: async (query, signal) => { calls.push({type: 'page', query, signal}); return page(query); }};
  return {calls, reader, page, totals};
}
const assertBounded = window => {
  const s = window.getSnapshot();
  assert.ok(s.retainedPages <= catalogWindowMaxPages);
  assert.ok(s.items.length <= catalogWindowPageSize * catalogWindowMaxPages);
  assert.equal(new Set(s.items.map(r => r.keyId)).size, s.items.length);
  assert.deepEqual(s.items.map(r => r.id), Array.from({length: s.items.length}, (_, i) => row(s.start + i).id));
};

test('the common window supports small recipe pages and pins first/end navigation to its opened generation', async () => {
  const f = fixture(50017);
  const window = new CatalogItemWindow(f.reader, {kind: 'recipe', role: 'input', relatedTo: 'mc:item_1'}, 20);
  await window.open();
  await window.next(); await window.next(); await window.next();
  assert.equal(window.getSnapshot().items.length, 60);
  assert.equal(window.getSnapshot().retainedPages, 3);
  const pageReads = f.calls.filter(call => call.type === 'page').length;
  await window.showPreviousPage();
  assert.equal(window.getSnapshot().visibleStart, 40);
  await window.showNextPage();
  assert.equal(window.getSnapshot().visibleStart, 60);
  assert.equal(f.calls.filter(call => call.type === 'page').length, pageReads, 'retained pages are navigable without asking for earlier window edges');
  const before = f.calls.filter(call => call.type === 'page').length;
  const last = await window.itemAt(50016);
  assert.equal(last.id, 'mc:item_50016');
  assert.equal(f.calls.filter(call => call.type === 'page').length, before + 1);
  await window.itemAt(0);
  assert.equal(f.calls.filter(call => call.type === 'stats').length, 1, 'seek must not choose a newer generation');
  assert.ok(f.calls.filter(call => call.type === 'page').every(call => call.query.limit === 20 && call.query.generation === 'g1'));
  window.dispose();
});

test('first load requests one finite page with complete query and whole-generation totals', async () => {
  const f = fixture();
  const query = {q: 'zhumen', ns: 'mc', f: '#c:doors:1,@mc:1', fmode: 'or', sort: 'name', dir: 'desc'};
  const window = new CatalogItemWindow(f.reader, query);
  await window.open();
  assert.equal(f.calls.length, 2);
  assert.deepEqual(f.calls[1].query, {...query, generation: 'g1', cursor: undefined, seek: undefined, limit: 200, total: 1});
  assert.equal(window.getSnapshot().items.length, 200);
  assert.equal(window.getSnapshot().total, 2517);
  assert.equal(window.getSnapshot().totals.items, 2617, 'filtered total is distinct from global item count');
  assertBounded(window);
});

test('forward and backward traversal has no gaps or duplicates and drops distant pages', async () => {
  const f = fixture(2517), window = new CatalogItemWindow(f.reader, {});
  await window.open();
  const visited = new Set(window.getSnapshot().items.map(r => r.id));
  while (window.getSnapshot().hasNext) {
    await window.next(); assertBounded(window);
    for (const item of window.getSnapshot().items) visited.add(item.id);
  }
  assert.equal(visited.size, 2517);
  assert.equal(window.getSnapshot().start + window.getSnapshot().items.length, 2517);
  while (window.getSnapshot().hasPrevious) { await window.previous(); assertBounded(window); }
  assert.equal(window.getSnapshot().start, 0);
  assert.ok(f.calls.filter(c => c.type === 'page').every(c => c.query.limit === 200));
});

test('End seeks directly and Home seeks first without walking intermediate pages', async () => {
  const f = fixture(50017), window = new CatalogItemWindow(f.reader, {});
  await window.open();
  const before = f.calls.filter(c => c.type === 'page').length;
  assert.equal((await window.itemAt(50016)).id, 'mc:item_50016');
  const seekCalls = f.calls.filter(c => c.type === 'page').slice(before);
  assert.equal(seekCalls.length, 1); assert.equal(seekCalls[0].query.seek, 'last');
  assert.equal(window.getSnapshot().start, 49817);
  assert.equal((await window.itemAt(0)).id, 'mc:item_0');
  assert.equal(f.calls.filter(c => c.type === 'page').length, before + 2);
  assertBounded(window);
});

test('keyboard destinations cross the loaded boundary instead of clamping to its last item', async () => {
  const f = fixture(), window = new CatalogItemWindow(f.reader, {});
  await window.open();
  assert.equal((await window.itemAt(201)).id, 'mc:item_201');
  assert.equal(f.calls.filter(c => c.type === 'page').length, 2);
  await window.itemAt(1203); assertBounded(window);
  const previousItem = window.getSnapshot().start - 1;
  assert.equal((await window.itemAt(previousItem)).id, `mc:item_${previousItem}`);
  assertBounded(window);
});

test('simultaneous next-page requests merge into one pending operation', async () => {
  const f = fixture(), gate = deferred();
  const window = new CatalogItemWindow({...f.reader, itemPage: async (query, signal) => {
    if (query.cursor) await gate.promise;
    return f.reader.itemPage(query, signal);
  }}, {});
  await window.open();
  const first = window.next(), second = window.next();
  assert.equal(first, second);
  gate.resolve(); await Promise.all([first, second]);
  assert.equal(f.calls.filter(c => c.type === 'page').length, 2);
  assertBounded(window);
});

test('reopening cancels old scope and late data cannot overwrite the new seek', async () => {
  const f = fixture(), gate = deferred();
  let hold = true;
  const window = new CatalogItemWindow({...f.reader, itemPage: async (query, signal) => {
    const data = await f.reader.itemPage(query, signal);
    if (hold) { hold = false; await gate.promise; }
    return data;
  }}, {});
  const old = window.open();
  await new Promise(resolve => setImmediate(resolve));
  const pendingSignal = f.calls.find(c => c.type === 'page').signal;
  await window.open(true);
  const start = window.getSnapshot().start;
  assert.equal(pendingSignal.aborted, true);
  gate.resolve(); await old;
  assert.equal(window.getSnapshot().start, start);
  assert.equal(start, 2317);
  window.dispose();
  assert.equal(window.getSnapshot().items.length, 0);
});

test('edge failure preserves displayed data; retry repeats the same cursor', async () => {
  const f = fixture(); let fail = true;
  const window = new CatalogItemWindow({...f.reader, itemPage: async (query, signal) => {
    if (query.cursor && fail) { fail = false; throw new Error('offline'); }
    return f.reader.itemPage(query, signal);
  }}, {});
  await window.open(); const previous = window.getSnapshot().items;
  await assert.rejects(window.next(), /offline/);
  assert.equal(window.getSnapshot().items, previous);
  assert.equal(window.getSnapshot().error, 'offline');
  await window.retry();
  assert.equal(window.getSnapshot().items.length, 400);
  assert.equal(window.getSnapshot().error, null);
});

test('empty, unresolved and invalid pagination remain explicit', async () => {
  const f = fixture(0), window = new CatalogItemWindow(f.reader, {});
  await window.open();
  assert.equal(window.getSnapshot().total, 0); assert.equal(window.getSnapshot().loading, null);
  assert.equal(window.getSnapshot().generation, 'g1');
  for (const transform of [page => ({...page, total: undefined}), page => ({...page, generation: 'wrong'}), page => ({...page, items: [...page.items, page.items[0]]})]) {
    const normal = fixture();
    const invalid = new CatalogItemWindow({...normal.reader, itemPage: async query => transform(normal.page(query))}, {});
    await assert.rejects(invalid.open());
    assert.equal(invalid.getSnapshot().items.length, 0);
    assert.ok(invalid.getSnapshot().error);
  }
});

test('distant recipe links use one bounded query for an ordinal or exact key', async () => {
  const f = fixture(50017);
  const window = new CatalogItemWindow(f.reader, {kind: 'recipe', role: 'input', relatedTo: 'mc:item_1'}, 20);
  await window.open();
  assert.equal((await window.itemAt(42000)).keyId, 'key-42000');
  assert.equal(f.calls.filter(call => call.query?.position === 42000).length, 1);
  assert.equal(window.getSnapshot().retainedPages, 1);
  assert.equal((await window.itemByKey('key-38017')).keyId, 'key-38017');
  assert.equal(f.calls.filter(call => call.query?.atKey === 'key-38017').length, 1);
  assert.equal(window.getSnapshot().start, 38000);
  await window.previous();
  assert.equal(window.getSnapshot().start, 37980);
  await assert.rejects(window.itemByKey('missing'), /No such recipe key/);
  assert.equal(window.getSnapshot().generation, 'g1');
  assert.equal(window.getSnapshot().items[0].keyId, 'key-37980');
  assert.ok(f.calls.every(call => !call.query || call.query.generation === 'g1' && call.query.limit === 20));
  window.dispose();
});

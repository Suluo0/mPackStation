import test from 'node:test';
import assert from 'node:assert/strict';
import {build} from 'esbuild';
import {readFile} from 'node:fs/promises';
import {fileURLToPath} from 'node:url';

const appRoot = fileURLToPath(new URL('../', import.meta.url));
const bundle = async entry => {
  const compiled = await build({entryPoints: [appRoot + entry], bundle: true, write: false, platform: 'node', format: 'esm'});
  return import(`data:text/javascript;base64,${Buffer.from(compiled.outputFiles[0].text).toString('base64')}`);
};
const search = await bundle('src/app/catalogSearch.ts');
const index = await bundle('src/api/catalogIndex.ts');
const api = await bundle('src/api/catalogMetadata.ts');
const oracle = JSON.parse(await readFile(new URL('../../server/internal/store/testdata/frontend-metadata.json', import.meta.url), 'utf8'));
const http = JSON.parse(await readFile(appRoot + 'src/api/fixtures/catalog-metadata-helpers.json', 'utf8'));
const catalog = oracle.catalog;

const concepts = text => {
  const q = text.trim().toLowerCase();
  if (search.TAG_CONCEPTS[q]) return search.TAG_CONCEPTS[q];
  if (q.length >= 3) for (const [name, tags] of Object.entries(search.TAG_CONCEPTS)) if (search.levenshtein(q, name) <= 1) return tags;
  return [];
};
const asFilter = cond => {
  const kind = search.condKind(cond.value), text = search.condQuery(cond.value);
  return {field: kind === 'ns' ? 'namespace' : kind, text, aliases: kind === 'tag' ? concepts(text) : []};
};

/* The Go store test reads this same file as its oracle. If a production client
   function changes and the fixture is not regenerated, these assertions fail
   first, so the cross-language comparison never silently grades stale numbers. */
test('generated metadata oracle still equals the current production client functions', () => {
  assert.deepEqual(oracle.budgets, {namespaceLimit: 200, tagLimit: 20, conditionLimit: 16});
  assert.equal(catalog.items.length, oracle.stats.items);
  assert.equal(catalog.recipes.length, oracle.stats.recipes);
  assert.equal(index.craftableItemCount(catalog), oracle.stats.craftable);
  assert.deepEqual(index.indexCatalog(catalog).namespaces, oracle.namespaces);
  for (const row of oracle.tagCases) assert.deepEqual(index.tagSuggestions(catalog.tags, row.needle, 20), row.suggestions, row.needle);
  for (const row of oracle.namespaceHints) assert.deepEqual(search.matchNamespace(catalog.items, row.needle), row.hit, row.needle);

  assert.equal(oracle.filterCases.length, 18);
  for (const row of oracle.filterCases) {
    const parsed = search.parseFilterSpec(row.wire.f, row.wire.fmode);
    const enabled = parsed.conds.filter(cond => cond.on);
    assert.ok(enabled.length > 0 && enabled.length <= oracle.budgets.conditionLimit, row.wire.f);
    assert.deepEqual(row.query.filters, enabled.map(asFilter), JSON.stringify(row.wire));
    assert.equal(search.applyFilter(catalog.items, parsed.conds, row.wire.fmode).length, row.combined, JSON.stringify(row.wire));
    assert.equal(row.conditions.length, enabled.length, JSON.stringify(row.wire));
    enabled.forEach((cond, i) => {
      const filter = asFilter(cond);
      assert.deepEqual(row.conditions[i], {field: filter.field, value: filter.text, aliases: filter.aliases, count: search.applyFilter(catalog.items, [{...cond, on: true}], 'and').length}, JSON.stringify([row.wire, i]));
    });
  }
});

test('shared helpers keep their old empty and bounded behaviour', () => {
  assert.equal(index.craftableItemCount(null), 0);
  assert.equal(index.craftableItemCount({items: [], tags: [], recipes: [{id: 'x:y', status: 'parsed', refs: [{role: 'output', kind: 'item_tag', id: 'demo:tools'}]}]}), 0);
  assert.deepEqual(index.tagSuggestions([], 'door', 20), []);
  assert.deepEqual(index.tagSuggestions(catalog.tags, '不存在', 20), []);
  assert.equal(index.tagSuggestions(catalog.tags, '', 3).length, 3);
  assert.equal(index.tagSuggestions(catalog.tags, '', 20)[0].members, 3);
});

const view = {generation: 'gen-1', stale: false, completeness: 'complete'};

test('the recorded live HTTP bodies pass the zod boundary unchanged', () => {
  const stats = api.catalogStatsSchema.parse(http.stats);
  assert.equal(stats.items, 4);assert.equal(stats.recipes, 1);assert.equal(stats.craftableItems, 1);
  const listing = api.catalogNamespaceListingSchema.parse(http.namespaces);
  assert.deepEqual(listing.namespaces, [{ns: 'minecraft', count: 3}, {ns: 'demo', count: 1}]);
  assert.equal(listing.nextCursor, '');
  const suggestions = api.catalogTagSuggestionsSchema.parse(http.tagSuggestions);
  assert.deepEqual(suggestions.tags, [{keyId: 'key-5f2c076e4f5cdeeadef5a932', id: 'minecraft:pickaxes', members: 1}]);
  const counts = api.catalogFilterCountResultSchema.parse(http.filterCounts);
  assert.deepEqual(counts.conditions, [{value: 'tools', count: 3}, {value: 'mine', count: 3}]);
  assert.equal(counts.combined, 2);
  for (const body of Object.values(http)) assert.equal(typeof body.generation, 'string');
});

test('zod keeps the server budgets and rejects impossible numbers', () => {
  const overNamespace = {...http.namespaces, namespaces: Array(201).fill(http.namespaces.namespaces[0])};
  const overTag = {...http.tagSuggestions, tags: Array(101).fill(http.tagSuggestions.tags[0])};
  const overCondition = {...http.filterCounts, conditions: Array(17).fill(http.filterCounts.conditions[0])};
  assert.equal(api.catalogNamespaceListingSchema.safeParse(overNamespace).success, false);
  assert.equal(api.catalogTagSuggestionsSchema.safeParse(overTag).success, false);
  assert.equal(api.catalogFilterCountResultSchema.safeParse(overCondition).success, false);
  assert.equal(api.catalogNamespaceListingSchema.safeParse({...http.namespaces, namespaces: [{ns: 'demo', count: 1.5}]}).success, false);
  assert.equal(api.catalogTagSuggestionsSchema.safeParse({...http.tagSuggestions, tags: [{keyId: '', id: 'demo:doors', members: 1}]}).success, false);
  assert.equal(api.catalogFilterCountResultSchema.safeParse({...http.filterCounts, combined: -1}).success, false);
  assert.equal(api.catalogStatsSchema.safeParse({...http.stats, items: Number.MAX_SAFE_INTEGER + 1}).success, false);
  assert.equal(api.catalogStatsSchema.safeParse({...http.stats, generation: ''}).success, false);
  assert.equal(api.catalogStatsSchema.safeParse({...http.stats, completeness: 'unknown'}).success, false);
  assert.equal(api.catalogStatsSchema.safeParse({...http.stats, craftableItems: undefined}).success, false);
});

const withFetch = async (payload, run) => {
  const oldFetch = globalThis.fetch, oldWindow = globalThis.window;
  const requests = [];
  globalThis.window = {setTimeout, clearTimeout};
  globalThis.fetch = async (url, options) => {requests.push({url, options}); return new Response(JSON.stringify(payload));};
  try {return await run(requests);} finally {globalThis.fetch = oldFetch; globalThis.window = oldWindow;}
};

test('helper calls hit the registered routes once and drop empty parameters', async () => {
  await withFetch(http.stats, async requests => {
    const result = await api.getCatalogStats('包 /一');
    assert.deepEqual(result, http.stats);
    assert.equal(requests.length, 1);
    const url = new URL(requests[0].url, 'http://127.0.0.1');
    assert.equal(url.pathname, '/api/packs/%E5%8C%85%20%2F%E4%B8%80/catalog/stats');
    assert.equal(url.search, '');
  });
  await withFetch(http.stats, async requests => {
    await api.getCatalogStats('p', 'gen-9');
    assert.equal(new URL(requests[0].url, 'http://127.0.0.1').searchParams.get('generation'), 'gen-9');
  });

  await withFetch(http.namespaces, async requests => {
    const result = await api.listCatalogNamespaces('p', {prefix: 'mine', generation: 'gen-1', cursor: 'a+/=', limit: 1});
    assert.equal(result.namespaces.length, 2);
    const url = new URL(requests[0].url, 'http://127.0.0.1');
    assert.equal(requests.length, 1);
    assert.equal(url.pathname, '/api/packs/p/catalog/namespaces');
    assert.equal(url.searchParams.get('prefix'), 'mine');
    assert.equal(url.searchParams.get('generation'), 'gen-1');
    assert.equal(url.searchParams.get('cursor'), 'a+/=');
    assert.equal(url.searchParams.get('limit'), '1');
    assert.equal(url.searchParams.has('kind'), false);
    assert.equal(url.searchParams.has('fmode'), false);
  });

  await withFetch(http.tagSuggestions, async requests => {
    await api.suggestCatalogTags('p', {needle: '不存在', registry: 'item', generation: 'gen-1', limit: 20});
    const url = new URL(requests[0].url, 'http://127.0.0.1');
    assert.equal(url.pathname, '/api/packs/p/catalog/tag-suggestions');
    assert.equal(url.searchParams.get('needle'), '不存在');
    assert.equal(url.searchParams.get('registry'), 'item');
    assert.equal(url.searchParams.get('limit'), '20');
  });

  await withFetch(http.filterCounts, async requests => {
    await api.countCatalogFilters('p', {f: '#tools:1,@mine:1', fmode: 'and'});
    const url = new URL(requests[0].url, 'http://127.0.0.1');
    assert.equal(requests.length, 1);
    assert.equal(url.pathname, '/api/packs/p/catalog/filter-counts');
    assert.equal(url.searchParams.get('f'), '#tools:1,@mine:1');
    assert.equal(url.searchParams.get('fmode'), 'and');
  });
});

test('an unbuilt or conflicting generation is one error, never a whole-catalog fallback', async () => {
  const oldFetch = globalThis.fetch, oldWindow = globalThis.window;
  globalThis.window = {setTimeout, clearTimeout};
  try {
    for (const [code, status] of [['catalog_query_not_built', 409], ['catalog_cursor_conflict', 409], ['pack_not_found', 404]]) {
      let calls = 0;
      globalThis.fetch = async () => {calls++; return new Response(JSON.stringify({error: {code, message: '需要重新读取'}}), {status});};
      for (const read of [
        () => api.getCatalogStats('p'),
        () => api.listCatalogNamespaces('p'),
        () => api.suggestCatalogTags('p'),
        () => api.countCatalogFilters('p', {f: '#tools:1'}),
      ]) {
        await assert.rejects(read(), error => error.status === status && error.code === code);
      }
      assert.equal(calls, 4);
    }
  } finally {globalThis.fetch = oldFetch; globalThis.window = oldWindow;}
});

test('a late helper response is cancelled when the scope changes', async () => {
  const oldFetch = globalThis.fetch, oldWindow = globalThis.window;
  globalThis.window = {setTimeout, clearTimeout};
  const controller = new AbortController();let calls = 0;
  globalThis.fetch = async (_url, {signal}) => {calls++; return new Promise((_resolve, reject) => {if (signal.aborted) reject(signal.reason);else signal.addEventListener('abort', () => reject(signal.reason), {once: true});});};
  try {
    const pending = api.getCatalogStats('first', undefined, controller.signal);
    controller.abort(new DOMException('项目已切换', 'AbortError'));
    await assert.rejects(pending, error => error.name === 'AbortError');
    assert.equal(calls, 1);
  } finally {globalThis.fetch = oldFetch; globalThis.window = oldWindow;}
});

test('the workbench reads these numbers from the shared helpers, not a second copy', async () => {
  const modeIndex = await readFile(appRoot + 'src/editor/ModeIndex.tsx', 'utf8');
  const filterBuilder = await readFile(appRoot + 'src/editor/FilterBuilder.tsx', 'utf8');
  assert.match(modeIndex, /totals\.craftableItems/);
  assert.doesNotMatch(modeIndex, /role === 'output'/);
  assert.match(filterBuilder, /client\.filterCounts\(/);
  assert.match(filterBuilder, /client\.suggestions\(/);
  assert.doesNotMatch(modeIndex + filterBuilder, /catalog\?\.items|catalog\?\.tags|applyFilter\(/);
});

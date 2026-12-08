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
const detail = await bundle('src/api/catalogDetail.ts');
const query = await bundle('src/api/catalogQuery.ts');
const http = JSON.parse(await readFile(appRoot + 'src/api/fixtures/catalog-resource-detail.json', 'utf8'));

/* The Go HTTP test writes this same file from live responses and refuses to pass
   when it drifts, so these assertions grade a real server body rather than a
   hand-written example. Only the per-database generation id is placeholdered. */
test('the recorded live HTTP bodies pass the zod boundary unchanged', () => {
  const one = detail.catalogResourceDetailSchema.parse(http.detail);
  assert.equal(one.keyId, 'key-5ef544269f865dd5088bc4b2');
  assert.equal(one.id, 'minecraft:bamboo');
  assert.equal(one.locale, 'en_us');
  assert.equal(one.resolvedLocale, '');
  // zh_cn has no en_us translation, so the page's fallback chain shows the id.
  assert.equal(one.displayName, 'minecraft:bamboo');
  assert.deepEqual(one.relations, []);
  assert.equal(one.stale, false);
  assert.equal(one.completeness, 'complete');

  const recipe = detail.catalogResourceDetailSchema.parse(http.recipeDetail);
  assert.equal(recipe.relations.length, 2);
  assert.deepEqual(recipe.relations[1], {role: 'output', kind: 'item', id: 'minecraft:stick', slot: 0, alternative: 0, count: 1, certainty: 'confirmed'});
  assert.equal(recipe.definitionPath, 'data/demo/recipes/sticks.json');
  assert.equal(recipe.type, 'minecraft:crafting_shapeless');

  const names = detail.catalogNamesSchema.parse(http.names);
  assert.deepEqual(names.resolved.map(row => row.id), ['minecraft:stick', 'minecraft:bamboo']);
  assert.deepEqual(names.missing, ['demo:never']);
  assert.deepEqual(names.resolved[0].icon, {status: 'missing', mime: '', width: 0, height: 0, rendererVersion: 'item-icon-v3', inputSha256: '', reason: 'missing_texture'});
  assert.deepEqual(names.resolved[1].icon, {status: 'ready', mime: 'image/png', width: 16, height: 16, rendererVersion: 'item-icon-v3', inputSha256: '61cedf5301bc05f0973e0320a4fedf7e59110b3f6903773af5675a25d7409859', reason: ''});
  const tags = detail.catalogNamesSchema.parse(http.tagNames);
  assert.equal(tags.kind, 'tag');
  assert.deepEqual(tags.missing, []);
  // A tag key never had an icon row, so it stays 'none' with no facts at all: the
  // three states are the live bodies, not a hand-written example.
  assert.deepEqual(tags.resolved[0].icon, {status: 'none', mime: '', width: 0, height: 0, rendererVersion: '', inputSha256: '', reason: ''});
});

test('the detail boundary reuses the page summary fields instead of a second copy', () => {
  const envelope = ['generation', 'stale', 'completeness', 'locale', 'recipe', 'definitionState'];
  const summary = Object.keys(query.catalogResourceSummarySchema.shape).sort();
  const shared = Object.keys(detail.catalogResourceDetailSchema.shape).filter(key => !envelope.includes(key)).sort();
  assert.deepEqual(shared, summary);
  // The recorded body must therefore carry exactly the page's keys plus the envelope.
  assert.deepEqual(Object.keys(http.detail).sort(), [...summary, ...envelope].sort());
});

test('zod keeps the server budgets and rejects impossible numbers', () => {
  const row = http.names.resolved[1];
  assert.equal(detail.catalogNamesSchema.safeParse({...http.names, resolved: Array(201).fill(row)}).success, false);
  assert.equal(detail.catalogNamesSchema.safeParse({...http.names, missing: ['ok', '']}).success, false);
  assert.equal(detail.catalogNamesSchema.safeParse({...http.names, resolved: [{...row, resolvedLocale: null}]}).success, false);
  assert.equal(detail.catalogNameResolutionSchema.safeParse({...row, keyId: ''}).success, false);
  // A status the publisher never wrote must fail closed rather than look like 'none'.
  assert.equal(detail.catalogIconStatusSchema.safeParse({...row.icon, status: 'failed'}).success, false);
  assert.equal(detail.catalogIconStatusSchema.safeParse({...row.icon, status: 'unsupported'}).success, false);
  assert.equal(detail.catalogIconStatusSchema.safeParse({status: 'failed', mime: '', width: 0, height: 0, rendererVersion: '', inputSha256: '', reason: 'runtime'}).success, false);
  assert.equal(detail.catalogIconStatusSchema.safeParse({...row.icon, inputSha256: 'not-a-hash'}).success, false);
  assert.equal(detail.catalogIconStatusSchema.safeParse({...row.icon, width: 0}).success, false);
  assert.equal(detail.catalogIconStatusSchema.safeParse({...row.icon, rendererVersion: ''}).success, false);
  assert.equal(detail.catalogIconStatusSchema.safeParse({status: 'none', mime: '', width: 0, height: 0, rendererVersion: '', inputSha256: '', reason: ''}).success, true);
  // `none` may not smuggle icon facts, and a missing relation field is a contract break.
  assert.equal(detail.catalogIconStatusSchema.safeParse({...row.icon, status: 'none'}).success, false);
  assert.equal(detail.catalogIconStatusSchema.safeParse({...row.icon, mime: '', status: 'ready'}).success, false);
  // The live failure row passes as recorded. It must explain itself, name the renderer
  // that attempted it, and claim no byte-level fact; a success must not carry a reason.
  const failed = http.names.resolved[0].icon;
  assert.equal(detail.catalogIconStatusSchema.safeParse(failed).success, true);
  assert.equal(detail.catalogIconStatusSchema.safeParse({...failed, reason: ''}).success, false);
  assert.equal(detail.catalogIconStatusSchema.safeParse({...failed, mime: 'image/png'}).success, false);
  assert.equal(detail.catalogIconStatusSchema.safeParse({...failed, inputSha256: 'a'.repeat(64)}).success, false);
  assert.equal(detail.catalogIconStatusSchema.safeParse({...failed, rendererVersion: ''}).success, false);
  assert.equal(detail.catalogIconStatusSchema.safeParse({...row.icon, reason: 'missing_texture'}).success, false);
  assert.equal(detail.catalogIconStatusSchema.safeParse({...failed, status: 'none'}).success, false);
  assert.equal(detail.catalogResourceDetailSchema.safeParse({...http.recipeDetail, relations: [{role: 'output', kind: 'item', id: 'minecraft:stick', slot: 0, alternative: 0, count: 1}]}).success, false);
  assert.equal(detail.catalogResourceDetailSchema.safeParse({...http.detail, generation: ''}).success, false);
  assert.equal(detail.catalogResourceDetailSchema.safeParse({...http.detail, stale: 'false'}).success, false);
  assert.equal(detail.catalogResourceDetailSchema.safeParse({...http.detail, completeness: 'unknown'}).success, false);
  assert.equal(detail.catalogResourceDetailSchema.safeParse({...http.detail, keyId: undefined}).success, false);
});

const withFetch = async (payload, run) => {
  const oldFetch = globalThis.fetch, oldWindow = globalThis.window;
  const requests = [];
  globalThis.window = {setTimeout, clearTimeout};
  globalThis.fetch = async (url, options) => {requests.push({url, options}); return new Response(JSON.stringify(payload));};
  try {return await run(requests);} finally {globalThis.fetch = oldFetch; globalThis.window = oldWindow;}
};

test('detail and name calls hit the registered routes once with the pinned version', async () => {
  await withFetch(http.detail, async requests => {
    const result = await detail.getCatalogResourceDetail('包 /一', 'key 1/2', {generation: 'gen-9', locale: 'en_us'});
    assert.deepEqual(result, http.detail);
    assert.equal(requests.length, 1);
    const url = new URL(requests[0].url, 'http://127.0.0.1');
    assert.equal(url.pathname, '/api/packs/%E5%8C%85%20%2F%E4%B8%80/catalog/resources/key%201%2F2');
    assert.equal(url.searchParams.get('generation'), 'gen-9');
    assert.equal(url.searchParams.get('locale'), 'en_us');
  });
  await withFetch(http.detail, async requests => {
    await detail.getCatalogResourceDetail('p', 'key-1');
    const url = new URL(requests[0].url, 'http://127.0.0.1');
    assert.equal(url.search, '', 'an unpinned detail read must send no extra parameters');
  });

  await withFetch(http.names, async requests => {
    const result = await detail.resolveCatalogNames('p', {ids: ['minecraft:stick', 'minecraft:bamboo', 'demo:never'], kind: 'item_model', registry: 'item', locale: 'zh_cn', generation: 'gen-9'});
    assert.equal(result.resolved.length, 2);
    assert.equal(requests.length, 1);
    const url = new URL(requests[0].url, 'http://127.0.0.1');
    assert.equal(url.pathname, '/api/packs/p/catalog/names');
    assert.equal(url.searchParams.get('ids'), 'minecraft:stick,minecraft:bamboo,demo:never');
    assert.equal(url.searchParams.get('kind'), 'item_model');
    assert.equal(url.searchParams.get('generation'), 'gen-9');
  });
  await withFetch(http.names, async requests => {
    await detail.resolveCatalogNames('p', {ids: ['demo:tools'], kind: 'tag', registry: 'item'});
    const url = new URL(requests[0].url, 'http://127.0.0.1');
    assert.equal(url.searchParams.has('locale'), false);
    assert.equal(url.searchParams.has('generation'), false);
    assert.equal(url.searchParams.get('kind'), 'tag');
  });
  await withFetch(http.names, async requests => {
    const ids = Array.from({length: 200}, (_value, index) => `demo:i${index}`);
    await detail.resolveCatalogNames('p', {ids});
    assert.equal(new URL(requests[0].url, 'http://127.0.0.1').searchParams.get('ids').split(',').length, 200);
  });
});

test('a version conflict or a pinned-generation miss is one error, never a fallback read', async () => {
  const oldFetch = globalThis.fetch, oldWindow = globalThis.window;
  globalThis.window = {setTimeout, clearTimeout};
  try {
    for (const [code, status] of [['catalog_key_not_found', 404], ['catalog_cursor_conflict', 409], ['catalog_query_not_built', 409], ['catalog_not_built', 409], ['catalog_query_too_large', 413], ['invalid_argument', 400], ['pack_not_found', 404]]) {
      let calls = 0;
      globalThis.fetch = async () => {calls++; return new Response(JSON.stringify({error: {code, message: '需要重新读取'}}), {status});};
      await assert.rejects(detail.getCatalogResourceDetail('p', 'key-1', {generation: 'gen-1'}), error => error.status === status && error.code === code);
      await assert.rejects(detail.resolveCatalogNames('p', {ids: ['demo:door'], generation: 'gen-1'}), error => error.status === status && error.code === code);
      assert.equal(calls, 2);
    }
  } finally {globalThis.fetch = oldFetch; globalThis.window = oldWindow;}
});

test('a late detail or name response is cancelled when the scope changes', async () => {
  const oldFetch = globalThis.fetch, oldWindow = globalThis.window;
  globalThis.window = {setTimeout, clearTimeout};
  const controller = new AbortController();let calls = 0;
  globalThis.fetch = async (_url, {signal}) => {calls++; return new Promise((_resolve, reject) => {if (signal.aborted) reject(signal.reason);else signal.addEventListener('abort', () => reject(signal.reason), {once: true});});};
  try {
    const pending = [detail.getCatalogResourceDetail('p', 'key-1', {generation: 'gen-1'}, controller.signal), detail.resolveCatalogNames('p', {ids: ['demo:door'], generation: 'gen-1'}, controller.signal)];
    controller.abort(new DOMException('项目已切换', 'AbortError'));
    for (const read of pending) await assert.rejects(read, error => error.name === 'AbortError');
    assert.equal(calls, 2);
  } finally {globalThis.fetch = oldFetch; globalThis.window = oldWindow;}
});

test('these reads never borrow the whole-catalog snapshot', async () => {
  const source = await readFile(appRoot + 'src/api/catalogDetail.ts', 'utf8');
  assert.doesNotMatch(source, /getWorkbenchCatalog|catalogSnapshot|catalog\.getItemCatalog/);
  assert.match(source, /from '\.\/catalogQuery'/, 'the detail schema must import the page summary schema');
});

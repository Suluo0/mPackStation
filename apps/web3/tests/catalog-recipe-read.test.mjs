import test from 'node:test';
import assert from 'node:assert/strict';
import {build} from 'esbuild';

const root = new URL('../', import.meta.url).pathname.replace(/^\/(\w:)/, '$1');
const compiled = await build({stdin: {contents: "export * from './src/app/catalogResourceClient'; export * from './src/app/catalogRecipeRead';", resolveDir: root}, bundle: true, write: false, platform: 'node', format: 'esm'});
const {CatalogResourceClient, readRecipeCards, readRecipePage} = await import(`data:text/javascript;base64,${Buffer.from(compiled.outputFiles[0].text).toString('base64')}`);
const envelope = {generation: 'g1', stale: false, completeness: 'complete', locale: 'zh_cn'};
const icon = {status: 'none', mime: '', width: 0, height: 0, rendererVersion: '', inputSha256: '', reason: ''};
const relation = (role, kind, id, slot = 0, certainty = 'confirmed') => ({role, kind, id, slot, alternative: 0, count: 1, certainty});
const row = (index = 0) => ({keyId: `key-${index}`, id: `demo:recipe_${index}`, kind: 'recipe', registry: 'recipe', displayName: `配方 ${index}`, resolvedLocale: '', type: 'minecraft:crafting_shaped', availability: 'available', sourceId: '', sourceName: 'demo', definitionId: '', definitionPath: 'data/demo/recipes/test.json', relations: [relation('input', 'item', 'demo:material'), relation('input', 'item_tag', 'demo:planks', 1), relation('output', 'item', 'demo:result'), relation('mention', 'item', 'demo:unrelated', 0, 'mentioned')]});
const detail = (index = 0) => ({...envelope, ...row(index), recipe: {parseStatus: 'parsed', pattern: ['AB', ' A'], diagnostics: [], cookingTime: 200, experience: .5}, definitionState: null});
const name = (id, kind = 'item_model') => ({id, keyId: `key-${kind}-${id}`, displayName: id === 'demo:material' ? '材料' : id, resolvedLocale: 'zh_cn', icon});

async function fixture(run, custom) {
  const oldFetch = globalThis.fetch, oldWindow = globalThis.window;
  const requests = [];
  globalThis.window = {setTimeout, clearTimeout};
  const answer = url => {
    if (url.pathname.endsWith('/resources')) return {...envelope, resources: Array.from({length: 20}, (_, i) => row(i)), total: 50000, nextCursor: 'next', previousCursor: ''};
    if (url.pathname.includes('/resources/key-')) return detail(Number(url.pathname.split('key-')[1]));
    if (url.pathname.endsWith('/names')) {
      const kind = url.searchParams.get('kind');
      return {...envelope, kind, registry: 'item', resolved: url.searchParams.get('ids').split(',').map(id => name(id, kind)), missing: []};
    }
    if (url.pathname.endsWith('/tag-members')) return {...envelope, tagKeyId: 'key-tag-demo:planks', tagId: 'demo:planks', kind: 'tag', registry: 'item', limit: 32, nextCursor: 'members-next', total: 1000,
      members: Array.from({length: 32}, (_, i) => ({...row(i), id: `demo:wood_${i}`, keyId: `wood-${i}`, kind: 'item_model', registry: 'item', certainty: 'confirmed', evidence: [], evidenceTruncated: false, icon}))};
    throw new Error(`Unexpected request ${url}`);
  };
  globalThis.fetch = async (input, options) => {
    const url = new URL(input, 'http://127.0.0.1'); requests.push(url);
    const response = custom ? await custom(url, options.signal, answer) : answer(url);
    return new Response(JSON.stringify(response));
  };
  const client = new CatalogResourceClient('pack', 'zh_cn');
  try {await run(client, requests);} finally {client.dispose(); globalThis.fetch = oldFetch; globalThis.window = oldWindow;}
}

test('R/U reads one pinned page with full count; never drains 50000 recipes', async () => {
  await fixture(async (client, requests) => {
    const page = await readRecipePage(client, 'g1', 'demo:result', 'output', '', new AbortController().signal);
    assert.equal(page.total, 50000); assert.equal(page.resources.length, 20); assert.equal(requests.length, 1);
    assert.deepEqual(Object.fromEntries(requests[0].searchParams), {generation: 'g1', kind: 'recipe', limit: '20', locale: 'zh_cn', registry: 'recipe', relatedRegistry: 'item', relatedTo: 'demo:result', role: 'output', total: '1'});
  });
});

test('card reads keep published shape/status and only the first tag page; mentions never become slots', async () => {
  await fixture(async (client, requests) => {
    const result = await readRecipeCards(client, 'g1', [row()], new AbortController().signal);
    assert.deepEqual(result.recipes[0].payload.pattern, ['AB', ' A']);
    assert.equal(result.recipes[0].payload.cookingtime, 200);
    assert.equal(result.recipes[0].status, 'parsed');
    assert.equal(result.recipes[0].refs.length, 3);
    assert.equal(result.names.get('demo:material').displayName, '材料');
    assert.equal(result.tags.get('demo:planks').total, 1000);
    assert.equal(result.tagById.get('demo:planks').members.length, 32);
    assert.equal(requests.filter(url => url.pathname.endsWith('/tag-members')).length, 1);
    assert.ok(requests.every(url => url.searchParams.get('generation') === 'g1'));
    assert.ok(requests.every(url => !url.pathname.endsWith('/definition') && !url.searchParams.has('view')));
    assert.ok(!result.names.has('demo:unrelated'));
    await readRecipeCards(client, 'g1', [row()], new AbortController().signal);
    assert.equal(requests.length, 4, 'fixed-generation details, members and names share the bounded cache');
  });
});

test('recipe card retains its recorded source file and static parse status', async () => {
  await fixture(async client => {
    const result = await readRecipeCards(client, 'g1', [row()], new AbortController().signal);
    assert.equal(result.details[0].definitionState.sourceFile, 'minecraft-1.21.1.jar');
    assert.equal(result.details[0].definitionState.runtimeStatus, 'static');
  }, (url, signal, answer) => {
    const body = answer(url);
    return url.pathname.includes('/resources/key-')
      ? {...body, definitionState: {parseStatus: 'parsed', runtimeStatus: 'static', diagnostics: {}, sourceFile: 'minecraft-1.21.1.jar'}}
      : body;
  });
});

test('historical missing display and wrong generation fail visibly without mutable fallback', async () => {
  for (const transform of [body => ({...body, recipe: null}), body => ({...body, generation: 'g2'})]) {
    await fixture(async (client, requests) => {
      await assert.rejects(readRecipeCards(client, 'g1', [row()], new AbortController().signal));
      assert.equal(requests.length, 1);
    }, (url, signal, answer) => transform(answer(url)));
  }
});

test('detail fanout is four and cancellation prevents further cards or names', async () => {
  let active = 0, maximum = 0;
  await fixture(async (client, requests) => {
    const controller = new AbortController();
    const reading = readRecipeCards(client, 'g1', Array.from({length: 20}, (_, i) => row(i)), controller.signal);
    const rejected = assert.rejects(reading, error => error.name === 'AbortError');
    await new Promise(resolve => setImmediate(resolve));
    assert.equal(requests.length, 4); controller.abort(); await rejected;
    assert.equal(maximum, 4);
    await new Promise(resolve => setImmediate(resolve));
    assert.equal(requests.length, 4);
  }, async (url, signal) => {
    active++; maximum = Math.max(maximum, active);
    await new Promise((resolve, reject) => signal.addEventListener('abort', () => {active--; reject(signal.reason);}, {once: true}));
  });
});

test('failed card cancels sibling reads and never returns an incomplete ready page', async () => {
  let siblingsAborted = 0;
  await fixture(async (client, requests) => {
    await assert.rejects(readRecipeCards(client, 'g1', Array.from({length: 20}, (_, i) => row(i)), new AbortController().signal), /配方信息/);
    await new Promise(resolve => setImmediate(resolve));
    assert.ok(siblingsAborted > 0); assert.ok(requests.length <= 5);
  }, async (url, signal, answer) => {
    if (url.pathname.endsWith('/key-0')) return {...answer(url), id: 'demo:wrong'};
    return await new Promise((resolve, reject) => signal.addEventListener('abort', () => {siblingsAborted++; reject(signal.reason);}, {once: true}));
  });
});

import test from 'node:test';
import assert from 'node:assert/strict';
import {build} from 'esbuild';
import {readFile} from 'node:fs/promises';

const root = new URL('../', import.meta.url).pathname.replace(/^\/(\w:)/, '$1');
const compiled = await build({entryPoints: [`${root}src/app/catalogResourceClient.ts`], bundle: true, write: false, platform: 'node', format: 'esm'});
const {CatalogResourceClient, publishedIconUrl} = await import(`data:text/javascript;base64,${Buffer.from(compiled.outputFiles[0].text).toString('base64')}`);
const envelope = {generation: 'generation-1', stale: false, completeness: 'complete'};
const icon = {status: 'none', mime: '', width: 0, height: 0, rendererVersion: '', inputSha256: '', reason: ''};
const item = {keyId: 'key-bamboo', id: 'minecraft:bamboo_door', kind: 'item_model', registry: 'item', displayName: '竹门', resolvedLocale: 'zh_cn', type: '', availability: 'available', sourceId: 'vanilla', sourceName: 'Minecraft', definitionId: 'def-bamboo', definitionPath: 'models/bamboo.json', relations: []};
const answer = (url, generation = 'generation-1') => {
  const fixed = {...envelope, generation};
  if (url.pathname.endsWith('/stats')) return {...fixed, items: 12000, recipes: 40000, craftableItems: 10000};
  if (url.pathname.endsWith('/namespaces')) return {...fixed, kind: 'item_model', registry: 'item', prefix: url.searchParams.get('prefix') ?? '', nextCursor: '', namespaces: [{ns: 'minecraft', count: 3}]};
  if (url.pathname.endsWith('/tag-suggestions')) return {...fixed, registry: 'item', tags: [{keyId: 'tag-tools', id: 'demo:tools', members: 2}]};
  if (url.pathname.endsWith('/filter-counts')) return {...fixed, kind: 'item_model', registry: 'item', combined: 3, conditions: [{value: '@minecraft', count: 3}]};
  if (url.pathname.endsWith('/names')) return {...fixed, locale: 'zh_cn', kind: 'item_model', registry: 'item', resolved: [{id: item.id, keyId: item.keyId, displayName: item.displayName, resolvedLocale: 'zh_cn', icon}], missing: []};
  return {...fixed, locale: 'zh_cn', resources: [item], nextCursor: 'next-do-not-fetch', previousCursor: '', total: url.searchParams.has('ns') ? 3 : 5000};
};
const fixture = async (run, respond = url => answer(url)) => {
  const oldFetch = globalThis.fetch, oldWindow = globalThis.window;
  const requests = [];
  globalThis.window = {setTimeout, clearTimeout};
  globalThis.fetch = async (input, options) => {
    const url = new URL(input, 'http://127.0.0.1');
    requests.push({url, signal: options.signal});
    return new Response(JSON.stringify(await respond(url, options.signal)));
  };
  try { await run(requests); }
  finally { globalThis.fetch = oldFetch; globalThis.window = oldWindow; }
};

test('search uses one bounded ranked page and names pinned to the same generation', async () => {
  await fixture(async requests => {
    const client = new CatalogResourceClient('包 /一', 'zh_cn');
    const result = await client.search(' 通用 ', 8);
    assert.equal(result.hits[0].displayName, '竹门');
    assert.equal(requests.length, 3);
    const page = requests[1].url;
    assert.equal(page.searchParams.get('limit'), '8');
    assert.equal(page.searchParams.get('q'), '通用');
    assert.equal(page.searchParams.get('generation'), result.generation);
    assert.equal(page.searchParams.has('sort'), false, 'autocomplete retains server ranking');
    assert.equal(requests[2].url.searchParams.get('generation'), result.generation);
    assert.equal(requests[2].url.searchParams.get('ids'), item.id);
    assert.ok(requests.every(({url}) => !url.searchParams.has('view') && !url.pathname.endsWith('/definition')));
    await client.search('通用', 8);
    assert.equal(requests.length, 3, 'cache avoids another page or name request');
    client.dispose();
    assert.equal(client.stats().entries, 0);
  });
});

test('recipe statistics and parse-state query stay pinned without a whole-catalog fallback', async () => {
  await fixture(async requests => {
    const client = new CatalogResourceClient('pack','zh_cn');
    await client.getTotals(undefined,'generation-1');
    await client.page({generation:'generation-1',kind:'recipe',registry:'recipe',parseState:'unparsed',limit:20,total:1});
    assert.equal(requests.length,2);
    assert.equal(requests[0].url.searchParams.get('generation'),'generation-1');
    assert.equal(requests[1].url.searchParams.get('parseState'),'unparsed');
    assert.equal(requests[1].url.searchParams.get('limit'),'20');
    assert.ok(requests.every(({url}) => !url.searchParams.has('view')));
    client.dispose();
  });
});

test('recipe output-name search is forwarded to the complete published query, never filtered locally', async () => {
  await fixture(async requests => {
    const client=new CatalogResourceClient('pack','zh_cn');
    const page=await client.page({generation:'generation-1',kind:'recipe',registry:'recipe',outputText:'竹门',limit:20,total:1});
    assert.equal(page.total,5000);
    assert.equal(requests.length,1);
    assert.equal(requests[0].url.searchParams.get('outputText'),'竹门');
    assert.equal(requests[0].url.searchParams.get('limit'),'20');
    assert.ok(!requests[0].url.searchParams.has('view'));
    client.dispose();
  });
});

test('explicitly pinned reads never turn an empty version into a latest-version fallback', async () => {
  await fixture(async requests => {
    const client=new CatalogResourceClient('pack','zh_cn');
    for (const read of [
      () => client.page({generation:''}),
      () => client.detail('','key'),
      () => client.names('',[item.id]),
      () => client.tagMembers({generation:'',tagKeyId:'tag-key'}),
      () => client.itemPage({generation:''}),
    ]) await assert.rejects(read(),/尚未准备/);
    assert.equal(requests.length,0);
    client.dispose();
  });
});

test('identical live consumers merge; cancelling one preserves the remaining search', async () => {
  let release;
  const held = new Promise(resolve => { release = resolve; });
  await fixture(async requests => {
    const client = new CatalogResourceClient('pack', 'zh_cn');
    const controller = new AbortController();
    const first = client.search('zhu', 12, controller.signal);
    const rejected = assert.rejects(first, error => error.name === 'AbortError');
    const second = client.search('zhu', 12);
    controller.abort();
    await rejected;
    assert.equal(requests[0].signal.aborted, false);
    release();
    assert.equal((await second).hits.length, 1);
    assert.equal(requests.length, 3);
    client.dispose();
  }, async url => { if (url.pathname.endsWith('/stats')) await held; return answer(url); });
});

test('reload cancels old reads, notifies callers and never reuses their latest-generation cache', async () => {
  let release;
  const held = new Promise(resolve => { release = resolve; });
  let first = true;
  await fixture(async () => {
    const client = new CatalogResourceClient('pack', 'zh_cn');
    let notifications = 0;
    const unsubscribe = client.subscribe(() => { notifications++; });
    const pending = client.search('old', 8);
    const rejected = assert.rejects(pending, error => error.name === 'AbortError');
    client.invalidate();
    await rejected;
    assert.equal(notifications, 1);
    assert.equal(client.getRevision(), 1);
    const current = await client.search('new', 8);
    assert.equal(current.generation, 'generation-2');
    release();
    await new Promise(resolve => setImmediate(resolve));
    assert.equal((await client.search('new', 8)).generation, 'generation-2');
    unsubscribe();
    client.dispose();
  }, async url => {
    if (first) { first = false; await held; return answer(url); }
    return answer(url, 'generation-2');
  });
});

test('mismatched pinned responses fail without snapshot fallback or follow-up pages', async () => {
  await fixture(async requests => {
    const client = new CatalogResourceClient('pack', 'zh_cn');
    await assert.rejects(client.search('bamboo', 8), error => error.name === 'CatalogGenerationConflict');
    assert.equal(requests.length, 2);
    client.dispose();
  }, url => answer(url, url.pathname.endsWith('/stats') ? 'generation-1' : 'generation-2'));
});

test('empty, failed and cancelled reads keep distinct meanings', async () => {
  await fixture(async requests => {
    const client = new CatalogResourceClient('pack', 'zh_cn');
    assert.deepEqual((await client.search('no-match', 8)).hits, []);
    assert.equal(requests.length, 2, 'empty pages need no name resolution');
    const aborted = new AbortController(); aborted.abort();
    await assert.rejects(client.search('no-match', 8, aborted.signal), error => error.name === 'AbortError');
    assert.equal(requests.length, 2, 'cancelled cache hits are not delivered');
    await assert.rejects(client.search('x', 201), RangeError);
    client.dispose();
  }, url => url.pathname.endsWith('/resources') ? {...answer(url), resources: []} : answer(url));
  await fixture(async requests => {
    const client = new CatalogResourceClient('pack', 'zh_cn');
    await assert.rejects(client.search('x', 8), /offline/);
    assert.equal(requests.length, 1);
    client.dispose();
  }, () => { throw new Error('offline'); });
});

test('icon addresses carry generation and safely escape pack/key identifiers', () => {
  const url = new URL(publishedIconUrl('包 /一', 'gen/1', 'key/a'), 'http://127.0.0.1');
  assert.equal(url.searchParams.get('generation'), 'gen/1');
  assert.ok(url.pathname.includes('/key%2Fa/icon'));
});

test('item list forwards cursor, seek, filters and ordering without client sorting or body reads', async () => {
  await fixture(async requests => {
    const client = new CatalogResourceClient('pack', 'zh_cn');
    const result = await client.itemPage({generation: 'generation-1', q: '#doors', ns: 'mc', f: '#c:wood:1', fmode: 'or', sort: 'type', dir: 'desc', seek: 'last', total: 1, limit: 200});
    assert.equal(result.items[0].keyId, item.keyId);
    assert.equal(result.items[0].icon.status, 'none');
    assert.equal(requests.length, 2);
    const query = requests[0].url.searchParams;
    for (const [key, value] of Object.entries({kind: 'item_model', registry: 'item', generation: 'generation-1', q: '#doors', ns: 'mc', f: '#c:wood:1', fmode: 'or', sort: 'type', dir: 'desc', seek: 'last', total: '1', limit: '200'})) assert.equal(query.get(key), value);
    client.dispose();
  });
});

test('production search requests match the fixture replayed through real backend routes', async () => {
  const expected = JSON.parse(await readFile(new URL('../src/api/fixtures/catalog-ui-requests.json', import.meta.url), 'utf8'));
  await fixture(async requests => {
    const client = new CatalogResourceClient('p', 'zh_cn');
    await client.search('bamboo', 8);
    assert.deepEqual(requests.map(({url}) => ({path: url.pathname, query: Object.fromEntries(url.searchParams)})), expected);
    client.dispose();
  }, url => {
    const result = answer(url);
    if (result.resources) result.resources = result.resources.map(row => ({...row, id: 'minecraft:bamboo'}));
    if (result.resolved) result.resolved = result.resolved.map(row => ({...row, id: 'minecraft:bamboo'}));
    return result;
  });
});

test('metadata helpers share a pinned generation and match the real-route request fixture', async () => {
  const expected = JSON.parse(await readFile(new URL('../src/api/fixtures/catalog-ui-metadata-requests.json', import.meta.url), 'utf8'));
  await fixture(async requests => {
    const client = new CatalogResourceClient('p', 'zh_cn');
    const hints = await client.suggestions('');
    assert.deepEqual(hints.map(h => h.value), ['@minecraft', '#demo:tools']);
    assert.equal((await client.filterCounts('@minecraft:1', 'and')).combined, 3);
    assert.equal(await client.namespaceCount('minecraft'), 3, 'one returned row must not replace the whole matching count');
    assert.deepEqual(requests.map(({url}) => ({path: url.pathname, query: Object.fromEntries(url.searchParams)})), expected);
    assert.ok(requests.every(({url}) => !url.searchParams.has('view')));
    client.dispose();
  });
});

test('prefix hints query remote tags/namespaces and search preview keeps full matching total', async () => {
  await fixture(async requests => {
    const client = new CatalogResourceClient('p', 'zh_cn');
    await client.suggestions('#c:doors');
    assert.equal(requests[1].url.searchParams.get('needle'), 'c:doors');
    assert.equal(requests[1].url.searchParams.get('limit'), '20');
    await client.suggestions('@mine');
    assert.equal(requests[2].url.searchParams.get('prefix'), 'mine');
    const result = await client.search('bamboo', 30, undefined, true);
    assert.equal(result.hits.length, 1); assert.equal(result.total, 5000);
    assert.equal(requests[3].url.searchParams.get('total'), '1');
    assert.equal(requests[3].url.searchParams.get('limit'), '30');
    client.dispose();
  });
});

test('viewport pages expose labels without rendering a page of icons', async () => {
  await fixture(async requests => {
    const client = new CatalogResourceClient('pack', 'zh_cn');
    const result = await client.itemPage({generation:'generation-1', limit:200}, undefined, true);
    assert.equal(requests.length, 1);
    assert.equal(result.items[0].keyId, item.keyId);
    assert.equal(result.items[0].displayName, item.displayName);
    assert.equal(result.items[0].icon, undefined);
    const names = await client.names(result.generation, [item.id]);
    assert.equal(names.resolved[0].icon.status, 'none');
    assert.equal(requests.length, 2);
    client.dispose();
  });
});

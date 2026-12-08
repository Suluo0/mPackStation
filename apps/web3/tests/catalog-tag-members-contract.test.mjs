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
const members = await bundle('src/api/catalogTagMembers.ts');
const query = await bundle('src/api/catalogQuery.ts');
const http = JSON.parse(await readFile(appRoot + 'src/api/fixtures/catalog-tag-members.json', 'utf8'));

/* The Go HTTP test writes this same file from live responses and refuses to pass
   when it drifts, so these assertions grade a real server body rather than a
   hand-written example. Only the per-database generation id and cursor are
   placeholdered. */
test('the recorded live HTTP bodies pass the zod boundary unchanged', () => {
  const page = members.catalogTagMemberPageSchema.parse(http.members);
  assert.equal(page.generation, '<generation>');
  assert.equal(page.tagKeyId, 'key-992d811ad81b2dcb15c4fbb7');
  assert.equal(page.tagId, 'demo:tools');
  assert.equal(page.kind, 'tag');
  assert.equal(page.registry, 'item');
  assert.equal(page.locale, 'zh_cn');
  assert.equal(page.limit, 50);
  assert.equal(page.total, 2);
  assert.equal(page.stale, false);
  assert.equal(page.completeness, 'complete');
  assert.equal(page.nextCursor, '');
  // The page order is the published sort order, so a member's position is not the
  // order the tag file listed its entries in.
  assert.deepEqual(page.members.map(row => row.id), ['demo:hinge', 'minecraft:bamboo']);
  const hinge = page.members[0];
  assert.deepEqual(hinge.evidence, []);
  assert.equal(hinge.evidenceTruncated, false);
  assert.equal(hinge.certainty, 'confirmed');
  assert.equal(hinge.keyId, 'key-b6bbc6a35f3c883f433051c0');
  // This member's icon was attempted and failed, so the generation records the failure
  // with the renderer's reason and no byte-level claim.
  assert.deepEqual(hinge.icon, {status: 'missing', mime: '', width: 0, height: 0, rendererVersion: 'item-icon-v3', inputSha256: '', reason: 'unsupported_model'});
  const bamboo = page.members[1];
  assert.equal(bamboo.displayName, 'Bamboo');
  assert.equal(bamboo.resolvedLocale, 'zh_cn');
  assert.equal(bamboo.icon.status, 'ready');
  assert.equal(bamboo.icon.rendererVersion, 'item-icon-v3');
  assert.equal(bamboo.icon.inputSha256, '61cedf5301bc05f0973e0320a4fedf7e59110b3f6903773af5675a25d7409859');

  const first = members.catalogTagMemberPageSchema.parse(http.firstPage);
  assert.equal(first.members.length, 1);
  assert.equal(first.limit, 1);
  assert.equal(first.nextCursor, '<cursor>');
  // A caller that did not ask for a count must not have one invented for it.
  assert.equal('total' in http.firstPage, false);
  assert.equal(first.total ?? undefined, undefined);

  const sibling = members.catalogTagMemberPageSchema.parse(http.sibling);
  assert.equal(sibling.tagId, 'minecraft:pickaxes');
  assert.equal(sibling.members.length, 1);
  // minecraft:chest has no en_us name, so the page's fallback chain shows the id.
  assert.equal(sibling.locale, 'en_us');
  assert.equal(sibling.members[0].resolvedLocale, '');
  assert.equal(sibling.members[0].displayName, 'minecraft:chest');
  // The sibling tag's member was never attempted for an icon, so it stays 'none' with
  // no facts: 'none' is not this build saying a key is unsupported.
  assert.deepEqual(sibling.members[0].icon, {status: 'none', mime: '', width: 0, height: 0, rendererVersion: '', inputSha256: '', reason: ''});

  const pinned = members.catalogTagMemberPageSchema.parse(http.pinned);
  assert.equal(pinned.stale, true);
  assert.deepEqual(pinned.members.map(row => row.displayName), ['Hinge', 'Bamboo']);
  const current = members.catalogTagMemberPageSchema.parse(http.current);
  assert.equal(current.stale, false);
  assert.equal(current.total, 1);
  assert.equal(current.members[0].displayName, '新竹');
});

test('a member row reuses the page summary fields and drops only relations', () => {
  const display = Object.keys(query.catalogResourceSummarySchema.shape).filter(key => key !== 'relations');
  const shape = Object.keys(members.catalogTagMemberSchema.shape).sort();
  assert.deepEqual(shape, [...display, 'certainty', 'icon', 'evidence', 'evidenceTruncated'].sort());
  // A relation list this read never loaded would read as "this member has none".
  assert.equal(shape.includes('relations'), false);
  assert.deepEqual(Object.keys(http.members.members[0]).sort(), shape);

  const envelope = ['generation', 'stale', 'completeness'];
  const pageShape = Object.keys(members.catalogTagMemberPageSchema.shape).sort();
  assert.deepEqual(pageShape, [...envelope, 'locale', 'tagKeyId', 'tagId', 'kind', 'registry', 'limit', 'nextCursor', 'total', 'members'].sort());
  assert.deepEqual(Object.keys(http.members).sort(), pageShape);
});

const readyRow = http.members.members[1];
const evidenceRow = {definitionId: 'definition-1', definitionPath: 'data/demo/tags/tools.json', sourceId: 'source-1', sourceName: 'Demo', entryOrdinal: 0, nestedPath: '[]'};
const withEvidence = (count, truncated) => ({...readyRow, evidence: Array(count).fill(evidenceRow), evidenceTruncated: truncated});

/* The recorded pages come from catalog-only tags, whose generation holds no
   definition evidence, so the evidence-bearing branches are graded against a row
   built from a recorded member. The publisher-written evidence rows themselves are
   read back from the parse pipeline in internal/store/catalog_query_tag_members_test.go. */
test('zod keeps the member, evidence and page budgets and fails closed', () => {
  assert.equal(members.catalogTagMemberSchema.safeParse(withEvidence(4, false)).success, true);
  assert.equal(members.catalogTagMemberSchema.safeParse(withEvidence(4, true)).success, true);
  assert.equal(members.catalogTagMemberPageSchema.safeParse({...http.members, members: Array(200).fill(readyRow), total: 200}).success, true);
  assert.equal(members.catalogTagMemberPageSchema.safeParse({...http.members, members: Array(201).fill(readyRow)}).success, false);
  assert.equal(members.catalogTagMemberSchema.safeParse(withEvidence(5, true)).success, false);
  // Truncation is only ever set once a fifth row was dropped, so a short list that
  // claims it is not a state this reader can show honestly.
  assert.equal(members.catalogTagMemberSchema.safeParse(withEvidence(3, true)).success, false);
  assert.equal(members.catalogTagMemberSchema.safeParse({...readyRow, evidence: null}).success, false);
  assert.equal(members.catalogTagMemberSchema.safeParse({...readyRow, certainty: 'likely'}).success, false);
  assert.equal(members.catalogTagMemberSchema.safeParse({...readyRow, certainty: undefined}).success, false);
  assert.equal(members.catalogTagMemberSchema.safeParse({...readyRow, keyId: ''}).success, false);
  // A nested path that is not a JSON array path is not something this page can show.
  assert.equal(members.catalogTagMemberEvidenceSchema.safeParse({...evidenceRow, nestedPath: '{"a":1}'}).success, false);
  assert.equal(members.catalogTagMemberEvidenceSchema.safeParse({...evidenceRow, nestedPath: 'values/0'}).success, false);
  assert.equal(members.catalogTagMemberEvidenceSchema.safeParse({...evidenceRow, nestedPath: '[1,"values"]'}).success, true);
  assert.equal(members.catalogTagMemberEvidenceSchema.safeParse({...evidenceRow, definitionId: ''}).success, false);
  assert.equal(members.catalogTagMemberEvidenceSchema.safeParse({...evidenceRow, entryOrdinal: -1}).success, false);
  assert.equal(members.catalogTagMemberEvidenceSchema.safeParse({...evidenceRow, entryOrdinal: 1.5}).success, false);
  // The icon keeps the shared /catalog/names semantics, including its fail-closed states.
  assert.equal(members.catalogTagMemberSchema.safeParse({...readyRow, icon: {...readyRow.icon, status: 'failed'}}).success, false);
  assert.equal(members.catalogTagMemberSchema.safeParse({...readyRow, icon: {...readyRow.icon, inputSha256: 'not-a-hash'}}).success, false);
  assert.equal(members.catalogTagMemberSchema.safeParse({...readyRow, icon: {...readyRow.icon, status: 'none'}}).success, false);
  assert.equal(members.catalogTagMemberSchema.safeParse({...readyRow, icon: {...readyRow.icon, reason: 'missing_texture'}}).success, false);
  // The recorded failure row passes as published, and loses its only claim if the
  // reason is dropped or a byte fact is invented for it.
  const failedRow = http.members.members[0];
  assert.equal(members.catalogTagMemberSchema.safeParse(failedRow).success, true);
  assert.equal(members.catalogTagMemberSchema.safeParse({...failedRow, icon: {...failedRow.icon, reason: ''}}).success, false);
  assert.equal(members.catalogTagMemberSchema.safeParse({...failedRow, icon: {...failedRow.icon, mime: 'image/png'}}).success, false);
  assert.equal(members.catalogTagMemberSchema.safeParse({...failedRow, icon: {...failedRow.icon, rendererVersion: ''}}).success, false);

  assert.equal(members.catalogTagMemberPageSchema.safeParse({...http.members, total: 1}).success, false);
  assert.equal(members.catalogTagMemberPageSchema.safeParse({...http.members, total: -1}).success, false);
  assert.equal(members.catalogTagMemberPageSchema.safeParse({...http.members, kind: 'item_model'}).success, false);
  assert.equal(members.catalogTagMemberPageSchema.safeParse({...http.members, tagKeyId: ''}).success, false);
  assert.equal(members.catalogTagMemberPageSchema.safeParse({...http.members, generation: ''}).success, false);
  assert.equal(members.catalogTagMemberPageSchema.safeParse({...http.members, limit: 0}).success, false);
  assert.equal(members.catalogTagMemberPageSchema.safeParse({...http.members, limit: 201}).success, false);
  assert.equal(members.catalogTagMemberPageSchema.safeParse({...http.members, stale: 'false'}).success, false);
  assert.equal(members.catalogTagMemberPageSchema.safeParse({...http.members, members: undefined}).success, false);
  // Only a full page may hand back a cursor; a short page offering one would loop.
  assert.equal(members.catalogTagMemberPageSchema.safeParse({...http.members, members: [readyRow], nextCursor: '<cursor>'}).success, false);
  assert.equal(members.catalogTagMemberPageSchema.safeParse({...http.firstPage, nextCursor: ''}).success, true);
});

const withFetch = async (payload, run) => {
  const oldFetch = globalThis.fetch, oldWindow = globalThis.window;
  const requests = [];
  globalThis.window = {setTimeout, clearTimeout};
  globalThis.fetch = async (url, options) => {requests.push({url, options}); return new Response(JSON.stringify(payload));};
  try {return await run(requests);} finally {globalThis.fetch = oldFetch; globalThis.window = oldWindow;}
};

test('the member page hits the registered route once with the pinned version', async () => {
  await withFetch(http.members, async requests => {
    const result = await members.listCatalogTagMembers('新 包/一', {tagKeyId: 'key 1/2', generation: 'gen-9', locale: 'zh_cn', limit: 20, total: 1});
    assert.deepEqual(result, http.members);
    assert.equal(requests.length, 1);
    const url = new URL(requests[0].url, 'http://127.0.0.1');
    assert.equal(url.pathname, '/api/packs/%E6%96%B0%20%E5%8C%85%2F%E4%B8%80/catalog/tag-members');
    assert.equal(url.searchParams.get('tagKeyId'), 'key 1/2');
    assert.equal(url.searchParams.get('generation'), 'gen-9');
    assert.equal(url.searchParams.get('locale'), 'zh_cn');
    assert.equal(url.searchParams.get('limit'), '20');
    assert.equal(url.searchParams.get('total'), '1');
  });
  await withFetch(http.firstPage, async requests => {
    await members.listCatalogTagMembers('p', {tagKeyId: 'key-9', cursor: http.firstPage.nextCursor, limit: 1});
    const url = new URL(requests[0].url, 'http://127.0.0.1');
    assert.equal(url.searchParams.get('cursor'), '<cursor>');
    assert.equal(url.searchParams.has('generation'), false);
    assert.equal(url.searchParams.has('total'), false);
  });
  await withFetch(http.members, async requests => {
    await members.listCatalogTagMembers('p', {tagKeyId: 'key-9'});
    assert.equal(new URL(requests[0].url, 'http://127.0.0.1').search, '?tagKeyId=key-9', 'an unpinned member read must send no extra parameters');
  });
  await withFetch(http.pinned, async requests => {
    const result = await members.listCatalogTagMembers('p', {tagKeyId: 'key-9', generation: 'gen-9'});
    assert.equal(result.stale, true);
    assert.equal(requests.length, 1);
  });
});

test('a conflict, an absent tag or an oversized page is one error, never a fallback read', async () => {
  const oldFetch = globalThis.fetch, oldWindow = globalThis.window;
  globalThis.window = {setTimeout, clearTimeout};
  try {
    for (const [code, status] of [['catalog_key_not_found', 404], ['catalog_cursor_conflict', 409], ['catalog_not_built', 409], ['catalog_query_too_large', 413], ['invalid_argument', 400], ['pack_not_found', 404]]) {
      let calls = 0;
      globalThis.fetch = async () => {calls++; return new Response(JSON.stringify({error: {code, message: '需要重新读取'}}), {status});};
      await assert.rejects(members.listCatalogTagMembers('p', {tagKeyId: 'key-9', generation: 'gen-1'}), error => error.status === status && error.code === code);
      assert.equal(calls, 1, `${code} must not be retried against a newer catalog`);
    }
  } finally {globalThis.fetch = oldFetch; globalThis.window = oldWindow;}
});

test('a late member page is cancelled when the scope changes', async () => {
  const oldFetch = globalThis.fetch, oldWindow = globalThis.window;
  globalThis.window = {setTimeout, clearTimeout};
  const controller = new AbortController();let calls = 0;
  globalThis.fetch = async (_url, {signal}) => {calls++; return new Promise((_resolve, reject) => {if (signal.aborted) reject(signal.reason);else signal.addEventListener('abort', () => reject(signal.reason), {once: true});});};
  try {
    const pending = [members.listCatalogTagMembers('p', {tagKeyId: 'key-9', generation: 'gen-1'}, controller.signal), members.listCatalogTagMembers('p', {tagKeyId: 'key-8', generation: 'gen-1'}, controller.signal)];
    controller.abort(new DOMException('项目已切换', 'AbortError'));
    for (const read of pending) await assert.rejects(read, error => error.name === 'AbortError');
    assert.equal(calls, 2);
  } finally {globalThis.fetch = oldFetch; globalThis.window = oldWindow;}
});

test('this read never borrows the whole-catalog snapshot', async () => {
  const source = await readFile(appRoot + 'src/api/catalogTagMembers.ts', 'utf8');
  assert.doesNotMatch(source, /getWorkbenchCatalog|catalogSnapshot|catalog\.getItemCatalog/);
  assert.match(source, /from '\.\/catalogQuery'/, 'the member schema must import the page summary schema');
  assert.match(source, /from '\.\/catalogDetail'/, 'the icon status must reuse the shared icon semantics');
});

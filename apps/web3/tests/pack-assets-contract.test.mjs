import test from 'node:test';
import assert from 'node:assert/strict';
import {build} from 'esbuild';
import {mkdtemp, writeFile, rm} from 'node:fs/promises';
import {tmpdir} from 'node:os';
import {join} from 'node:path';
import {pathToFileURL} from 'node:url';

const compiled = await build({entryPoints: [new URL('../src/api/packAssets.ts', import.meta.url).pathname.replace(/^\/(\w:)/, '$1')], bundle: true, write: false, platform: 'node', format: 'esm'});
const dir = await mkdtemp(join(tmpdir(), 'mpack-assets-contract-'));
let api;
try { const p = join(dir, 'assets.mjs'); await writeFile(p, compiled.outputFiles[0].text); api = await import(pathToFileURL(p).href); }
finally { await rm(dir, {recursive: true, force: true}); }
const asset = {id: 'asset-1', kind: 'resourcepack', name: '中文资源包', path: 'resourcepacks/中文 GUI.zip', sha1: 'a'.repeat(40), sizeBytes: 200};
test('asset schema accepts real file roles and rejects synthetic mods or malformed hashes', () => {
  assert.equal(api.packAssetSchema.parse(asset).path, asset.path);
  assert.equal(api.packAssetSchema.safeParse({...asset, kind: 'mod'}).success, false);
  assert.equal(api.packAssetSchema.safeParse({...asset, sha1: ''}).success, false);
});
test('reclassification adapts the real response and refreshes only the affected pack', async () => {
  const oldFetch = globalThis.fetch, oldWindow = globalThis.window;
  let request, event;
  globalThis.window = {setTimeout, clearTimeout, dispatchEvent: value => {event = value;}};
  globalThis.fetch = async (url, options) => {request = {url, options}; return new Response(JSON.stringify(asset));};
  try {
    const result = await api.reclassifyResourcepack('pack/1', 'mod/2');
    assert.equal(result.kind, 'resourcepack');
    assert.equal(request.url, '/api/packs/pack%2F1/mods/mod%2F2/reclassify-resourcepack');
    assert.equal(request.options.method, 'POST');
    assert.equal(event.type, api.packAssetsChanged);
    assert.deepEqual(event.detail, {packId: 'pack/1'});
  } finally {globalThis.fetch = oldFetch; globalThis.window = oldWindow;}
});
test('asset listing uses the backend API path and validates its envelope', async () => {
  const oldFetch = globalThis.fetch, oldWindow = globalThis.window;
  let requested;
  globalThis.window = {setTimeout, clearTimeout};
  globalThis.fetch = async url => {requested = url; return new Response(JSON.stringify({items: [asset], total: 1, next_cursor: null}));};
  try {
    assert.deepEqual(await api.listPackAssets('pack/1'), [asset]);
    assert.equal(requested, '/api/packs/pack%2F1/assets');
  } finally {globalThis.fetch = oldFetch; globalThis.window = oldWindow;}
});
test('a saved classification still refreshes when queuing the catalog fails', async () => {
  const oldFetch = globalThis.fetch, oldWindow = globalThis.window;
  const events = [];
  globalThis.window = {setTimeout, clearTimeout, dispatchEvent: event => events.push(event)};
  globalThis.fetch = async () => new Response(JSON.stringify({error: {code: 'catalog_enqueue_failed', message: '已归类，更新未启动'}}), {status: 503});
  try {
    await assert.rejects(api.reclassifyResourcepack('pack-1', 'mod-1'), /已归类/);
    assert.equal(events.length, 1);
    assert.deepEqual(events[0].detail, {packId: 'pack-1'});
    globalThis.fetch = async () => new Response(JSON.stringify({error: {code: 'resourcepack_hash_mismatch', message: '不一致'}}), {status: 422});
    await assert.rejects(api.reclassifyResourcepack('pack-1', 'mod-1'), /不一致/);
    assert.equal(events.length, 1);
  } finally {globalThis.fetch = oldFetch; globalThis.window = oldWindow;}
});

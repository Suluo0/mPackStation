import test from 'node:test';
import assert from 'node:assert/strict';
import {build} from 'esbuild';
import {mkdtemp, writeFile, rm} from 'node:fs/promises';
import {tmpdir} from 'node:os';
import {join} from 'node:path';
import {pathToFileURL} from 'node:url';

const compiled = await build({entryPoints: [new URL('../src/app/developmentRefreshTrace.ts', import.meta.url).pathname.replace(/^\/(\w:)/, '$1')], bundle: true, write: false, platform: 'node', format: 'esm'});
const dir = await mkdtemp(join(tmpdir(), 'mpack-refresh-trace-'));
let api;
try { const p = join(dir, 'trace.mjs'); await writeFile(p, compiled.outputFiles[0].text); api = await import(pathToFileURL(p).href); }
finally { await rm(dir, {recursive: true, force: true}); }
function storage() {
  let raw = null;
  return {getItem: () => raw, setItem: (_key, value) => {raw = value;}, entries: () => JSON.parse(raw)};
}
test('trace survives a document restart, bounds count and includes actual signal details', () => {
  const saved = storage();
  const record = api.createRefreshRecorder(saved, () => new Date('2026-10-08T06:00:00Z'));
  for (let i=0;i<60;i++) record('module-update', {paths: [`/src/${i}.tsx`]});
  assert.equal(saved.entries().length, 40);
  assert.equal(saved.entries()[0].detail.paths[0], '/src/20.tsx');
  record('full-reload-request', {path: '/index.html'});
  api.createRefreshRecorder(saved)('document-start', {navigation: 'reload', timeOrigin: 123});
  assert.equal(saved.entries().at(-2).kind, 'full-reload-request');
  assert.equal(saved.entries().at(-1).detail.navigation, 'reload');
});
test('oversized payloads, corrupt storage and quota errors cannot disrupt the app', () => {
  const saved = storage(), record = api.createRefreshRecorder(saved);
  for (let i=0;i<100;i++) record('module-update', {paths: Array.from({length:200}, () => 'x'.repeat(4000))});
  assert.ok(saved.getItem().length <= 32768);
  assert.ok(saved.entries().length <= 40);
  assert.equal(saved.entries().at(-1).detail.paths.length, 12);
  assert.equal(saved.entries().at(-1).detail.paths[0].length, 200);
  saved.setItem('', '{bad'); record('dev-disconnected');
  assert.deepEqual(saved.entries().map(e => e.kind), ['dev-disconnected']);
  assert.doesNotThrow(() => api.createRefreshRecorder({getItem: () => {throw new Error('denied');}, setItem: () => {throw new Error('quota');}})('document-start'));
});
test('development signals are distinguished and every listener is removed on dispose', () => {
  const oldWindow = globalThis.window, oldDocument = globalThis.document, saved = storage(), listeners = new Map();
  let inspected;
  globalThis.window = {sessionStorage: saved};
  globalThis.document = {documentElement: {setAttribute: (_name, value) => {inspected = value;}, removeAttribute: () => {inspected = null;}}};
  const hot = {on: (name, fn) => listeners.set(name, fn), off: (name, fn) => {assert.equal(listeners.get(name), fn); listeners.delete(name);}};
  try {
    const dispose = api.installDevelopmentRefreshTrace(hot);
    listeners.get('vite:afterUpdate')({updates:[{path:'/src/panels/SourcesPanel.tsx?t=1'}]});
    listeners.get('vite:beforeFullReload')({path:'/index.html', triggeredBy:'/src/main.tsx'});
    listeners.get('vite:ws:disconnect')({});
    listeners.get('vite:ws:connect')({});
    assert.deepEqual(saved.entries().map(e => e.kind), ['document-start','module-update','full-reload-request','dev-disconnected','dev-connected']);
    assert.deepEqual(saved.entries()[1].detail.paths, ['/src/panels/SourcesPanel.tsx']);
    assert.equal(inspected, saved.getItem());
    dispose(); assert.equal(listeners.size, 0);
    assert.equal(inspected, null);
  } finally {globalThis.window = oldWindow; globalThis.document = oldDocument;}
});

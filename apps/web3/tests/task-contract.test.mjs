import test from 'node:test';
import assert from 'node:assert/strict';
import {mkdtemp, readFile, writeFile, rm} from 'node:fs/promises';
import {tmpdir} from 'node:os';
import {join} from 'node:path';
import {pathToFileURL} from 'node:url';
import {build} from 'esbuild';

// Bundle the real adapter so Node exercises the same schema and response path as Vite.
const compiled = await build({entryPoints: [new URL('../src/api/tasks.ts', import.meta.url).pathname.replace(/^\/(\w:)/, '$1')],
  bundle: true, write: false, platform: 'node', format: 'esm'});
const bundleDir = await mkdtemp(join(tmpdir(), 'mpack-task-contract-'));
let api;
try {
  const bundlePath = join(bundleDir, 'tasks.mjs');
  await writeFile(bundlePath, compiled.outputFiles[0].text);
  api = await import(pathToFileURL(bundlePath).href);
} finally { await rm(bundleDir, {recursive: true, force: true}); }
const fixture = JSON.parse(await readFile(new URL('../src/api/fixtures/task-local-offset.json', import.meta.url), 'utf8'));

test('task detail accepts the actual Windows local-offset completion response', async () => {
  const previousWindow = globalThis.window, previousFetch = globalThis.fetch;
  globalThis.window = {setTimeout, clearTimeout};
  globalThis.fetch = async () => new Response(JSON.stringify(fixture));
  try {
    const result = await api.getTask(fixture.id);
    assert.equal(result.status, 'success');
    assert.equal(result.finishedAt, fixture.finishedAt);
  } finally {
    globalThis.window = previousWindow;
    globalThis.fetch = previousFetch;
  }
});

test('task times accept UTC, positive/negative offsets and null, but reject unzoned or malformed values', () => {
  for (const timestamp of ['2026-10-07T16:31:52.452Z', '2026-10-08T00:31:52.452+08:00', '2026-10-07T11:31:52.452-05:00', null]) {
    assert.equal(api.taskSchema.safeParse({...fixture, startedAt: timestamp, finishedAt: timestamp}).success, true);
  }
  for (const timestamp of ['2026-10-08T00:31:52', '2026-10-08 00:31:52', '2026-10-08T25:31:52+08:00', 'yesterday']) {
    assert.equal(api.taskSchema.safeParse({...fixture, startedAt: timestamp}).success, false);
  }
});

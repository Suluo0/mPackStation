import test from 'node:test';
import assert from 'node:assert/strict';
import {mkdtemp, writeFile, unlink, rmdir} from 'node:fs/promises';
import {tmpdir} from 'node:os';
import {join} from 'node:path';
import {pathToFileURL} from 'node:url';
import {build} from 'esbuild';

const compiled = await build({entryPoints: [new URL('../src/app/contentTaskRefresh.ts', import.meta.url).pathname.replace(/^\/(\w:)/, '$1')], bundle: true, write: false, platform: 'node', format: 'esm'});
const dir = await mkdtemp(join(tmpdir(), 'mpack-content-refresh-'));
const file = join(dir, 'refresh.mjs');
let refresh;
try {
  await writeFile(file, compiled.outputFiles[0].text);
  refresh = (await import(pathToFileURL(file).href)).contentTasksFinished;
} finally { await unlink(file); await rmdir(dir); }

const task = (id, status, packId = 'pack-a', type = 'parse_mod_content') => ({id, status, packId, type});

test('historical completions establish a baseline without triggering refresh', () => {
  assert.equal(refresh(null, [task('old', 'success')], 'pack-a'), false);
});

test('success, failed batches and cancellations refresh their durable partial results once', () => {
  for (const status of ['success', 'failed', 'cancelled']) {
    const previous = [task('parse', 'running')], current = [task('parse', status)];
    assert.equal(refresh(previous, current, 'pack-a'), true);
    assert.equal(refresh(current, current.map(t => ({...t})), 'pack-a'), false);
  }
});

test('fast tasks completed entirely between polls still refresh', () => {
  const before = [task('old', 'success')];
  const after = [task('fast', 'failed'), ...before];
  assert.equal(refresh(before, after, 'pack-a'), true);
});

test('another pack, unrelated tasks and nonterminal progress do not refresh content', () => {
  const before = [task('catalog', 'running')];
  assert.equal(refresh(before, [task('catalog', 'running'), task('other', 'success', 'pack-b'), task('build', 'success', 'pack-a', 'build')], 'pack-a'), false);
  assert.equal(refresh(before, [task('catalog', 'success')], null), false);
});

test('a catalog completion is observed even when a parse finished in the same poll', () => {
  const before = [task('parse', 'running'), task('catalog', 'queued', 'pack-a', 'catalog_init')];
  const after = [task('parse', 'failed'), task('catalog', 'success', 'pack-a', 'catalog_init')];
  assert.equal(refresh(before, after, 'pack-a'), true);
  assert.equal(refresh(after, after, 'pack-a'), false);
});

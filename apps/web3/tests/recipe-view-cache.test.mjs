import test from 'node:test';
import assert from 'node:assert/strict';
import {build} from 'esbuild';
import {mkdtemp, writeFile, rm} from 'node:fs/promises';
import {tmpdir} from 'node:os';
import {join} from 'node:path';
import {pathToFileURL} from 'node:url';

const compiled = await build({entryPoints: [new URL('../src/editor/recipeView.ts', import.meta.url).pathname.replace(/^\/(\w:)/, '$1')], bundle: true, write: false, platform: 'node', format: 'esm'});
const dir = await mkdtemp(join(tmpdir(), 'mpack-recipe-cache-'));
let makeRecipeViewCache;
try {
  const file = join(dir, 'views.mjs');
  await writeFile(file, compiled.outputFiles[0].text);
  ({makeRecipeViewCache} = await import(pathToFileURL(file).href));
} finally { await rm(dir, {recursive: true, force: true}); }
const recipe = i => ({id: `fixture:r${i}`, type: 'fixture:machine', status: 'unsupported', diagnostics: [], refs: [], payload: {}});

test('browsing thousands of recipes releases old views while retaining recently used views', () => {
  const view = makeRecipeViewCache({itemById: new Map(), tagById: new Map()});
  const first = view(recipe(0));
  const cold = view(recipe(1));
  for (let i = 2; i < 256; i++) view(recipe(i));
  assert.equal(view(recipe(0)), first);
  const recent = view(recipe(255));
  for (let i = 256; i < 400; i++) view(recipe(i));
  assert.equal(view(recipe(255)), recent);
  assert.notEqual(view(recipe(1)), cold);
  for (let i = 400; i < 2000; i++) view(recipe(i));
  assert.notEqual(view(recipe(0)), first);
});

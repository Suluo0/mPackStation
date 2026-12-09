import test from 'node:test';
import assert from 'node:assert/strict';
import {build} from 'esbuild';
import {mkdtemp, writeFile, rm} from 'node:fs/promises';
import {fileURLToPath, pathToFileURL} from 'node:url';
import {join, resolve} from 'node:path';

// Render the production preview with bounded server data; request semantics are
// checked by catalog-resource-client and the shared fixture's real Go route tests.
const appRoot = fileURLToPath(new URL('../', import.meta.url));
const compiled = await build({
  stdin: {contents: `
    import {createElement} from 'react';
    import {renderToStaticMarkup} from 'react-dom/server';
    import {MemoryRouter} from './src/__tests__/fixtureRouter';
    import {CatalogSearchResultsView} from './src/panels/CatalogSearchResults';
    export function renderResults(result, q) {
      return renderToStaticMarkup(createElement(MemoryRouter, {initialEntries:['/?pack=fixture']},
        createElement(CatalogSearchResultsView, {q, result})));
    }
  `, resolveDir:appRoot, loader:'js'},
  bundle:true, write:false, platform:'node', format:'esm', packages:'external',
  outfile:join(appRoot, 'search.mjs'),
});
const nodeModules = resolve(appRoot, 'node_modules');
const temporary = await mkdtemp(join(nodeModules, '.mpack-search-test-'));
let renderResults;
try {
  const path = join(temporary, 'search.mjs');
  const module = compiled.outputFiles.find(output => output.path.endsWith('.mjs'));
  assert.ok(module, 'esbuild emitted a JavaScript module alongside the CSS');
  await writeFile(path, module.text);
  ({renderResults} = await import(pathToFileURL(path).href));
} finally {
  assert.ok(resolve(temporary).startsWith(nodeModules + '/') || resolve(temporary).startsWith(nodeModules + '\\'));
  await rm(temporary, {recursive:true, force:true});
}
const result = (total, size = Math.min(30, total)) => ({generation: 'g1', stale: false, total,
  hits: Array.from({length: size}, (_,i) => ({id:`fixture:item_${i}`,keyId:`key-${i}`,displayName:`测试物品 ${i}`,resolvedLocale:'zh_cn',
    icon:{status:'none',mime:'',width:0,height:0,rendererVersion:'',inputSha256:'',reason:''}}))});
const rows = html => (html.match(/class="p-row click/g) ?? []).length;

test('a broad tag search reports 38,235 matches from a page of only 30 rows', () => {
  const html = renderResults(result(38235), '#browse');
  assert.equal(rows(html), 30);
  assert.match(html, /标签命中 38235/);
  assert.match(html, /查看全部 38235 个物品/);
});

test('ordinary search reports its full count and offers the same complete-result route', () => {
  const html = renderResults(result(38235), '测试物品');
  assert.equal(rows(html), 30);
  assert.match(html, /命中 38235/);
  assert.match(html, /查看全部 38235 个物品/);
});

test('small results stay complete and empty searches do not offer a misleading view-all action', () => {
  assert.equal(rows(renderResults(result(8), '#browse')), 8);
  assert.doesNotMatch(renderResults(result(8), '#browse'), /查看全部/);
  assert.match(renderResults(result(0), '#absent'), /没有找到匹配/);
  assert.doesNotMatch(renderResults(result(0), '#absent'), /查看全部/);
});

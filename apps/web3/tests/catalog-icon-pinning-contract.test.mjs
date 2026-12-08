import test from 'node:test';
import assert from 'node:assert/strict';
import {build} from 'esbuild';
import {fileURLToPath} from 'node:url';

const appRoot = fileURLToPath(new URL('../', import.meta.url));
const compiled = await build({entryPoints:[appRoot+'src/editor/recipeUtils.ts'],bundle:true,write:false,platform:'node',format:'esm'});
const utils = await import(`data:text/javascript;base64,${Buffer.from(compiled.outputFiles[0].text).toString('base64')}`);

test('legacy icon URLs can pin the displayed catalog generation while old callers remain compatible', () => {
  assert.equal(utils.iconUrl('pack /中','demo:iron'),'/api/packs/pack%20%2F%E4%B8%AD/catalog/icon?itemId=demo%3Airon');
  const pinned = new URL(utils.iconUrl('pack /中','demo:iron','gen-7'),'http://127.0.0.1');
  assert.equal(pinned.pathname,'/api/packs/pack%20%2F%E4%B8%AD/catalog/icon');
  assert.equal(pinned.searchParams.get('itemId'),'demo:iron');
  assert.equal(pinned.searchParams.get('generation'),'gen-7');
});

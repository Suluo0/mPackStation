import test from 'node:test';
import assert from 'node:assert/strict';
import {build} from 'esbuild';
import {fileURLToPath} from 'node:url';

const appRoot = fileURLToPath(new URL('../', import.meta.url));
const compiled = await build({entryPoints:[appRoot+'src/api/catalogWire.ts'],bundle:true,write:false,platform:'node',format:'esm'});
const wire = await import(`data:text/javascript;base64,${Buffer.from(compiled.outputFiles[0].text).toString('base64')}`);

const compact = extra => ({version:1,revision:4,builtAt:8,locale:'zh_cn',availableLocales:['zh_cn'],warnings:[],strings:['demo:iron','铁锭','zh_cn','model','','ready',''],
  items:[[0,1,2,3,4,5,6,[],[]]],tags:[],recipes:[],...extra});

test('compact catalog preserves optional generation-pinned item keys without changing item tuples', () => {
  const parsed = wire.compactCatalogSchema.parse(compact({generation:'gen-a',itemKeyIds:['key-a']}));
  assert.equal(parsed.generation,'gen-a');
  assert.equal(parsed.items[0].keyId,'key-a');
  assert.equal(parsed.items[0].id,'demo:iron');

  // Old compact v1 payloads remain accepted during mixed-version updates.
  const old = wire.compactCatalogSchema.parse(compact({}));
  assert.equal(old.items[0].keyId,undefined);
  assert.equal(old.generation,undefined);
  assert.equal(wire.compactCatalogSchema.safeParse(compact({itemKeyIds:[]})).success,false);
});

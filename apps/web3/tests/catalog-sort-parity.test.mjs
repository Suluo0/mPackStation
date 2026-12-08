import test from 'node:test';
import assert from 'node:assert/strict';
import {readFile} from 'node:fs/promises';
import {fileURLToPath} from 'node:url';
import {build} from 'esbuild';

const compiled=await build({entryPoints:[fileURLToPath(new URL('../src/app/catalogSearch.ts',import.meta.url))],bundle:true,write:false,platform:'node',format:'esm'});
const search=await import(`data:text/javascript;base64,${Buffer.from(compiled.outputFiles[0].text).toString('base64')}`);
const fixture=JSON.parse(await readFile(new URL('../../server/internal/store/testdata/frontend-sort.json',import.meta.url),'utf8'));
test('production sorts still match the shared SQL ordering oracle without changing source items',()=>{
 const original=JSON.stringify(fixture.items);
 for(const entry of fixture.cases)assert.deepEqual(search.sortCatalogItems(fixture.items,entry.sort,entry.dir).map(i=>i.id),entry.ids,entry.sort+'/'+entry.dir);
 assert.equal(JSON.stringify(fixture.items),original);
});

import test from 'node:test';
import assert from 'node:assert/strict';
import {build} from 'esbuild';
import {readFile} from 'node:fs/promises';
import {fileURLToPath} from 'node:url';
const appRoot=fileURLToPath(new URL('../',import.meta.url));
const compiled=await build({entryPoints:[appRoot+'src/app/catalogSearch.ts'],bundle:true,write:false,platform:'node',format:'esm'});
const search=await import(`data:text/javascript;base64,${Buffer.from(compiled.outputFiles[0].text).toString('base64')}`);
const fixture=JSON.parse(await readFile(new URL('../../server/internal/store/testdata/frontend-filters.json',import.meta.url),'utf8'));
test('backend filter oracle follows current production predicates, concept order and wire decoding',()=>{
  assert.deepEqual(fixture.concepts,search.TAG_CONCEPTS);
  assert.equal(fixture.items.length,14);assert.equal(fixture.cases.length,1296);
  for(const row of fixture.cases){
    const {q,f,fmode,ns}=row.wire,{conds,mode}=search.parseFilterSpec(f,fmode);
    let items=search.applyFilter(fixture.items,conds,mode);
    if(ns)items=items.filter(item=>item.id.startsWith(`${ns}:`));
    const raw=q.trim();
    if(raw)items=items.filter(item=>raw.startsWith('#')?search.tagMatchItem(item,raw.slice(1)):raw.startsWith('@')?item.id.split(':')[0].toLowerCase().startsWith(raw.slice(1).toLowerCase()):search.textMatchItem(item,raw));
    assert.deepEqual(items.map(item=>item.id).sort(),row.matches,JSON.stringify(row.wire));
  }
  for(const row of fixture.tagCases)assert.deepEqual(search.searchCatalogByTag(fixture.items,row.q.slice(1)).map(hit=>({id:hit.item.id,score:hit.score})),row.matches,row.q);
});

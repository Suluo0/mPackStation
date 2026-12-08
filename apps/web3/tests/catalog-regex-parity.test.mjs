import test from 'node:test';
import assert from 'node:assert/strict';
import {build} from 'esbuild';
import {readFile} from 'node:fs/promises';
import {fileURLToPath} from 'node:url';
const root=fileURLToPath(new URL('../',import.meta.url));
const compiled=await build({entryPoints:[root+'src/app/catalogSearch.ts'],bundle:true,write:false,platform:'node',format:'esm'});
const search=await import(`data:text/javascript;base64,${Buffer.from(compiled.outputFiles[0].text).toString('base64')}`);
const oracle=JSON.parse(await readFile(new URL('../../server/internal/store/testdata/frontend-regex.json',import.meta.url),'utf8'));
test('backend regex oracle uses production text/filter predicates and JavaScript RegExp semantics',()=>{
  assert.ok(oracle.matcherCases.length>=80);assert.ok(oracle.cases.length>=240);
  for(const row of oracle.matcherCases){
    const got=oracle.terms.map(value=>{try{return new RegExp(row.expression,'i').test(value);}catch{return false;}});
    assert.deepEqual(got,row.matches,row.expression);
  }
  for(const row of oracle.cases){
    const {conds,mode}=search.parseFilterSpec(row.f,row.query.filterMode ?? 'and');
    const matches=search.applyFilter(oracle.items,conds,mode).filter(item=>search.textMatchItem(item,row.q)).map(item=>item.id).sort();
    assert.deepEqual(matches,row.matches,row.q+' '+row.f);
  }
});

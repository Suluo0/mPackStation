import test from 'node:test';
import assert from 'node:assert/strict';
import {build} from 'esbuild';
import {pinyin} from 'pinyin-pro';
import {readFile} from 'node:fs/promises';
import {fileURLToPath} from 'node:url';
const appRoot=fileURLToPath(new URL('../',import.meta.url));
const compiled=await build({entryPoints:[appRoot+'src/app/catalogSearch.ts'],bundle:true,write:false,platform:'node',format:'esm'});
const frontend=await import(`data:text/javascript;base64,${Buffer.from(compiled.outputFiles[0].text).toString('base64')}`);
const fixture=JSON.parse(await readFile(new URL('../../server/internal/catalogtext/testdata/frontend-pinyin.json',import.meta.url),'utf8'));
const items=fixture.cases.map(item=>({id:item.id,displayName:item.name,names:[],tags:[]}));

test('backend phonetic oracle stays bound to the actual frontend converter and predicates',()=>{
  assert.equal(fixture.converter,'pinyin-pro@3.29.4');
  assert.equal(fixture.cases.length,41);
  assert.equal(fixture.searchCases.length,311);
  for(let i=0;i<fixture.cases.length;i++){
    const row=fixture.cases[i],han=[...row.name].filter(r=>r>='\u4e00'&&r<='\u9fff').join('');
    const syllables=han?pinyin(han,{toneType:'none',type:'array'}).map(s=>s.toLowerCase()):[];
    assert.deepEqual(row.syllables,syllables,row.name);
    for(const query of row.queries){
      assert.equal(frontend.pinyinMatchName(items[i],query.q),query.match,`${row.name}/${query.q}`);
      assert.equal(frontend.textMatchItem(items[i],query.q),query.textMatch,`${row.name}/${query.q}`);
    }
  }
  for(const query of fixture.searchCases){
    const actual=items.filter(item=>frontend.textMatchItem(item,query.q)).map(item=>item.id).sort();
    assert.deepEqual(actual,query.matches,query.q);
  }
});

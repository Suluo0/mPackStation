import test from 'node:test';
import assert from 'node:assert/strict';
import {build} from 'esbuild';
import {mkdtemp,writeFile,rm} from 'node:fs/promises';
import {tmpdir} from 'node:os';
import {join} from 'node:path';
import {pathToFileURL} from 'node:url';

const compiled=await build({entryPoints:[new URL('../src/app/catalogSearch.ts',import.meta.url).pathname.replace(/^\/(\w:)/,'$1')],bundle:true,write:false,platform:'node',format:'esm'});
const directory=await mkdtemp(join(tmpdir(),'mpack-search-cache-'));
let api;
try{const path=join(directory,'search.mjs');await writeFile(path,compiled.outputFiles[0].text);api=await import(pathToFileURL(path).href);}
finally{await rm(directory,{recursive:true,force:true});}
const item=(name)=>({id:'fixture:door',displayName:name,names:[],tags:[]});
const translation=(name)=>({locale:'zh_cn',name,key:'item.fixture.door',source:'fixture'});

test('warm pinyin searches retain full, initial and mixed syllable matching',()=>{
  const door=item('竹门');
  for(let round=0;round<3;round++){
    for(const query of ['zhumen','zm','zmen'])assert.equal(api.pinyinMatchName(door,query),true);
    assert.equal(api.pinyinMatchName(door,'iron'),false);
    assert.equal(api.pinyinMatchName(door,'竹门'),false);
    assert.equal(api.searchCatalogItems([door],'zmen',null)[0].item,door);
  }
});
test('renames and translation edits invalidate a warmed item search',()=>{
  const door=item('竹门');
  assert.equal(api.pinyinMatchName(door,'zhumen'),true);
  door.displayName='铁锭';
  assert.equal(api.pinyinMatchName(door,'zhumen'),false);
  assert.equal(api.pinyinMatchName(door,'tieding'),true);
  door.names.push(translation('竹门'));
  assert.equal(api.pinyinMatchName(door,'zhumen'),true);
  door.names[0].name='铜锭';
  assert.equal(api.pinyinMatchName(door,'zhumen'),false);
  assert.equal(api.pinyinMatchName(door,'tongding'),true);
  door.names=[];
  assert.equal(api.pinyinMatchName(door,'tongding'),false);
});
test('the same item ID in a new project uses that project’s actual names',()=>{
  const first=item('竹门'),second=item('铁锭');
  for(let round=0;round<3;round++){
    assert.equal(api.pinyinMatchName(first,'zhumen'),true);
    assert.equal(api.pinyinMatchName(second,'zhumen'),false);
    assert.equal(api.pinyinMatchName(second,'tieding'),true);
  }
});
test('concept searches stay correct after many unrelated query terms',()=>{
  const pickaxe={...item('镐'),tags:['minecraft:pickaxes']};
  assert.equal(api.tagMatchItem(pickaxe,'tools'),true);
  for(let i=0;i<500;i++)assert.equal(api.tagMatchItem(pickaxe,`missing_${i}`),false);
  assert.equal(api.tagMatchItem(pickaxe,'tools'),true);
  assert.equal(api.tagMatchItem(pickaxe,'工具'),true);
});

import test from 'node:test';
import assert from 'node:assert/strict';
import {build} from 'esbuild';
const compiled=await build({entryPoints:[new URL('../src/editor/gridKeyboard.ts',import.meta.url).pathname.replace(/^\/(\w:)/,'$1')],bundle:true,write:false,platform:'node',format:'esm'});
const {gridKeySelection}=await import(`data:text/javascript;base64,${Buffer.from(compiled.outputFiles[0].text).toString('base64')}`);
test('Home and End use the current expanded or narrowed list',()=>{
  assert.deepEqual(gridKeySelection(38235,12,0,['End']),{index:38234,changed:true,open:false});
  assert.deepEqual(gridKeySelection(1,12,38234,['End']),{index:0,changed:true,open:false});
  assert.deepEqual(gridKeySelection(38235,12,38234,['Home']),{index:0,changed:true,open:false});
});
test('a burst carries its selection through each direction and opens the final item',()=>{
  assert.deepEqual(gridKeySelection(200,6,199,['Home','ArrowRight','ArrowRight','ArrowLeft','Enter']),{index:1,changed:true,open:true});
  assert.deepEqual(gridKeySelection(200,6,1,['ArrowDown','ArrowDown','ArrowUp']),{index:7,changed:true,open:false});
});
test('boundary moves clamp to the first and last item including a partial row',()=>{
  assert.equal(gridKeySelection(200,6,199,['ArrowRight','ArrowDown']).index,199);
  assert.equal(gridKeySelection(200,6,0,['ArrowLeft','ArrowUp']).index,0);
  assert.equal(gridKeySelection(200,6,195,['ArrowDown']).index,199);
});
test('an empty list and an invalid Enter selection never open an old item',()=>{
  assert.deepEqual(gridKeySelection(0,6,199,['End','Enter']),{index:-1,changed:false,open:false});
  assert.deepEqual(gridKeySelection(1,6,199,['Enter']),{index:-1,changed:false,open:false});
});
test('unknown keys do not move selection and commands after opening are not replayed',()=>{
  assert.deepEqual(gridKeySelection(200,6,7,['R','Escape']),{index:7,changed:false,open:false});
  assert.deepEqual(gridKeySelection(200,6,7,['Enter','End']),{index:7,changed:false,open:true});
});

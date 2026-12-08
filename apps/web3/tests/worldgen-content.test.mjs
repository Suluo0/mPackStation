import test from 'node:test';
import assert from 'node:assert/strict';
import {build} from 'esbuild';

const root = new URL('../', import.meta.url).pathname.replace(/^\/(\w:)/,'$1');
const compiled = await build({entryPoints:[root+'src/editor/worldgenModel.ts'],bundle:true,write:false,platform:'node',format:'esm'});
const {describeWorldgen} = await import('data:text/javascript;base64,'+Buffer.from(compiled.outputFiles[0].text).toString('base64'));

const item = {id:'fixture',key:'demo:glow/hills',kind:'worldgen',path:'data/demo/worldgen/biome/glow/hills.json',isDynamic:false};
test('biomes use actual localized keys and show only recognized parsed fields',()=>{
  const language = new Map([['biome.demo.glow.hills','荧光丘陵']]);
  const described = describeWorldgen({...item,payload:{temperature:0,downfall:0.3,has_precipitation:false,effects:{sky_color:32,water_color:'not-number'}}},language);
  assert.equal(described.name,'荧光丘陵');
  assert.equal(described.category,'群系');
  assert.deepEqual(described.facts.map(f=>f.value),['0','0.3','否','#000020']);
  assert.equal(describeWorldgen({...item,payload:{}},new Map()).name,'demo:glow/hills');
  assert.deepEqual(describeWorldgen({...item,parseError:'bad-data',payload:{temperature:1}},language).facts,[]);
});
test('feature details distinguish kinds without inventing unsupported data',()=>{
  const feature = describeWorldgen({...item,path:'data/demo/worldgen/placed_feature/hills.json',payload:{feature:'demo:glow',placement:[{},{}]}},new Map());
  assert.equal(feature.category,'地形特征放置');
  assert.deepEqual(feature.facts.map(f=>f.value),['demo:glow','2']);
});


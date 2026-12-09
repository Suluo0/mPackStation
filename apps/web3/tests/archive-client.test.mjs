import test from 'node:test';
import assert from 'node:assert/strict';
import {build} from 'esbuild';
import {readFile} from 'node:fs/promises';
import {fileURLToPath} from 'node:url';

const compiled=await build({
  stdin: {contents: "export * from './src/api/archive'; export {listModSearchSources} from './src/api/mods'; export {prepareCatalogSearch} from './src/api/catalog';",
    resolveDir: fileURLToPath(new URL('../', import.meta.url)), loader: 'js'},
  bundle:true, write:false, platform:'node', format:'esm',
});
const api=await import('data:text/javascript;base64,'+Buffer.from(compiled.outputFiles[0].text).toString('base64'));
const fixture=JSON.parse(await readFile(new URL('../src/api/fixtures/archive.json',import.meta.url),'utf8'));
fixture.recipes=JSON.parse(await readFile(new URL('../src/api/fixtures/archiveRecipes.json',import.meta.url),'utf8'));
async function mocked(run,fetcher){
  const oldFetch=globalThis.fetch,oldWindow=globalThis.window;
  globalThis.window={setTimeout,clearTimeout};globalThis.fetch=fetcher;
  try{return await run();}finally{globalThis.fetch=oldFetch;globalThis.window=oldWindow;}
}
test('archive schemas parse actual production HTTP fixtures and retain byte versions',()=>{
  for(const [schema,name] of [[api.archiveDirectorySchema,'directory'],[api.archivePreviewSchema,'preview'],[api.archiveSearchSchema,'index'],[api.archiveSearchSchema,'search'],[api.archiveRecipePageSchema,'recipes']])assert.deepEqual(schema.parse(fixture[name]),fixture[name]);
  assert.equal(fixture.search.items[0].revision,fixture.directory.revision);
  assert.equal(api.archiveSearchSchema.safeParse({...fixture.search,items:[{...fixture.search.items[0],revision:undefined}]}).success,false);
});
test('file navigation encodes locators, pins page revisions and forwards cancellation',async()=>{
  const calls=[],c=new AbortController();
  await mocked(async()=>{
    await api.listArchiveDirectory('包 /','source /','data/test/配方',c.signal,'data/test/配方/a.json','sha');
    const u=new URL(calls[0].url,'http://localhost');assert.ok(u.pathname.includes('%E5%8C%85%20%2F'));
    assert.equal(u.searchParams.get('path'),'data/test/配方');assert.equal(u.searchParams.get('revision'),'sha');assert.ok(calls[0].options.signal instanceof AbortSignal);assert.equal(calls[0].options.cache,'no-store');
  },async(url,options)=>{calls.push({url,options});return new Response(JSON.stringify(fixture.directory));});
});
test('index requests use mounted-file indexing rather than the semantic parse chain',async()=>{
  await mocked(async()=>api.indexArchiveContent('p','s','META-INF/MANIFEST.MF'),async(url,options)=>{
    assert.equal(url,'/api/packs/p/archive/index');assert.equal(options.method,'POST');assert.deepEqual(JSON.parse(options.body),{source:'s',path:'META-INF/MANIFEST.MF'});
    return new Response(JSON.stringify(fixture.index),{status:202});
  });
  const u=new URL(api.archiveDownloadUrl('p','s','a&b.bin','sha'),'http://localhost');assert.equal(u.searchParams.get('path'),'a&b.bin');assert.equal(u.searchParams.get('revision'),'sha');
});
test('preview preserves original text and surfaces changed-source conflicts',async()=>{
  await mocked(async()=>{const v=await api.previewArchiveFile('p','s','recipe.json',new AbortController().signal,'sha');assert.equal(v.text,fixture.preview.text);},async()=>new Response(JSON.stringify(fixture.preview)));
  await mocked(async()=>assert.rejects(api.previewArchiveFile('p','s','recipe.json',new AbortController().signal,'old'),e=>e.status===409&&e.code==='archive_changed'),async()=>new Response(JSON.stringify(fixture.stale),{status:409}));
});

test('scoped recipe reads send only the selected source, query, cursor and archive revision', async () => {
  const {source, revision} = fixture.recipes;
  const cursor = fixture.recipes.items[0].path;
  await mocked(async () => {
    const page = await api.listArchiveRecipes('pack id', source, 'minecraft:dirt', new AbortController().signal, cursor, revision);
    assert.equal(page.items[0].path, cursor);
  }, async (url, options) => {
    const request = new URL(url, 'http://localhost');
    assert.equal(request.pathname, `/api/packs/pack%20id/mods/${source}/archive/recipes`);
    assert.deepEqual(Object.fromEntries(request.searchParams), {q: 'minecraft:dirt', cursor, revision, limit: '50'});
    assert.equal(options.cache, 'no-store');
    return new Response(JSON.stringify(fixture.recipes));
  });
});

test('progressive archive polling can refresh without signalling new search activity', async () => {
  await mocked(async () => {
    await api.searchArchiveContent('pack', fixture.recipes.source, 'dirt', new AbortController().signal, true);
  }, async url => {
    const request = new URL(url, 'http://localhost');
    assert.equal(request.searchParams.get('poll'), '1');
    return new Response(JSON.stringify(fixture.search));
  });
});

test('foreground source discovery and semantic admission accept actual Go HTTP fixtures', async () => {
  const load = async name => JSON.parse(await readFile(new URL(`../src/api/fixtures/${name}.json`, import.meta.url), 'utf8'));
  const [sourceFixture, admissionFixture] = await Promise.all([load('modSearchSources'), load('catalogSearchAdmission')]);
  const pack = sourceFixture.items[0].packId;
  await mocked(async () => {
    const members = await api.listModSearchSources(pack, new AbortController().signal);
    assert.deepEqual(members, sourceFixture.items);
    assert.deepEqual(await api.prepareCatalogSearch(pack), admissionFixture);
  }, async (url, options) => {
    if (url.endsWith('/mods/search-sources')) {
      assert.equal(url, `/api/packs/${pack}/mods/search-sources`);
      return Response.json(sourceFixture);
    }
    assert.equal(url, `/api/packs/${pack}/catalog/prepare-search`);
    assert.equal(options.method, 'POST');
    assert.equal(options.body, undefined);
    return Response.json(admissionFixture, {status: 202});
  });
});

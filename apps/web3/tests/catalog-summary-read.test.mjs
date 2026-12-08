import test from 'node:test';
import assert from 'node:assert/strict';
import {build} from 'esbuild';
import {readFile} from 'node:fs/promises';
const root=new URL('../',import.meta.url).pathname.replace(/^\/(\w:)/,'$1');
const bundled=await build({stdin:{contents:"export * from './src/app/catalogResourceClient';export * from './src/app/catalogSummaryRead';",resolveDir:root},bundle:true,write:false,platform:'node',format:'esm'});
const api=await import('data:text/javascript;base64,'+Buffer.from(bundled.outputFiles[0].text).toString('base64'));
const stats={generation:'g1',stale:false,completeness:'complete',items:50000,recipes:100000,craftableItems:40000};
const status={sourceRevision:1,builtRevision:1,status:'succeeded',builtAt:1,lastError:'',warnings:[],stale:false};
test('production bootstrap/reload loads only statistics and status, with no full catalog or worker',async()=>{
 const nativeFetch=globalThis.fetch,nativeWindow=globalThis.window,requests=[];globalThis.window={setTimeout,clearTimeout};
 globalThis.fetch=async input=>{const url=new URL(input,'http://127.0.0.1');requests.push(url);if(url.pathname.endsWith('/stats'))return Response.json(stats);if(url.pathname.endsWith('/status'))return Response.json(status);throw new Error('whole catalog read');};
 const client=new api.CatalogResourceClient('pack','zh_cn');
 try{const result=await api.readCatalogSummary(client,new AbortController().signal);assert.deepEqual(result.map(r=>r.status),['fulfilled','fulfilled']);assert.equal(requests.length,2);client.invalidate();await api.readCatalogSummary(client,new AbortController().signal);assert.equal(requests.length,4);assert.ok(requests.every(r=>!r.searchParams.has('view')));
 const provider=await readFile(new URL('../src/app/CatalogContext.tsx',import.meta.url),'utf8');assert.ok(provider.includes('readCatalogSummary(resourceClient!'));assert.ok(!provider.includes('getWorkbenchSnapshot'));
 }finally{client.dispose();globalThis.fetch=nativeFetch;globalThis.window=nativeWindow;}
});
test('failed metadata preserves independent status and never starts a rebuild or compatibility fallback',async()=>{
 const nativeFetch=globalThis.fetch,nativeWindow=globalThis.window,requests=[];globalThis.window={setTimeout,clearTimeout};
 globalThis.fetch=async input=>{const url=new URL(input,'http://127.0.0.1');requests.push(url);if(url.pathname.endsWith('/status'))return Response.json(status);return Response.json({error:{code:'catalog_query_not_built',message:'需要更新目录'}},{status:409});};
 const client=new api.CatalogResourceClient('pack','zh_cn');
 try{const result=await api.readCatalogSummary(client,new AbortController().signal);assert.equal(result[0].status,'rejected');assert.equal(result[1].status,'fulfilled');assert.equal(requests.length,2);}
 finally{client.dispose();globalThis.fetch=nativeFetch;globalThis.window=nativeWindow;}
});

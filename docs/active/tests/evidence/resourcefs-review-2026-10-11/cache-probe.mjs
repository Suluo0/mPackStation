import {build} from 'esbuild';
const compiled=await build({entryPoints:['src/app/catalogRequestStore.ts'],bundle:true,write:false,platform:'node',format:'esm'});
const {CatalogRequestStore}=await import(`data:text/javascript;base64,${Buffer.from(compiled.outputFiles[0].text).toString('base64')}`);
let clock=0;
const value='汉汉';
const store=new CatalogRequestStore({maxEntries:2,maxBytes:3,ttlMs:10},async()=>value,{now:()=>clock});
await store.read('test');
const initial=store.stats();clock=11;const expired=store.stats();
console.log(JSON.stringify({value,utf8Bytes:Buffer.byteLength(value,'utf8'),utf16CodeUnits:value.length,budgetBytes:3,initial,afterTTLWithoutAnotherRead:expired,acceptedOversizeValueIntoCache:initial.entries===1&&Buffer.byteLength(value,'utf8')>3}));

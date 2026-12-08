import {decodeCatalog,type CatalogDecodeRequest,type CatalogDecodeReply} from '../api/catalogDecode';
import {packCatalogDefinitions} from '../api/catalogDefinitions';
// Fixture-only gate: transfer the real buffer but hold decoding until release.
const thread=globalThis as unknown as {onmessage:(event:MessageEvent<CatalogDecodeRequest|{type:'release'}>)=>void;postMessage:(reply:CatalogDecodeReply,transfer?:Transferable[])=>void};
let job:CatalogDecodeRequest|null=null;
thread.onmessage=event=>{
  if(event.data.type==='decode-catalog'){job=event.data;return;}
  if(!job)return;
  try{const snapshot=decodeCatalog(job.buffer,job.format),definitions=packCatalogDefinitions(snapshot);thread.postMessage({type:'catalog-decoded',result:'success',snapshot,definitions},[definitions.bytes,definitions.offsets]);}
  catch(error){thread.postMessage({type:'catalog-decoded',result:'error',message:error instanceof Error?error.message:'decode failed'});}
  job=null;
};

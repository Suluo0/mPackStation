import {decodeCatalog,type CatalogFormat,type CatalogDecodeReply} from './catalogDecode';
import type {CatalogSnapshot} from './catalogIndex';
import {attachCatalogDefinitions,packCatalogDefinitions} from './catalogDefinitions';

export type CatalogWorker=Pick<Worker,'addEventListener'|'removeEventListener'|'postMessage'|'terminate'>;
type WorkerFactory=()=>CatalogWorker;
const browserWorker:WorkerFactory=()=>new Worker(new URL('./catalogDecode.worker.ts',import.meta.url),{type:'module'});

/** One worker per read. Transfer the response buffer; terminate and unsubscribe
 * on success, error, deadline or scope cancellation. No catalog is cached here. */
export function decodeCatalogInBackground(buffer:ArrayBuffer,format:CatalogFormat,signal:AbortSignal,
  factory:WorkerFactory|undefined=typeof Worker==='undefined'?undefined:browserWorker):Promise<CatalogSnapshot> {
  if(signal.aborted)return Promise.reject(signal.reason??new DOMException('Aborted','AbortError'));
  if(!factory)return Promise.resolve().then(()=>{
    if(signal.aborted)throw signal.reason??new DOMException('Aborted','AbortError');
    const snapshot=decodeCatalog(buffer,format);
    attachCatalogDefinitions(snapshot,packCatalogDefinitions(snapshot));
    return snapshot;
  });
  return new Promise((resolve,reject)=>{
    let worker:CatalogWorker;
    try {worker=factory();}catch {reject(new Error('无法开始读取目录，请重试。'));return;}
    let finished=false;
    const cleanup=()=>{
      signal.removeEventListener('abort',aborted);
      worker.removeEventListener('message',message);
      worker.removeEventListener('error',failed);
      worker.removeEventListener('messageerror',failed);
      worker.terminate();
    };
    const finish=(snapshot?:CatalogSnapshot,error?:unknown)=>{
      if(finished)return;finished=true;cleanup();
      if(snapshot)resolve(snapshot);else reject(error);
    };
    const aborted=()=>finish(undefined,signal.reason??new DOMException('Aborted','AbortError'));
    const failed=()=>finish(undefined,new Error('目录处理失败，请重试。'));
    const message=(event:Event)=>{
      const reply=(event as MessageEvent<CatalogDecodeReply>).data;
      if(reply?.type!=='catalog-decoded'){failed();return;}
      if(reply.result==='error'){
        if(typeof reply.message!=='string'){failed();return;}
        finish(undefined,new Error(reply.message));return;
      }
      if(reply.result!=='success'){failed();return;}
      const snapshot=reply.snapshot,index=snapshot?.index;
      if(!snapshot?.catalog || !(index?.itemById instanceof Map) || !(index.tagById instanceof Map)
        || !(index.recipesByInput instanceof Map) || !(index.recipesByOutput instanceof Map)
        || !(index.unstructuredByMention instanceof Map) || !Array.isArray(index.namespaces)) {failed();return;}
      try {if(reply.definitions!==undefined)attachCatalogDefinitions(snapshot,reply.definitions);}
      catch(error){finish(undefined,error);return;}
      finish(snapshot);
    };
    worker.addEventListener('message',message);
    worker.addEventListener('error',failed);
    worker.addEventListener('messageerror',failed);
    signal.addEventListener('abort',aborted,{once:true});
    if(signal.aborted){aborted();return;}
    try {worker.postMessage({type:'decode-catalog',buffer,format},[buffer]);}
    catch {failed();}
  });
}

import {decodeCatalog,type CatalogDecodeRequest,type CatalogDecodeReply} from './catalogDecode';
import {packCatalogDefinitions} from './catalogDefinitions';

const thread=globalThis as unknown as {
  onmessage:(event:MessageEvent<CatalogDecodeRequest>)=>void;
  postMessage:(reply:CatalogDecodeReply,transfer?:Transferable[])=>void;
};
thread.onmessage=event=>{
  try {
    const {type,buffer,format}=event.data;
    if(type!=='decode-catalog' || !(buffer instanceof ArrayBuffer)
      || (format!=='compact' && format!=='workbench'))throw new Error('目录处理请求无效。');
    const snapshot=decodeCatalog(buffer,format),definitions=packCatalogDefinitions(snapshot);
    thread.postMessage({type:'catalog-decoded',result:'success',snapshot,definitions},[definitions.bytes,definitions.offsets]);
  } catch(error) {
    thread.postMessage({type:'catalog-decoded',result:'error',message:error instanceof Error?error.message:'目录处理失败，请重试。'});
  }
};

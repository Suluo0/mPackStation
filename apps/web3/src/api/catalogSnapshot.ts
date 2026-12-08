import {getDecoded,ApiError} from './http';
import {decodeCatalogInBackground} from './catalogBackground';
import type {CatalogFormat} from './catalogDecode';
import type {CatalogSnapshot} from './catalogIndex';

export async function getWorkbenchSnapshot(packId:string,locale='zh_cn',signal?:AbortSignal):Promise<CatalogSnapshot> {
  const base=`/api/packs/${encodeURIComponent(packId)}/catalog`;
  const read=(format:CatalogFormat)=>getDecoded(`${base}?view=${format==='compact'?'workbench-compact':'workbench'}&locale=${encodeURIComponent(locale)}`,
    async(response,scope)=>decodeCatalogInBackground(await response.arrayBuffer(),format,scope),{signal});
  try {return await read('compact');}
  catch(error) {
    if(!(error instanceof ApiError) || error.status!==400 || error.code!=='invalid_argument')throw error;
    return read('workbench');
  }
}

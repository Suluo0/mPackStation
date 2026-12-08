import {itemCatalogSchema} from './catalog';
import {compactCatalogSchema} from './catalogWire';
import {indexCatalog,type CatalogSnapshot} from './catalogIndex';
import type {CatalogDefinitions} from './catalogDefinitions';

export type CatalogFormat='compact'|'workbench';
export type CatalogDecodeRequest={type:'decode-catalog';format:CatalogFormat;buffer:ArrayBuffer};
export type CatalogDecodeReply={type:'catalog-decoded';result:'success';snapshot:CatalogSnapshot;definitions?:CatalogDefinitions}
  | {type:'catalog-decoded';result:'error';message:string};

export function decodeCatalog(buffer:ArrayBuffer,format:CatalogFormat):CatalogSnapshot {
  let body:unknown;
  try {body=JSON.parse(new TextDecoder().decode(buffer));}
  catch {throw new Error('目录数据无法读取，请重试。');}
  const result=(format==='compact'?compactCatalogSchema:itemCatalogSchema).safeParse(body);
  if(!result.success)throw new Error(`接口数据结构不符合约定：${result.error.issues.map(issue=>issue.message).join('；')}`);
  return {catalog:result.data,index:indexCatalog(result.data)};
}

import {z} from 'zod';
import {get} from './http';
import {catalogGenerationView} from './catalogMetadata';

const translation=z.object({locale:z.string(),name:z.string(),source:z.string()});
const membership=z.object({keyId:z.string().min(1),id:z.string().min(1),certainty:z.enum(['confirmed','possible'])});
export const catalogAnnotationPageSchema=z.object({...catalogGenerationView,keyId:z.string().min(1),view:z.enum(['names','tags']),limit:z.number().int().min(1).max(200),total:z.number().int().nonnegative().safe(),nextCursor:z.string(),names:z.array(translation).max(200).nullable(),tags:z.array(membership).max(200).nullable()}).superRefine((page,ctx)=>{
  const values=page.view==='names'?page.names:page.tags;
  if(values===null||(page.view==='names'?page.tags:page.names)!==null)ctx.addIssue({code:'custom',message:'未请求的视图必须为空，请求的视图必须有列表'});
  else if(values.length>page.limit||values.length>page.total||(values.length<page.limit&&page.nextCursor))ctx.addIssue({code:'custom',message:'注释分页与数量不一致'});
});
export type CatalogAnnotationPage=z.infer<typeof catalogAnnotationPageSchema>;
export type CatalogAnnotationQuery={generation:string;keyId:string;view:'names'|'tags';cursor?:string;limit?:number};
export function getCatalogAnnotations(pack:string,query:CatalogAnnotationQuery,signal?:AbortSignal):Promise<CatalogAnnotationPage>{
  const {keyId,...values}=query,params=new URLSearchParams();
  for(const [key,value]of Object.entries(values))if(value!==undefined&&value!=='')params.set(key,String(value));
  return get(`/api/packs/${encodeURIComponent(pack)}/catalog/resources/${encodeURIComponent(keyId)}/annotations?${params}`,catalogAnnotationPageSchema,{signal});
}

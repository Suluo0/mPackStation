import {z} from 'zod';
import {get, post} from './http';

const entrySchema=z.object({path:z.string(),name:z.string(),directory:z.boolean(),ambiguous:z.boolean()});
export const archiveDirectorySchema=z.object({items:z.array(entrySchema),next_cursor:z.string().nullable(),total:z.number().int(),revision:z.string()});
export type ArchiveDirectory=z.infer<typeof archiveDirectorySchema>;
export const archiveSearchSchema=z.object({revision:z.number(),complete:z.boolean(),ready:z.array(z.string()),pending:z.array(z.string()),failed:z.record(z.string(),z.string()),total:z.number().int(),items:z.array(z.object({source:z.string(),revision:z.string(),id:z.string(),kind:z.string(),path:z.string(),nameEn:z.string(),nameZh:z.string()}))});
export type ArchiveSearch=z.infer<typeof archiveSearchSchema>;
export const archivePreviewSchema=z.object({path:z.string(),revision:z.string(),size:z.number().int(),mediaType:z.string(),text:z.string(),image:z.string(),truncated:z.boolean()});
export type ArchivePreview=z.infer<typeof archivePreviewSchema>;

const packBase=(pack:string)=>`/api/packs/${encodeURIComponent(pack)}/archive`;
const sourceBase=(pack:string,source:string)=>`/api/packs/${encodeURIComponent(pack)}/mods/${encodeURIComponent(source)}/archive`;
const query=(values:Record<string,string|undefined>)=>{const q=new URLSearchParams();for(const [key,value] of Object.entries(values))if(value)q.set(key,value);return q.toString();};

export function listArchiveDirectory(pack:string,source:string,path:string,signal:AbortSignal,cursor?:string,revision?:string){
  return get(`${sourceBase(pack,source)}?${query({path,cursor,revision,limit:'50'})}`,archiveDirectorySchema,{signal,cache:'no-store'});
}
export function previewArchiveFile(pack:string,source:string,path:string,signal:AbortSignal,revision?:string){
  return get(`${sourceBase(pack,source)}/preview?${query({path,revision})}`,archivePreviewSchema,{signal,cache:'no-store'});
}
export function archiveDownloadUrl(pack:string,source:string,path:string,revision:string){
  return `${sourceBase(pack,source)}/file?${query({path,revision})}`;
}
export function searchArchiveContent(pack:string,source:string|undefined,q:string,signal:AbortSignal,poll=false){
  return get(`${packBase(pack)}/search?${query({source,q,limit:'100',poll:poll?'1':undefined})}`,archiveSearchSchema,{signal,cache:'no-store'});
}
export type ArchiveRecipeRole = 'input' | 'output';

export function isQualifiedRecipeItem(id: string) {
  return id.length <= 512 && id === id.trim() && /^[a-z0-9_.-]+:[a-z0-9_./-]+$/.test(id);
}

const archiveRecipeRelationsSchema = archiveSearchSchema.extend({next_cursor: z.string().min(1).optional()});
export type ArchiveRecipeRelationsPage = z.infer<typeof archiveRecipeRelationsSchema>;

export function searchArchiveRecipeRelations(pack: string, item: string, role: ArchiveRecipeRole, signal: AbortSignal, poll = false, cursor?: string) {
  return get(`${packBase(pack)}/recipe-relations?${query({item,role,limit:'30',poll:poll?'1':undefined,cursor})}`,
    archiveRecipeRelationsSchema, {signal,cache:'no-store'});
}

export function indexArchiveContent(pack:string,source?:string,path?:string){
  return post(`${packBase(pack)}/index`,{source:source??'',path:path??''},archiveSearchSchema);
}

export const archiveRecipePageSchema = z.object({
  source: z.string().min(1),
  revision: z.string().min(1),
  items: z.array(z.object({
    source: z.string(), revision: z.string(), id: z.string(), kind: z.literal('recipe'),
    path: z.string(), nameEn: z.string(), nameZh: z.string(),
    type: z.string(), parseStatus: z.string(),
  })),
  next_cursor: z.string().nullable(),
});
export type ArchiveRecipePage = z.infer<typeof archiveRecipePageSchema>;

export function listArchiveRecipes(pack: string, source: string, q: string, signal: AbortSignal, cursor?: string, revision?: string) {
  return get(`${sourceBase(pack, source)}/recipes?${query({q, cursor, revision, limit: '50'})}`, archiveRecipePageSchema, {signal, cache: 'no-store'});
}

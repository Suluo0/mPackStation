import {z} from 'zod';
import {get} from './http';
import {catalogGenerationView} from './catalogMetadata';
import {catalogIconStatusSchema} from './catalogDetail';
import {catalogResourceSummarySchema} from './catalogQuery';

const base=(pack:string)=>`/api/packs/${encodeURIComponent(pack)}/catalog`;
const params=(query:Record<string,string|number|undefined>)=>{
  const search=new URLSearchParams();
  for(const [key,value] of Object.entries(query))if(value!==undefined&&value!=='')search.set(key,String(value));
  return search;
};

// A member row shows exactly what the page summary shows for the same key. The
// relation list is deliberately not forwarded: this read never loads relations, so
// an empty array here would read as "this member has none" instead of "not asked".
const {relations:_relations,...catalogTagMemberDisplayShape}=catalogResourceSummarySchema.shape;

/** The definition row that put one member into one tag in one generation. */
export const catalogTagMemberEvidenceSchema=z.object({
  definitionId:z.string().min(1),definitionPath:z.string(),sourceId:z.string(),sourceName:z.string(),
  entryOrdinal:z.number().int().nonnegative().safe(),
  nestedPath:z.string().refine(value=>{try{return Array.isArray(JSON.parse(value));}catch{return false;}},{message:'nestedPath 必须是 JSON 数组路径'}),
});

export const catalogTagMemberSchema=z.object({
  ...catalogTagMemberDisplayShape,
  // An unknown certainty is a contract break: the publisher's CHECK allows exactly
  // these two values, so a third one must not be relabelled or dropped silently.
  certainty:z.enum(['confirmed','possible']),icon:catalogIconStatusSchema,
  evidence:z.array(catalogTagMemberEvidenceSchema).max(4),evidenceTruncated:z.boolean(),
}).superRefine((member,ctx)=>{
  // The server only flags truncation once a fifth row exists, so exactly four rows
  // with the flag off is a full but complete list. A flag on a short list cannot be
  // produced by that rule and means the response stopped matching the contract.
  if(member.evidence.length<4&&member.evidenceTruncated)ctx.addIssue({code:'custom',message:'未填满的证据列表不应声明截断'});
});

export const catalogTagMemberPageSchema=z.object({
  ...catalogGenerationView,locale:z.string().min(1),tagKeyId:z.string().min(1),tagId:z.string().min(1),
  kind:z.string().min(1),registry:z.string().min(1),limit:z.number().int().min(1).max(200).safe(),nextCursor:z.string(),
  total:z.number().int().nonnegative().safe().nullish(),members:z.array(catalogTagMemberSchema).max(200),
}).superRefine((page,ctx)=>{
  if(page.total!==undefined&&page.total!==null&&page.total<page.members.length)ctx.addIssue({code:'custom',message:'总数不得小于本页成员数'});
  if(page.kind!=='tag')ctx.addIssue({code:'custom',message:'标签成员页必须落在 tag 投影上'});
  if(page.members.length<page.limit&&page.nextCursor!=='')ctx.addIssue({code:'custom',message:'未满一页却给出了游标'});
});
export type CatalogTagMemberEvidence=z.infer<typeof catalogTagMemberEvidenceSchema>;
export type CatalogTagMember=z.infer<typeof catalogTagMemberSchema>;
export type CatalogTagMemberPage=z.infer<typeof catalogTagMemberPageSchema>;
export type CatalogTagMemberQuery={tagKeyId:string;generation?:string;locale?:string;limit?:number;cursor?:string;total?:0|1};

/**
 * Page one tag's members inside the generation the caller already displays. The tag
 * is addressed by key id, never by resource id, so a same-named tag in another
 * registry or a newer version cannot be reached by accident. Evidence stays bounded
 * per member, and an empty evidence list is a published fact about that version.
 */
export function listCatalogTagMembers(pack:string,query:CatalogTagMemberQuery,signal?:AbortSignal):Promise<CatalogTagMemberPage> {
  return get(`${base(pack)}/tag-members?${params({tagKeyId:query.tagKeyId,generation:query.generation,locale:query.locale,limit:query.limit,cursor:query.cursor,total:query.total})}`,catalogTagMemberPageSchema,{signal});
}

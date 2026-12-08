import {z} from 'zod';
import {get,put} from './http';
import {projectFileEntrySchema} from './projectFiles';

const recipeOverrideSchema=z.object({
  path:z.string().min(1),canSave:z.boolean(),entry:projectFileEntrySchema.nullable(),definition:z.string(),
}).refine(result=>!result.entry||(
  result.entry.kind==='file'&&result.entry.path===result.path&&!!result.entry.revision&&!!result.entry.entryId
));
export type RecipeOverride=z.infer<typeof recipeOverrideSchema>;
const endpoint=(pack:string,id:string)=>'/api/packs/'+encodeURIComponent(pack)+'/catalog/recipe-override?'+new URLSearchParams({id});

export function getRecipeOverride(pack:string,id:string,signal?:AbortSignal) {
  return get(endpoint(pack,id),recipeOverrideSchema,{signal,cache:'no-store'});
}

export function putRecipeOverride(pack:string,id:string,key:string,input:{
  generation?:string;keyId?:string;definitionId?:string;revision?:string;definition:string;
}) {
  return put(endpoint(pack,id),input,recipeOverrideSchema,{headers:{'Idempotency-Key':key}});
}

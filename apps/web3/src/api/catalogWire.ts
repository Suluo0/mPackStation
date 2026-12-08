import {z} from 'zod';
import type {ItemCatalog} from './catalog';

const index = z.number().int().nonnegative();
const name = z.tuple([index,index,index,index]);
const item = z.tuple([index,index,index,index,index,index,index,z.array(name),z.array(index)]);
const tag = z.tuple([index,index,index,index,index,z.array(z.string()),z.array(index)]);
const ref = z.tuple([z.union([z.literal(0),z.literal(1)]),z.union([z.literal(0),z.literal(1)]),index,z.number().int(),z.number().int(),z.number().int()]);
const recipe = z.tuple([index,index,index,z.unknown(),z.array(z.string()),z.array(ref)]);
const wire = z.object({version:z.literal(1),revision:z.number().int(),builtAt:z.number().int(),locale:z.string(),
  generation:z.string().optional(),itemKeyIds:z.array(z.string()).optional(),availableLocales:z.array(z.string()),warnings:z.array(z.string()),strings:z.array(z.string()),
  items:z.array(item),tags:z.array(tag),recipes:z.array(recipe)});

// Validate dictionary references before creating the normal domain objects.
// No second full-catalog Zod clone is needed after this checked transform.
export const compactCatalogSchema = wire.superRefine((c, ctx) => {
  if (c.itemKeyIds && c.itemKeyIds.length !== c.items.length) ctx.addIssue({code:'custom',message:'物品键数量与物品数量不一致',path:['itemKeyIds']});
  const check = (indices: number[], path: (string | number)[]) => {
    if (indices.some(i => i >= c.strings.length)) ctx.addIssue({code:'custom',message:'目录引用越界',path});
  };
  c.items.forEach((r,i) => {
    check(r.slice(0,7) as number[],['items',i]);
    r[7].forEach((n,j) => check(n,['items',i,7,j]));
    check(r[8],['items',i,8]);
  });
  c.tags.forEach((r,i) => { check(r.slice(0,5) as number[],['tags',i]); check(r[6],['tags',i,6]); });
  c.recipes.forEach((r,i) => {
    check(r.slice(0,3) as number[],['recipes',i]);
    r[5].forEach((n,j) => check([n[2]],['recipes',i,5,j,2]));
  });
}).transform((c): ItemCatalog => {
  const s = c.strings;
  return {revision:c.revision,builtAt:c.builtAt,...(c.generation !== undefined ? {generation:c.generation} : {}),locale:c.locale,availableLocales:c.availableLocales,warnings:c.warnings,blocks:[],
    items:c.items.map((r,i) => ({id:s[r[0]],...(c.itemKeyIds !== undefined ? {keyId:c.itemKeyIds[i]} : {}),displayName:s[r[1]],resolvedLocale:s[r[2]],evidence:s[r[3]],modelPath:s[r[4]],iconStatus:s[r[5]],iconReason:s[r[6]],
      names:r[7].map(n => ({locale:s[n[0]],name:s[n[1]],key:s[n[2]],source:s[n[3]]})),tags:r[8].map(i => s[i])})),
    tags:c.tags.map(r => ({registry:'item',id:s[r[0]],displayName:s[r[1]],resolvedLocale:s[r[2]],status:s[r[3]],labelSource:s[r[4]],diagnostics:r[5],members:r[6].map(i => s[i])})),
    recipes:c.recipes.map(r => ({id:s[r[0]],type:s[r[1]],status:s[r[2]],payload:r[3],diagnostics:r[4],
      refs:r[5].map(n => ({role:n[0] === 0 ? 'input' : 'output',kind:n[1] === 0 ? 'item' : 'item_tag',id:s[n[2]],slot:n[3],alternative:n[4],count:n[5]}))}))};
});

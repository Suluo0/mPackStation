import type {CatalogRecipe} from '../api/catalog';
import type {CatalogResourceDefinition} from '../api/catalogQuery';
import {collectRecipes,type RecipeHit} from './recipeView';

export type RelatedRecipe={recipe:CatalogRecipe;output:boolean;input:boolean;unresolved:boolean;viaTag:string|null};
export function itemRecipes(id:string,tags:string[],outputs:Map<string,CatalogRecipe[]>,inputs:Map<string,CatalogRecipe[]>,mentions:Map<string,CatalogRecipe[]>):RelatedRecipe[] {
  const found=new Map<string,RelatedRecipe>();
  const add=(hit:RecipeHit,role:'output'|'input'|'unresolved')=>{
    let entry=found.get(hit.rec.id);
    if(!entry){entry={recipe:hit.rec,output:false,input:false,unresolved:false,viaTag:hit.viaTag};found.set(hit.rec.id,entry);}
    entry[role]=true;
  };
  for(const hit of collectRecipes(outputs.get(id),outputs,tags))add(hit,'output');
  for(const hit of collectRecipes(inputs.get(id),inputs,tags))add(hit,'input');
  for(const key of [id,...tags])for(const recipe of mentions.get(key)??[])add({rec:recipe,viaTag:key===id?null:key},'unresolved');
  return [...found.values()];
}

const object=(v:unknown):v is Record<string,unknown>=>!!v&&typeof v==='object'&&!Array.isArray(v);
export function readRecipeDefinition(text:string):Record<string,unknown> {
  const value:unknown=JSON.parse(text);
  if(!object(value))throw new Error('配方定义需要是一个对象。');
  if(typeof value.type!=='string'||!value.type.trim())throw new Error('配方需要提供类型。');
  return value;
}

/** Draft stores the complete native definition. No guessed refs or game apply. */
export function recipeDraftPayload(focusItem:string,definition:Record<string,unknown>,source:CatalogRecipe|null,target:string,sourceIdentity?:Pick<CatalogResourceDefinition,'generation'|'keyId'|'definitionId'|'revision'|'origin'>) {
  const {type,result,conditions,...input}=definition;
  return {schema_version:1,type,input,output:result??{},...(conditions===undefined?{}:{conditions}),
    metadata:{recipeEdit:{format:1,operation:source?'replace':'create',target,focusItem,definition,
      ...(source?{source:{id:source.id,type:source.type,definition:source.payload,...(sourceIdentity?{identity:sourceIdentity}:{})}}:{})}}};
}

export function newItemRecipe(item:string):Record<string,unknown> {
  return {type:'minecraft:crafting_shapeless',ingredients:[],result:{id:item,count:1}};
}

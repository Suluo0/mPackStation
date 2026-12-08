import {z} from 'zod';
import {get} from './http';
import {listModContent,modContentItemSchema,type ModContentItem} from './modContent';
import {listContentSources} from './mods';
type Languages=Map<string,string>;

/** Complete only the selected source, one bounded page at a time. */
export async function readSourceContent(pack:string,source:string,kind:string,signal:AbortSignal,onPage?:(loaded:number,total:number)=>void):Promise<ModContentItem[]> {
  const seen=new Set<string>(),items=new Map<string,ModContentItem>();let cursor:string|undefined;
  do {
    if(signal.aborted)throw signal.reason;
    const page=await listModContent(pack,source,{kind,limit:200,cursor,signal});
    for(const item of page.items)items.set(item.id,item);
    onPage?.(items.size,page.total);
    cursor=page.next_cursor??undefined;
    if(cursor&&seen.has(cursor))throw new Error('读取分页没有继续前进，请重试。');
    if(cursor)seen.add(cursor);
  }while(cursor);
  return [...items.values()];
}

async function sourceLanguages(pack:string,source:string,locale:string,signal:AbortSignal):Promise<{fallback:Languages;localized:Languages}> {
  const dictionaries=new Map<string,Languages>(),seen=new Set<string>();let cursor:string|undefined;
  do {
    const page=await listModContent(pack,source,{kind:'lang',limit:20,cursor,signal});
    for(const item of page.items) {
      const match=item.path.match(/\/lang\/([^/]+)\.json$/i),lang=match?.[1].toLowerCase();
      if((lang!==locale&&lang!=='en_us')||item.parseError)continue;
      const values=item.payload;if(!values||typeof values!=='object'||Array.isArray(values))continue;
      const dictionary=dictionaries.get(lang)??new Map<string,string>();
      for(const [key,value] of Object.entries(values))if(typeof value==='string')dictionary.set(key,value);
      dictionaries.set(lang,dictionary);
    }
    cursor=page.next_cursor??undefined;if(cursor&&seen.has(cursor))throw new Error('语言分页没有继续前进，请重试。');if(cursor)seen.add(cursor);
  }while(cursor);
  return {fallback:dictionaries.get('en_us')??new Map(),localized:dictionaries.get(locale)??new Map()};
}

export async function readAdvancementLanguages(pack:string,source:string,locale:string,signal:AbortSignal):Promise<{language:Languages;warnings:string[]}> {
  let builtin:string|undefined;const warnings:string[]=[];
  try {const sources=await listContentSources(pack,signal);if(signal.aborted)throw signal.reason;builtin=sources.find(s=>s.origin==='builtin')?.id;}
  catch(error){if(signal.aborted)throw signal.reason;warnings.push('原版语言暂时无法读取。');}
  const ids=[...new Set([builtin,source].filter((id):id is string=>!!id))];
  const results=await Promise.allSettled(ids.map(id=>sourceLanguages(pack,id,locale,signal)));
  if(signal.aborted)throw signal.reason;
  const language=new Map<string,string>();
  // Locale wins across sources; source priority then applies within a locale.
  // A mod's English fallback must not overwrite an available Chinese string.
  for(const layer of ['fallback','localized'] as const)for(const result of results)
    if(result.status==='fulfilled')for(const [key,value] of result.value[layer])language.set(key,value);
  if(results.some(result=>result.status==='rejected'))warnings.push('部分语言暂时无法读取，可重新读取。');
  return {language,warnings:[...new Set(warnings)]};
}

export async function locateAdvancementSources(pack:string,key:string,from:string,signal:AbortSignal) {
  const query = new URLSearchParams({key,from});
  const result = await get(`/api/packs/${encodeURIComponent(pack)}/content/advancement-sources?${query}`,z.object({
    sources:z.array(z.object({sourceId:z.string(),sourceName:z.string(),item:modContentItemSchema})).max(8),
    hasMore:z.boolean(),
  }),{signal});
  if(result.sources.some(row=>row.sourceId===from || row.item.key!==key || row.item.kind!=='advancement')) {
    throw new Error('进度来源与查询条件不一致。');
  }
  return result;
}

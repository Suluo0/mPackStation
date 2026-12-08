import type {CatalogResourceClient} from '../app/catalogResourceClient';
import type {CatalogResourceSummary} from '../api/catalogQuery';
import {interpret,type Ref} from './interpret';
import {resolveTick} from './ticks';
import {preferChoice,type ChainChoice,type ChainLookup} from './indexedExpand';
import rulesJson from './chainRules.json';

/** One expansion owner. Retains only compact chosen edges, never all bodies. */
export function catalogChainLookup(client:CatalogResourceClient,generation:string):ChainLookup{
  const choices=new Map<string,ChainChoice|null>(),members=new Map<string,string|null>();
  let requests=0,bytes=0;
  const budget=()=>{if(++requests>6000)throw new Error('链路读取较多，请从较小的目标开始查看。');};
  const edgeOf=async(row:CatalogResourceSummary,target:string,signal:AbortSignal):Promise<ChainChoice|null>=>{
    budget();const detail=await client.detail(generation,row.keyId,signal);
    if(detail.id!==row.id||detail.kind!=='recipe')throw new Error('配方信息与链路不一致，请刷新后重试。');
    const status=detail.recipe?.parseStatus??detail.definitionState?.parseStatus;
    const parsed=status==='parsed';
    if(parsed&&!detail.relations.some(ref=>ref.role==='output'&&ref.kind==='item'&&ref.id===target))return null;
    budget();const body=await client.definition(generation,row.keyId,signal);
    if(body.id!==row.id||body.kind!=='recipe')throw new Error('配方定义与链路不一致，请刷新后重试。');
    signal.throwIfAborted();
    if(new TextEncoder().encode(body.rawText).byteLength>8*1024*1024)throw new Error('这条配方的定义较大，已超出本次链路查看预算。');
    let payload:unknown;try{payload=JSON.parse(body.rawText);}catch{return null;}
    if(!payload||typeof payload!=='object'||Array.isArray(payload))return null;
    const pending=[{value:payload,depth:0}];let visited=0;
    while(pending.length){const {value,depth}=pending.pop()!;if(++visited>50000||depth>64)throw new Error('这条配方的定义较复杂，无法在当前预算内展开链路。');if(value&&typeof value==='object'){const children=Object.values(value);if(pending.length+children.length>50000)throw new Error('这条配方的定义较复杂，无法展开完整链路。');for(const child of children)pending.push({value:child,depth:depth+1});}}
    const data=payload as Record<string,unknown>;
    let inputs:Ref[],outputs:Ref[];
    if(parsed){
      const bySlot=new Map<number,typeof detail.relations[number]>();
      for(const ref of detail.relations.filter(ref=>ref.role==='input'&&ref.certainty!=='mentioned').sort((a,b)=>a.slot-b.slot||a.alternative-b.alternative)){
        if((ref.kind==='item'||ref.kind==='item_tag')&&!bySlot.has(ref.slot))bySlot.set(ref.slot,ref);
      }
      inputs=[...bySlot.values()].map(ref=>({id:ref.id,kind:ref.kind as Ref['kind'],qty:ref.count,unit:'item'}));
      outputs=detail.relations.filter(ref=>ref.role==='output'&&ref.certainty!=='mentioned'&&(ref.kind==='item'||ref.kind==='item_tag')).map(ref=>({id:ref.id,kind:ref.kind as Ref['kind'],qty:ref.count,unit:'item'}));
    }else{const result=interpret(row.type,data);if(!result.ok)return null;inputs=result.inputs;outputs=result.outputs;}
    if(!inputs.length||!outputs.some(ref=>ref.id===target&&ref.kind==='item'))return null;
    if(inputs.length+outputs.length>2000)throw new Error('这条配方的材料较多，无法展开完整链路。');
    if([...inputs,...outputs].some(ref=>!Number.isFinite(ref.qty)||ref.qty<=0))throw new Error('配方中的材料或产物数量无效，无法计算链路。');
    const energy=['energy','power','heat','mana'].reduce((sum,key)=>sum+(typeof data[key]==='number'?data[key] as number:0),0);
    // Shipped JSON includes intentional null ticks; resolveTick's runtime type
    // check leaves those unknown, just as in the existing chain implementation.
    return {id:row.id,type:row.type,parsed,inputs,outputs,tick:resolveTick(row.type,data,rulesJson as unknown as Parameters<typeof resolveTick>[2]),energy};
  };
  return {
    choose:async(id,signal)=>{
      if(choices.has(id))return choices.get(id)!;
      let cursor='',best:ChainChoice|null=null,seen=0,total:number|undefined;
      do{
        budget();const page=await client.page({generation,kind:'recipe',registry:'recipe',relatedTo:id,relatedRegistry:'item',role:'all',limit:100,total:1,cursor},signal);
        if(page.total===undefined||page.total>2000)throw new Error('这个物品的相关配方较多，无法在当前预算内核对完整链路。');
        if(total!==undefined&&total!==page.total)throw new Error('链路的配方集合已变化，请刷新后重试。');total=page.total;
        if(page.resources.length>100||(!page.resources.length&&page.nextCursor))throw new Error('链路分页无法继续读取。');
        for(const row of page.resources){signal.throwIfAborted();const candidate=await edgeOf(row,id,signal);if(candidate&&(!best||preferChoice(candidate,best,id)))best=candidate;}
        seen+=page.resources.length;cursor=page.nextCursor;
        if(seen>total)throw new Error('链路配方分页出现重复，请刷新后重试。');
      }while(cursor);
      if(seen!==total)throw new Error('无法完整核对这个物品的配方。');
      bytes+=new TextEncoder().encode(JSON.stringify(best)).byteLength;
      if(choices.size>=600||bytes>8*1024*1024)throw new Error('链路数据较多，已达到本次查看的预算。');
      choices.set(id,best);return best;
    },
    member:async(tag,signal)=>{
      if(members.has(tag))return members.get(tag)!;
      budget();const names=await client.names(generation,[tag],'tag',signal);
      if(!names.resolved.length){members.set(tag,null);return null;}
      let cursor='',result:string|null=null;
      do{
        budget();const page=await client.tagMembers({generation,tagKeyId:names.resolved[0].keyId,limit:100,cursor,total:1},signal);
        const member=page.members.find(member=>member.certainty==='confirmed');if(member){result=member.id;break;}
        cursor=page.nextCursor;
      }while(cursor);
      members.set(tag,result);return result;
    },
  };
}

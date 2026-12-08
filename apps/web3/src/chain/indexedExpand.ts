import type {Chain,ChainNode} from './expand';
import type {Ref} from './interpret';
import type {Tick} from './ticks';
import rulesJson from './chainRules.json';

export type ChainChoice={id:string;type:string;parsed:boolean;inputs:Ref[];outputs:Ref[];tick:Tick;energy:number};
export type ChainLookup={choose:(id:string,signal:AbortSignal)=>Promise<ChainChoice|null>;member:(tag:string,signal:AbortSignal)=>Promise<string|null>};

/** Pick across the complete candidate set, using the requested output quantity. */
export function preferChoice(a:ChainChoice,b:ChainChoice,target:string):boolean{
  if(a.parsed!==b.parsed)return a.parsed;
  const quantity=(edge:ChainChoice)=>edge.outputs.filter(ref=>ref.id===target&&ref.kind==='item').reduce((sum,ref)=>sum+ref.qty,0);
  if(quantity(a)!==quantity(b))return quantity(a)>quantity(b);
  const tags=(edge:ChainChoice)=>edge.inputs.filter(ref=>ref.kind==='item_tag').length;
  if(tags(a)!==tags(b))return tags(a)<tags(b);
  return a.id.localeCompare(b.id)<0;
}

export async function expandIndexedChain(lookup:ChainLookup,target:string,qty:number,signal:AbortSignal,opts:{maxNodes?:number;maxDepth?:number}={}):Promise<Chain>{
  if(!Number.isFinite(qty)||qty<=0)throw new Error('物品数量必须大于零。');
  const maxNodes=opts.maxNodes??600,maxDepth=opts.maxDepth??24;
  const gather=(rulesJson as {gather?:Record<string,unknown>}).gather??{};
  const totals={energy:0,items:new Map<string,number>()},broken:ChainNode[]=[];
  let nodes=1;
  const root:ChainNode={id:target,need:qty,unit:'item',depth:0,children:[]};
  const stop=(node:ChainNode,reason:NonNullable<ChainNode['leaf']>)=>{node.leaf=reason;broken.push(node);};
  const visit=async(node:ChainNode,path:Set<string>):Promise<void>=>{
    signal.throwIfAborted();
    if(node.depth>maxDepth){stop(node,'cap');return;}
    if(path.has(node.id)){stop(node,'cycle');return;}
    const edge=await lookup.choose(node.id,signal);signal.throwIfAborted();
    if(!edge){if(gather[node.id]){node.leaf='gather';totals.items.set(node.id,(totals.items.get(node.id)??0)+node.need);}else stop(node,'no-recipe');return;}
    const output=edge.outputs.filter(ref=>ref.kind==='item'&&ref.id===node.id).reduce((sum,ref)=>sum+ref.qty,0);
    if(!Number.isFinite(output)||output<=0){stop(node,'unresolved');return;}
    const cycles=Math.ceil(node.need/output);
    node.via={recipeId:edge.id,type:edge.type,machine:edge.type.split(':').slice(1).join(':')||edge.type,tick:edge.tick,cycles};
    totals.energy+=edge.energy*cycles;
    if(!Number.isFinite(totals.energy))throw new Error('链路能量数量超出可计算范围。');
    const next=new Set(path);next.add(node.id);
    for(const input of edge.inputs){
      if(nodes>=maxNodes){stop(node,'cap');break;}
      // Batch recipes consume full runs even when the requested count leaves
      // spare outputs; continuous rate rules retain their proportional input.
      const need=(edge.tick.mode==='rate'?node.need/output:cycles)*input.qty;
      if(!Number.isFinite(need)||need<=0){stop(node,'unresolved');break;}
      const child:ChainNode={id:input.id,need,unit:input.unit,depth:node.depth+1,children:[]};node.children.push(child);nodes++;
      if(input.kind==='item_tag'){
        const member=await lookup.member(input.id,signal);signal.throwIfAborted();
        if(!member){stop(child,'tag-unresolvable');continue;}
        child.id=member;
      }
      await visit(child,next);
    }
  };
  await visit(root,new Set());return {root,nodes,broken,totals};
}

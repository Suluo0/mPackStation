import {useState} from 'react';
import {useFocus,useUrlPatch,useUrlState} from '../app/url';
import {useCatalogRead} from '../app/useCatalogRead';
import {useCatalog} from '../app/CatalogState';
import {readVisibleNames} from '../app/catalogNamesRead';
import {catalogChainLookup} from '../chain/catalogChainLookup';
import {expandIndexedChain} from '../chain/indexedExpand';
import {ChainView} from '../chain/ChainView';

export function ModeChain(){
  const [focus]=useFocus(),patch=useUrlPatch(),{packId}=useUrlState(),{reload}=useCatalog(),[retry,setRetry]=useState(0);
  const id=focus?.kind==='item'?focus.id:null;
  const version=useCatalogRead(['chain-version',id,retry],(client,signal)=>client.getTotals(signal),!!id,0);
  const generation=version.value?.generation??'';
  const read=useCatalogRead(['indexed-chain',generation,id,retry],async(client,signal)=>{
    const lifetime=AbortSignal.any([signal,AbortSignal.timeout(30000)]);
    let chain;
    try{chain=await expandIndexedChain(catalogChainLookup(client,generation),id!,1,lifetime);}catch(error){if(lifetime.aborted&&!signal.aborted)throw new Error('链路读取超出时间预算，请从较小的目标开始查看。');throw error;}
    const ids=new Set<string>();const walk=(node:typeof chain.root)=>{if(node.unit==='item')ids.add(node.id);node.children.forEach(walk);};walk(chain.root);
    const names=await readVisibleNames(client,generation,[...ids].filter(value=>/^[a-z0-9_.-]+:[a-z0-9_./-]+$/.test(value)),lifetime);
    return {chain,names};
  },!!generation&&!!id,0);
  if(!id)return <div className="ed-placeholder">先在索引里选择一个目标物品。<button className="p-btn" onClick={()=>patch({mode:'index'})}>去索引</button></div>;
  const error=version.error??read.error;
  if(error)return <div className="ed-placeholder" role="alert">{error}<button className="p-btn" onClick={()=>setRetry(v=>v+1)}>重新计算</button><button className="p-btn" onClick={()=>void reload()}>刷新内容</button></div>;
  if(!read.value||!packId)return <div className="ed-placeholder" role="status">正在读取这个目标的配方并计算链路…</div>;
  return <ChainView chain={read.value.chain} packId={packId} generation={generation} names={read.value.names}/>;
}

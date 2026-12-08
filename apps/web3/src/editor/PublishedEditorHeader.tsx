import {commandShortcutLabel} from '../app/shortcutLabels';
import {useState} from 'react';
import {useCatalogRead} from '../app/useCatalogRead';
import {PublishedItemIcon} from '../app/PublishedItemIcon';
import {Icon} from '../ui/Icon';
import {MODES,useFocus,useUrlPatch,useUrlState} from '../app/url';

const HOTKEYS:Partial<Record<string,string>>={graph:'↵',edit:'E',quest:'Q',chain:'C'};
export function EditorHeader(){
  const {packId,mode}=useUrlState(),patch=useUrlPatch(),[focus,setFocus]=useFocus();
  const [open,setOpen]=useState(false);
  const id=focus?.kind==='item'?focus.id:null;
  const version=useCatalogRead(['header-version',id],(client,signal)=>client.getTotals(signal),!!id,0);
  const generation=version.value?.generation??'';
  const names=useCatalogRead(['header-name',generation,id],(client,signal)=>client.names(generation,[id!],'item_model',signal),!!generation&&!!id,0);
  const item=names.value?.resolved[0],name=item?.displayName??(id??focus?.id??'');
  const source=useCatalogRead(['header-source',generation,item?.keyId],(client,signal)=>client.detail(generation,item!.keyId,signal),open&&!!generation&&!!item,0);
  if(!packId)return null;
  return <>
    <div className="ed-header">
      {focus?<span className="eh-ctx" role="button" tabIndex={0} onClick={()=>setOpen(v=>!v)} onKeyDown={e=>{if(e.key==='Enter'||e.key===' '){e.preventDefault();setOpen(v=>!v);}}} title="展开/收起详情">
        {item&&<PublishedItemIcon pack={packId} generation={generation} item={item} className="eh-icon"/>}
        {!item&&<span className="ctx-glyph">◎</span>}<span className="eh-name">{name}</span><span className="eh-kind">{id?'物品':'资源'}</span>
        <span className="eh-caret"><Icon name={open?'caretDown':'caretRight'} size={13}/></span>
        <button type="button" className="ctx-clear" aria-label="清除焦点" onClick={e=>{e.stopPropagation();setFocus(null);setOpen(false);}}>✕</button>
      </span>:<span className="eh-ctx" style={{opacity:.55}}><span className="sub">未选中物品 —— 点索引或按 {commandShortcutLabel} 选一个</span></span>}
      <span style={{flex:1}}/><nav className="eh-lenses">{MODES.map(m=>{const disabled=(m.mode==='graph'||m.mode==='chain')&&!id;return <button type="button" key={m.mode} className={`eh-lens${m.mode===mode?' on':''}`} disabled={disabled} title={disabled?'先在索引中选中一个物品':undefined} onClick={()=>patch({mode:m.mode,...(m.mode==='edit'&&id?{doc:null}:{})})}>{m.label}{HOTKEYS[m.mode]&&<sup className="eh-key">{HOTKEYS[m.mode]}</sup>}</button>;})}</nav>
    </div>
    {focus&&open&&<div className="ed-header-detail">
      {(version.loading||names.loading)&&<div className="p-empty" role="status">正在查询物品详情…</div>}
      {(version.error||names.error)&&<div className="p-empty" role="alert">{version.error??names.error}</div>}
      {names.value?.missing.length? <div className="p-empty">此目录未收录这个物品，已保留物品 ID。</div>:null}
      {item&&<>
        <HeaderAnnotations key={`${generation}:${item.keyId}:names`} generation={generation} keyId={item.keyId} view="names"/>
        <HeaderAnnotations key={`${generation}:${item.keyId}:tags`} generation={generation} keyId={item.keyId} view="tags"/>
        <div className="ehd-block"><div className="p-title">来源</div>{source.loading&&<div className="p-empty">正在查询来源…</div>}{source.error&&<div className="p-empty" role="alert">{source.error}</div>}{source.value&&<><div className="p-row">{source.value.sourceName||'来源尚未确定'}</div>{source.value.definitionPath&&<div className="p-row">{source.value.definitionPath}</div>}</>}</div>
        <div className="ehd-block"><div className="p-title">传送门</div><div style={{display:'flex',gap:4,flexWrap:'wrap',padding:'0 6px 4px'}}><button className="p-btn" onClick={()=>patch({mode:'index'})}>在索引打开</button><button className="p-btn" onClick={()=>patch({mode:'graph'})}>看关系</button><button className="p-btn" onClick={()=>patch({mode:'edit',doc:null})}>去魔改</button></div></div>
      </>}
    </div>}
  </>;
}

function HeaderAnnotations({generation,keyId,view}:{generation:string;keyId:string;view:'names'|'tags'}){
  const [cursor,setCursor]=useState(''),[history,setHistory]=useState<string[]>([]),[retry,setRetry]=useState(0);
  const read=useCatalogRead(['header-annotations',generation,keyId,view,cursor,retry],(client,signal)=>client.annotations({generation,keyId,view,cursor,limit:20},signal),true,0);
  return <div className="ehd-block"><div className="p-title">{view==='names'?'多语言名称':'所属标签'} <span className="count">{read.value?.total??'…'}</span></div>
    {read.loading&&<div className="p-empty">正在查询…</div>}{read.error&&<div className="p-empty" role="alert">{read.error}<button className="p-btn" onClick={()=>setRetry(v=>v+1)}>重试</button></div>}
    {read.value?.names?.map(entry=><div className="p-row" key={entry.locale}><span className="sub" style={{width:52,flex:'none'}}>{entry.locale||'默认'}</span><span className="grow">{entry.name}</span><span className="sub">{entry.source}</span></div>)}
    <div style={{display:'flex',gap:4,flexWrap:'wrap'}}>{read.value?.tags?.map(entry=><span className="tag-chip" key={entry.keyId}>{entry.id}{entry.certainty==='possible'?'（待确认）':''}</span>)}</div>
    {read.value?.total===0&&<div className="p-empty">{view==='names'?'没有记录多语言名称。':'没有记录所属标签。'}</div>}
    {read.value&&<div className="p-empty"><button className="p-btn" disabled={!history.length} onClick={()=>{setCursor(history[history.length-1]);setHistory(history.slice(0,-1));}}>上一页</button><button className="p-btn" disabled={!read.value.nextCursor} onClick={()=>{setHistory([...history.slice(-31),cursor]);setCursor(read.value!.nextCursor);}}>下一页</button>{history.length>0&&<button className="p-btn" onClick={()=>{setCursor('');setHistory([]);}}>最前面</button>}</div>}
  </div>;
}

import {useState} from 'react';
import {useCatalog} from '../app/CatalogState';

/** Retrying a read must not enqueue a catalog rebuild. Keep usable content on
 * screen when refreshing fails; rebuilding is a separate, explicit action. */
export function CatalogReadNotice() {
  const {summary,error,refreshing,reload,status,rebuild}=useCatalog();
  const [submitting,setSubmitting]=useState(false);
  const [rebuildError,setRebuildError]=useState<string|null>(null);
  if(!error)return null;
  const rebuilding=submitting||status?.status==='running'||status?.status==='pending';
  const needsRebuild=!!status&&(status.stale||status.builtRevision===0||status.status==='failed');
  const rebuildHere=async()=>{
    setSubmitting(true);setRebuildError(null);
    try{await rebuild();}
    catch(reason){setRebuildError(reason instanceof Error?reason.message:String(reason));}
    finally{setSubmitting(false);}
  };
  return <div className={summary?'p-empty':'ed-placeholder'} role="alert">
    <div>{error}</div>
    <button type="button" className="p-btn primary" disabled={refreshing}
      onClick={()=>void reload()}>{refreshing?'正在读取…':'重新读取'}</button>
    {needsRebuild&&<button type="button" className="p-btn" disabled={rebuilding||refreshing}
      onClick={()=>void rebuildHere()}>{rebuilding?'正在更新…':'更新物品目录'}</button>}
    {rebuildError&&<div>{rebuildError}</div>}
  </div>;
}

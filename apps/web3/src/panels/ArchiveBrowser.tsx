import {useEffect,useState} from 'react';
import {archiveDownloadUrl,listArchiveDirectory,previewArchiveFile,searchArchiveContent,type ArchiveDirectory,type ArchivePreview,type ArchiveSearch} from '../api/archive';
import {Modal} from '../ui/Modal';
import {Icon} from '../ui/Icon';
import './archiveBrowser.css';

/** Original source access remains available while the search index is building. */
export function ArchiveBrowser({pack,source,label}:{pack:string;source:string;label:string}){
  const [open,setOpen]=useState(false);
  return <><button type="button" className="p-row click archive-open" onClick={()=>setOpen(true)}><Icon name="folderOpen" size={14}/>浏览原文件</button>
    {open&&<ArchiveContents key={`${pack}:${source}`} pack={pack} source={source} label={label} onClose={()=>setOpen(false)}/>}</>;
}

function ArchiveContents({pack,source,label,onClose}:{pack:string;source:string;label:string;onClose:()=>void}){
  const [path,setPath]=useState('');
  const [cursor,setCursor]=useState<string>();
  const [pageRevision,setPageRevision]=useState<string>();
  const [directory,setDirectory]=useState<ArchiveDirectory|null>(null);
  const [q,setQ]=useState('');
  const [search,setSearch]=useState<ArchiveSearch|null>(null);
  const [selection,setSelection]=useState<{path:string;revision?:string}|null>(null);
  const [preview,setPreview]=useState<ArchivePreview|null>(null);
  const [error,setError]=useState('');
  const [readError,setReadError]=useState('');
  const [loading,setLoading]=useState(false);
  const [refresh,setRefresh]=useState(0);

  useEffect(()=>{
    const c=new AbortController();let timer:ReturnType<typeof setTimeout>|undefined;
    setError('');setLoading(true);setSearch(null);setDirectory(null);
    const load=async()=>{
      try{
        if(q.trim()){
          const result=await searchArchiveContent(pack,source,q,c.signal);
          if(c.signal.aborted)return;
          setSearch(result);
          if(!result.complete&&!result.failed[source])timer=setTimeout(()=>void load(),700);
        }else{
          const result=await listArchiveDirectory(pack,source,path,c.signal,cursor,pageRevision);
          if(!c.signal.aborted)setDirectory(result);
        }
      }catch(e){if(!c.signal.aborted)setError(e instanceof Error?e.message:String(e));}
      finally{if(!c.signal.aborted)setLoading(false);}
    };
    timer=setTimeout(()=>void load(),q.trim()?200:0);
    return()=>{c.abort();if(timer)clearTimeout(timer);};
  },[pack,source,path,cursor,pageRevision,q,refresh]);

  useEffect(()=>{
    const c=new AbortController();setPreview(null);setReadError('');
    if(selection)previewArchiveFile(pack,source,selection.path,c.signal,selection.revision).then(v=>{if(!c.signal.aborted)setPreview(v);}).catch(e=>{if(!c.signal.aborted)setReadError(e instanceof Error?e.message:String(e));});
    return()=>c.abort();
  },[pack,source,selection,refresh]);

  const navigate=(next:string)=>{setPath(next);setCursor(undefined);setQ('');setSelection(null);};
  const rows=search?.items.map(hit=>({path:hit.path,name:hit.nameZh||hit.nameEn||hit.path,directory:false,ambiguous:false,revision:hit.revision}))??directory?.items.map(row=>({...row,revision:directory.revision}))??[];
  return <Modal onClose={onClose} className="archive-browser">
    <header><strong>{label} · 原文件</strong><button type="button" className="p-btn" onClick={onClose} aria-label="关闭原文件浏览">关闭</button></header>
    <div className="archive-toolbar">
      <button type="button" className="p-btn" onClick={()=>navigate('')}>根目录</button>
      <button type="button" className="p-btn" disabled={!path} onClick={()=>navigate(path.includes('/')?path.slice(0,path.lastIndexOf('/')):'')}>上一级</button>
      <button type="button" className="p-btn" onClick={()=>{setCursor(undefined);setSelection(null);setRefresh(v=>v+1);}}>刷新</button>
      <input className="p-input" aria-label="搜索原包文件" placeholder="搜索文件路径、资源 ID 或名称" value={q} onChange={e=>{setQ(e.target.value);setCursor(undefined);}}/>
    </div>
    <div className="archive-location">{q.trim()?`搜索：${q}`:path||'/'}</div>
    <div className="archive-columns">
      <nav aria-label="原包文件列表">
        {loading&&<p className="p-empty">正在读取…</p>}
        {error&&<p className="p-empty" role="alert">{error}</p>}
        {search&&!search.complete&&!search.failed[source]&&<p className="p-empty" role="status">正在建立索引，已就绪的文件可以先打开。</p>}
        {search?.failed[source]&&<p className="p-empty" role="alert">{search.failed[source]}</p>}
        {!loading&&!error&&rows.length===0&&(!search||search.complete)&&<p className="p-empty">{search?'没有找到文件。':'空目录'}</p>}
        {rows.map(row=><button key={row.path} type="button" className={`p-row click archive-file${selection?.path===row.path?' active':''}`} disabled={row.ambiguous}
          title={row.ambiguous?'归档内有重名文件，无法唯一定位':row.path}
          onClick={()=>row.directory?navigate(row.path):setSelection({path:row.path,revision:row.revision})}>
          <Icon name={row.directory?'folder':'layers'} size={14}/><span>{row.name}</span>{row.ambiguous&&<span>重名</span>}
        </button>)}
        {directory?.next_cursor&&<button type="button" className="p-btn" onClick={()=>{setCursor(directory.next_cursor??undefined);setPageRevision(directory.revision);setSelection(null);}}>下一页</button>}
        {cursor&&<button type="button" className="p-btn" onClick={()=>setCursor(undefined)}>返回首页</button>}
        {search&&search.total>search.items.length&&<p className="p-empty">还有更多结果，请补充搜索条件。</p>}
      </nav>
      <section aria-label="原文件预览">
        {!selection&&<p className="p-empty">选择文件查看内容。</p>}
        {selection&&!preview&&!readError&&<p className="p-empty">正在打开…</p>}
        {readError&&<p className="p-empty" role="alert">{readError}</p>}
        {preview&&<>
          <div className="archive-preview-title"><span>{preview.path}</span><a className="p-btn" href={archiveDownloadUrl(pack,source,preview.path,preview.revision)}>下载原文件</a></div>
          {preview.image?<img src={preview.image} alt={preview.path}/>:preview.text?<pre>{preview.text}</pre>:<p className="p-empty">{preview.size===0?'空文件':preview.truncated?'文件较大，请下载查看。':'二进制文件，请下载查看。'}</p>}
        </>}
      </section>
    </div>
  </Modal>;
}

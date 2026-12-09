import {useEffect,useState} from 'react';
import {archiveDownloadUrl,listArchiveDirectory,listArchiveRecipes,previewArchiveFile,searchArchiveContent,type ArchiveRecipePage,type ArchiveDirectory,type ArchivePreview,type ArchiveSearch} from '../api/archive';
import {noteIndexSearchActivity} from '../api/indexActivity';
import {Modal} from '../ui/Modal';
import {Icon} from '../ui/Icon';
import './archiveBrowser.css';

/** Original source access remains available while the search index is building. */
export function ArchiveBrowser({pack,source,label}:{pack:string;source:string;label:string}){
  const [open,setOpen]=useState<'files'|'recipes'|null>(null);
  return <>
    <button type="button" className="p-row click archive-open" onClick={()=>setOpen('files')}><Icon name="folderOpen" size={14}/>浏览原文件</button>
    <button type="button" className="p-row click archive-open" onClick={()=>setOpen('recipes')}><Icon name="layers" size={14}/>查找模组配方</button>
    {open&&<ArchiveContents key={JSON.stringify([pack,source,open])} pack={pack} source={source} label={label}
      recipes={open==='recipes'} onClose={()=>setOpen(null)}/>}
  </>;
}

type ArchiveContentsProps = {
  pack: string; source: string; label: string; onClose: () => void;
  recipes?: boolean; initialQuery?: string;
};

export function ArchiveContents({pack,source,label,onClose,recipes=false,initialQuery=''}: ArchiveContentsProps) {
  const [path,setPath]=useState('');
  const [cursor,setCursor]=useState<string>();
  const [pageRevision,setPageRevision]=useState<string>();
  const [directory,setDirectory]=useState<ArchiveDirectory|null>(null);
  const [q,setQ]=useState(initialQuery);
  const [recipePage,setRecipePage]=useState<ArchiveRecipePage|null>(null);
  const [search,setSearch]=useState<ArchiveSearch|null>(null);
  const [selection,setSelection]=useState<{path:string;revision?:string}|null>(null);
  const [error,setError]=useState('');
  const [loading,setLoading]=useState(true);
  const [refresh,setRefresh]=useState(0);

  useEffect(()=>{
    const c=new AbortController();let timer:ReturnType<typeof setTimeout>|undefined;
    setError('');setLoading(true);setSearch(null);setDirectory(null);setRecipePage(null);
    const load=async(poll=false)=>{
      try{
        if (recipes) {
          const result=await listArchiveRecipes(pack,source,q.trim(),c.signal,cursor,pageRevision);
          if(!c.signal.aborted)setRecipePage(result);
        }else if(q.trim()){
          const result=await searchArchiveContent(pack,source,q,c.signal,poll);
          if(c.signal.aborted)return;
          setSearch(result);
          if(!result.complete&&!result.failed[source])timer=setTimeout(()=>void load(true),1200);
        }else{
          const result=await listArchiveDirectory(pack,source,path,c.signal,cursor,pageRevision);
          if(!c.signal.aborted)setDirectory(result);
        }
      }catch(e){if(!c.signal.aborted)setError(e instanceof Error?e.message:String(e));}
      finally{if(!c.signal.aborted)setLoading(false);}
    };
    timer=setTimeout(()=>void load(),q.trim()?200:0);
    return()=>{c.abort();if(timer)clearTimeout(timer);};
  },[pack,source,path,cursor,pageRevision,q,refresh,recipes]);

  const navigate=(next:string)=>{setPath(next);setQ('');reset();};
  const select=setSelection;
  const reset=()=>{setCursor(undefined);setPageRevision(undefined);select(null);};
  const changeQuery=(next: string)=>{
    if(next.trim())noteIndexSearchActivity();
    setQ(next);reset();setLoading(true);setError('');setSearch(null);setRecipePage(null);setDirectory(null);
  };
  const rows=recipePage?.items.map(hit=>({path:hit.path,name:hit.nameZh||hit.nameEn||hit.id,directory:false,ambiguous:false,revision:hit.revision}))
    ??search?.items.map(hit=>({path:hit.path,name:hit.nameZh||hit.nameEn||hit.path,directory:false,ambiguous:false,revision:hit.revision}))
    ??directory?.items.map(row=>({...row,revision:directory.revision}))??[];
  const page=recipePage??directory;
  const title=recipes?'原始配方':'原文件';
  return <Modal onClose={onClose} className="archive-browser">
    <header><strong>{label} · {title}</strong><button type="button" className="p-btn" onClick={onClose} aria-label={recipes?'关闭模组配方':'关闭原文件浏览'}>关闭</button></header>
    <div className="archive-toolbar">
      {!recipes&&<>
        <button type="button" className="p-btn" onClick={()=>navigate('')}>根目录</button>
        <button type="button" className="p-btn" disabled={!path} onClick={()=>navigate(path.includes('/')?path.slice(0,path.lastIndexOf('/')):'')}>上一级</button>
      </>}
      <button type="button" className="p-btn" onClick={()=>{reset();setRefresh(v=>v+1);}}>刷新</button>
      <input className="p-input" aria-label={recipes?'搜索模组配方':'搜索原包文件'}
        placeholder={recipes?'搜索配方 ID、原料或产物':'搜索文件路径、资源 ID 或名称'} value={q}
        onChange={e=>changeQuery(e.target.value)}/>
      {q&&<button type="button" className="p-btn" onClick={()=>changeQuery('')}>清除搜索</button>}
    </div>
    {!recipes&&<div className="archive-location">{q.trim()||path||'/'}</div>}
    <div className="archive-columns">
      <nav aria-label={recipes?'模组配方列表':'原包文件列表'}>
        {loading&&<p className="p-empty">正在读取…</p>}
        {error&&<p className="p-empty" role="alert">{error} <button type="button" className="p-btn" onClick={()=>{reset();setRefresh(v=>v+1);}}>重试</button></p>}
        {search&&!search.complete&&!search.failed[source]&&<p className="p-empty" role="status">部分文件仍在准备，已找到的文件可以先打开。</p>}
        {search?.failed[source]&&<p className="p-empty" role="alert">{search.failed[source]}</p>}
        {!loading&&!error&&rows.length===0&&(!search||search.complete)&&<p className="p-empty">
          {recipes?(page?.next_cursor?'这一页没有找到配方，可以继续查找。':'没有找到配方。'):search?'没有找到文件。':'空目录'}
        </p>}
        {rows.map(row=><button key={row.path} type="button" className={`p-row click archive-file${selection?.path===row.path?' active':''}`} disabled={row.ambiguous}
          title={row.ambiguous?'归档内有重名文件，无法唯一定位':row.path}
          onClick={()=>row.directory?navigate(row.path):select({path:row.path,revision:row.revision})}>
          <Icon name={row.directory?'folder':'layers'} size={14}/><span>{row.name}</span>{row.ambiguous&&<span>重名</span>}
        </button>)}
        {page?.next_cursor&&<button type="button" className="p-btn" onClick={()=>{setCursor(page.next_cursor??undefined);setPageRevision(page.revision);select(null);}}>下一页</button>}
        {cursor&&<button type="button" className="p-btn" onClick={reset}>返回首页</button>}
        {search&&search.total>search.items.length&&<p className="p-empty">还有更多结果，请补充搜索条件。</p>}
      </nav>
      {selection
        ? <ArchivePreviewPane key={JSON.stringify([selection.path,selection.revision,refresh])}
          pack={pack} source={source} path={selection.path} revision={selection.revision} recipe={recipes}/>
        : <section aria-label={recipes?'配方原文':'原文件预览'}>
          <p className="p-empty">{recipes?'选择配方查看原文。':'选择文件查看内容。'}</p>
        </section>}
    </div>
  </Modal>;
}

type PreviewLocator = {pack: string; source: string; path: string; revision?: string; recipe?: boolean};

export function ArchiveFileDialog({onClose, ...locator}: PreviewLocator & {onClose: () => void}) {
  return <Modal onClose={onClose} className="archive-browser">
    <header><strong>{locator.recipe?'配方原文':'原文件'}</strong>
      <button type="button" className="p-btn" onClick={onClose} aria-label="关闭原文件预览">关闭</button>
    </header>
    <div className="archive-preview-only"><ArchivePreviewPane {...locator}/></div>
  </Modal>;
}

function ArchivePreviewPane({pack,source,path,revision,recipe}: PreviewLocator) {
  const [preview,setPreview]=useState<ArchivePreview|null>(null);
  const [error,setError]=useState('');
  const [retry,setRetry]=useState(0);
  useEffect(()=>{
    const controller=new AbortController();
    previewArchiveFile(pack,source,path,controller.signal,revision).then(value=>{
      if(!controller.signal.aborted)setPreview(value);
    },reason=>{
      if(!controller.signal.aborted)setError(reason instanceof Error?reason.message:String(reason));
    });
    return ()=>controller.abort();
  },[pack,source,path,revision,retry]);
  return <section aria-label={recipe?'配方原文':'原文件预览'}>
    {!preview&&!error&&<p className="p-empty" role="status">正在打开…</p>}
    {error&&<p className="p-empty" role="alert">{error}{' '}
      <button type="button" className="p-btn" onClick={()=>{setError('');setRetry(n=>n+1);}}>重试</button>
    </p>}
    {preview&&<>
      <div className="archive-preview-title"><span>{preview.path}</span>
        <a className="p-btn" href={archiveDownloadUrl(pack,source,preview.path,preview.revision)}>下载原文件</a>
      </div>
      {preview.image?<img src={preview.image} alt={preview.path}/>:preview.text?<pre>{preview.text}</pre>
        :<p className="p-empty">{preview.size===0?'空文件':preview.truncated?'文件较大，请下载查看。':'二进制文件，请下载查看。'}</p>}
    </>}
  </section>;
}

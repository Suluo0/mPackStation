import {useEffect,useRef,useState} from 'react';
import {createProjectFile,listProjectFiles,readProjectFile,saveProjectFile,projectFileNameSchema,type ProjectFileEntry,type ProjectFilePage} from '../api/projectFiles';
import {ensureProjectFileIdentity} from '../app/projectFileAccess';
import {SERVICE_RECONNECTED} from '../app/serviceConnection';
import {contentChangedEvent} from '../app/contentEvents';
import {useContextMenu} from '../ui/useContextMenu';
import {useCopyText} from '../ui/useCopyText';
import {Modal} from '../ui/Modal';
import {Icon} from '../ui/Icon';
import {ApiError} from '../api/http';
import {encodeProjectFileText} from './projectFileEditor';

type Location={id:string|null;name:string;writable:boolean;cursor:string|undefined;previous:(string|undefined)[]};
type SaveOperation={key:string;text:string;bytes:Uint8Array};
type Preview={name:string;path:string;entryId:string;revision:string;text:string|null;baseline:string|null;binary:boolean;writable:boolean;operation:SaveOperation|null;uncertain:boolean;conflicted:boolean;saving:boolean;error:string|null};
const rootLocation=():Location=>({id:null,name:'项目目录',writable:true,cursor:undefined,previous:[]});

export function ProjectFilesPanel({packId}:{packId:string}) {
  return <FileScope key={packId} packId={packId}/>;
}
function FileScope({packId}:{packId:string}) {
  const [trail,setTrail]=useState<Location[]>([rootLocation()]);
  const location=trail[trail.length-1];
  const [page,setPage]=useState<ProjectFilePage|null>(null),[loading,setLoading]=useState(false);
  const [busy,setBusy]=useState(false),[error,setError]=useState<string|null>(null),[revision,setRevision]=useState(0);
  const [notice,setNotice]=useState<string|null>(null);
  const [preview,setPreview]=useState<Preview|null>(null),[create,setCreate]=useState<Location|null>(null);
  const seq=useRef(0),pending=useRef<AbortController|null>(null),alive=useRef(false);
  const accessing=useRef(false);
  const submitting=useRef(false);
  const menu=useContextMenu(),clipboard=useCopyText();
  const refresh=()=>{
    setTrail(old=>old.map((entry,i)=>i===old.length-1?{...entry,cursor:undefined,previous:[]}:entry));
    setRevision(v=>v+1);
  };
  useEffect(()=>{alive.current=true;return()=>{alive.current=false;++seq.current;pending.current?.abort();};},[]);
  useEffect(()=>{
    const controller=new AbortController();setPage(null);setLoading(true);setError(null);
    void listProjectFiles(packId,{directoryId:location.id??undefined,cursor:location.cursor,limit:20,signal:controller.signal})
      .then(result=>{if(!controller.signal.aborted){setPage(result);setLoading(false);}})
      .catch(e=>{if(!controller.signal.aborted){setError(e instanceof Error?e.message:String(e));setLoading(false);}});
    return()=>controller.abort();
  },[packId,location.id,location.cursor,revision]);
  useEffect(()=>{
    const reconnect=()=>{
      setTrail(old=>old.map(entry=>({...entry,cursor:undefined,previous:[]})));
      setRevision(v=>v+1);
    };
    const content=(event:Event)=>{if((event as CustomEvent<{packId:string}>).detail.packId===packId)reconnect();};
    window.addEventListener(SERVICE_RECONNECTED,reconnect);window.addEventListener(contentChangedEvent,content);
    return()=>{window.removeEventListener(SERVICE_RECONNECTED,reconnect);window.removeEventListener(contentChangedEvent,content);};
  },[packId]);
  const access=async(row:ProjectFileEntry,forCreate=false)=>{
    if(accessing.current)return;
    if(row.kind==='file'&&row.size>1024*1024){setError('这个文件超过1 MiB，暂不支持文本预览。');return;}
    accessing.current=true;
    const request=new AbortController(),ticket=++seq.current;
    pending.current?.abort();pending.current=request;setBusy(true);setError(null);
    try {
      const selected=await ensureProjectFileIdentity(packId,location.id,row,crypto.randomUUID(),request.signal);
      if(row.kind==='directory') {
        const next:Location={id:selected.directoryId!,name:selected.name,writable:selected.writable===true,cursor:undefined,previous:[]};
        if(alive.current&&ticket===seq.current){if(forCreate)setCreate(next);else setTrail(old=>[...old,next]);}
      } else {
        if(!selected.entryId)throw new Error('暂时无法打开这个文件。');
        const content=await readProjectFile(packId,selected.entryId,{signal:request.signal,maxBytes:1024*1024});
        if(content.notModified)throw new Error('暂时无法读取文件，请重试。');
        let text:string|null=null,binary=false;
        try {text=new TextDecoder('utf-8',{fatal:true}).decode(content.bytes);if(text.includes('\0')){text=null;binary=true;}}
        catch {binary=true;}
        if(alive.current&&ticket===seq.current)setPreview({name:selected.name,path:selected.path,entryId:selected.entryId,revision:content.revision,text,binary,baseline:text,writable:selected.writable===true,operation:null,uncertain:false,conflicted:false,saving:false,error:null});
      }
    } catch(e) {if(alive.current&&ticket===seq.current&&!request.signal.aborted)setError(e instanceof Error?e.message:String(e));}
    finally {accessing.current=false;if(alive.current&&ticket===seq.current)setBusy(false);}
  };
  const replaceLocation=(next:Location)=>setTrail(old=>[...old.slice(0,-1),next]);
  const updatePreview=(patch:Partial<Preview>)=>setPreview(old=>old?{...old,...patch}:old);
  const save=async()=>{
    if(!preview||preview.binary||!preview.writable||submitting.current||preview.saving||preview.conflicted||preview.text===null)return;
    if(!preview.uncertain&&preview.text===preview.baseline)return;
    let operation=preview.operation;
    if(!operation) {
      let bytes:Uint8Array;
      try {bytes=encodeProjectFileText(preview.text);}
      catch(e) {updatePreview({error:e instanceof Error?e.message:String(e)});return;}
      operation={key:crypto.randomUUID(),text:preview.text,bytes};
    }
    submitting.current=true;
    updatePreview({operation,saving:true,error:null});
    const controller=new AbortController();pending.current?.abort();pending.current=controller;
    try {
      const saved=await saveProjectFile(packId,preview.entryId,preview.revision,operation.bytes,{idempotencyKey:operation.key,signal:controller.signal});
      if(!alive.current)return;
      if(!saved.revision)throw new Error('保存响应缺少文件版本，结果尚未确认。');
      updatePreview({revision:saved.revision,baseline:operation.text,text:operation.text,operation:null,uncertain:false,conflicted:false,saving:false,error:null});
      setNotice('文件保存成功。');refresh();
      window.dispatchEvent(new CustomEvent(contentChangedEvent,{detail:{packId,id:'',quest:false}}));
    } catch(e) {
      if(!alive.current)return;
      const conflict=e instanceof ApiError&&(e.status===409||e.status===412);
      updatePreview({saving:false,uncertain:!conflict,conflicted:conflict,error:conflict?'文件已在外部修改，当前文本已保留。请关闭后重新打开最新文件，再合并修改。':`保存结果尚未确认。${e instanceof Error?e.message:String(e)}请使用“重试保存”复用本次操作。`});
    } finally {
      submitting.current=false;
    }
  };
  const requestClosePreview=()=>{
    if(!preview)return;
    if(preview.uncertain){updatePreview({error:'保存结果尚未确认，请使用“重试保存”确认本次操作后再关闭。'});return;}
    if(preview.text!==preview.baseline){updatePreview({error:'文本尚未保存。选择“放弃修改”会关闭此文件；选择“继续编辑”会保留文本。'});return;}
    setPreview(null);
  };
  return <section className="project-files" aria-label="项目目录">
    <div className="pf-actions">
      <button className="p-btn" disabled={busy||trail.length===1} onClick={()=>setTrail(old=>old.slice(0,-1))}>上一级</button>
      <button className="p-btn" disabled={busy||loading} onClick={refresh}>刷新</button>
      <button className="p-btn" disabled={busy||loading||!location.writable} onClick={()=>setCreate(location)}>新建目录</button>
    </div>
    <div className="p-empty" title={trail.map(p=>p.name).join(' / ')}>{trail.map(p=>p.name).join(' / ')}</div>
    {(error||clipboard.error)&&<div className="p-empty" role="alert">{error||clipboard.error}</div>}
    {notice&&<div className="p-empty" role="status">{notice}</div>}
    {loading&&<div className="p-empty" role="status">正在读取目录…</div>}
    {busy&&<div className="p-empty" role="status">正在打开…</div>}
    {page?.items.map(row=><button type="button" className="p-row pf-entry" key={row.path} disabled={busy}
      title={row.path} onClick={()=>void access(row)} onContextMenu={event=>menu.open(event,[
        {label:'打开',icon:'folder',disabled:busy,action:()=>{void access(row);}},
        ...(row.kind==='directory'?[{label:'新建目录…',icon:'folderPlus',disabled:busy||row.writable!==true,action:()=>{void access(row,true);}}]:[]),
        {label:'复制名称',icon:'copy',action:()=>{void clipboard.copy(row.name);}},
        {label:'复制相对路径',icon:'copy',action:()=>{void clipboard.copy(row.path);}},
      ])}>
      <Icon name={row.kind==='directory'?'folder':'content'} size={13}/><span className="grow">{row.name}</span>
      <span className="sub">{row.kind==='directory'?'目录':row.writable===false?'依赖或运行文件':'文件'}</span>
    </button>)}
    {page&&page.items.length===0&&<div className="p-empty">这个目录里没有文件。</div>}
    {page&&<div className="pf-actions">
      <button className="p-btn" disabled={busy||!location.previous.length} onClick={()=>replaceLocation({...location,cursor:location.previous.at(-1),previous:location.previous.slice(0,-1)})}>上一页</button>
      <span className="sub">共 {page.total} 个条目</span>
      <button className="p-btn" disabled={busy||page.next_cursor===null} onClick={()=>replaceLocation({...location,cursor:page.next_cursor??undefined,previous:[...location.previous,page.cursor??location.cursor]})}>下一页</button>
    </div>}
    {preview&&<Modal width={720} onClose={requestClosePreview}>
      <h3>{preview.name}</h3><p className="sub">{preview.path}</p>
      {preview.binary?<p>这个文件暂不支持文本预览。</p>:!preview.writable?<><p>这个文件只读。</p><textarea className="pf-preview" aria-label="文件内容" readOnly value={preview.text??''}/></>:<textarea className="pf-preview" aria-label="文件内容" readOnly={preview.uncertain||preview.conflicted||preview.saving} value={preview.text??''} onChange={event=>updatePreview({text:event.target.value,error:null})}/>}
      {preview.error&&<p role="alert">{preview.conflicted?'文件已在外部修改，当前文本已保留。请先复制当前文本，再关闭并重新打开最新文件，手动合并后保存。':preview.error}</p>}
      <div className="pf-actions"><button className="p-btn" disabled={preview.saving} onClick={requestClosePreview}>关闭</button>
        {preview.conflicted&&preview.text!==null&&<button className="p-btn" onClick={()=>void clipboard.copy(preview.text!)}>复制当前文本</button>}
        {preview.text!==null&&preview.writable&&!preview.conflicted&&<button className="p-btn primary" disabled={preview.saving||(!preview.uncertain&&preview.text===preview.baseline)} onClick={()=>void save()}>{preview.saving?'保存中…':preview.uncertain?'重试保存':preview.text===preview.baseline?'已保存':'保存'}</button>}
        {(preview.text!==preview.baseline||preview.conflicted)&&!preview.saving&&!preview.uncertain&&<button className="p-btn" onClick={()=>{setPreview(null);}}>关闭并放弃本地文本</button>}</div>
    </Modal>}
    {create&&<CreateDirectoryDialog packId={packId} directory={create} onClose={()=>{setCreate(null);refresh();}} onDone={created=>{setCreate(null);setNotice(`目录已创建：${created.path}`);refresh();}}/>}
    {menu.menu}
  </section>;
}

function CreateDirectoryDialog({packId,directory,onClose,onDone}:{packId:string;directory:Location;onClose:()=>void;onDone:(entry:ProjectFileEntry)=>void}) {
  const [name,setName]=useState(''),[busy,setBusy]=useState(false),[error,setError]=useState<string|null>(null);
  const operation=useRef<{key:string;name:string}|null>(null),pending=useRef<AbortController|null>(null),alive=useRef(false),submitting=useRef(false);
  useEffect(()=>{alive.current=true;return()=>{alive.current=false;pending.current?.abort();};},[]);
  const submit=async()=>{
    if(submitting.current||!name.trim())return;
    if(!projectFileNameSchema.safeParse(name.trim()).success){setError('目录名称不能包含斜杠、控制字符，也不能是“.”或“..”。');return;}
    submitting.current=true;setBusy(true);setError(null);
    if(!operation.current)operation.current={key:crypto.randomUUID(),name:name.trim()};
    const captured=operation.current,controller=new AbortController();pending.current=controller;
    try {
      const created=await createProjectFile(packId,{kind:'directory',name:captured.name,parentDirectoryId:directory.id},{idempotencyKey:captured.key,signal:controller.signal});
      if(alive.current)onDone(created);
    } catch(e) {
      if(e instanceof ApiError&&[400,403,404].includes(e.status))operation.current=null;
      if(alive.current&&!controller.signal.aborted)setError(e instanceof Error?e.message:String(e));
    }
    finally {submitting.current=false;if(alive.current)setBusy(false);}
  };
  return <Modal onClose={()=>{if(!submitting.current)onClose();}}>
    <h3>新建目录</h3><p className="sub">{directory.name}</p>
    <form onSubmit={event=>{event.preventDefault();void submit();}}>
      <label>目录名称<input autoFocus maxLength={255} value={name} disabled={busy||operation.current!==null} onChange={event=>setName(event.target.value)}/></label>
      {error&&<p role="alert">{error}</p>}
      <div className="pf-actions"><button type="button" className="p-btn" disabled={busy} onClick={onClose}>取消</button>
        <button type="submit" className="p-btn primary" disabled={busy||!name.trim()}>{busy?'创建中…':operation.current?'重试':'创建'}</button></div>
    </form>
  </Modal>;
}

import {StrictMode,useState} from 'react';
import {createRoot} from 'react-dom/client';
import {ProjectFilesPanel} from '../panels/ProjectFilesPanel';
import type {ProjectFileEntry} from '../api/projectFiles';
import '../styles/tokens.css';import '../styles/themes.css';import '../styles/base.css';import '../ui/ui.css';import '../app/frame.css';import '../panels/panels.css';

const original=window.fetch,requests:string[]=[];
const entries=new Map<string,ProjectFileEntry>(),receipts=new Map<string,unknown>();
const fileRecords=new Map<string,{text:string;revision:string}>(),saveReceipts=new Map<string,{ifMatch:string|null;contentBase64:string;result:Record<string,unknown>}>();
const saveRequests:{entryId:string;key:string|null;ifMatch:string|null;contentBase64:string}[]=[],saveCommits:Record<string,number>={};
let failure=false,delay=false,identity=0,conflictSave=false,saveFailureOnce=false,revisionSequence=1;
const stamp='2026-10-12T10:00:00Z',revision='a'.repeat(64);
function row(path:string,directory=false):ProjectFileEntry {
  const name=path.split('/').at(-1)!;
  return directory?{kind:'directory',path,name,size:0,directoryId:null,entryId:null,mode:null,revision:null,indexed:null,modifiedAt:stamp,writable:true}
    :{kind:'file',path,name,size:10,directoryId:null,entryId:null,mode:null,revision:null,indexed:null,modifiedAt:stamp,writable:true};
}
entries.set('config',row('config',true));entries.set('config/竹门.json',row('config/竹门.json'));
for(let i=0;i<45;i++)entries.set(`file-${String(i).padStart(2,'0')}.txt`,row(`file-${String(i).padStart(2,'0')}.txt`));
const response=(value:unknown,status=200)=>Response.json(value,{status});
window.fetch=async(input,options={})=>{
  const url=new URL(String(input),location.origin),method=options.method??'GET';
  requests.push(`${method} ${url.pathname}${url.search}`);if(requests.length>200)requests.shift();
  if(options.signal?.aborted)throw options.signal.reason;
  if(!url.pathname.includes('/project-files'))throw new Error('夹具拒绝访问其它接口');
  if(delay)await new Promise(resolve=>setTimeout(resolve,600));
  if(failure)return response({error:{code:'fixture_failure',message:'目录暂不可用'}},503);
  const base=url.pathname.split('/project-files')[0]+'/project-files';
  const parent=(id:unknown)=>id==null||id===''?'':[...entries.values()].find(r=>r.directoryId===id)?.path??'';
  if(method==='GET'&&url.pathname===base) {
    const path=parent(url.searchParams.get('directoryId')),all=[...entries.values()].filter(r=>r.path.split('/').slice(0,-1).join('/')===path).sort((a,b)=>a.name.localeCompare(b.name,'en'));
    const cursor=url.searchParams.get('cursor'),limit=Number(url.searchParams.get('limit')??20),start=cursor?all.findIndex(r=>r.name===cursor)+1:0;
    const items=all.slice(start,start+limit);return response({items,total:all.length,next_cursor:start+limit<all.length?items.at(-1)!.name:null});
  }
  if(method==='POST'&&url.pathname===base+'/register') {
    const key=new Headers(options.headers).get('Idempotency-Key')!,body=JSON.parse(String(options.body));
    if(receipts.has(key))return response({...receipts.get(key)!,reused:true});
    const path=parent(body.directoryId),items=body.names.map((name:string)=>{
      const entry=entries.get(path?`${path}/${name}`:name);if(!entry)throw new Error('fixture missing');
      if(entry.kind==='directory')entry.directoryId??=`pdir-fixture-${++identity}`;
      else {entry.entryId??=`pfile-fixture-${++identity}`;entry.mode=420;entry.indexed=false;
        let record=fileRecords.get(entry.entryId);if(!record){record={text:'{"item":"minecraft:bamboo_door"}',revision};fileRecords.set(entry.entryId,record);}
        entry.revision=record.revision;entry.size=new TextEncoder().encode(record.text).byteLength;
      }
      return {...entry};
    });
    const result={items,reused:false};receipts.set(key,result);return response(result);
  }
  if(method==='POST'&&url.pathname===base) {
    const body=JSON.parse(String(options.body)),path=parent(body.parentDirectoryId),created=row(path?`${path}/${body.name}`:body.name,true);
    if(!body.name||body.name.includes('/'))return response({error:{code:'invalid_argument',message:'目录名称无效'}},400);
    created.directoryId=`pdir-fixture-${++identity}`;entries.set(created.path,created);return response({...created,reused:false},201);
  }
  const contentMatch=url.pathname.match(/\/project-files\/([^/]+)\/content$/);
  if(method==='GET'&&contentMatch){const entryId=decodeURIComponent(contentMatch[1]),record=fileRecords.get(entryId);if(!record)return response({error:{code:'not_found',message:'文件不存在'}},404);
    return new Response(record.text,{headers:{ETag:`"${record.revision}"`}});}
  if(method==='PUT'&&/^\/api\/packs\/[^/]+\/project-files\/[^/]+$/.test(url.pathname)) {
    const headers=new Headers(options.headers),key=headers.get('Idempotency-Key'),ifMatch=headers.get('If-Match'),body=JSON.parse(String(options.body));
    const entryId=decodeURIComponent(url.pathname.split('/').at(-1)!),contentBase64=body.contentBase64;
    saveRequests.push({entryId,key,ifMatch,contentBase64});
    const previous=key?saveReceipts.get(key):undefined;
    if(previous){if(previous.ifMatch!==ifMatch||previous.contentBase64!==contentBase64)return response({error:{code:'idempotency_conflict',message:'重放正文或版本发生变化'}},422);
      return response({...previous.result,reused:true});}
    const file=fileRecords.get(entryId),entry=[...entries.values()].find(item=>item.kind==='file'&&item.entryId===entryId);
    if(!file||!entry)return response({error:{code:'not_found',message:'文件不存在'}},404);
    if(conflictSave||ifMatch!==`"${file.revision}"`)return response({error:{code:'revision_conflict',message:'文件已发生变化'}},412);
    const bytes=Uint8Array.from(atob(contentBase64),(char:string)=>char.charCodeAt(0));
    const text=new TextDecoder('utf-8',{fatal:true}).decode(bytes),nextRevision=(revisionSequence++).toString(16).padStart(64,'0');
    file.text=text;file.revision=nextRevision;entry.revision=nextRevision;entry.size=bytes.byteLength;saveCommits[entryId]=(saveCommits[entryId]??0)+1;
    const result={...entry,reused:false},captured={ifMatch,contentBase64,result};
    if(key)saveReceipts.set(key,captured);
    if(saveFailureOnce){saveFailureOnce=false;throw new Error('模拟服务端提交成功但响应丢失');}
    return response(result);
  }
  throw new Error('夹具拒绝未声明操作');
};
function Fixture(){
  const [pack,setPack]=useState('fixture-files'),[record,setRecord]=useState('');
  return <main style={{padding:16,maxWidth:800}}>
    <div><button onClick={()=>setPack(p=>p==='fixture-files'?'fixture-other':'fixture-files')}>切换包</button>
      <button onClick={()=>{failure=!failure;}}>切换读取失败</button><button onClick={()=>{delay=!delay;}}>切换延迟</button>
      <button onClick={()=>{conflictSave=!conflictSave;}}>切换保存冲突</button><button onClick={()=>{saveFailureOnce=true;}}>模拟一次保存结果丢失</button>
      <button onClick={()=>setRecord(JSON.stringify({requests,saveRequests,saveCommits,saveOperationKeys:[...saveReceipts.keys()],registered:[...entries.values()].filter(r=>r.entryId||r.directoryId).map(r=>r.path)}))}>记录请求</button></div>
    <output>{record}</output><ProjectFilesPanel packId={pack}/>
  </main>;
}
const root=createRoot(document.getElementById('root')!);root.render(<StrictMode><Fixture/></StrictMode>);
if(import.meta.hot)import.meta.hot.dispose(()=>{root.unmount();window.fetch=original;});

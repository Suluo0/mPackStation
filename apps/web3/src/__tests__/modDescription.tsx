import {useState} from 'react';
import {createRoot} from 'react-dom/client';
import {modSchema} from '../api/mods';
import {ModDescriptionRow} from '../panels/ModDescriptionRow';
import '../styles/tokens.css';
import '../styles/themes.css';
import '../styles/base.css';
import '../panels/panels.css';

let failed=false,empty=false,delayed=false;
let release: (()=>void)|null=null;
let record: (text:string)=>void=()=>{};
window.fetch=async input=>{
  const path=new URL(String(input),window.location.href).pathname;
  record(path);
  const modId=path.split('/')[5];
  const description=empty?null:modId==='mod-a'?'从本地模组读取的工具简介。':'另一模组的机器简介。';
  const status=failed?422:200;
  if(delayed) {delayed=false;await new Promise<void>(resolve=>{release=resolve;});}
  return new Response(JSON.stringify(status===422?{error:{code:'mod_description_unavailable',message:'文件不一致'}}:{packId:'fixture',modId,sha1:'a'.repeat(40),description,source:description?'archive':'none'}),{status});
};
function Fixture(){
  const [id,setID]=useState('mod-a'),[custom,setCustom]=useState<string|null>(null),[open,setOpen]=useState(false),[requests,setRequests]=useState<string[]>([]);
  record=text=>setRequests(old=>[...old,text]);
  const mod=modSchema.parse({id,canonicalModId:'fixture',selectionId:'selection',packId:'fixture',source:'local',projectId:null,versionId:null,displayName:id,fileName:'fixture.jar',sha1:'a'.repeat(40),status:'installed',required:true,mirrorSource:null,mirrorProjectId:null,origin:'manual',addedAt:'2026-10-08T00:00:00Z',updatedAt:'2026-10-08T00:00:00Z',nameZh:null,description:custom,contentKinds:{}});
  return <main style={{padding:20,maxWidth:650}}>
    <h1>实际简介组件验收</h1>
    <p>仅使用内存响应，不访问共享项目。</p>
    <button onClick={()=>setOpen(value=>!value)}>{open?'收起模组':'展开模组'}</button>
    <button onClick={()=>{failed=false;empty=false;setCustom(null);setID('mod-a');}}>本地简介</button>
    <button onClick={()=>{failed=true;setOpen(false);}}>模拟读取失败</button>
    <button onClick={()=>{failed=false;empty=true;setOpen(false);}}>没有声明简介</button>
    <button onClick={()=>setCustom('用户自己写的简介。')}>自定义简介</button>
    <button onClick={()=>{failed=false;empty=false;delayed=true;setCustom(null);setID('mod-a');setOpen(false);}}>延迟旧模组</button>
    <button onClick={()=>setID('mod-b')}>切到另一模组</button>
    <button onClick={()=>{release?.();release=null;}}>释放旧响应</button>
    <section aria-label="模组展开内容">{open&&<ModDescriptionRow mod={mod}/>}</section>
    <pre aria-label="请求记录">{requests.join('\n')}</pre>
  </main>;
}
createRoot(document.getElementById('root')!).render(<Fixture/>);

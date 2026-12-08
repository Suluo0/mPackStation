import {useEffect, useState} from 'react';
import {getVcsDiff} from '../api/vcs';
import {Modal} from '../ui/Modal';

export function VcsDiffDialog({packId,path,onClose}:{packId:string;path:string;onClose:()=>void;}) {
  const [patch,setPatch]=useState<string|null>(null);
  const [error,setError]=useState('');
  const [attempt,retry]=useState(0);
  useEffect(()=>{
    const request=new AbortController();
    setError('');setPatch(null);
    void getVcsDiff(packId,path,request.signal)
      .then(result=>{if(!request.signal.aborted)setPatch(result.patch);})
      .catch(reason=>{if(!request.signal.aborted)setError(reason instanceof Error?reason.message:String(reason));});
    return ()=>request.abort();
  },[packId,path,attempt]);
  return <Modal width={740} onClose={onClose}>
    <section role="dialog" aria-modal="true" aria-label="文件差异">
      <h2>{path}</h2>
      {error?<div className="p-empty" role="alert">{error}<button className="p-btn" onClick={()=>retry(attempt+1)}>重试</button></div>
        :patch===null?<p role="status">正在读取差异…</p>
        :patch?<pre aria-label="差异内容" tabIndex={0} style={{maxHeight:'56vh',overflow:'auto',whiteSpace:'pre-wrap',overflowWrap:'anywhere'}}>{patch}</pre>
        :<p>当前工作文件与上次提交一致。</p>}
      <button className="p-btn" onClick={onClose}>关闭</button>
    </section>
  </Modal>;
}

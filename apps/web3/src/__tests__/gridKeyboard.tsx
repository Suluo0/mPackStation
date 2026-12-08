import {StrictMode, useMemo, useState} from 'react';
import {createRoot} from 'react-dom/client';
import {MemoryRouter} from './fixtureRouter';
import {createMemoryRouter, RouterProvider} from 'react-router-dom';
import {UrlPatchProvider} from '../app/UrlPatchProvider';
import {useFocus, useUrlPatch, useUrlState} from '../app/url';
import {ItemGrid} from '../editor/ItemGrid';
import type {CatalogItem} from '../api/catalog';
import '../styles/tokens.css';
import '../styles/themes.css';
import '../styles/base.css';
import '../editor/editor.css';

const items:CatalogItem[]=Array.from({length:200},(_,i)=>({id:i===0?'minecraft:bamboo_door':`fixture:item_${i}`,
  displayName:i===0?'竹门':`物品 ${i}`,resolvedLocale:'zh_cn',evidence:'model',modelPath:'',iconStatus:'missing',iconReason:'fixture',names:[],tags:[]}));
const delayed=new URLSearchParams(location.search).get('router')==='delayed';
let releaseNavigation=()=>{};
let loadedQuery:string|null='竹门';
function loader({request}:{request:Request}) {
  const q=new URL(request.url).searchParams.get('q');
  if(q===loadedQuery)return null;
  return new Promise<null>(resolve=>{
    const release=()=>{loadedQuery=q;resolve(null);};
    releaseNavigation=release;
    request.signal.addEventListener('abort',()=>{
      if(releaseNavigation===release)releaseNavigation=()=>{};
      resolve(null);
    },{once:true});
  });
}
function Fixture() {
  const patch=useUrlPatch(),state=useUrlState(),[focus,setFocus]=useFocus();
  const [shown,setShown]=useState(true),[opened,setOpened]=useState('');
  const visible=useMemo(()=>state.q==='empty'?[]:state.q?items.slice(0,1):items,[state.q]);
  const keys=(commands:string[])=>{
    const grid=document.querySelector<HTMLElement>('[role="grid"]');
    grid?.focus();
    for(const key of commands)grid?.dispatchEvent(new KeyboardEvent('keydown',{key,bubbles:true,cancelable:true}));
  };
  return <main style={{padding:20}}><h1>网格键盘时序回归</h1>
    <p>仅200个占位物品，不访问项目数据。</p>
    <p>导航：{delayed?'手工提交筛选':'即时'}</p>
    {delayed&&<button onMouseDown={event=>event.preventDefault()} onClick={()=>releaseNavigation()}>提交筛选导航</button>}
    <button onClick={()=>{patch({q:null});keys(['End']);}}>清空并到末项</button>
    <button onClick={()=>{patch({q:'竹门'});keys(['End']);}}>缩小并到末项</button>
    <button onClick={()=>{patch({q:'empty'});keys(['End']);}}>无结果并到末项</button>
    <button onClick={()=>{keys(['Home','ArrowRight','ArrowRight','ArrowLeft','Enter']);}}>连续移动并打开</button>
    <button onClick={()=>{keys(['End']);setShown(false);}}>定位后关闭网格</button>
    <button onMouseDown={event=>event.preventDefault()}
      onClick={()=>patch({pack:'fixture-other',q:'竹门',item:null})}>切换项目</button>
    <button onClick={()=>{patch({q:'竹门',item:'minecraft:bamboo_door'});setShown(true);setOpened('');}}>重置</button>
    <output aria-label="键盘结果">{JSON.stringify({q:state.q,item:focus?.id,opened,shown,total:visible.length,pack:state.packId})}</output>
    <div className="editor" style={{height:350,width:500,marginTop:16}}><div className="ed-scroll">
      {shown&&<ItemGrid packId={state.packId??'fixture-keyboard'} items={visible} selectedId={focus?.id??null}
        onSelect={id=>setFocus({kind:'item',id})} onOpen={setOpened} onQuick={()=>{}}/>}
    </div></div>
  </main>;
}
const root=createRoot(document.getElementById('root')!);
const initial='/?pack=fixture-keyboard&q=竹门&item=minecraft:bamboo_door';
const router=delayed?createMemoryRouter([{path:'*',loader,element:<UrlPatchProvider><Fixture/></UrlPatchProvider>}],{initialEntries:[initial]}):null;
root.render(<StrictMode>{router?<RouterProvider router={router}/>:<MemoryRouter initialEntries={[initial]}><Fixture/></MemoryRouter>}</StrictMode>);
if(import.meta.hot)import.meta.hot.dispose(()=>{root.unmount();router?.dispose();});

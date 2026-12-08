import {StrictMode, useRef} from 'react';
import {createRoot} from 'react-dom/client';
import {createBrowserRouter, RouterProvider, useLocation, useNavigate} from 'react-router-dom';
import {BrowserRouter, MemoryRouter} from './fixtureRouter';
import {UrlPatchProvider} from '../app/UrlPatchProvider';
import {useUrlPatch} from '../app/url';

const initial='?pack=fixture&view=table&f=tag%3Aminecraft%3Aplanks%3Aon&q=%E7%AB%B9%E9%97%A8';
const routerKind=new URLSearchParams(window.location.search).get('router') ?? 'memory';
// Different owners reproduce a search edit followed by selection before a render.
function Search({register}:{register:(fn:()=>void)=>void}) {
  const patch=useUrlPatch(); register(()=>patch({q:null})); return null;
}
function Selection({register}:{register:(fn:()=>void)=>void}) {
  const patch=useUrlPatch(); register(()=>patch({item:'minecraft:iron_ingot',mode:'graph'},{push:true})); return null;
}
function Fixture() {
  const clear=useRef<()=>void>(()=>{}),select=useRef<()=>void>(()=>{});
  const location=useLocation(),navigate=useNavigate(),patch=useUrlPatch();
  return <main style={{padding:24,fontFamily:'sans-serif'}}>
    <h1>连续操作状态回归</h1>
    <p>路由：{routerKind}</p>
    <Search register={fn=>{clear.current=fn;}}/><Selection register={fn=>{select.current=fn;}}/>
    <button onClick={()=>{clear.current();select.current();}}>清空并选物品</button>
    <button onClick={()=>{patch({q:'铁'});patch({q:'铁锭'});patch({dock:'1',dtab:'run'});}}>连续输入并打开运行</button>
    <button onClick={()=>navigate(initial)}>重置</button>
    <button onClick={()=>navigate(-1)}>后退</button><button onClick={()=>navigate(1)}>前进</button>
    <button onClick={()=>navigate('?pack=external&q=外部')}>外部导航</button>
    <button onClick={()=>patch({dock:'1'})}>展开底栏</button>
    <output aria-label="当前参数">{JSON.stringify(Object.fromEntries(new URLSearchParams(location.search)))}</output>
  </main>;
}
const root=createRoot(document.getElementById('root')!);
const fixture=routerKind==='data'
  ? <RouterProvider router={createBrowserRouter([{path:'*',element:<UrlPatchProvider><Fixture/></UrlPatchProvider>}])}/>
  : routerKind==='browser' ? <BrowserRouter><Fixture/></BrowserRouter>
  : <MemoryRouter initialEntries={[`/${initial}`]}><Fixture/></MemoryRouter>;
root.render(<StrictMode>{fixture}</StrictMode>);
if(import.meta.hot)import.meta.hot.dispose(()=>root.unmount());

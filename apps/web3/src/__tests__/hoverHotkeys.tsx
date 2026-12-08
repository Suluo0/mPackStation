import {useRef} from 'react';
import {createRoot} from 'react-dom/client';
import {MemoryRouter} from './fixtureRouter';
import {useHotkeys} from '../app/useHotkeys';
import {useFocus, useUrlState} from '../app/url';
import {clearHoverTarget, setHoverTarget} from '../app/hoverTarget';
import '../styles/tokens.css';
import '../styles/themes.css';
import '../styles/base.css';

// Measures the production shortcut hook at the same owning-component boundary
// as AppFrame. No catalog load, provider transport, or shared project write.
function EditorProbe() {
  const renders = useRef(0); renders.current++;
  return <p aria-label="编辑区渲染次数">{renders.current}</p>;
}
function FrameProbe() {
  const renders = useRef(0); renders.current++;
  const [palette] = useHotkeys();
  const {mode,rd} = useUrlState();
  const [focus] = useFocus();
  return <section>
    <p>工作台根渲染次数：<output aria-label="根渲染次数">{renders.current}</output></p>
    <EditorProbe/>
    <p aria-label="快捷键结果">{JSON.stringify({mode,rd,focus,palette})}</p>
    <input aria-label="输入保护" placeholder="在输入框里按 R/U"/>
  </section>;
}
function Fixture() {
  return <main style={{padding:24}}>
    <h2>悬停与快捷键回归 · 不加载整合包</h2>
    <button onClick={()=>setHoverTarget('minecraft:bamboo_door')}>指向竹门</button>
    <button onClick={()=>setHoverTarget('minecraft:iron_ingot')}>指向铁锭</button>
    <button onClick={()=>setHoverTarget(null)}>离开物品</button>
    <button onClick={()=>clearHoverTarget('minecraft:bamboo_door')}>清理旧竹门</button>
    <FrameProbe/>
  </main>;
}
const root = createRoot(document.getElementById('root')!);
root.render(<MemoryRouter initialEntries={['/?pack=fixture-hover&item=minecraft:bamboo_door']}><Fixture/></MemoryRouter>);
if (import.meta.hot) import.meta.hot.dispose(()=>root.unmount());

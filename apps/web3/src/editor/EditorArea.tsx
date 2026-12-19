import {lazy, Suspense} from 'react';
import {useUrlState} from '../app/url';
import {EditorHeader} from './EditorHeader';
import {Welcome} from './Welcome';
import './editor.css';

const ModeIndex = lazy(() => import('./ModeIndex').then(m => ({default: m.ModeIndex})));
const ModeGraph = lazy(() => import('./ModeGraph').then(m => ({default: m.ModeGraph})));
const ModeChain = lazy(() => import('./ModeChain').then(m => ({default: m.ModeChain})));
const ModeEdit = lazy(() => import('./ModeEdit').then(m => ({default: m.ModeEdit})));
const ModeQuest = lazy(() => import('./ModeQuest').then(m => ({default: m.ModeQuest})));

/* 编辑区（V3 §1 右侧主体）：无包 = 迎新；有包 = 编辑区头（选中对象才出现，含四透镜）
   + 当前态画布。四个态组件零 props、自己读 URL（第三步替换叶子时容器不动）。 */
export function EditorArea() {
  const {packId, mode} = useUrlState();

  if (!packId) return <Welcome/>;

  return (
    <main className="editor">
      <EditorHeader/>
      <Suspense fallback={<div className="ed-placeholder" role="status">正在打开编辑区…</div>}>
        {mode === 'index' && <ModeIndex/>}
        {mode === 'graph' && <ModeGraph/>}
        {mode === 'chain' && <ModeChain/>}
        {mode === 'edit' && <ModeEdit/>}
        {mode === 'quest' && <ModeQuest/>}
      </Suspense>
    </main>
  );
}

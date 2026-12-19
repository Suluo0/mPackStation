import {lazy, Suspense} from 'react';
import {useUrlPatch, useUrlState} from '../app/url';
import {ActivityFooter} from './ActivityFooter';
import {ResizeHandle} from '../ui/ResizeHandle';
import './panels.css';

const NavTree = lazy(() => import('../app/NavTree').then(m => ({default: m.NavTree})));
const QuestPanel = lazy(() => import('./QuestPanel').then(m => ({default: m.QuestPanel})));
const StorePanel = lazy(() => import('./StorePanel').then(m => ({default: m.StorePanel})));
const BuildPanel = lazy(() => import('./BuildPanel').then(m => ({default: m.BuildPanel})));
const RunPanel = lazy(() => import('./RunPanel').then(m => ({default: m.RunPanel})));
const ContentPanel = lazy(() => import('./ContentPanel').then(m => ({default: m.ContentPanel})));
const VcsPanel = lazy(() => import('./VcsPanel').then(m => ({default: m.VcsPanel})));

/* 侧边栏（六区骨架里的第 3 区）：**一块区域**，内容由第 2 区（图标轨）的按钮决定。

   「项目管理」= 包根目录树（根 + 模组管理 / 任务书管理 / 自建内容管理），
   展开分组即内联该类的清单 —— 旧的「来源」面板的内容整块搬进「模组管理」，
   不再单独占一屏。其余按钮各自是自己的面板。

   滚动由各面板自己的 .tp-body 接管，树本身在内容超长时自己滚。
   拖右缘调宽，当前默认宽度为最小值，上界保留主编辑区空间。无包时不渲染整列。 */
export function ToolPanel({width, minWidth, maxWidth, onResize}: {
  width: number; minWidth: number; maxWidth: number; onResize: (w: number) => void;
}) {
  const {packId, tool, panel} = useUrlState();
  const patch = useUrlPatch();

  if (!packId || panel === '0') return null;

  return (
    <aside className="tool-panel" style={{width}} data-panel={panel}>
      <button type="button" className="panel-close" aria-label="收起侧边栏"
        onClick={() => patch({panel: '0'})}>✕</button>
      <Suspense fallback={<div className="p-empty" role="status">正在打开侧栏…</div>}>
        {tool === 'sources' && <NavTree/>}
        {tool === 'quest' && <QuestPanel/>}
        {tool === 'store' && <StorePanel/>}
        {tool === 'build' && <BuildPanel key={packId}/>}
        {tool === 'run' && <RunPanel/>}
        {tool === 'content' && <ContentPanel/>}
        {(tool === 'vcs' || tool === 'releases') && <VcsPanel key={tool} initialTab={tool === 'releases' ? 'releases' : 'commit'}/>}
      </Suspense>
      <ActivityFooter/>
      <ResizeHandle className="tp-resizer" orientation="vertical" label="调整侧边栏宽度"
        value={width} min={minWidth} max={maxWidth} onChange={onResize}/>
    </aside>
  );
}

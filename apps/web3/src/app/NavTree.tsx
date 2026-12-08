import {useState, type ReactNode} from 'react';
import {useUrlState} from './url';
import {usePackSummaryOptional} from './PackSummaryState';
import {loaderLabel} from '../api/packs';
import {Icon} from '../ui/Icon';
import {NavRootSlot} from './navRootSlot';
import {SourcesPanel} from '../panels/SourcesPanel';
import {PackAssetsPanel} from '../panels/PackAssetsPanel';
import {QuestPanel} from '../panels/QuestPanel';
import {ContentPanel} from '../panels/ContentPanel';
import {ItemsPanel, RecipesPanel} from '../panels/CatalogPanels';
import {usePackContextMenu} from './packContextMenu';
import {useContextMenu} from '../ui/useContextMenu';
import {useCopyText} from '../ui/useCopyText';
import {WorkbenchFolderProvider, useWorkbenchFolders} from './WorkbenchFolders';
import {WorkbenchFolderTree} from '../panels/WorkbenchFolderTree';
import type {FolderArea} from '../api/folders';

/* 第 3 区 · 侧边栏的**唯一内容**：包根目录。

   根 = 这个包本身，下面三类内容各一个分组，**展开即内联该类的清单**。

   旧的「来源」面板不再单独占一屏：它的内容整块搬进「模组管理」节点下。
   所以这里只有一块区域 —— 不存在「上面一棵树、下面一个面板」那种两块结构
   （那种结构做过一次，被否了）。

   分组上的计数来自看板的聚合读模型（modCount / edits），不额外发请求。 */
export function NavTree() {
  const {packId} = useUrlState();
  return <WorkbenchFolderProvider packId={packId}><NavTreeContent/></WorkbenchFolderProvider>;
}

function NavTreeContent() {
  const {packId} = useUrlState();
  const summary = usePackSummaryOptional();
  const pack = summary?.pack ?? null;
  const packMenu = usePackContextMenu();
  /* 默认展开「模组管理」：进包第一眼要看到装了什么。
     折叠态是本地 state，故意不进 URL —— 分享链接不该带上谁展开了哪一枝。 */
  const [open, setOpen] = useState<Record<string, boolean>>({'pack-content': true, mods: true});
  /* 根行右侧的动作插槽：内容面板把它的按钮 portal 进来（navRootSlot.ts）。
     用 state 存节点而不是 ref —— ref 拿到时首次渲染已经过去，面板会错过插槽。 */
  const [slot, setSlot] = useState<HTMLDivElement | null>(null);
  const [overlaySlot, setOverlaySlot] = useState<HTMLDivElement | null>(null);
  const groupMenu = useContextMenu();
  const clipboard = useCopyText();
  const folders = useWorkbenchFolders();
  const areaFor = (key: string): FolderArea => key === 'pack-content' ? 'game' : key as FolderArea;
  const openGroupMenu = (e: React.MouseEvent, key: string, label: string) => groupMenu.open(e, [
    {label: '新建目录…', icon: 'folderPlus', disabled: !folders.ready, action: () => {
      setOpen(v => ({...v, [key]: true})); folders.create(areaFor(key));
    }},
    {label: open[key] ? '收起分组' : '展开分组', icon: 'layers', action: () => setOpen(v => ({...v, [key]: !v[key]}))},
    {label: '复制分组名称', icon: 'copy', action: () => { void clipboard.copy(label); }},
  ]);

  if (!packId) return null;

  /* D1 菜单层级：分组支持两级。
     「内容管理」下挂模组 / 物品 / 配方 —— 三者都是从包里抽出来的内容，
     自建内容与任务书另列；版本管理由左侧独立入口进入。 */
  const groups: {
    key: string; label: string; icon: string; count?: string;
    body?: () => ReactNode;
    children?: {key: string; label: string; icon: string; count?: string; body: () => ReactNode}[];
  }[] = [
    {
      key: 'pack-content', label: '内容管理', icon: 'layers',
      children: [
        {
          key: 'mods', label: '模组管理', icon: 'layers',
          count: pack ? `${pack.modCount.installed}/${pack.modCount.total}` : undefined,
          body: () => <SourcesPanel/>,
        },
        {key: 'items', label: '物品管理', icon: 'search', body: () => <ItemsPanel/>},
        {key: 'recipes', label: '配方管理', icon: 'build', body: () => <RecipesPanel/>},
        {key: 'assets', label: '资源包与项目文件', icon: 'folder', body: () => <PackAssetsPanel/>},
      ],
    },
    {
      key: 'quest', label: '任务书管理', icon: 'quest',
      /* 不放计数：数字只统计「已应用修订」的章节+节点，草稿里的新节点不计入，
         数字常年滞后于实际内容（2026-10-05 用户反馈）——章节数/节点数展开后
         自然可见，标题保持干净。 */
      body: () => <QuestPanel/>,
    },
    {
      key: 'content', label: '自建内容管理', icon: 'wrench',
      count: pack ? String(pack.edits.recipes + pack.edits.structures + pack.edits.ores) : undefined,
      body: () => <ContentPanel/>,
    },
  ];

  return (
    <div className="nav-tree">
      <header className="nav-header">
      <div className="nav-root" onContextMenu={e => { if (pack) packMenu.open(e, pack, [
        {label: '新建目录…', icon: 'folderPlus', disabled: !folders.ready, action: () => folders.create('project')},
        {label: '展开全部分组', icon: 'layers', action: () => setOpen(Object.fromEntries(groups.flatMap(g => [g.key, ...(g.children?.map(c => c.key) ?? [])]).map(key => [key, true])))},
        {label: '收起全部分组', icon: 'layers', action: () => setOpen({})},
      ]); }}>
        <Icon name="sources" size={13}/>
        <span className="grow" title={pack?.name}>{pack?.name ?? '当前包'}</span>
      </div>
      {packMenu.error && <div className="p-empty" role="alert">{packMenu.error}</div>}
      {clipboard.error && <div className="p-empty" role="alert">{clipboard.error}</div>}
      <div className="nav-root-tools">
        {pack && <span className="nav-meta">{pack.mcVersion} · {loaderLabel(pack.loader)}</span>}
        {/* 当前分组的面板把自己的动作按钮送到这里 —— 按钮跟着包名走，
            不再悬在面板顶上变成孤儿（动作归谁，就摆在那一行）。 */}
        <div className="nav-acts" ref={setSlot}/>
      </div>
      <div className="nav-overlays" ref={setOverlaySlot}/>
      </header>

      <NavRootSlot.Provider value={{actions: slot, overlays: overlaySlot}}>
        <div className="nav-body">
        <WorkbenchFolderTree area="project"/>
        {groups.map(g => {
        const on = !!open[g.key];
        return (
          <div key={g.key} className="nav-group">
            <button type="button" className="nav-branch"
              onContextMenu={e => openGroupMenu(e, g.key, g.label)}
              aria-expanded={on} onClick={() => setOpen(v => ({...v, [g.key]: !on}))}>
              <Icon name={on ? 'caretDown' : 'caretRight'} size={12}/>
              <Icon name={g.icon} size={13}/>
              <span className="grow">{g.label}</span>
              {g.count && <span className="nav-count">{g.count}</span>}
            </button>
            {on && !g.children && <div className="nav-children"><WorkbenchFolderTree area={areaFor(g.key)}/>{g.body?.()}</div>}
            {g.children && (
              <div className="nav-children" hidden={!on}>
                {on && <WorkbenchFolderTree area="game"/>}
                {g.children.map(c => {
                  const con = !!open[c.key];
                  return (
                    <div key={c.key} className="nav-group">
                      <button type="button" className="nav-branch sub"
                        onContextMenu={e => openGroupMenu(e, c.key, c.label)}
                        aria-expanded={con} onClick={() => setOpen(v => ({...v, [c.key]: !con}))}>
                        <Icon name={con ? 'caretDown' : 'caretRight'} size={12}/>
                        <Icon name={c.icon} size={13}/>
                        <span className="grow">{c.label}</span>
                        {c.count && <span className="nav-count">{c.count}</span>}
                      </button>
                      {(con || c.key === 'mods') && <div className="nav-children" hidden={!con}>
                        {con && c.key !== 'mods' && <WorkbenchFolderTree area={areaFor(c.key)}/>}
                        {c.body()}
                      </div>}
                    </div>
                  );
                })}
              </div>
            )}
          </div>
        );})}
        </div>
      </NavRootSlot.Provider>
      {packMenu.menu}
      {groupMenu.menu}
    </div>
  );
}

import {RAIL_TOOLS, TOOLS, useUrlPatch, useUrlState} from './url';
import {Icon} from '../ui/Icon';
import {useWorkspaceBounds} from './paneSize';

/* 第 2 区 · 侧边按钮栏（六区骨架，见 docs/backup/frontend-refactor/04-align-pack-root.md §8）。

   一个按钮一件事：项目管理 / 新增模组 / 版本管理 / 构建。
   点按钮换的是**第 3 区（侧边栏）的内容**，不是在这条轨道上展开子菜单、也不是
   在侧边栏里再叠一棵树 —— 那两种做法都试过，都被否了。

   版本管理复用历史图标，包版本收进同一个工具窗口，不再占第二个 Git 入口。 */
const LABEL = new Map(TOOLS.map(t => [t.tool, t.label]));

export function IconRail() {
  const {tool, panel} = useUrlState();
  const activeTool = tool === 'releases' ? 'vcs' : tool;
  const bounds = useWorkspaceBounds();
  const visible = panel === '1' || (panel === 'auto' && bounds.width >= 700);
  const patch = useUrlPatch();

  return (
    <nav className="icon-rail">
      {RAIL_TOOLS.map(name => (
        <button key={name} type="button"
          className={`rail-btn${activeTool === name && visible ? ' on' : ''}`}
          aria-expanded={activeTool === name && visible}
          title={LABEL.get(name) ?? name} aria-label={LABEL.get(name) ?? name}
          onClick={() => patch({tool: name, panel: activeTool === name && visible ? '0' : '1'})}>
          <Icon name={name === 'vcs' ? 'releases' : name}/>
        </button>
      ))}
      <div className="rail-spacer"/>
    </nav>
  );
}

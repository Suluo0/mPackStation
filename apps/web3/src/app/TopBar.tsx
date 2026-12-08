import {commandShortcutLabel} from './shortcutLabels';
import {useState} from 'react';
import {useUrlPatch, useUrlState} from './url';
import {usePackSummary} from './PackSummaryState';
import {PackMenu} from './PackMenu';
import {Icon} from '../ui/Icon';
import {parseAllPackContent} from '../api/modContent';

/* 顶栏（第三轮反馈：四个编辑器 tab 降为二级能力，挪进编辑区头——选中对象后才出现）。
   顶栏只剩一级能力：包名菜单 + 问题徽标 + 任务胶囊 + 包级动作 + ⌘K。

   右侧动作按钮是对**当前包**做一次动作，不是「进入某个内容区」，
   所以不占左侧按钮轨（04-align-pack-root.md §7）。
   它们换的是侧边栏内容，所以当前 tool 命中时按钮要亮着。

   C5（2026-10-06 用户口径）：删掉「自建内容」—— 侧边栏 NavTree 里已有
   「自建内容管理」指向同一面板，顶栏再放一个是重复入口；
   原位置换成「包模组解析」（B6 的全局解析动作）。 */
const ACTIONS = [
  {tool: 'run', label: '运行', icon: 'run'},
] as const;

export function TopBar({onOpenPalette}: {onOpenPalette: () => void}) {
  const {packId, tool} = useUrlState();
  const patch = useUrlPatch();
  const {pack, tasks, pendingConflicts, refresh} = usePackSummary();

  const [parsing, setParsing] = useState(false);
  const [parseError, setParseError] = useState<string | null>(null);

  /* C5 原位的「包模组解析」：一次排队解析整个包（B6），后端按 sha1 增量跳过，
     所以反复点不会重复劳动。进度落在底部「日志」。 */
  const parsePack = async () => {
    if (!packId) return;
    setParsing(true);
    setParseError(null);
    try {
      await parseAllPackContent(packId);
      patch({dock: '1', dtab: 'log'});
      refresh();
    } catch (e) {
      setParseError(e instanceof Error ? e.message : String(e));
    } finally {
      setParsing(false);
    }
  };

  const errs = pendingConflicts.filter(c => c.severity === 'error').length;
  const warns = pendingConflicts.filter(c => c.severity !== 'error').length;
  const liveTask = tasks.find(t => t.status === 'running' || t.status === 'queued' || t.status === 'paused');

  return (
    <header className="topbar">
      <PackMenu/>

      <div className="tb-right">
        {/* 徽标点击 = 打开底部 dock 的「问题」页签（2026-10-05：弹窗取消）。 */}
        {packId && (errs > 0 ? (
          <button type="button" className="problems-chip err" title={`${errs} 个 error 级问题 —— 点击在下方工作台查看`}
            onClick={() => patch({dock: '1', dtab: 'problems'})}>
            <Icon name="problems" size={12}/> {errs}
          </button>
        ) : warns > 0 ? (
          <button type="button" className="problems-chip warn" title={`${warns} 个 warning 级问题 —— 点击在下方工作台查看`}
            onClick={() => patch({dock: '1', dtab: 'problems'})}>
            <Icon name="problems" size={12}/> {warns}
          </button>
        ) : (
          <button type="button" className="problems-chip clean" title="没有待解决问题"
            onClick={() => patch({dock: '1', dtab: 'problems'})}>
            ✓
          </button>
        ))}
        {liveTask && (
          <button type="button" className="task-chip" title={`${liveTask.title || liveTask.type} · ${liveTask.progress}%`}
            onClick={() => patch({dock: '1'})}>
            <span>⏳</span>
            <span className="t-name">{liveTask.title || liveTask.type}</span>
            <span>{liveTask.progress}%</span>
          </button>
        )}
        {pack && <span className="ps-sub">v{pack.packVersion}</span>}
        {packId && (
          <button type="button" className={`tb-btn tb-act${parsing ? ' on' : ''}`}
            disabled={parsing}
            title={parseError ?? '解析包内全部模组的内容（已解析过的自动跳过）；进度看底部「日志」'}
            onClick={() => void parsePack()}>
            <Icon name="layers" size={12}/> {parsing ? '解析中…' : '包模组解析'}
          </button>
        )}
        {packId && ACTIONS.map(a => (
          <button key={a.tool} type="button"
            className={`tb-btn tb-act${tool === a.tool ? ' on' : ''}`}
            onClick={() => patch({tool: a.tool, panel: '1'})}>
            <Icon name={a.icon} size={12}/> {a.label}
          </button>
        ))}
        <button type="button" className="tb-btn" onClick={onOpenPalette}>
          <Icon name="search" size={12}/> <span style={{marginLeft: 4}}>{commandShortcutLabel}</span>
        </button>
      </div>
    </header>
  );
}

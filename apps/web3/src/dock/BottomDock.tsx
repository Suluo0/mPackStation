import {useEffect, useRef, useState} from 'react';
import {fetchTaskLog, type TaskLogEvent} from '../api/launcher';
import {cancelTask, pauseTask, resumeTask, retryTask, type Task} from '../api/tasks';
import {useUrlPatch, useUrlState} from '../app/url';
import {usePackSummary} from '../app/PackSummaryState';
import {ProblemsPanel} from './ProblemsPanel';
import {HealthPanel} from './HealthPanel';
import {RunBar} from './RunBar';
import {Button} from '../ui/Button';
import {DetailFields} from '../ui/DetailFields';
import {MasterDetail} from '../ui/MasterDetail';
import {ResizeHandle} from '../ui/ResizeHandle';
import {useContextMenu} from '../ui/useContextMenu';
import {useCopyText} from '../ui/useCopyText';

const STATUS_TEXT: Record<Task['status'], string> = {
  queued: '排队', running: '进行中', success: '成功', failed: '失败', cancelled: '已取消', paused: '已暂停',
};

const STATUS_DOT: Record<Task['status'], string> = {
  queued: 'var(--mc-muted)', running: 'var(--mc-orange)', success: 'var(--mc-success)',
  failed: 'var(--mc-fail)', cancelled: 'var(--mc-muted)', paused: 'var(--mc-muted)',
};

function clock(iso: string | null): string {
  if (!iso) return '—';
  const d = new Date(iso);
  return Number.isNaN(d.getTime()) ? iso : d.toLocaleTimeString('zh-CN', {hour12: false});
}

function elapsed(t: Task): string {
  if (!t.startedAt) return '—';
  const a = new Date(t.startedAt).getTime();
  const b = t.finishedAt ? new Date(t.finishedAt).getTime() : Date.now();
  if (Number.isNaN(a)) return '—';
  const ms = Math.max(0, b - a);
  return ms < 1000 ? `${ms} ms` : `${(ms / 1000).toFixed(1)} s`;
}

/* 底部停靠（V3 §1）：大标题 Log + 左任务列表 + 右详情。
   日志 = GET /api/tasks/{id}/log（NDJSON），任务运行中每 3s 轮询；
   没有 command 输入框——后端没有可执行命令的端点，禁假 affordance。

   布局走 ui/MasterDetail：以前这里手写过「选中项不在列表里就回落到第一条」，
   那份兜底现在由组件统一给。 */
export function BottomDock({height, minHeight, maxHeight, onResize}: {
  height: number; minHeight: number; maxHeight: number; onResize: (h: number) => void;
}) {
  const {dock, dtab, packId, taskLogId} = useUrlState();
  const patch = useUrlPatch();
  const {tasks, pendingConflicts, refresh} = usePackSummary();

  const [selected, setSelected] = useState<string | null>(null);
  const [lines, setLines] = useState<TaskLogEvent[]>([]);
  const [error, setError] = useState<string | null>(null);
  const logRef = useRef<HTMLDivElement>(null);
  const followLog = useRef(true);
  const menu = useContextMenu();
  const clipboard = useCopyText();
  const [controlError, setControlError] = useState<string | null>(null);
  const controlling = useRef(new Set<string>());
  const scope = useRef(packId);
  scope.current = packId;
  const control = async (t: Task, action: (id: string) => Promise<Task>) => {
    if (controlling.current.has(t.id)) return;
    const packScope = packId;
    controlling.current.add(t.id);
    setControlError(null);
    clipboard.clearError();
    try {
      const result = await action(t.id);
      if (scope.current !== packScope) return;
      setSelected(result.id);
      refresh();
    } catch (e) {
      if (scope.current === packScope) setControlError(e instanceof Error ? e.message : String(e));
    } finally { controlling.current.delete(t.id); }
  };
  const taskItems = (t: Task) => [
    {label: '查看任务日志', icon: 'search', action: () => setSelected(t.id)},
    {label: '复制任务 ID', icon: 'copy', action: () => { void clipboard.copy(t.id); }},
    {label: '复制任务名称', icon: 'copy', action: () => { void clipboard.copy(t.title || t.type); }},
    ...(['running', 'queued'].includes(t.status) ? [{label: '暂停', icon: 'pause', action: () => { void control(t, pauseTask); }}] : []),
    ...(t.status === 'paused' ? [{label: '继续', icon: 'play', action: () => { void control(t, resumeTask); }}] : []),
    ...(['failed', 'cancelled'].includes(t.status) ? [{label: '重试', icon: 'refresh', action: () => { void control(t, retryTask); }}] : []),
    ...(['running', 'queued', 'paused'].includes(t.status) ? [{label: '取消', icon: 'close', action: () => { void control(t, cancelTask); }}] : []),
  ];

  useEffect(() => { setControlError(null); clipboard.clearError(); }, [packId, clipboard.clearError]);

  /* 默认选中最近一个运行中/最近的任务 */
  useEffect(() => {
    if (selected && tasks.some(t => t.id === selected)) return;
    const live = tasks.find(t => t.status === 'running' || t.status === 'queued') ?? tasks[0];
    setSelected(live?.id ?? null);
  }, [tasks, selected]);

  const requestedTask = tasks.find(t => t.id === taskLogId && (!packId || t.packId === packId));
  useEffect(() => {
    if (requestedTask?.id) setSelected(requestedTask.id);
  }, [requestedTask?.id, dtab]);

  useEffect(() => {
    setLines([]); setError(null); followLog.current = true;
    if (!dock || dtab !== 'log' || !selected) return;
    let alive = true;
    let pending = false;
    const pull = async () => {
      if (pending) return;
      pending = true;
      try {
        const events = await fetchTaskLog(selected);
        if (alive) { setLines(events); setError(null); }
      } catch (e) {
        if (alive) setError(e instanceof Error ? e.message : String(e));
      }
      finally { pending = false; }
    };
    void pull();
    const t = window.setInterval(pull, 3000);
    return () => { alive = false; window.clearInterval(t); };
  }, [dock, dtab, selected]);

  useEffect(() => {
    const el = logRef.current;
    if (el && followLog.current) el.scrollTop = el.scrollHeight;
  }, [lines]);

  if (!dock) return null;

  /* 三页签（2026-10-05 用户反馈：健康不是独立页面——打开问题就应先看到健康概览）：
     顶栏徽标与状态条健康分点击后直接落到问题页签，不再弹窗。日志页签保持原 MasterDetail。
     运行栏（B5）展示整场游戏的实时输出，与「任务日志」是两回事：任务只活几百毫秒。 */
  const tabs = [
    {key: 'log' as const, label: `日志${tasks.length ? ` · ${tasks.length}` : ''}`},
    {key: 'run' as const, label: '运行栏'},
    {key: 'problems' as const, label: `问题${pendingConflicts.length ? ` · ${pendingConflicts.length}` : ''}`},
  ];
  const openTab = (key: 'log' | 'run' | 'problems') =>
    patch(dock && dtab === key ? {dock: null} : {dock: '1', dtab: key});

  return (
    <section className="md dock" style={{height}}>
      <ResizeHandle className="dock-resizer" orientation="horizontal" label="调整底边栏高度"
        value={height} min={minHeight} max={maxHeight} onChange={onResize}/>
      <header className="md-head">
        <span className="md-title">工作台</span>
        <span className="dock-tabs">
          {tabs.map(tb => (
            <button key={tb.key} type="button"
              className={`dock-tab${dtab === tb.key ? ' on' : ''}`}
              aria-pressed={dtab === tb.key}
              onClick={() => openTab(tb.key)}>{tb.label}</button>
          ))}
        </span>
        <span style={{flex: 1}}/>
        <Button onClick={() => patch({dock: null})}>收起</Button>
      </header>
      {dtab === 'run' && (
        <div className="dock-body dock-run">
          {requestedTask && requestedTask.status !== 'success' && (
            <div className="p-row">
              {requestedTask.error && <span className="grow sub" role="alert">{requestedTask.error}</span>}
              <button type="button" className="p-btn" onClick={() => patch({dtab: 'log'})}>查看启动任务</button>
            </div>
          )}
          <RunBar packId={packId}/>
        </div>
      )}
      {dtab === 'problems' && (
        <div className="dock-body dock-scroll">
          <HealthPanel/>
          <ProblemsPanel/>
        </div>
      )}
      {dtab === 'log' && (
        <>
        {(controlError || clipboard.error) && <div className="p-empty" role="alert">{controlError || clipboard.error}</div>}
    <MasterDetail<Task>
      className="dock-log"
      title="任务日志"
      titleExtra={tasks.length > 0 ? `${tasks.length} 个任务` : null}
      items={tasks}
      itemKey={t => t.id}
      selectedId={selected}
      onSelect={setSelected}
      listWidth={240} minListWidth={160} maxListWidth={420}
      listSizeKey="web3.taskListW"
      listEmpty="还没有后台任务。"
      renderItem={(t, on) => (
        <div className={`p-row click${on ? ' on' : ''}`} title={t.title || t.type}
          onContextMenu={e => menu.open(e, taskItems(t))}>
          <span className="dot" style={{background: STATUS_DOT[t.status]}}/>
          <span className="grow">{t.title || t.type}</span>
          <span className="sub">
            {STATUS_TEXT[t.status]} {t.status === 'running' || t.status === 'queued' ? `${t.progress}%` : ''}
          </span>
          {(t.status === 'running' || t.status === 'queued') && (
            <button type="button" className="p-btn" title="暂停" onClick={e => { e.stopPropagation(); void control(t, pauseTask); }}>⏸</button>
          )}
          {t.status === 'paused' && (
            <button type="button" className="p-btn" title="继续" onClick={e => { e.stopPropagation(); void control(t, resumeTask); }}>▶</button>
          )}
          {(t.status === 'failed' || t.status === 'cancelled') && (
            <button type="button" className="p-btn" title="重试" onClick={e => { e.stopPropagation(); void control(t, retryTask); }}>↺</button>
          )}
          {(t.status === 'running' || t.status === 'queued' || t.status === 'paused') && (
            <button type="button" className="p-btn" title="取消" onClick={e => { e.stopPropagation(); void control(t, cancelTask); }}>✕</button>
          )}
        </div>
      )}
      detailTitle={t => `${t.title || t.type} · ${STATUS_TEXT[t.status]}`}
      detailActions={() => (
        /* 真能力：把这条任务的日志按「序号 消息」拼成纯文本进剪贴板。
           没有后端端点支持导出，所以不做「导出文件」按钮。 */
        <Button title="复制这条任务的全部日志"
          onClick={() => void clipboard.copy(
            lines.map(ev => `${ev.sequence}  ${ev.message}`).join('\n'))}>
          复制日志
        </Button>
      )}
      detailEmpty="左侧选一个任务查看日志。"
      renderDetail={t => (
        <>
          <div className="task-progress">
            <span>{STATUS_TEXT[t.status]}</span>
            <progress aria-label="任务进度" value={t.progress} max={100}/>
            <span>{t.progress}%</span>
            <span className="sub">{elapsed(t)}</span>
          </div>
          <details className="task-details">
            <summary>任务详情{t.error ? ` · 错误：${t.error}` : ''}</summary>
            <DetailFields fields={[
            {label: '类型', value: t.type, mono: true},
            {label: '状态', value: STATUS_TEXT[t.status],
              tone: t.status === 'failed' ? 'fail' : t.status === 'success' ? 'ok' : undefined},
            {label: '进度', value: `${t.progress}%`},
            {label: '开始', value: clock(t.startedAt), mono: true},
            {label: '结束', value: clock(t.finishedAt), mono: true},
            {label: '耗时', value: elapsed(t), mono: true},
            ...(t.error ? [{label: '错误', value: t.error, wide: true, tone: 'fail' as const}] : []),
            ]}/>
          </details>
          <div className="dock-log-body task-log-lines" ref={logRef}
            role="log" aria-label="任务执行过程"
            onContextMenu={e => menu.open(e, [
              {label: '复制任务日志', icon: 'copy', disabled: !!error || !lines.length,
                action: () => { void clipboard.copy(lines.map(ev => `${ev.sequence}  ${ev.message}`).join('\n')); }},
            ])}
            onScroll={e => {
              const el = e.currentTarget;
              followLog.current = el.scrollHeight - el.scrollTop - el.clientHeight < 24;
            }}>
            {error && <div className="log-line err">{error}</div>}
            {lines.map(ev => (
              <div key={ev.id} className={`log-line${ev.status === 'failed' ? ' err' : ev.status === 'success' ? ' ok' : ''}`}>
                <span className="seq">{ev.sequence}</span>{ev.message}
              </div>
            ))}
            {!error && lines.length === 0 && <div className="log-line">这条任务还没有日志。</div>}
          </div>
        </>
      )}
    />
        </>
      )}
      {menu.menu}
    </section>
  );
}

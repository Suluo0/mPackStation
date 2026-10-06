import {useCallback, useEffect, useMemo, useRef, useState} from 'react';
import {
  fetchRunSessionLog, fetchRunSessions, subscribeRunSession,
  type RunSession, type RunSessionLine,
} from '../api/launcher';

/* 运行栏（B5）：整场游戏的输出，不是任务日志。
   任务只活几百毫秒（把会话推进到「已启动」就结束），游戏却要跑几十分钟，
   所以这里读的是运行会话（B3）+ SSE 实时流（B2）。

   日志等级直接来自 Minecraft log4j2 的行格式（[hh:mm:ss] [thread/LEVEL]），
   后端已解析好；解析不出来的行标 RAW，一律不丢。 */

const LEVEL_COLOR: Record<string, string> = {
  TRACE: 'var(--mc-muted)',
  DEBUG: 'var(--mc-muted)',
  INFO: 'var(--mc-text-2)',
  WARN: 'var(--mc-orange)',
  ERROR: 'var(--mc-fail)',
  FATAL: 'var(--mc-fail)',
  RAW: 'var(--mc-muted)',
};

const STATUS_TEXT: Record<string, string> = {
  starting: '启动中', running: '运行中', exited: '已结束', failed: '异常结束',
};

type Filter = 'all' | 'warn' | 'error';

const FILTERS: {key: Filter; label: string}[] = [
  {key: 'all', label: '全部'},
  {key: 'warn', label: 'WARN 以上'},
  {key: 'error', label: '只看 ERROR'},
];

function clock(ms: number): string {
  const d = new Date(ms);
  return Number.isNaN(d.getTime()) ? String(ms) : d.toLocaleTimeString('zh-CN', {hour12: false});
}

export function RunBar({packId, sessionId}: {packId?: string | null; sessionId?: string | null}) {
  const [sessions, setSessions] = useState<RunSession[]>([]);
  const [selected, setSelected] = useState<string | null>(sessionId ?? null);
  const [lines, setLines] = useState<RunSessionLine[]>([]);
  const [filter, setFilter] = useState<Filter>('all');
  const [error, setError] = useState<string | null>(null);
  const bodyRef = useRef<HTMLDivElement>(null);
  const stickRef = useRef(true);

  const refresh = useCallback(() => {
    fetchRunSessions(packId ?? undefined, 10)
      .then(list => {
        setSessions(list);
        setError(null);
        setSelected(prev => {
          if (prev && list.some(s => s.id === prev)) return prev;
          // 默认跟最近一场：运行中的优先，否则取最新一条。
          const live = list.find(s => s.status === 'running' || s.status === 'starting');
          return (live ?? list[0])?.id ?? null;
        });
      })
      .catch(e => setError(e instanceof Error ? e.message : String(e)));
  }, [packId]);

  useEffect(() => { void refresh(); }, [refresh]);

  /* 选中会话：先回放历史，再订阅增量流。断开时后端会推 end 事件。 */
  useEffect(() => {
    if (!selected) { setLines([]); return; }
    let alive = true;
    let last = 0;
    fetchRunSessionLog(selected, 0).then(history => {
      if (!alive) return;
      setLines(history);
      if (history.length) last = history[history.length - 1].seq;
    }).catch(() => undefined);

    const close = subscribeRunSession(selected,
      line => {
        if (!alive || line.seq <= last) return;
        last = line.seq;
        setLines(prev => (prev.length > 4000 ? [...prev.slice(-2000), line] : [...prev, line]));
      },
      () => { if (alive) void refresh(); });
    return () => { alive = false; close(); };
  }, [selected, refresh]);

  useEffect(() => {
    const el = bodyRef.current;
    if (el && stickRef.current) el.scrollTop = el.scrollHeight;
  }, [lines]);

  const current = useMemo(() => sessions.find(s => s.id === selected) ?? null, [sessions, selected]);
  const shown = useMemo(() => {
    if (filter === 'all') return lines;
    const rank = (lv: string) => (lv === 'ERROR' || lv === 'FATAL' ? 2 : lv === 'WARN' ? 1 : 0);
    return lines.filter(l => rank(l.level) >= (filter === 'error' ? 2 : 1));
  }, [lines, filter]);

  const counts = useMemo(() => {
    let warn = 0, err = 0;
    for (const l of lines) {
      if (l.level === 'WARN') warn++;
      else if (l.level === 'ERROR' || l.level === 'FATAL') err++;
    }
    return {warn, err};
  }, [lines]);

  return (
    <>
      <div className="p-section">
        <div className="p-title">运行会话</div>
        <div className="p-row">
          <span className="dot" style={{
            background: current?.status === 'running' ? 'var(--mc-success)'
              : current?.status === 'failed' ? 'var(--mc-fail)' : 'var(--mc-muted)',
          }}/>
          <span className="grow sub">
            {current
              ? `${STATUS_TEXT[current.status] ?? current.status} · ${current.versionId || '未知版本'}` +
                (current.pid ? ` · pid ${current.pid}` : '') +
                (current.exitCode != null && current.exitCode !== 0 ? ` · 退出码 ${current.exitCode}` : '')
              : '还没有运行会话'}
          </span>
          {counts.warn > 0 && <span className="sub" style={{color: 'var(--mc-orange)'}}>WARN {counts.warn}</span>}
          {counts.err > 0 && <span className="sub" style={{color: 'var(--mc-fail)'}}>ERROR {counts.err}</span>}
          <button type="button" className="p-btn" onClick={() => void refresh()}>刷新</button>
        </div>
        {sessions.length > 1 && (
          <div className="p-row">
            <select className="p-input" value={selected ?? ''}
              onChange={e => setSelected(e.target.value)}>
              {sessions.map(s => (
                <option key={s.id} value={s.id}>
                  {clock(s.startedAt)} · {STATUS_TEXT[s.status] ?? s.status} · {s.lineCount ?? 0} 行
                </option>
              ))}
            </select>
          </div>
        )}
        <div className="p-row">
          {FILTERS.map(f => (
            <button key={f.key} type="button"
              className={`p-btn${filter === f.key ? ' on' : ''}`}
              onClick={() => setFilter(f.key)}>{f.label}</button>
          ))}
          <span className="grow"/>
          <span className="sub">{shown.length} / {lines.length} 行</span>
        </div>
        {current?.error && <div className="p-empty">{current.error}</div>}
        {error && <div className="p-empty">{error}</div>}
      </div>
      <div className="dock-log-body" ref={bodyRef}
        onScroll={e => {
          const el = e.currentTarget;
          // 用户往上翻看历史时不要把他拽回底部，回到底部才恢复自动滚动。
          stickRef.current = el.scrollHeight - el.scrollTop - el.clientHeight < 40;
        }}>
        {shown.map(l => (
          <div key={l.seq} className={`log-line${l.level === 'ERROR' || l.level === 'FATAL' ? ' err' : ''}`}
            style={{color: LEVEL_COLOR[l.level] ?? 'var(--mc-text-2)'}}>
            <span className="seq">{clock(l.at)}</span>
            <span className="sub" style={{minWidth: 44}}>{l.level}</span>
            {l.text}
          </div>
        ))}
        {!error && shown.length === 0 && (
          <div className="log-line">
            {lines.length === 0 ? '这场会话还没有输出。启动游戏后，日志会实时出现在这里。' : '当前过滤条件下没有匹配的行。'}
          </div>
        )}
      </div>
    </>
  );
}

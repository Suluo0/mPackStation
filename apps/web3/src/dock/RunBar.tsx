import {useCallback, useEffect, useMemo, useRef, useState} from 'react';
import {
  confirmRunSessionClosed, fetchRunSessionReplay, fetchRunSessions, stopRunSession, subscribeRunSession,
  type RunSession, type RunSessionLine,
} from '../api/launcher';
import {useContextMenu} from '../ui/useContextMenu';
import {useCopyText} from '../ui/useCopyText';
import {filterRunLog, levelOf, mergeRunLog, replayRunLog, runSessionNotice, runSessionStatusText} from './runLog';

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

const LEVELS = ['TRACE', 'DEBUG', 'INFO', 'WARN', 'ERROR', 'FATAL', 'RAW'];

function clock(ms: number): string {
  const d = new Date(ms);
  return Number.isNaN(d.getTime()) ? String(ms) : d.toLocaleTimeString('zh-CN', {hour12: false});
}

export function RunBar({packId, sessionId}: {packId?: string | null; sessionId?: string | null}) {
  const [sessions, setSessions] = useState<RunSession[]>([]);
  const [selected, setSelected] = useState<string | null>(null);
  const [lines, setLines] = useState<RunSessionLine[]>([]);
  const [excluded, setExcluded] = useState<Set<string>>(new Set());
  const [query, setQuery] = useState('');
  const [error, setError] = useState<string | null>(null);
  const [logError, setLogError] = useState<string | null>(null);
  const [replayGap, setReplayGap] = useState(false);
  const [streamError, setStreamError] = useState<string | null>(null);
  const [loading, setLoading] = useState(false);
  const [controlError, setControlError] = useState<string | null>(null);
  const [controlling, setControlling] = useState(false);
  const pendingControl = useRef(false);
  const [reload, setReload] = useState(0);
  const bodyRef = useRef<HTMLDivElement>(null);
  const stickRef = useRef(true);
  const context = useContextMenu();
  const clipboard = useCopyText();
  const scope = useRef(packId);
  scope.current = packId;
  const generation = useRef(0);
  const request = useRef(0);
  const manualSelection = useRef(false);
  const preferred = useRef(sessionId);
  preferred.current = sessionId;

  const refresh = useCallback(() => {
    const seq = ++request.current;
    const epoch = generation.current;
    return fetchRunSessions(packId ?? undefined, 10)
      .then(list => {
        if (seq !== request.current || epoch !== generation.current || scope.current !== packId) return;
        setSessions(list);
        setError(null);
        setSelected(prev => {
          if (preferred.current && list.some(s => s.id === preferred.current)) return preferred.current;
          if (manualSelection.current && prev && list.some(s => s.id === prev)) return prev;
          // 默认跟最近一场：运行中的优先，否则取最新一条。
          const live = list.find(s => s.status === 'running' || s.status === 'starting');
          return (live ?? list[0])?.id ?? null;
        });
      })
      .catch(e => { if (seq === request.current && epoch === generation.current && scope.current === packId) setError(e instanceof Error ? e.message : String(e)); });
  }, [packId]);

  useEffect(() => {
    generation.current += 1;
    manualSelection.current = false;
    setSessions([]); setSelected(null); setLines([]);
    setError(null); setLogError(null); setStreamError(null);
    void refresh();
    const timer = window.setInterval(() => void refresh(), 3000);
    return () => { generation.current += 1; window.clearInterval(timer); };
  }, [refresh]);
  useEffect(() => {
    if (sessionId && sessions.some(s => s.id === sessionId)) setSelected(sessionId);
  }, [sessionId, sessions]);
  const current = useMemo(() => sessions.find(s => s.id === selected) ?? null, [sessions, selected]);
  const inProgress = current?.status === 'running' || current?.status === 'starting';
  const live = inProgress && current?.observing !== false;
  const controlSession = async (action: 'stop' | 'confirm') => {
    if (!current || pendingControl.current) return;
    const message = action === 'stop'
      ? '强制结束 Minecraft 可能丢失未保存的进度。确定结束此会话？'
      : '请先退出该实例的所有 Minecraft 窗口。确定游戏已经关闭？';
    if (!window.confirm(message)) return;
    pendingControl.current = true;
    setControlling(true); setControlError(null);
    try {
      await (action === 'stop' ? stopRunSession : confirmRunSessionClosed)(current.id);
      await refresh();
    } catch (e) {
      setControlError(e instanceof Error ? e.message : String(e));
    } finally {
      pendingControl.current = false;
      setControlling(false);
    }
  };
  const sessionScope = current?.packId;

  /* Historical replay has its own cursor. A newer SSE line cannot advance it
     past missing history; replay and live events merge by sequence. */
  useEffect(() => {
    setLines([]); setLogError(null); setStreamError(null); setReplayGap(false);
    stickRef.current = true;
    if (!selected || sessionScope == null || (packId && sessionScope !== packId)) { setLoading(false); return; }
    let alive = true;
    let pending = false;
    let replayCursor = 0;
    const collected = new Map<number, RunSessionLine>();
    const merge = (batch: RunSessionLine[]) => {
      if (!alive) return;
      const result = mergeRunLog(collected, batch);
      if (result) setLines(result);
    };
    const pull = async () => {
      if (!alive || pending) return;
      pending = true; setLoading(true);
      try {
        replayCursor = await replayRunLog(replayCursor,
          (since, limit) => fetchRunSessionReplay(selected, since, limit), merge,
          () => { if (alive) setReplayGap(true); }, () => alive);
        if (alive) setLogError(null);
      } catch (e) {
        if (alive) setLogError(`日志未完整读取：${e instanceof Error ? e.message : String(e)}`);
      } finally { pending = false; if (alive) setLoading(false); }
    };
    const close = live ? subscribeRunSession(selected,
      line => { if (alive) merge([line]); },
      () => { if (alive) { setStreamError(null); void pull(); void refresh(); } },
      {since: replayCursor, onReplayGap: () => { if (alive) setReplayGap(true); },
        onOpen: () => { if (alive) { setStreamError(null); void pull(); } },
        onError: message => { if (alive) setStreamError(message); }}) : () => {};
    void pull();
    // The server's replay/subscription handoff can race with an appended line;
    // bounded incremental replay also closes that gap while the game is live.
    const timer = live ? window.setInterval(() => void pull(), 3000) : null;
    return () => { alive = false; close(); if (timer !== null) window.clearInterval(timer); };
  }, [selected, sessionScope, packId, live, refresh, reload]);

  useEffect(() => {
    const el = bodyRef.current;
    if (el && stickRef.current) el.scrollTop = el.scrollHeight;
  }, [lines]);

  const levels = useMemo(() => [...new Set([...LEVELS, ...lines.map(levelOf)])], [lines]);
  const shown = useMemo(() => filterRunLog(lines, excluded, query), [lines, excluded, query]);
  const toggleLevel = (level: string) => setExcluded(previous => {
    const next = new Set(previous);
    if (next.has(level)) next.delete(level); else next.add(level);
    return next;
  });

  const counts = useMemo(() => {
    let warn = 0, err = 0;
    for (const l of lines) {
      if (levelOf(l) === 'WARN') warn++;
      else if (levelOf(l) === 'ERROR' || levelOf(l) === 'FATAL') err++;
    }
    return {warn, err};
  }, [lines]);
  const sessionNotice = runSessionNotice(current?.status, replayGap);
  const recoveredNotice = inProgress && current?.observing === false ? '已恢复运行状态。可回看已有日志。' : null;

  return (
    <div className="run-bar">
      <div className="p-section run-tools">
        <div className="p-row" onContextMenu={e => context.open(e, [
          {label: '复制会话 ID', icon: 'copy', disabled: !current, action: () => { void clipboard.copy(current?.id ?? ''); }},
          {label: '复制游戏版本', icon: 'copy', disabled: !current?.versionId, action: () => { void clipboard.copy(current?.versionId ?? ''); }},
          {label: '复制实例路径', icon: 'copy', disabled: !current?.minecraftDir, action: () => { void clipboard.copy(current?.minecraftDir ?? ''); }},
          {separator: true},
          {label: '复制筛选后的日志', icon: 'copy', disabled: shown.length === 0, action: () => { void clipboard.copy(shown.map(l => l.text).join('\n')); }},
        ])}>
          <span className="dot" style={{
            background: current?.status === 'running' ? 'var(--mc-success)'
              : current?.status === 'failed' ? 'var(--mc-fail)' : 'var(--mc-muted)',
          }}/>
          <span className="grow sub">
            {current
              ? `${runSessionStatusText(current.status, current.stoppedByUser)} · ${current.versionId || '未知版本'}` +
                (current.pid ? ` · pid ${current.pid}` : '') +
                (!current.stoppedByUser && current.exitCode != null && current.exitCode !== 0 ? ` · 退出码 ${current.exitCode}` : '')
              : '还没有运行会话'}
          </span>
          {counts.warn > 0 && <span className="sub" style={{color: 'var(--mc-orange)'}}>WARN {counts.warn}</span>}
          {counts.err > 0 && <span className="sub" style={{color: 'var(--mc-fail)'}}>ERROR {counts.err}</span>}
          {current?.canStop && <button type="button" className="p-btn" disabled={controlling}
            onClick={() => void controlSession('stop')}>强制结束游戏</button>}
          {current?.canConfirmClosed && <button type="button" className="p-btn" disabled={controlling}
            onClick={() => void controlSession('confirm')}>确认游戏已关闭</button>}
          <button type="button" className="p-btn" onClick={() => { void refresh(); setReload(value => value + 1); }}>刷新</button>
        </div>
        {current?.canStop && <div className="p-row sub">如需保留进度，请在 Minecraft 菜单中保存并退出。</div>}
        {sessions.length > 1 && (
          <div className="p-row">
            <select className="p-input" value={selected ?? ''}
              onChange={e => { manualSelection.current = true; setSelected(e.target.value); }}>
              {sessions.map(s => (
                <option key={s.id} value={s.id}>
                  {clock(s.startedAt)} · {runSessionStatusText(s.status, s.stoppedByUser)} · {s.lineCount ?? 0} 行
                </option>
              ))}
            </select>
          </div>
        )}
        <div className="p-row run-levels" role="group" aria-label="日志级别">
          {levels.map(level => (
            <button key={level} type="button" aria-pressed={!excluded.has(level)}
              className={`p-btn${excluded.has(level) ? '' : ' on'}`}
              onClick={() => toggleLevel(level)}>{level}</button>
          ))}
        </div>
        <div className="p-row">
          <input className="p-input run-search" aria-label="搜索运行日志" placeholder="搜索运行日志…"
            value={query} onChange={e => setQuery(e.target.value)}/>
          {query && <button type="button" className="p-btn" onClick={() => setQuery('')}>清除搜索</button>}
          <span className="sub">{loading ? '读取中 · ' : ''}{shown.length} / {lines.length} 行</span>
        </div>
        {(current?.error || error || logError || streamError || clipboard.error || sessionNotice || recoveredNotice || controlError) && <div role="alert" className="run-feedback">
          {[current?.status === 'lost' ? null : current?.error, sessionNotice, recoveredNotice, controlError, error, logError, streamError, clipboard.error].filter(Boolean).join('；')}
        </div>}
      </div>
      <div className="dock-log-body run-log-lines" ref={bodyRef} role="region" tabIndex={0} aria-label="运行日志"
        onScroll={e => {
          const el = e.currentTarget;
          // 用户往上翻看历史时不要把他拽回底部，回到底部才恢复自动滚动。
          stickRef.current = el.scrollHeight - el.scrollTop - el.clientHeight < 40;
        }}>
        {shown.map(l => (
          <div key={l.seq} className={`log-line${levelOf(l) === 'ERROR' || levelOf(l) === 'FATAL' ? ' err' : ''}`}
            onContextMenu={e => context.open(e, [
              {label: '复制日志行', icon: 'copy', action: () => { void clipboard.copy(l.text); }},
              {label: '复制筛选后的日志', icon: 'copy', action: () => { void clipboard.copy(shown.map(line => line.text).join('\n')); }},
            ])}
            style={{color: LEVEL_COLOR[levelOf(l)] ?? 'var(--mc-text-2)'}}>
            <span className="seq">{clock(l.at)}</span>
            <span className="sub" style={{minWidth: 44}}>{l.level}</span>
            {l.text}
          </div>
        ))}
        {!error && !logError && !loading && shown.length === 0 && (
          <div className="log-line">
            {!current ? '还没有运行会话。' : lines.length === 0 ? '这场会话还没有输出。启动游戏后，日志会实时出现在这里。' : '当前过滤条件下没有匹配的行。'}
          </div>
        )}
      </div>
      {context.menu}
    </div>
  );
}

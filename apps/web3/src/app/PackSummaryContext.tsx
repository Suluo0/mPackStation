import {useCallback, useEffect, useMemo, useRef, useState, type ReactNode} from 'react';
import {Ctx, type PackSummary} from './PackSummaryState';
import {packHealth, listLocks, listConflicts, type PackHealth, type Lock, type Conflict} from '../api/mods';
import {fetchTasks, type Task} from '../api/tasks';
import {fetchDashboard, type DashboardPack} from '../api/dashboard';
import {useUrlState} from './url';
import {SERVICE_RECONNECTED} from './serviceConnection';
import {contentChangedEvent, type DeletedContent} from './contentEvents';

/* 迁自 web2 PackSummaryContext，一处适配：packId 从 useParams().id 改为 URL ?pack=。
   健康分公式只此一处：error 级待解决 -8，warning -3，崩溃 -6，可更新 -1，下限 0 上限 100。 */

function computeScore(h: PackHealth | null, p: DashboardPack | null): number {
  return Math.max(0, Math.min(100,
    100
    - (h?.pendingErrors ?? 0) * 8
    - (h?.pendingWarnings ?? 0) * 3
    - (p?.alerts.crashes ?? 0) * 6
    - (p?.alerts.updatable ?? 0),
  ));
}

/* Conflict.status 是自由字符串；resolve/ignore 会写 'resolved'/'ignored'，其余算待解决。 */
const EMPTY_TASKS: Task[] = [];
const SETTLED = new Set(['resolved', 'ignored']);

export function PackSummaryProvider({children}: {children: ReactNode}) {
  const {packId} = useUrlState();
  const [pack, setPack] = useState<DashboardPack | null>(null);
  const [recentPack, setRecentPack] = useState<DashboardPack | null>(null);
  const [health, setHealth] = useState<PackHealth | null>(null);
  const [locks, setLocks] = useState<Lock[]>([]);
  const [pending, setPending] = useState<Conflict[]>([]);
  const [tasks, setTasks] = useState<Task[] | null>(null);
  const [loading, setLoading] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const request = useRef(0);
  const [loadedPackId, setLoadedPackId] = useState<string | null>(null);

  const load = useCallback(async () => {
    const id = ++request.current;
    if (!packId) {
      setPack(null); setHealth(null); setLocks([]); setPending([]);
      setError(null); setLoading(false); setLoadedPackId(null);
      return;
    }
    setLoading(true);
    try {
      const [dash, h, l, c] = await Promise.all([
        fetchDashboard(), packHealth(packId), listLocks(packId), listConflicts(packId),
      ]);
      if (id !== request.current) return;
      setPack(dash.packs.find(p => p.id === packId) ?? null);
      setHealth(h); setLocks(l);
      setPending(c.filter(x => !SETTLED.has(x.status)));
      setError(null);
      setLoadedPackId(packId);
    } catch (e) {
      if (id !== request.current) return;
      setError(e instanceof Error ? e.message : String(e));
      setLoadedPackId(packId);
      setPack(null); setHealth(null); setLocks([]); setPending([]);
    } finally {
      if (id === request.current) setLoading(false);
    }
  }, [packId]);

  useEffect(() => {
    void load();
    const reload = () => void load();
    const contentChanged = (e: Event) => { if ((e as CustomEvent<DeletedContent>).detail.packId === packId) void load(); };
    window.addEventListener(SERVICE_RECONNECTED, reload);
    window.addEventListener(contentChangedEvent, contentChanged);
    return () => { ++request.current; window.removeEventListener(SERVICE_RECONNECTED, reload); window.removeEventListener(contentChangedEvent, contentChanged); };
  }, [load]);

  /* 无包上下文时取最近编辑包，给 ⌘K/迎新当锚点；包内不额外发请求。 */
  useEffect(() => {
    if (packId) return;
    let active = true;
    const loadRecent = () => void fetchDashboard()
      .then(d => { if (active) setRecentPack(d.packs.find(p => p.id === d.lastEditedPackId) ?? d.packs[0] ?? null); })
      .catch(() => { if (active) setRecentPack(null); });
    loadRecent();
    window.addEventListener(SERVICE_RECONNECTED, loadRecent);
    return () => { active = false; window.removeEventListener(SERVICE_RECONNECTED, loadRecent); };
  }, [packId]);

  /* 任务轮询 5s，放 context：切 tab/切面板/开关停靠都不丢进度（v2.1 §5-6 沿用）。 */
  useEffect(() => {
    let active = true;
    let pending = false;
    const tick = async () => {
      if (pending) return;
      pending = true;
      try {
        const result = await fetchTasks();
        if (active) setTasks(result);
      } catch { /* 下一轮再试 */ }
      finally { pending = false; }
    };
    void tick();
    const t = window.setInterval(tick, 5000);
    return () => { active = false; window.clearInterval(t); };
  }, []);

  const value = useMemo<PackSummary>(() => ({
    packId, anchorPackId: packId ?? recentPack?.id ?? null, recentPack,
    pack: loadedPackId === packId ? pack : null,
    health: loadedPackId === packId ? health : null,
    locks: loadedPackId === packId ? locks : [],
    pendingConflicts: loadedPackId === packId ? pending : [], tasks: tasks ?? EMPTY_TASKS, tasksLoaded: tasks !== null,
    score: loadedPackId === packId ? computeScore(health, pack) : 100,
    alertCount: loadedPackId === packId ? (health?.pendingErrors ?? 0) + (pack?.alerts.crashes ?? 0) : 0,
    loading: loading || loadedPackId !== packId,
    error: loadedPackId === packId ? error : null, refresh: () => void load(),
  }), [packId, loadedPackId, recentPack, pack, health, locks, pending, tasks, loading, error, load]);

  return <Ctx.Provider value={value}>{children}</Ctx.Provider>;
}

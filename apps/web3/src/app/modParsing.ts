import {createContext, useContext, useEffect, useRef, useState} from 'react';
import {parseModContent} from '../api/modContent';
import {getTask, type Task} from '../api/tasks';

export type ModParseState = {
  taskId: string | null;
  status: 'submitting' | Task['status'];
  error: string | null;
};
const isActive = (job: ModParseState) => ['submitting', 'queued', 'running', 'paused'].includes(job.status);

/** Tracking belongs to the source tree, so closing a mod row cannot lose its
 * accepted task. Both the row and its context menu submit through this boundary. */
export function useModParsing(packId: string | null, onParsed: () => void) {
  const [snapshot, setSnapshot] = useState<{packId: string | null; jobs: Record<string, ModParseState>}>({packId, jobs: {}});
  const jobs = useRef<Record<string, ModParseState>>({});
  const scope = useRef(packId);
  const generation = useRef(0);
  scope.current = packId;
  const parsed = useRef(onParsed);
  parsed.current = onParsed;
  const mounted = useRef(false);
  useEffect(() => { mounted.current = true; return () => { mounted.current = false; }; }, []);

  const publish = (modId: string, value: ModParseState) => {
    jobs.current = {...jobs.current, [modId]: value};
    setSnapshot({packId: scope.current, jobs: jobs.current});
  };

  useEffect(() => {
    generation.current += 1;
    jobs.current = {};
    setSnapshot({packId, jobs: {}});
    if (!packId) return;
    let alive = true;
    let pending = false;
    const pull = async () => {
      if (pending) return;
      pending = true;
      try {
        await Promise.all(Object.entries(jobs.current).filter(([, job]) => job.taskId && isActive(job)).map(async ([modId, job]) => {
          try {
            const result = await getTask(job.taskId!);
            if (!alive || scope.current !== packId || jobs.current[modId]?.taskId !== job.taskId) return;
            publish(modId, {taskId: job.taskId, status: result.status,
              error: result.status === 'failed' ? result.error ?? '解析失败，请查看任务日志。'
                : result.status === 'cancelled' ? '已取消解析。' : null});
            if (['success', 'failed', 'cancelled'].includes(result.status)) parsed.current();
          } catch (e) {
            if (alive && scope.current === packId && jobs.current[modId]?.taskId === job.taskId) {
              publish(modId, {...job, error: e instanceof Error ? e.message : String(e)});
            }
          }
        }));
      } finally { pending = false; }
    };
    const timer = window.setInterval(() => void pull(), 3000);
    return () => { alive = false; window.clearInterval(timer); };
  }, [packId]);

  const submit = async (modId: string, force = false) => {
    if (!packId || scope.current !== packId || (jobs.current[modId] && isActive(jobs.current[modId]))) return false;
    publish(modId, {taskId: null, status: 'submitting', error: null});
    const submittedGeneration = generation.current;
    try {
      const result = await parseModContent(packId, modId, force);
      if (!mounted.current || scope.current !== packId || generation.current !== submittedGeneration) return false;
      publish(modId, {taskId: result.taskId, status: 'queued', error: null});
      return true;
    } catch (e) {
      if (mounted.current && scope.current === packId && generation.current === submittedGeneration) publish(modId, {taskId: null, status: 'failed', error: e instanceof Error ? e.message : String(e)});
      return false;
    }
  };
  const entries = snapshot.packId === packId ? snapshot.jobs : {};
  return {entries, submit, active: (id: string) => entries[id] ? isActive(entries[id]) : false};
}

type ModParsing = ReturnType<typeof useModParsing>;
export const ModParsingContext = createContext<ModParsing | null>(null);
export function useModParsingContext() {
  const value = useContext(ModParsingContext);
  if (!value) throw new Error('模组解析必须位于来源树中');
  return value;
}

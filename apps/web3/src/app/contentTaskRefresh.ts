import {useEffect, useRef} from 'react';
import type {Task} from '../api/tasks';
import {usePackSummary} from './PackSummaryState';

const CONTENT_TASKS = new Set(['parse_mod_content', 'catalog_init']);
const TERMINAL = new Set<Task['status']>(['success', 'failed', 'cancelled']);

/** A failed batch or cancelled parse can still have durable partial results.
 * Refresh once for new terminal snapshots, including tasks started elsewhere. */
export function contentTasksFinished(previous: Task[] | null, current: Task[], packId: string | null) {
  if (!previous || !packId) return false;
  const before = new Map(previous.map(t => [t.id, t.status]));
  return current.some(t => t.packId === packId && CONTENT_TASKS.has(t.type)
    && TERMINAL.has(t.status) && before.get(t.id) !== t.status);
}

export function useContentTaskRefresh(packId: string | null, refresh: () => void) {
  const {tasks, tasksLoaded = true} = usePackSummary();
  const previous = useRef<{packId: string | null; tasks: Task[] | null}>({packId, tasks: null});
  useEffect(() => {
    if (!tasksLoaded) return;
    const prior = previous.current.packId === packId ? previous.current.tasks : null;
    previous.current = {packId, tasks};
    if (contentTasksFinished(prior, tasks, packId)) refresh();
  }, [tasks, tasksLoaded, packId, refresh]);
}

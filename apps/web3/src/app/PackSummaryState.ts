import {createContext, useContext} from 'react';
import type {PackHealth, Lock, Conflict} from '../api/mods';
import type {Task} from '../api/tasks';
import type {DashboardPack} from '../api/dashboard';

export type PackSummary = {
  packId: string | null;
  anchorPackId: string | null;
  recentPack?: DashboardPack | null;
  pack: DashboardPack | null;
  health: PackHealth | null;
  locks: Lock[];
  pendingConflicts: Conflict[];
  tasks: Task[];
  tasksLoaded?: boolean;
  score: number;
  alertCount: number;
  loading: boolean;
  error: string | null;
  refresh: () => void;
};

export const Ctx = createContext<PackSummary | null>(null);

export function usePackSummary(): PackSummary {
  const v = useContext(Ctx);
  if (!v) throw new Error('usePackSummary 必须在 PackSummaryProvider 内使用');
  return v;
}

/* 独立商店允许没有包上下文。Context 与 Provider 分开，避免热更新边界混用。 */
export function usePackSummaryOptional(): PackSummary | null {
  return useContext(Ctx);
}


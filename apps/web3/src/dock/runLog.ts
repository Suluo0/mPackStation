export type ReplayPage<T> = {
  lines: T[];
  replayGap?: boolean;
  earliestSeq?: number;
  nextSeq?: number;
  throughSeq?: number;
};

/** Read through an explicit server watermark; a short page alone says nothing
 * about whether older output was truncated. Missing legacy metadata is kept
 * visibly unknown instead of being treated as proof of complete history. */
export async function replayRunLog<T extends {seq: number}>(
  since: number,
  read: (since: number, limit: number) => Promise<ReplayPage<T>>,
  publish: (batch: T[]) => void,
  onGap: (page: ReplayPage<T>) => void,
  isCurrent: () => boolean,
): Promise<number> {
  let cursor = since;
  while (isCurrent()) {
    const page = await read(cursor, 2000);
    if (!isCurrent()) return cursor;
    publish(page.lines);
    const gapKnown = page.replayGap !== false;
    if (gapKnown) onGap(page);
    const lastLine = page.lines.reduce((max, line) => Math.max(max, line.seq), cursor);
    const next = page.nextSeq ?? lastLine;
    const normalizedNext = page.lines.length === 0 && next === 0 ? cursor : next;
    const through = Math.max(cursor, page.throughSeq ?? normalizedNext);
    const previous = cursor;
    if (normalizedNext < previous || normalizedNext > through) throw new Error('日志回放序号不一致，请刷新重试。');
    if (normalizedNext > cursor) cursor = normalizedNext;
    if (cursor >= through) return cursor;
    if (normalizedNext <= previous) {
      // A metadata-aware server must either advance the watermark or declare
      // that the requested interval is unavailable. Avoid an unbounded retry.
      if (!gapKnown) onGap(page);
      return through;
    }
  }
  return cursor;
}

export function mergeRunLog<T extends {seq: number}>(collected: Map<number, T>, batch: T[]): T[] | null {
  let changed = false;
  for (const line of batch) {
    if (!collected.has(line.seq)) { collected.set(line.seq, line); changed = true; }
  }
  return changed ? [...collected.values()].sort((a, b) => a.seq - b.seq) : null;
}

export const levelOf = (line: {level: string}) => line.level.trim().toUpperCase() || 'RAW';
export function runSessionStatusText(status: string, stoppedByUser = false): string {
  if (status === 'exited' && stoppedByUser) return '已强制结束';
  const labels: Record<string, string> = {
    starting: '启动中', running: '运行中', exited: '已结束', failed: '异常结束', lost: '运行状态未知',
  };
  return labels[status] ?? status;
}

export function runSessionNotice(status: string | undefined, replayGap: boolean): string | null {
  const notices = [
    status === 'lost' ? '运行状态未知，服务已失去对该进程的观察' : null,
    replayGap ? '部分较早日志无法读取' : null,
  ].filter((value): value is string => value !== null);
  return notices.length ? notices.join('；') : null;
}

export function filterRunLog<T extends {level: string; text: string}>(lines: T[], excluded: Set<string>, query: string): T[] {
  const text = query.trim().toLocaleLowerCase();
  return lines.filter(line => !excluded.has(levelOf(line)) && (!text || line.text.toLocaleLowerCase().includes(text)));
}

import {z} from 'zod';
import {get, post} from './http';

/* 启动器域：调用自研 Rust 启动器内核 mPackLauncher 安装/启动 Minecraft。
   安装/启动经 /api/launcher/* 入队为后台任务（202 {taskId}），
   进度与日志从任务域（fetchTasks / 任务日志端点）轮询获取。 */

export type LauncherInstallInput = {
  // 已装过的目录走重装/修复：给 versionId。
  // 首次安装或主动更新整合包时给 artifactId，版本信息由包内 manifest 决定。
  version?: string;
  loader?: string;
  // 加载器版本（如 0.16.14）；留空由启动器取 latest。
  loaderVersion?: string;
  mirror?: string;
  javaPath?: string;
  minecraftDir: string;
  packId?: string;
  artifactId?: string;
};

export type LauncherLaunchInput = {
  // 留空即由后端解析该目录实际装出来的版本目录 ID（GET /api/launcher/installs 同源）。
  // 带加载器时它是 fabric-loader-<ver>-<mc>，不等于包的 mcVersion。
  version?: string;
  username: string;
  minecraftDir: string;
  javaPath?: string;
  xmxMb?: number;
  packId?: string;
  aiDebug?: boolean;
};

export const launcherInstallSchema = z.object({
  id: z.string(),
  minecraftDir: z.string(),
  versionId: z.string(),
  loader: z.string(),
  mcVersion: z.string(),
  packId: z.string(),
  taskId: z.string(),
  installedAt: z.iso.datetime(),
});
export type LauncherInstall = z.infer<typeof launcherInstallSchema>;

const taskRefSchema = z.object({taskId: z.string()});
const installsSchema = z.object({installs: z.array(launcherInstallSchema)});

export function installLauncher(input: LauncherInstallInput): Promise<{taskId: string}> {
  return post('/api/launcher/install', {
    version: input.version ?? '',
    loader: input.loader ?? '',
    loader_version: input.loaderVersion ?? '',
    mirror: input.mirror ?? '',
    java_path: input.javaPath ?? '',
    minecraft_dir: input.minecraftDir,
    pack_id: input.packId ?? '',
    artifact_id: input.artifactId ?? '',
  }, taskRefSchema);
}

/** 本机已装出来的版本目录列表：启动入参必须来自它，而不是包的 mcVersion。 */
export function listLauncherInstalls(packId?: string, minecraftDir?: string): Promise<LauncherInstall[]> {
  const params = new URLSearchParams();
  if (packId) params.set('packId', packId);
  if (minecraftDir) params.set('minecraftDir', minecraftDir);
  const qs = params.toString();
  return get(`/api/launcher/installs${qs ? `?${qs}` : ''}`, installsSchema).then(r => r.installs);
}

/* 运行目标：选了包就有目录（用户 2026-10-06 口径，玩家不该手填路径）。
   minecraftDir 已按「该包最近一次安装且目录仍存在 > <data>/instances/<包名>」解析好；
   install 是该目录的安装记录（可能没有）；artifactId 是可用的 mrpack 产物（可能没有）；
   mc/loader 是包自身的版本信息 —— 产物和安装记录都没有时按它直接装。
   launcherReady 表示服务端能否找到 mpack-launcher 内核，false 时安装/启动必失败。 */
export const runTargetSchema = z.object({
  minecraftDir: z.string(),
  source: z.enum(['bound', 'install', 'project', 'default', 'selected']),
  install: launcherInstallSchema.nullish(),
  artifactId: z.string().optional(),
  mcVersion: z.string().optional(),
  loader: z.string().optional(),
  loaderVersion: z.string().optional(),
  launcherReady: z.boolean().optional(),
  launcherPath: z.string().optional(),
  // 实例 versions/ 里实际存在的版本目录名（项目实例没有库记录，但有它）。
  installedVersionId: z.string().optional(),
  installPending: z.boolean().optional(),
  recoverInstallTaskId: z.string().optional(),
});
export type PackRunTarget = z.infer<typeof runTargetSchema>;

export function fetchRunTarget(packId: string, minecraftDir?: string): Promise<PackRunTarget> {
  const query = minecraftDir ? `?${new URLSearchParams({minecraftDir})}` : '';
  return get(`/api/packs/${encodeURIComponent(packId)}/run-target${query}`, runTargetSchema);
}

/* 内存推荐：按物理内存 + mods/ 里的模组数算出的堆区间，以及要注入的 JVM 调优参数。
   min/max 是留给用户微调的余地，ceiling 是硬件硬上限（物理内存六成与「减 4 GB」取小）。
   启动时如果没带 xmx_mb，后端会用同一套算法兜底，所以前端与服务端口径一致。 */
export const memoryPlanSchema = z.object({
  total_mb: z.number(),
  available_mb: z.number(),
  mod_count: z.number(),
  need_mb: z.number(),
  ceiling_mb: z.number(),
  min_mb: z.number(),
  recommended_mb: z.number(),
  max_mb: z.number(),
  xms_mb: z.number(),
  jvm_args: z.array(z.string()),
  notes: z.array(z.string()).nullable().transform(notes => notes ?? []),
});
export type MemoryPlan = z.infer<typeof memoryPlanSchema>;

export function fetchMemoryPlan(minecraftDir: string, version?: string): Promise<MemoryPlan> {
  const params = new URLSearchParams({minecraftDir});
  if (version) params.set('version', version);
  return get(`/api/launcher/memory?${params.toString()}`, memoryPlanSchema);
}

export function recoverLauncherInstall(taskId: string): Promise<{taskId: string}> {
  return post(`/api/launcher/install/${encodeURIComponent(taskId)}/recover`, {}, taskRefSchema);
}

export function launchLauncher(input: LauncherLaunchInput): Promise<{taskId: string}> {
  const path = input.aiDebug ? '/api/launcher/launch-ai-debug' : '/api/launcher/launch';
  return post(path, {
    version: input.version ?? '',
    username: input.username,
    minecraft_dir: input.minecraftDir,
    java_path: input.javaPath ?? '',
    xmx_mb: input.xmxMb ?? 0,
    pack_id: input.packId ?? '',
  }, taskRefSchema);
}

/* 任务日志端点返回 NDJSON（每行一个任务事件），fetch 后按行解析。 */
export type TaskLogEvent = {
  id: string;
  taskId: string;
  sequence: number;
  status: string;
  message: string;
  detail: unknown;
  createdAt: string;
};

export async function fetchTaskLog(taskId: string): Promise<TaskLogEvent[]> {
  const res = await fetch(`/api/tasks/${encodeURIComponent(taskId)}/log`);
  if (!res.ok) throw new Error(`任务日志请求失败：HTTP ${res.status}`);
  const text = await res.text();
  return text.split('\n')
    .filter(Boolean)
    .map(line => JSON.parse(line) as TaskLogEvent);
}

/* ---- 运行会话（B3）/ 实时输出（B2）---- */

export const runSessionLineSchema = z.object({
  seq: z.number(),
  at: z.number(),
  stream: z.string(),
  level: z.string(),
  text: z.string(),
});
export type RunSessionLine = z.infer<typeof runSessionLineSchema>;

export const runSessionSchema = z.object({
  id: z.string(),
  packId: z.string(),
  minecraftDir: z.string(),
  versionId: z.string(),
  pid: z.number(),
  status: z.string(),
  startedAt: z.number(),
  endedAt: z.number().nullish(),
  exitCode: z.number().nullish(),
  error: z.string().optional(),
  lineCount: z.number().optional(),
  observing: z.boolean().optional(),
  canStop: z.boolean().optional(),
  canConfirmClosed: z.boolean().optional(),
  stoppedByUser: z.boolean().optional(),
});
export type RunSession = z.infer<typeof runSessionSchema>;

export const runSessionListSchema = z.object({sessions: z.array(runSessionSchema)});

export function fetchRunSessions(packId?: string, limit = 10): Promise<RunSession[]> {
  const params = new URLSearchParams();
  if (packId) params.set('packId', packId);
  params.set('limit', String(limit));
  return get(`/api/run-sessions?${params.toString()}`, runSessionListSchema).then(r => r.sessions);
}

export function stopRunSession(id: string): Promise<RunSession> {
  return post(`/api/run-sessions/${encodeURIComponent(id)}/stop`, {}, runSessionSchema);
}

export function confirmRunSessionClosed(id: string): Promise<RunSession> {
  return post(`/api/run-sessions/${encodeURIComponent(id)}/confirm-closed`, {}, runSessionSchema);
}

export const runSessionLogSchema = z.object({
  lines: z.array(runSessionLineSchema),
  replayGap: z.boolean().optional(),
  earliestSeq: z.number().optional().default(0),
  nextSeq: z.number().optional(),
  throughSeq: z.number().optional(),
});
export type RunSessionReplay = z.infer<typeof runSessionLogSchema>;

/** Read a bounded replay page with explicit loss and watermark metadata. */
export function fetchRunSessionReplay(id: string, since = 0, limit = 2000): Promise<RunSessionReplay> {
  const params = new URLSearchParams({since: String(since), limit: String(limit)});
  return get(`/api/run-sessions/${encodeURIComponent(id)}/log?${params.toString()}`,
    runSessionLogSchema);
}

/** 回放会话输出；since = 最后拿到的 seq，用于增量轮询。 */
export function fetchRunSessionLog(id: string, since = 0, limit = 2000): Promise<RunSessionLine[]> {
  return fetchRunSessionReplay(id, since, limit).then(r => r.lines);
}

export type RunSessionReplayGap = {
  earliestSeq?: number;
  fromSeq?: number;
  throughSeq?: number;
  recovered?: boolean;
};

/**
 * 会话实时流（SSE，B2）：全仓第一个流式通道。
 * 返回关闭函数；onEnd 在会话结束（游戏退出）时触发。
 */
export function subscribeRunSession(
  id: string,
  onLine: (line: RunSessionLine) => void,
  onEnd?: (session: RunSession) => void,
  options: {
    onOpen?: () => void;
    onError?: (message: string) => void;
    onReplayGap?: (gap: RunSessionReplayGap) => void;
    since?: number;
  } = {},
): () => void {
  const params = new URLSearchParams();
  if (options.since != null && options.since > 0) params.set('since', String(options.since));
  const query = params.size ? `?${params.toString()}` : '';
  const es = new EventSource(`/api/run-sessions/${encodeURIComponent(id)}/stream${query}`);
  let lastSeq = options.since ?? 0;
  es.addEventListener('line', e => {
    try {
      const line = runSessionLineSchema.parse(JSON.parse((e as MessageEvent<string>).data));
      if (line.seq <= lastSeq) return;
      lastSeq = line.seq;
      onLine(line);
    } catch { options.onError?.('收到无法读取的日志，请刷新重试。'); }
  });
  es.addEventListener('replay-gap', e => {
    try {
      options.onReplayGap?.(JSON.parse((e as MessageEvent<string>).data) as RunSessionReplayGap);
    } catch { options.onError?.('部分较早日志无法读取。'); }
  });
  es.addEventListener('end', e => {
    try {
      onEnd?.(runSessionSchema.parse(JSON.parse((e as MessageEvent<string>).data)));
    } catch { options.onError?.('无法读取运行结束状态，请刷新重试。'); }
    es.close();
  });
  es.addEventListener('open', () => options.onOpen?.());
  es.addEventListener('error', () => options.onError?.('实时日志连接中断，正在重连…'));
  return () => es.close();
}

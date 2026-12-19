import {useCallback, useEffect, useRef, useState} from 'react';
import {
  fetchMemoryPlan, fetchRunTarget, installLauncher, launchLauncher, listLauncherInstalls, recoverLauncherInstall,
  type MemoryPlan, type PackRunTarget,
} from '../api/launcher';
import {ApiError} from '../api/http';
import {DirectoryPicker} from '../ui/DirectoryPicker';
import {useOnboardingOptional} from '../app/OnboardingState';
import {usePackSummary} from '../app/PackSummaryState';
import {useUrlPatch, useUrlState} from '../app/url';

/** MB → 人类可读的 GB，整数就不带小数位。 */
function fmtMb(mb: number): string {
  if (!mb) return '—';
  const gb = mb / 1024;
  return `${Number.isInteger(gb) ? gb : gb.toFixed(1)} GB`;
}

/* 运行面板：游戏目录 + 安装记录 + 启动配置。动作全部真接口；
   安装/启动入队为后台任务，成功触发后自动弹底部停靠看进度与日志（V3 §1）。

   游戏目录不由玩家手填（用户 2026-10-06 口径）：打开面板即向后端要
   run-target —— 该包最近一次安装的目录，或 <data>/instances/<包名> 的默认目录。
   玩家仍然可以改，但那是「换个地方装」，不是「不填就不给启动」。 */
export function RunPanel() {
  const {packId} = useUrlState();
  return packId ? <PackRunPanel key={packId} packId={packId}/> : null;
}

function PackRunPanel({packId}: {packId: string}) {
  const patch = useUrlPatch();
  const {refresh, tasks} = usePackSummary();
  const onboarding = useOnboardingOptional();
  // 目录的初始值一律等 run-target：空串表示「正在解析」，而不是「请你来填」。
  const [dir, setDir] = useState('');
  // 只在目录失焦后探测：模组数和物理内存都不需要在每次按键时重算。
  const [probeDir, setProbeDir] = useState('');
  const [username, setUsername] = useState(() => localStorage.getItem('web3.username') ?? 'Player');
  // 内存的权威在后端：它按「物理内存 + mods/ 里的 jar 数」算出堆区间（G-014）。
  // memMb === 0 表示「自动」—— 提交时不带 xmx_mb，后端用自己的推荐值兜底。
  // 只有用户真的拖动滑块才记成一个具体值，避免把可能过期的显示值写死进请求。
  const [memMb, setMemMb] = useState(() => {
    const v = Number(localStorage.getItem('web3.memMb') ?? '');
    return Number.isFinite(v) && v > 0 ? v : 0;
  });
  const [plan, setPlan] = useState<MemoryPlan | null>(null);
  const [memoryState, setMemoryState] = useState<'loading' | 'ready' | 'error' | 'idle'>('idle');
  const [picking, setPicking] = useState(false);
  const [runTarget, setRunTarget] = useState<PackRunTarget | null>(null);
  // 解析失败必须可见、可重试 —— 永远停在「正在解析」是最糟的状态：用户既不知道
  // 出了什么事，也没有任何按钮能动（2026-10-06 实测就是这个问题）。
  const [resolving, setResolving] = useState(true);
  const [resolveError, setResolveError] = useState<string | null>(null);
  const [error, setError] = useState<string | null>(null);
  const [busy, setBusy] = useState(false);
  const [sessionConflict, setSessionConflict] = useState(false);
  const [confirming, setConfirming] = useState(false);
  const submitLock = useRef(false);
  const targetRequest = useRef(0);
  const memoryRequest = useRef(0);
  const changedDirectory = useRef(false);
  const latestInstall = tasks.find(t => t.packId === packId && t.type === 'launcher_install');
  const installRevision = latestInstall ? `${latestInstall.id}:${latestInstall.status}` : '';
  const activeInstall = latestInstall?.status === 'queued' || latestInstall?.status === 'running';

  // 打开面板/切包时解析一次运行目标：目录、安装记录、可装产物、内核状态一次拿齐。
  const resolve = useCallback((selectedDir?: string) => {
    const request = ++targetRequest.current;
    setResolving(true); setResolveError(null);
    fetchRunTarget(packId, selectedDir).then(async t => {
      let target = t;
      // Older bound-target responses omitted the install record for this directory.
      if (t.source === 'bound' && !t.install && !t.installedVersionId && !t.installPending) {
        const [install] = await listLauncherInstalls(packId, t.minecraftDir);
        if (install) target = {...t, install};
      }
      if (request !== targetRequest.current) return;
      setRunTarget(target);
      if (!changedDirectory.current) setDir(t.minecraftDir);
    }).catch((e: unknown) => {
      if (request === targetRequest.current) setResolveError(e instanceof Error ? e.message : String(e));
    }).finally(() => { if (request === targetRequest.current) setResolving(false); });
  }, [packId]);
  useEffect(() => { if (!activeInstall) resolve(probeDir || undefined); }, [resolve, probeDir, activeInstall, installRevision]);

  const memoryDir = runTarget?.minecraftDir === dir.trim() ? dir.trim() : '';
  const memoryVersion = runTarget?.install?.versionId ?? runTarget?.installedVersionId;
  const loadMemory = useCallback((target: string, version?: string) => {
    const request = ++memoryRequest.current;
    setPlan(null); setMemoryState(target ? 'loading' : 'idle');
    if (!target) return;
    fetchMemoryPlan(target, version).then(p => {
      if (request === memoryRequest.current) { setPlan(p); setMemoryState('ready'); }
    }).catch(() => {
      if (request === memoryRequest.current) setMemoryState('error');
    });
  }, []);
  useEffect(() => { loadMemory(memoryDir, memoryVersion); }, [loadMemory, memoryDir, memoryVersion, activeInstall]);

  // 探测出新方案时，把用户的选择夹回有效区间；越界（换目录、换机器）就回到「自动」。
  // 0 是自动，不是一个越界值，所以原样保留。
  useEffect(() => {
    if (!plan) return;
    setMemMb(prev => (prev === 0 || (prev >= plan.min_mb && prev <= plan.ceiling_mb) ? prev : 0));
  }, [plan]);

  const knownTarget = runTarget?.minecraftDir === dir.trim() ? runTarget : null;
  const artifactId = knownTarget?.artifactId;
  const installedVersion = knownTarget?.install?.versionId ?? knownTarget?.installedVersionId ?? '';
  // 滑块的上下界：下界是推荐区间的最小值，上界用硬件上限（越过推荐的 max 只是浪费，
  // 但不禁止 —— 有人宁可多给）。拿不到推荐时退回一个保守默认，滑块仍然可用。
  const lo = plan?.min_mb ?? 2048;
  const hi = Math.max(plan?.ceiling_mb ?? 16384, lo + 512);
  // 滑块显示的是「当前会用多少」：自动时就是后端推荐值。
  const autoMem = !plan || memMb === 0;
  const xmx = plan ? memMb || plan.recommended_mb : 0;
  const launchTasks = tasks.filter(t => t.packId === packId && (t.type.includes('launch') || t.type.includes('install'))).slice(0, 5);
  const canInstallByVersion = !!knownTarget?.mcVersion;
  const pendingInstall = knownTarget?.installPending === true;
  const recoverTask = knownTarget?.recoverInstallTaskId;
  const canInstall = !activeInstall && !resolving && !resolveError && !!dir.trim() && knownTarget?.launcherReady === true && (pendingInstall ? !!recoverTask : !!artifactId || canInstallByVersion);
  const canLaunch = !activeInstall && !pendingInstall && !resolving && !resolveError && !!installedVersion && !!username.trim() && knownTarget?.launcherReady === true;
  const buildArtifact = artifactId && !installedVersion ? artifactId : undefined;
  const canUpdatePack = !!artifactId && !pendingInstall && !!installedVersion && knownTarget?.install?.packId === packId;
  const sourceLabel = buildArtifact ? '使用该项目构建的整合包'
    : canInstallByVersion ? `按项目配置安装 Minecraft ${knownTarget?.mcVersion}${knownTarget?.loaderVersion ? ` · ${knownTarget.loader} ${knownTarget.loaderVersion}` : ''}` : '';

  const doInstall = async (updatePack = false) => {
    if (!canInstall || submitLock.current) return;
    if (updatePack && (!canUpdatePack || !window.confirm(
      `将最新构建安装到 ${dir.trim()}？\n同名文件会被替换，已撤销的配方和物品标签也会从游戏中移除。请先退出游戏。`
    ))) return;
    submitLock.current = true;
    setBusy(true); setError(null); setSessionConflict(false);
    try {
      let selectedArtifact = buildArtifact;
      if (updatePack) {
        // Another tab can finish a build while this panel stays open.
        const latest = await fetchRunTarget(packId, dir.trim());
        if (latest.minecraftDir !== dir.trim() || latest.install?.packId !== packId ||
            latest.installPending || !latest.artifactId || !latest.launcherReady) {
          resolve(dir.trim());
          throw new Error('安装目标已变化，请核对当前目录和安装状态后重试。');
        }
        selectedArtifact = latest.artifactId;
      }
      const task = recoverTask ? await recoverLauncherInstall(recoverTask) : await installLauncher(selectedArtifact
          ? {artifactId: selectedArtifact, minecraftDir: dir.trim(), packId}
          : {
            version: knownTarget?.mcVersion ?? '',
            loader: knownTarget?.loader ?? '',
            loaderVersion: knownTarget?.loaderVersion ?? '',
            minecraftDir: dir.trim(), packId,
          });
      patch({dock: '1', dtab: 'log', task: task.taskId});
      refresh();
    } catch (e) {
      setError(e instanceof Error ? e.message : String(e));
      if (e instanceof ApiError) {
        if (e.code === 'launcher_install_recovery_required') resolve(dir.trim());
        if (e.code === 'run_session_recovery_required' || e.code === 'launcher_instance_running') setSessionConflict(true);
      }
    } finally { submitLock.current = false; setBusy(false); }
  };

  const doLaunch = async (aiDebug = false) => {
    if (!canLaunch || submitLock.current) return;
    submitLock.current = true;
    setBusy(true); setError(null); setSessionConflict(false);
    try {
      localStorage.setItem('web3.username', username.trim());
      localStorage.setItem('web3.memMb', String(memMb));
      // 自动（memMb === 0）时不带 xmx_mb：初始堆、最大堆、G1 调优全部由后端一次算齐，
      // 前端只负责展示。用户在滑块上改了值才以显式参数覆盖。
      const task = await launchLauncher({
        username: username.trim(), minecraftDir: dir.trim(), packId,
        xmxMb: autoMem ? undefined : memMb, aiDebug,
      });
      // B5：点运行后焦点直接落到「运行栏」，那是整场游戏输出的地方；
      // 停在「任务日志」页签只会看到一条几百毫秒就结束的启动任务。
      patch({dock: '1', dtab: 'run', task: task.taskId});
      refresh();
    } catch (e) {
      setError(e instanceof Error ? e.message : String(e));
      if (e instanceof ApiError) {
        if (e.code === 'launcher_install_recovery_required') resolve(dir.trim());
        if (e.code === 'run_session_recovery_required' || e.code === 'launcher_instance_running') setSessionConflict(true);
      }
    } finally { submitLock.current = false; setBusy(false); }
  };

  const confirmLaunchSetup = async () => {
    if (!onboarding || !canLaunch || confirming) return;
    setConfirming(true); setError(null);
    try {
      await onboarding.ack('launcherReady');
    } catch (e) {
      setError(e instanceof Error ? e.message : String(e));
    } finally { setConfirming(false); }
  };

  const dirHint = resolving
    ? '正在解析游戏目录…'
    : resolveError
      ? `解析失败：${resolveError}`
      : !knownTarget && dir.trim()
        ? '按回车或选定目录后检查游戏文件'
        : pendingInstall
          ? '上次安装尚未完成'
        : installedVersion
        ? (runTarget?.source === 'project'
          ? `本项目实例已装 ${installedVersion}，可直接启动`
          : `已装 ${installedVersion}`)
        : dir.trim()
          ? (sourceLabel ? `该目录还没装过 —— 点「安装游戏文件」${sourceLabel}` : '该目录还没有本包的安装记录')
          : '请选择或填写游戏目录';

  return (
    <>
      <div className="tp-head"><span>运行</span></div>
      <div className="tp-body">
      <div className="p-section">
        <div className="p-title">游戏目录</div>
        <div className="p-row">
        <input className="p-input" aria-label="游戏目录" style={{flex: 1, minWidth: 0}} value={dir} placeholder="游戏目录"
          onKeyDown={e => { if (e.key === 'Enter') e.currentTarget.blur(); }}
          onChange={e => { changedDirectory.current = true; setDir(e.target.value); }}
          onBlur={() => {
            const t = dir.trim();
            if (changedDirectory.current) {
              if (t === probeDir) resolve(t); else setProbeDir(t);
            }
          }}/>
          <button type="button" className="p-btn" onClick={() => setPicking(true)}>浏览…</button>
        </div>
        <div className="p-row">
          <span className="dot" style={{background: installedVersion ? 'var(--mc-success)' : resolveError ? 'var(--mc-fail)' : 'var(--mc-muted)'}}/>
          <span className="grow sub" style={{overflowWrap: 'anywhere'}}>{dirHint}</span>
          {resolveError && (
            <button type="button" className="p-btn" onClick={() => resolve(changedDirectory.current ? dir.trim() : undefined)}>重试</button>
          )}
        </div>
        {runTarget && runTarget.launcherReady === false && (
          <div className="p-empty">
            启动器不可用，请安装或更新 mPackLauncher。
          </div>
        )}
        {error && <div className="p-empty" role="alert" style={{overflowWrap: 'anywhere'}}>{error}</div>}
        {sessionConflict && <button type="button" className="p-btn"
          onClick={() => patch({dock: '1', dtab: 'run'})}>查看运行会话</button>}
      </div>

      <div className="p-section">
        <div className="p-title">启动配置</div>
        <div className="p-row">
          <label className="sub" htmlFor="run-player-name" style={{width: 76}}>本机玩家名</label>
          <input id="run-player-name" className="p-input" style={{flex: 1, minWidth: 0}} value={username} onChange={e => setUsername(e.target.value)}/>
        </div>
        {plan ? <>
          <div className="p-row">
            <label className="sub" htmlFor="run-memory" style={{width: 44}}>内存</label>
            <input id="run-memory" type="range" style={{flex: 1, minWidth: 0}} min={lo} max={hi} step={512}
              value={xmx} onChange={e => setMemMb(Number(e.target.value))}/>
            <span className="sub" style={{width: 92, textAlign: 'right'}}>
              {autoMem ? `自动 ${fmtMb(xmx)}` : fmtMb(xmx)}
            </span>
          </div>
          {!autoMem && (
            <div className="p-row">
              <button type="button" className="p-btn" style={{marginLeft: 48}}
                onClick={() => setMemMb(0)}>恢复自动（{fmtMb(plan.recommended_mb)}）</button>
            </div>
          )}
          <div className="p-row">
            <span className="sub grow">{`推荐 ${fmtMb(plan.recommended_mb)}｜区间 ${fmtMb(plan.min_mb)}–${fmtMb(plan.max_mb)}｜本机上限 ${fmtMb(plan.ceiling_mb)}`}</span>
          </div>
        </> : <div className="p-row">
          <span className="sub grow">{memoryState === 'error' ? '无法读取内存建议。启动时自动分配。'
            : memoryState === 'loading' ? '正在读取内存建议…' : '内存自动分配'}</span>
          {memoryState === 'error' && <button type="button" className="p-btn"
            onClick={() => loadMemory(memoryDir, memoryVersion)}>重试内存检测</button>}
        </div>}
        <div style={{display: 'flex', flexWrap: 'wrap', gap: 4}}>
          <button type="button" className="p-btn" disabled={!canInstall || busy} onClick={() => void doInstall()}
            title={sourceLabel}>{recoverTask ? '恢复安装' : installedVersion ? '按项目配置安装游戏文件' : '安装游戏文件'}</button>
          {canUpdatePack && <button type="button" className="p-btn" disabled={!canInstall || busy}
            onClick={() => void doInstall(true)}>安装最新构建</button>}
          <button type="button" className="p-btn primary" disabled={!canLaunch || busy}
            onClick={() => void doLaunch()}>▶ 启动 Minecraft</button>
          {runTarget?.loader === 'neoforge' && runTarget.mcVersion === '1.21.1' && (
            <button type="button" className="p-btn" disabled={!canLaunch || !installedVersion.startsWith('neoforge-21.1.') || busy}
              onClick={() => void doLaunch(true)}>AI 调试启动</button>
          )}
        </div>
        {onboarding?.steps?.launcherReady === false && canLaunch && (
          <button type="button" className="p-btn" disabled={confirming} onClick={() => void confirmLaunchSetup()}>
            确认启动配置
          </button>
        )}
      </div>

      <div className="p-section">
        <div className="p-title">本包运行任务 <span className="count">{launchTasks.length}</span></div>
        {launchTasks.map(t => (
          <div key={t.id} className="p-row">
            <span className="dot" style={{background: t.status === 'success' ? 'var(--mc-success)' : t.status === 'failed' ? 'var(--mc-fail)' : 'var(--mc-orange)'}}/>
            <span className="grow sub">{t.title || t.type}</span>
            <button type="button" className="p-btn" onClick={() => patch({dock: '1', dtab: 'log', task: t.id})}>查看日志</button>
          </div>
        ))}
        {launchTasks.length === 0 && <div className="p-empty">还没有安装/启动任务。</div>}
      </div>
      </div>
      {picking && <DirectoryPicker title="选择游戏目录" onClose={() => setPicking(false)}
        onPick={path => {
          changedDirectory.current = true;
          setDir(path); setError(null); setPicking(false);
          if (path === probeDir) resolve(path); else setProbeDir(path);
        }}/>}
    </>
  );
}

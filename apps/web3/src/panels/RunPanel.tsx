import {useCallback, useEffect, useRef, useState} from 'react';
import {
  fetchMemoryPlan, fetchRunTarget, installLauncher, launchLauncher, listLauncherInstalls,
  type LauncherInstall, type MemoryPlan, type PackRunTarget,
} from '../api/launcher';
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
  const [installs, setInstalls] = useState<{dir: string; rows: LauncherInstall[]} | null>(null);
  const [artifactId, setArtifactId] = useState('');
  const [runTarget, setRunTarget] = useState<PackRunTarget | null>(null);
  // 解析失败必须可见、可重试 —— 永远停在「正在解析」是最糟的状态：用户既不知道
  // 出了什么事，也没有任何按钮能动（2026-10-06 实测就是这个问题）。
  const [resolving, setResolving] = useState(true);
  const [resolveError, setResolveError] = useState<string | null>(null);
  const [error, setError] = useState<string | null>(null);
  const [busy, setBusy] = useState(false);
  const submitLock = useRef(false);
  const targetRequest = useRef(0);
  const installsRequest = useRef(0);
  const activeInstall = tasks.some(t => t.packId === packId && t.type === 'launcher_install' && (t.status === 'queued' || t.status === 'running'));

  // 打开面板/切包时解析一次运行目标：目录、安装记录、可装产物、内核状态一次拿齐。
  const resolve = useCallback(() => {
    if (!packId) return;
    const request = ++targetRequest.current;
    setResolving(true); setResolveError(null);
    fetchRunTarget(packId).then(t => {
      if (request !== targetRequest.current) return;
      setRunTarget(t);
      setDir(prev => (prev.trim() && prev.trim() !== t.minecraftDir ? prev : t.minecraftDir));
      setProbeDir(prev => (prev && prev !== t.minecraftDir ? prev : t.minecraftDir));
      setArtifactId(t.artifactId ?? '');
    }).catch((e: unknown) => {
      if (request === targetRequest.current) setResolveError(e instanceof Error ? e.message : String(e));
    }).finally(() => { if (request === targetRequest.current) setResolving(false); });
  }, [packId]);
  useEffect(() => { if (!activeInstall) resolve(); }, [resolve, activeInstall]);

  const load = useCallback((target: string) => {
    const t = target.trim();
    const request = ++installsRequest.current;
    if (!t) { setInstalls(null); setPlan(null); return; }
    listLauncherInstalls(packId, t).then(rows => {
      if (request === installsRequest.current) setInstalls({dir: t, rows});
    }).catch(() => { if (request === installsRequest.current) setInstalls(null); });
    fetchMemoryPlan(t).then(p => { if (request === installsRequest.current) setPlan(p); })
      .catch(() => { if (request === installsRequest.current) setPlan(null); });
  }, [packId]);
  useEffect(() => { if (!activeInstall) load(probeDir); }, [load, probeDir, activeInstall]);

  // 探测出新方案时，把用户的选择夹回有效区间；越界（换目录、换机器）就回到「自动」。
  // 0 是自动，不是一个越界值，所以原样保留。
  useEffect(() => {
    if (!plan) return;
    setMemMb(prev => (prev === 0 || (prev >= plan.min_mb && prev <= plan.ceiling_mb) ? prev : 0));
  }, [plan]);

  const installed = installs?.dir === dir.trim() ? installs.rows[0] : undefined;
  // 滑块的上下界：下界是推荐区间的最小值，上界用硬件上限（越过推荐的 max 只是浪费，
  // 但不禁止 —— 有人宁可多给）。拿不到推荐时退回一个保守默认，滑块仍然可用。
  const lo = plan?.min_mb ?? 2048;
  const hi = Math.max(plan?.ceiling_mb ?? 16384, lo + 512);
  // 滑块显示的是「当前会用多少」：自动时就是后端推荐值。
  const autoMem = memMb === 0;
  const xmx = memMb || plan?.recommended_mb || 8192;
  const launchTasks = tasks.filter(t => t.packId === packId && (t.type.includes('launch') || t.type.includes('install'))).slice(0, 5);
  // 已装版本：库里的安装记录优先，退回实例目录里实际装出来的版本目录
  // （项目实例是用户在外面装好的，库里没有记录，但 versions/ 里就是有）。
  const installedVersion = installed?.versionId || (runTarget?.minecraftDir === dir.trim() ? runTarget.install?.versionId || runTarget.installedVersionId : '') || '';
  // 可装的三条路：已有版本目录 → 修复/补齐；否则该包的 mrpack 产物；否则按包自身
  // mc/loader 从零装（最后手段 —— 会真下载，目录已有实例时不该走到这里）。
  const canInstallByVersion = !!runTarget?.mcVersion && runTarget.launcherReady !== false;
  const canInstall = !activeInstall && !resolving && !!dir.trim() && runTarget?.launcherReady === true && (!!artifactId || canInstallByVersion);
  const canLaunch = !activeInstall && !resolving && !!installedVersion && !!username.trim() && runTarget?.launcherReady === true;
  const sourceLabel = installedVersion ? `按已装版本 ${installedVersion} 修复/补齐`
    : artifactId ? '用本包构建的 mrpack 安装'
      : canInstallByVersion ? `按包版本安装（${runTarget?.mcVersion} · ${runTarget?.loader ?? ''}）` : '';

  const doInstall = async () => {
    if (!canInstall || submitLock.current) return;
    submitLock.current = true;
    setBusy(true); setError(null);
    try {
      const task = await installLauncher(artifactId && !installedVersion
          ? {artifactId, minecraftDir: dir.trim(), packId}
          : {
            version: runTarget?.mcVersion ?? '',
            loader: runTarget?.loader ?? '',
            loaderVersion: runTarget?.loaderVersion ?? '',
            minecraftDir: dir.trim(), packId,
          });
      patch({dock: '1', dtab: 'log', task: task.taskId});
      refresh();
    } catch (e) {
      setError(e instanceof Error ? e.message : String(e));
    } finally { submitLock.current = false; setBusy(false); }
  };

  const doLaunch = async (aiDebug = false) => {
    if (!canLaunch || submitLock.current) return;
    submitLock.current = true;
    setBusy(true); setError(null);
    try {
      localStorage.setItem('web3.username', username.trim());
      localStorage.setItem('web3.memMb', String(memMb));
      // 自动（memMb === 0）时不带 xmx_mb：初始堆、最大堆、G1 调优全部由后端一次算齐，
      // 前端只负责展示。用户在滑块上改了值才以显式参数覆盖。
      const task = await launchLauncher({
        username: username.trim(), minecraftDir: dir.trim(), packId,
        xmxMb: memMb > 0 ? memMb : undefined, aiDebug,
      });
      // B5：点运行后焦点直接落到「运行栏」，那是整场游戏输出的地方；
      // 停在「任务日志」页签只会看到一条几百毫秒就结束的启动任务。
      patch({dock: '1', dtab: 'run', task: task.taskId});
      refresh();
    } catch (e) {
      setError(e instanceof Error ? e.message : String(e));
    } finally { submitLock.current = false; setBusy(false); }
  };

  const dirHint = resolving
    ? '正在解析游戏目录…'
    : resolveError
      ? `解析失败：${resolveError}`
      : installedVersion
        ? (runTarget?.source === 'project'
          ? `本项目实例已装 ${installedVersion}，可直接启动`
          : `已装 ${installedVersion}`)
        : dir.trim()
          ? (sourceLabel ? `该目录还没装过 —— 点「安装游戏文件」${sourceLabel}` : '该目录还没有本包的安装记录')
          : '请填写游戏目录';

  return (
    <>
      <div className="tp-head"><span>运行</span></div>
      <div className="tp-body">
      <div className="p-section">
        <div className="p-title">游戏目录</div>
        <input className="p-input" style={{width: '100%'}} value={dir} placeholder="正在解析游戏目录…"
          onChange={e => setDir(e.target.value)}
          onBlur={() => {
            const t = dir.trim();
            // 目录没变时 state 不会触发 effect，这里补一次探测（装完新模组想重算就是这条）。
            if (t === probeDir) load(t); else setProbeDir(t);
          }}/>
        <div className="p-row">
          <span className="dot" style={{background: installedVersion ? 'var(--mc-success)' : resolveError ? 'var(--mc-fail)' : 'var(--mc-muted)'}}/>
          <span className="grow sub">{dirHint}</span>
          {resolveError && (
            <button type="button" className="p-btn" onClick={() => resolve()}>重试</button>
          )}
        </div>
        {runTarget && runTarget.launcherReady === false && (
          <div className="p-empty">
            启动器不可用，请安装或更新 mPackLauncher。
          </div>
        )}
        {error && <div className="p-empty">{error}</div>}
      </div>

      <div className="p-section">
        <div className="p-title">启动配置</div>
        <div className="p-row">
          <span className="sub" style={{width: 44}}>用户名</span>
          <input className="p-input" style={{flex: 1, minWidth: 0}} value={username} onChange={e => setUsername(e.target.value)}/>
        </div>
        <div className="p-row">
          <span className="sub" style={{width: 44}}>内存</span>
          <input type="range" style={{flex: 1, minWidth: 0}} min={lo} max={hi} step={512}
            value={xmx} disabled={!plan} onChange={e => setMemMb(Number(e.target.value))}/>
          <span className="sub" style={{width: 92, textAlign: 'right'}}>
            {autoMem ? `自动 ${fmtMb(xmx)}` : fmtMb(xmx)}
          </span>
        </div>
        {!autoMem && (
          <div className="p-row">
            <button type="button" className="p-btn" style={{marginLeft: 48}}
              onClick={() => setMemMb(0)}>恢复自动（{fmtMb(plan?.recommended_mb ?? 0)}）</button>
          </div>
        )}
        <div className="p-row">
          <span className="sub grow">
            {plan
              ? `推荐 ${fmtMb(plan.recommended_mb)}｜区间 ${fmtMb(plan.min_mb)}–${fmtMb(plan.max_mb)}｜本机上限 ${fmtMb(plan.ceiling_mb)}`
              : '解析出游戏目录后，按该实例的模组数与本机内存自动给出区间'}
          </span>
        </div>
        {plan && (
          <div className="p-row">
            <span className="sub grow">
              {`${plan.mod_count} 个模组｜初始堆 ${fmtMb(plan.xms_mb)}｜G1 调优 ${plan.jvm_args.length} 项`}
            </span>
          </div>
        )}
        {plan?.notes.map(n => <div key={n} className="p-empty">{n}</div>)}
        <div style={{display: 'flex', gap: 4}}>
          <button type="button" className="p-btn" disabled={!canInstall || busy} onClick={() => void doInstall()}
            title={sourceLabel}>{installedVersion ? '安装/修复游戏文件' : '安装游戏文件'}</button>
          <button type="button" className="p-btn primary" disabled={!canLaunch || busy}
            onClick={() => void doLaunch()}>▶ 启动 Minecraft</button>
          {runTarget?.loader === 'neoforge' && runTarget.mcVersion === '1.21.1' && (
            <button type="button" className="p-btn" disabled={!canLaunch || busy}
              onClick={() => void doLaunch(true)}>AI 调试启动</button>
          )}
        </div>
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
    </>
  );
}

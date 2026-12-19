import {useCallback, useEffect, useRef, useState} from 'react';
import {
  buildPack, createVersion, listArtifacts, listDeliveryChecks, listReleases, listVersions, pollRelease, publishPack, retryRelease, runDeliveryChecks,
  publicationTarget, type Artifact, type DeliveryCheck, type PackVersion, type Release,
} from '../api/releases';
import {listExportDirs, registerExportDir, type ExportDir} from '../api/fs';
import {registerExistingImportOverrides} from '../api/imports';
import {usePackSummary} from '../app/PackSummaryState';
import {useCatalog} from '../app/CatalogState';
import {useUrlState} from '../app/url';
import {Icon} from '../ui/Icon';
import {DirectoryPicker} from '../ui/DirectoryPicker';

/* 构建面板（版本/构建语义 + 四个构建动作）：
   注意口径：这里没有 Git —— 后端不存在任何 git 集成，「分支图标」是早期
   设计稿的说法（2026-10-04 用户反馈「有 Git 跟踪但不能提交」源于此）。
   流程涵盖版本登记、.mrpack 构建、交付检查及 Modrinth 发布。
   顶部四个动作 = 这个工具真正要产出的东西 ——
     1 构建发布包      走包内权威清单装配 .mrpack（正式产物）
     2 检查包是否存在异常 把真实信号（冲突 / 健康 / 目录 / 版本 / 任务书）落成交付检查
     3 生成一键导入文件  调试用，钉在一个 draft 版本上，随时可重复生成
     4 工作台内容重建   重建物品目录（原在索引态工具栏最右侧，见「重排目录」反馈）
   下面几段是状态回读：版本、产物、交付检查、发布记录。

   闸门口径：有 error 级待解决冲突时禁用登记与构建，比后端 assertPackBuildable 取严。
   产物必须落在一个已批准（带 .mpackstation-export 标记）的目录里，所以先选目录。 */

const DIR_KEY = 'web3.exportDir';

function detailText(raw: string): string {
  if (!raw) return '';
  try {
    const v = JSON.parse(raw) as {message?: string};
    return typeof v?.message === 'string' ? v.message : raw;
  } catch { return raw; }
}

export function BuildPanel() {
  const {packId} = useUrlState();
  const {refresh, pendingConflicts, health} = usePackSummary();
  const {status: catalogStatus, rebuild} = useCatalog();
  const [versions, setVersions] = useState<PackVersion[]>([]);
  const [artifacts, setArtifacts] = useState<Artifact[]>([]);
  const [artifactState, setArtifactState] = useState<'loading' | 'ready' | 'error'>('loading');
  const artifactRequest = useRef(0);
  const [releases, setReleases] = useState<Release[]>([]);
  const [releaseState, setReleaseState] = useState<'loading' | 'ready' | 'error'>('loading');
  const releaseRequest = useRef(0);
  const [checks, setChecks] = useState<DeliveryCheck[] | null>(null);
  const [version, setVersion] = useState('');
  const [selectedVersion, setSelectedVersion] = useState<PackVersion | null>(null);
  const [publishArtifactId, setPublishArtifactId] = useState('');
  const [modrinthProject, setModrinthProject] = useState('');
  const [originalArchive, setOriginalArchive] = useState('');
  const [dirs, setDirs] = useState<ExportDir[]>([]);
  const [dirName, setDirName] = useState<string>(() => localStorage.getItem(DIR_KEY) ?? '');
  const [picking, setPicking] = useState(false);
  const [busy, setBusy] = useState<string | null>(null);
  const [msg, setMsg] = useState<string | null>(null);
  const [error, setError] = useState<string | null>(null);

  const loadReleases = useCallback(() => {
    if (!packId) return;
    const request = ++releaseRequest.current;
    setReleaseState('loading');
    listReleases(packId).then(rows => {
      if (releaseRequest.current !== request) return;
      setReleases(rows);
      setReleaseState('ready');
    }).catch(() => {
      if (releaseRequest.current === request) setReleaseState('error');
    });
  }, [packId]);

  const loadArtifacts = useCallback(() => {
    if (!packId) return;
    const request = ++artifactRequest.current;
    setArtifactState('loading');
    listArtifacts(packId).then(rows => {
      if (artifactRequest.current !== request) return;
      setArtifacts(rows);
      setArtifactState('ready');
    }).catch(() => {
      if (artifactRequest.current === request) setArtifactState('error');
    });
  }, [packId]);

  const load = useCallback(() => {
    if (!packId) return;
    listVersions(packId).then(setVersions).catch(e => setError(String(e)));
    loadArtifacts();
    loadReleases();
    listExportDirs().then(list => {
      setDirs(list);
      setDirName(cur => list.some(d => d.name === cur) ? cur : (list[0]?.name ?? ''));
    }).catch(() => setDirs([]));
  }, [packId, loadArtifacts, loadReleases]);
  useEffect(load, [load]);
  useEffect(() => { setOriginalArchive(''); }, [packId]);
  useEffect(() => { if (dirName) localStorage.setItem(DIR_KEY, dirName); }, [dirName]);

  const target = versions.find(v => v.id === selectedVersion?.id) ?? versions.find(v => v.channel === 'release') ?? versions[0];
  const targetId = target?.id;
  const [checkRefresh, setCheckRefresh] = useState(0);
  const conflictCount = pendingConflicts.length;
  const catalogRevision = catalogStatus?.sourceRevision;
  useEffect(() => {
    if (!packId || !targetId) {
      setChecks(null);
      return;
    }
    let current = true;
    setChecks(null);
    listDeliveryChecks(packId, targetId).then(result => {
      if (current) setChecks(result.items);
    }).catch(() => {
      if (current) setChecks([]);
    });
    return () => { current = false; };
  }, [packId, targetId, checkRefresh, conflictCount, catalogRevision]);

  if (!packId) return null;
  const errorConflicts = pendingConflicts.filter(c => c.severity === 'error').length;
  const gated = errorConflicts > 0;
  /* 构建的版本：优先选中的，否则第一个正式版，再否则任意一个。 */
  const uploadable = artifacts.filter(a => a.status === 'ready' && a.kind === 'mrpack' && a.packVersionId === target?.id && target?.channel === 'release');
  const upload = uploadable.find(a => a.id === publishArtifactId)
    ?? uploadable.find(a => a.latestBuild)
    ?? (uploadable.length === 1 ? uploadable[0] : undefined);
  const releaseRows = releases.map(release => ({release, destination: publicationTarget(release)}));
  const existingRelease = releaseRows.find(({release, destination}) =>
    release.provider === 'modrinth' && release.status !== 'pending' && destination &&
    destination.versionId === target?.version &&
    [destination.projectId, destination.submittedProjectId].includes(modrinthProject.trim()));
  const canPublish = !busy && artifactState === 'ready' && !!upload &&
    releaseState === 'ready' && !existingRelease && !!modrinthProject.trim();

  /* 四个动作各自需要的前置条件不同：只有产物落盘才需要目录，只有产物才需要版本；
     检查与重建不写文件，不该被目录卡住。 */
  const guard = (need: {version?: boolean; dir?: boolean}) => {
    if (need.dir && !dirName) return '先选一个导出目录（产物要落在一个已批准的本机目录里）。';
    if (need.version && !target) return '先登记一个版本 —— 构建产物必须挂在某个版本上。';
    if (gated) return `有 ${errorConflicts} 条 error 级冲突未解决，构建已禁用。`;
    return null;
  };

  const addVersion = async () => {
    if (!version.trim() || gated) return;
    await createVersion(packId, {version: version.trim(), channel: 'release'});
    setVersion('');
    load();
    refresh();
  };

  const doBuildRelease = async () => {
    const stop = guard({version: true, dir: true});
    if (stop) { setError(stop); return; }
    setBusy('release'); setError(null); setMsg(null);
    try {
      const r = await buildPack(packId, {packVersionId: target!.id, exportDirName: dirName});
      setPublishArtifactId(r.artifact.id);
      setMsg(`发布包已生成：${r.artifact.fileName}（${Math.max(1, Math.round(r.artifact.sizeBytes / 1024))} KB，${r.artifact.kind}）`);
      load(); refresh(); setCheckRefresh(value => value + 1);
    } catch (e) { setError(e instanceof Error ? e.message : String(e)); } finally { setBusy(null); }
  };

  const doBuildDebug = async () => {
    const stop = guard({dir: true});
    if (stop) { setError(stop); return; }
    setBusy('debug'); setError(null); setMsg(null);
    try {
      /* 调试包钉在一个 draft 版本上：不占用正式版本号，随时可重复生成。 */
      let v = versions.find(x => x.channel === 'draft') ?? null;
      if (!v) {
        v = await createVersion(packId, {version: `${version.trim() || '0.0.0'}-debug`, channel: 'draft', changelog: '调试用一键导入包'});
      }
      const r = await buildPack(packId, {packVersionId: v.id, exportDirName: dirName});
      setMsg(`一键导入文件已生成：${r.artifact.fileName}（${Math.max(1, Math.round(r.artifact.sizeBytes / 1024))} KB）—— 直接拖进启动器即可导入。`);
      load(); refresh(); setCheckRefresh(value => value + 1);
    } catch (e) { setError(e instanceof Error ? e.message : String(e)); } finally { setBusy(null); }
  };

  /* 检查包是否存在异常：读真实信号（冲突 / 健康 / 目录新鲜度 / 版本 / 任务书），
     组装成后端认得的那几种交付检查后落库 —— 结论可回读，不是一次性的 toast。 */
  const doCheck = async () => {
    /* 检查不写产物、也不该被闸门挡住 —— 它正是用来把「有多少条 error」算清楚的手段。 */
    if (!target) { setError('先登记一个版本 —— 检查结论要挂在一个版本上。'); return; }
    setBusy('check'); setError(null); setMsg(null);
    try {
      const r = await runDeliveryChecks(packId, {packVersionId: target.id});
      const bad = r.items.filter(c => c.status === 'blocked').length;
      setChecks(r.items);
      setMsg(bad > 0 ? `检查完成：${bad} 项阻断，先处理再构建。` : '检查完成：没有阻断项。');
    } catch (e) { setError(e instanceof Error ? e.message : String(e)); } finally { setBusy(null); }
  };

  const updateRelease = async (action: () => Promise<Release>) => {
    setBusy('publish'); setError(null); setMsg(null);
    try {
      const result = await action();
      setMsg(result.status === 'succeeded' ? 'Modrinth 已确认发布。'
        : result.status === 'failed' ? '发布失败，请查看发布记录。' : '等待 Modrinth 确认，稍后可核对结果。');
    } catch (e) {
      setError(e instanceof Error ? e.message : String(e));
    } finally {
      loadReleases();
      setBusy(null);
    }
  };

  const publishToModrinth = () => {
    if (!target || !upload || !canPublish) return;
    void updateRelease(() => publishPack(packId, 'modrinth', {
      artifactId: upload.id,
      packVersionId: target.id,
      projectId: modrinthProject.trim(),
      versionId: target.version,
      idempotencyKey: crypto.randomUUID(),
    }));
  };

  const registerOriginalFiles = async () => {
    const archive = originalArchive.trim().replace(/^"(.*)"$/, '$1');
    if (!archive) return;
    setBusy('import-files'); setError(null); setMsg(null);
    try {
      const result = await registerExistingImportOverrides(packId, archive);
      setMsg(`补登记 ${result.registered} 项，已有 ${result.unchanged} 项，未匹配 ${result.unmatched} 项。${result.unverifiedVariants
        ? ` 另有 ${result.unverifiedVariants} 项归档独有文件无法确认来源，已跳过。` : ''}`);
      setCheckRefresh(value => value + 1);
      refresh();
    } catch (e) {
      setError(e instanceof Error ? e.message : String(e));
    } finally {
      setBusy(null);
    }
  };

  const doRebuildCatalog = async () => {
    setBusy('catalog'); setError(null); setMsg(null);
    try {
      await rebuild();
      setMsg('已触发目录重建，进度见底部任务；完成后物品与配方立刻可用。');
    } catch (e) { setError(e instanceof Error ? e.message : String(e)); } finally { setBusy(null); }
  };

  return (
    <>
      <div className="tp-head"><span>构建</span></div>
      <div className="tp-body">
        <div className="p-section">
          <div className="p-title">产物目录</div>
          <div className="p-row">
            <span className="dot" style={{background: dirName ? 'var(--mc-success)' : 'var(--mc-orange)'}}/>
            <select className="p-input" style={{flex: 1, minWidth: 0}} value={dirName}
              onChange={e => setDirName(e.target.value)} title="构建产物写到哪个本机目录">
              {dirs.length === 0 && <option value="">还没有批准过的目录</option>}
              {dirs.map(d => <option key={d.name} value={d.name}>{d.name} · {d.directory}</option>)}
            </select>
            <button type="button" className="p-btn" onClick={() => setPicking(true)}>选…</button>
          </div>
          {dirs.length === 0 && <div className="p-empty">还没有导出目录。点「选…」挑一个本机目录，系统会在里面放一个标记文件再启用。</div>}
        </div>

        <div className="p-section">
          <div className="p-title">构建动作</div>
          <div className="build-actions">
            <button type="button" className="p-btn primary" disabled={!!busy}
              onClick={() => void doBuildRelease()}
              title="按包内权威清单装配 .mrpack 发布包">
              <Icon name="hammer" size={13}/> {busy === 'release' ? '构建中…' : '构建发布包'}
            </button>
            <button type="button" className="p-btn" disabled={!!busy}
              onClick={() => void doCheck()}
              title="核对当前版本的冲突、依赖、内容及打包文件">
              {busy === 'check' ? '检查中…' : '检查包是否存在异常'}
            </button>
            <button type="button" className="p-btn" disabled={!!busy}
              onClick={() => void doBuildDebug()}
              title="生成一个可直接拖进启动器的调试用整合包文件（钉在 draft 版本上，可重复生成）">
              {busy === 'debug' ? '生成中…' : '生成一键导入文件'}
            </button>
            <button type="button" className="p-btn" disabled={!!busy}
              onClick={() => void doRebuildCatalog()}
              title="重建物品/配方目录（原「重建目录」，已从索引工具栏挪到此处）">
              {busy === 'catalog' ? '重建中…' : '工作台内容重建'}
            </button>
          </div>
          <details>
            <summary className="p-btn">补登记原包文件</summary>
            <div className="p-row">
              <input className="p-input grow" aria-label="原整合包路径" placeholder="输入原 ZIP 或 MRPACK 的完整路径"
                value={originalArchive} onChange={e => setOriginalArchive(e.target.value)} disabled={!!busy}/>
              <button type="button" className="p-btn" disabled={!!busy || !originalArchive.trim()}
                onClick={() => void registerOriginalFiles()}>核对并登记</button>
            </div>
          </details>
          {error && <div className="p-empty">{error}</div>}
          {msg && <div className="p-empty" style={{color: 'var(--mc-success)'}}>{msg}</div>}
        </div>

        {/* D1：物品目录状态灯。原先叫「内容目录」挂在模组管理最底部 —— 名字像
            「装内容的目录」、位置也不对（它是构建产物，不是模组清单的一部分）。
            挪到构建面板、紧挨着「工作台内容重建」按钮，名称与成因一目了然。 */}
        <div className="p-section">
          <div className="p-title">物品目录</div>
          <div className="p-row">
            <span className="dot" style={{background: busy === 'catalog' || catalogStatus?.status === 'running'
              ? 'var(--mc-orange)' : catalogStatus?.status === 'failed' ? 'var(--mc-fail)'
                : catalogStatus?.stale ? 'var(--mc-orange)' : 'var(--mc-success)'}}/>
            <span className="grow sub">{busy === 'catalog' || catalogStatus?.status === 'running'
              ? '目录构建中…'
              : !catalogStatus
                ? '目录未构建'
                : (catalogStatus.stale || catalogStatus.status === 'failed' || catalogStatus.status === 'pending')
                  ? '需要重建 —— 点上方「工作台内容重建」'
                  : `目录已就绪（r${catalogStatus.builtRevision ?? 0}）`}</span>
          </div>
        </div>

        <div className="p-section">
          <div className="p-title">版本 <span className="count">{versions.length}</span></div>
          <div style={{display: 'flex', gap: 4}}>
            <input className="p-input" style={{flex: 1, minWidth: 0}} value={version} placeholder="新版本号，如 0.4.0"
              onChange={e => setVersion(e.target.value)}
              onKeyDown={e => { if (e.key === 'Enter') void addVersion().catch(e => setError(String(e))); }}/>
            <button type="button" className="p-btn primary" disabled={gated || !version.trim()}
              onClick={() => void addVersion().catch(e => setError(String(e)))}>登记</button>
          </div>
          {gated && <div className="p-empty">有 {errorConflicts} 条 error 级冲突未解决，构建闸门已禁用本段动作。</div>}
          {versions.map(v => (
            <div key={v.id} className={`p-row click${target?.id === v.id ? ' on' : ''}`}
              onClick={() => { setSelectedVersion(v); setPublishArtifactId(''); }} title="点击选中此版本进行构建">
              <span className="grow">{v.version}</span>
              <span className="sub">{v.channel}</span>
            </div>
          ))}
          {versions.length === 0 && !error && <div className="p-empty">还没有版本。登记一个版本后才会跑交付检查。</div>}
        </div>

        <div className="p-section">
          <div className="p-title">产物 <span className="count">{artifacts.length}</span></div>
          {artifacts.map(a => (
            <div key={a.id} className="p-row">
              <span className="dot" style={{background: a.status === 'ready' ? 'var(--mc-success)' : a.status === 'failed' ? 'var(--mc-fail)' : 'var(--mc-muted)'}}/>
              <span className="grow" title={a.fileName}>{a.fileName}</span>
              <span className="sub">{a.kind}</span>
              <span className="sub">{Math.max(1, Math.round(a.sizeBytes / 1024))} KB</span>
              {a.status === 'ready' && (
                <a className="p-btn" href={`/api/packs/${encodeURIComponent(packId)}/artifacts/${encodeURIComponent(a.id)}/download`} download>下载</a>
              )}
            </div>
          ))}
          {artifacts.length === 0 && <div className="p-empty">还没有产物。用上面的「构建发布包」生成一个。</div>}
        </div>

        <div className="p-section">
          <div className="p-title">交付检查 <span className="count">{checks?.length ?? 0}</span></div>
          {(checks ?? []).map((c, i) => (
            <div key={`${c.kind}-${i}`} className="p-row">
              <span className="dot" style={{background: c.status === 'passed' ? 'var(--mc-success)' : c.status === 'blocked' ? 'var(--mc-fail)' : 'var(--mc-orange)'}}/>
              <span className="grow">{detailText(c.detail) || c.kind}</span>
              <span className="sub">{c.kind} · {c.status === 'stale' ? '需要复查' : c.status}</span>
            </div>
          ))}
          {checks?.length === 0 && (
            <div className="p-empty">还没有检查记录。点「检查包是否存在异常」跑一次。</div>
          )}
        </div>

        <div className="p-section">
          <div className="p-title">Modrinth 发布</div>
          {artifactState === 'error' ? (
            <div className="p-row">
              <span className="grow" role="alert">未能读取构建文件。</span>
              <button type="button" className="p-btn" onClick={loadArtifacts}>重新读取文件</button>
            </div>
          ) : artifactState === 'loading' ? (
            <div className="sub">正在读取构建文件…</div>
          ) : uploadable.length > 0 ? (
            <>
              <div className="p-row">
                <select className="p-input grow" aria-label="发布产物" value={upload?.id ?? ''}
                  onChange={e => setPublishArtifactId(e.target.value)} disabled={!!busy}>
                  {!upload && <option value="" disabled>选择要发布的文件</option>}
                  {uploadable.map(a => <option key={a.id} value={a.id}>{a.fileName}{a.latestBuild ? '（最近构建）' : ''}</option>)}
                </select>
              </div>
              <div className="p-row">
                <input className="p-input grow" aria-label="Modrinth 项目" placeholder="Modrinth 项目 ID 或 slug"
                  value={modrinthProject} onChange={e => setModrinthProject(e.target.value)} disabled={!!busy}/>
                <button type="button" className="p-btn primary" disabled={!canPublish}
                  onClick={publishToModrinth}>发布 {target?.version}</button>
              </div>
              {existingRelease && <div className="sub">
                {existingRelease.release.status === 'succeeded' ? '该版本已发布。'
                  : existingRelease.release.status === 'publishing' ? '该版本正在等待确认，请在发布记录中核对结果。'
                  : '该版本已有发布记录，请从原记录重试。'}
              </div>}
            </>
          ) : <div className="p-empty">选择正式版本并构建发布包后，即可发布到 Modrinth。</div>}
        </div>

        <div className="p-section">
          <div className="p-title">发布记录 <span className="count">{releases.length}</span></div>
          {releaseState === 'error' && <div className="p-row">
            <span className="grow" role="alert">未能读取发布记录。</span>
            <button type="button" className="p-btn" onClick={loadReleases}>重新读取</button>
          </div>}
          {releaseState === 'loading' && <div className="sub">正在读取发布记录…</div>}
          {releaseRows.map(({release: r, destination}) => (
            <div key={r.id} className="p-row">
              <span className="grow" style={{overflowWrap:'anywhere'}}>
                {[r.provider === 'modrinth' ? 'Modrinth' : r.provider,
                  destination?.submittedProjectId || destination?.projectId,
                  destination?.versionId ?? versions.find(v => v.id === r.packVersionId)?.version,
                ].filter(Boolean).join(' · ')}
              </span>
              <span className="sub">{r.status === 'publishing' ? '待核对' : r.status === 'succeeded' ? '已发布'
                : r.status === 'failed' ? '失败' : '待提交'}{r.remoteId ? ` · ${r.remoteId}` : ''}</span>
              {r.provider === 'modrinth' && r.status === 'publishing' && (
                <button type="button" className="p-btn" disabled={!!busy || releaseState !== 'ready'}
                  onClick={() => void updateRelease(() => pollRelease(r.id))}>核对结果</button>
              )}
              {r.provider === 'modrinth' && r.status === 'failed' && (
                <button type="button" className="p-btn" disabled={!!busy || releaseState !== 'ready'}
                  onClick={() => void updateRelease(() => retryRelease(r.id, {}))}>重试</button>
              )}
            </div>
          ))}
          {releaseState === 'ready' && releases.length === 0 && (
            <div className="p-empty">还没有发布记录。</div>
          )}
        </div>

        {health && (
          <div className="p-section">
            <div className="p-title">闸门状态</div>
            <div className="p-row">
              <span className="dot" style={{background: health.healthy ? 'var(--mc-success)' : 'var(--mc-orange)'}}/>
              <span className="grow sub">{health.healthy ? '健康，可以构建' : `待处理：错误 ${health.pendingErrors} · 警告 ${health.pendingWarnings}`}</span>
            </div>
          </div>
        )}
      </div>

      {picking && (
        <DirectoryPicker title="选择产物目录" onClose={() => setPicking(false)}
          onPick={async path => {
            const name = path.split(/[\/]/).filter(Boolean).pop() || 'export';
            await registerExportDir(name, path);
            setDirName(name); setPicking(false); load();
          }}/>
      )}
    </>
  );
}

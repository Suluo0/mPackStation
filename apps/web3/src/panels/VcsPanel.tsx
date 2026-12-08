import {useCallback, useEffect, useRef, useState} from 'react';
import {commitVcs, getVcsHistory, getVcsStatus, initVcs, vcsCommitSchema, type VcsStatus} from '../api/vcs';
import {z} from 'zod';
import {useUrlState} from '../app/url';
import {Button} from '../ui/Button';
import {VcsDiffDialog} from './VcsDiffDialog';
import {useContextMenu} from '../ui/useContextMenu';
import {useCopyText} from '../ui/useCopyText';
import {VcsRestoreDialog} from './VcsRestoreDialog';
import {VcsConflictDialog} from './VcsConflictDialog';
import {VcsBackupDialog} from './VcsBackupDialog';
import {ReleasesPanel} from './ReleasesPanel';

/* 版本管理（B7，形态对标 IDEA）：
   页签一 = Commit 工具窗口（改动列表 + 勾选 + message + 提交）
   页签二 = Git Log 工具窗口（提交历史）
   页签三 = 包版本注册（旧入口收进同一工具窗口）

   只跟踪清单与自建内容；模组 = 依赖，不跟踪（.gitignore 里排除）。
   后端先把包状态物化成 pack-log.json / content/**.json，git 才有东西可跟踪 ——
   没有物化就没有可提交对象，这是 B7 的第一层。 */

const STATUS_TEXT: Record<string, string> = {
  '??': '未跟踪', 'M ': '已修改', ' M': '已修改', 'MM': '已修改',
  'A ': '新增', 'D ': '删除', ' D': '删除', 'R ': '重命名', 'AM': '新增',
};

function statusLabel(code: string): string {
  return STATUS_TEXT[code] ?? (code.trim() === '' ? '' : `变更 ${code.trim()}`);
}

type VersionTab = 'commit' | 'log' | 'releases';

export function VcsPanel({initialTab='commit'}:{initialTab?:VersionTab}={}) {
  const {packId} = useUrlState();
  const [tab, setTab] = useState<VersionTab>(initialTab);
  const [status, setStatus] = useState<VcsStatus | null>(null);
  const [commits, setCommits] = useState<z.infer<typeof vcsCommitSchema>[]>([]);
  const [selected, setSelected] = useState<Set<string>>(new Set());
  const [message, setMessage] = useState('');
  const [error, setError] = useState<string | null>(null);
  const [statusError, setStatusError] = useState<string | null>(null);
  const [logError, setLogError] = useState<string | null>(null);
  const [loading, setLoading] = useState(false);
  const [logLoading, setLogLoading] = useState(false);
  const [busy, setBusy] = useState(false);
  const [diffPath, setDiffPath] = useState<string | null>(null);
  const [restoreCommit, setRestoreCommit] = useState<{packId: string; hash: string} | null>(null);
  const [conflictPack, setConflictPack] = useState<string | null>(null);
  const [backupPack, setBackupPack] = useState<string | null>(null);
  const [notice, setNotice] = useState<string | null>(null);
  const busyRef = useRef(false);
  const scope = useRef({packId, generation: 0});
  if (scope.current.packId !== packId) scope.current = {packId, generation: scope.current.generation + 1};
  const statusSeq = useRef(0);
  const logSeq = useRef(0);
  const context = useContextMenu();
  const clipboard = useCopyText();

  const loadStatus = useCallback(() => {
    if (!packId) return;
    const generation = scope.current.generation, seq = ++statusSeq.current;
    const current = () => generation === scope.current.generation && seq === statusSeq.current;
    setLoading(true);
    getVcsStatus(packId)
      .then(s => {
        if (!current()) return;
        setStatus(s); setStatusError(s.error ?? null);
        setSelected(previous => new Set([...previous].filter(path => s.changes.some(change => change.path === path))));
      })
      .catch(e => { if (current()) setStatusError(e instanceof Error ? e.message : String(e)); })
      .finally(() => { if (current()) setLoading(false); });
  }, [packId]);

  const loadLog = useCallback(() => {
    if (!packId) return;
    const generation = scope.current.generation, seq = ++logSeq.current;
    const current = () => generation === scope.current.generation && seq === logSeq.current;
    setLogLoading(true);
    getVcsHistory(packId)
      .then(r => { if (current()) { setCommits(r.commits); setLogError(null); } })
      .catch(e => { if (current()) setLogError(e instanceof Error ? e.message : String(e)); })
      .finally(() => { if (current()) setLogLoading(false); });
  }, [packId]);

  useEffect(() => {
    setStatus(null); setCommits([]); setSelected(new Set()); setMessage('');
    setDiffPath(null); setRestoreCommit(null); setConflictPack(null); setBackupPack(null); setNotice(null);
    setError(null); setStatusError(null); setLogError(null); setLogLoading(false); setBusy(false); busyRef.current = false;
    if (initialTab !== 'releases') loadStatus();
    return () => { ++statusSeq.current; ++logSeq.current; ++scope.current.generation; };
  }, [loadStatus,initialTab]);
  useEffect(() => { if (tab === 'log') loadLog(); }, [tab, loadLog]);

  if (!packId) return null;

  const init = async () => {
    if (busyRef.current) return;
    const generation = scope.current.generation;
    busyRef.current = true; setBusy(true); setError(null);
    try {
      const result = await initVcs(packId);
      if (generation !== scope.current.generation) return;
      if (result.error) throw new Error(result.error);
      setStatus(result);
      loadStatus();
    } catch (e) {
      if (generation === scope.current.generation) setError(e instanceof Error ? e.message : String(e));
    } finally { if (generation === scope.current.generation) { busyRef.current = false; setBusy(false); } }
  };

  const commit = async () => {
    if (busyRef.current || selected.size === 0 || !message.trim()) return;
    const generation = scope.current.generation;
    busyRef.current = true; setBusy(true); setError(null);
    try {
      const result = await commitVcs(packId, message.trim(), [...selected]);
      if (generation !== scope.current.generation) return;
      if (result.error) throw new Error(result.error);
      setStatus(result);
      setMessage(''); setSelected(new Set());
      loadStatus(); loadLog();
    } catch (e) {
      if (generation === scope.current.generation) setError(e instanceof Error ? e.message : String(e));
    } finally { if (generation === scope.current.generation) { busyRef.current = false; setBusy(false); } }
  };

  const toggle = (p: string) => { if (busyRef.current) return; setSelected(prev => {
    const next = new Set(prev);
    if (next.has(p)) next.delete(p); else next.add(p);
    return next;
  }); };

  const changes = status?.changes ?? [];

  return (
    <div className="tp-body">
      <div className="p-section">
        <div className="p-row" style={{flexWrap:'wrap'}}>
          <span className="grow" style={{fontWeight: 600}}>版本管理</span>
          {tab !== 'releases' && <>
          <button type="button" className="p-btn" disabled={busy || loading} onClick={() => { loadStatus(); if (tab === 'log') loadLog(); }}>刷新</button>
          <button type="button" className="p-btn" disabled={busy || loading} onClick={() => setConflictPack(packId)}>检查文件冲突</button>
          <button type="button" className="p-btn" disabled={busy} onClick={() => setBackupPack(packId)}>内容备份</button>
          {status?.initialized && status.branch && <span className="sub">{status.branch}</span>}
          </>}
        </div>
        <div className="p-row" role="group" aria-label="版本管理视图">
          <button type="button" className={`p-btn${tab === 'commit' ? ' on' : ''}`}
            disabled={busy} onClick={() => {if(tab==='releases')loadStatus();setTab('commit');}}>改动</button>
          <button type="button" className={`p-btn${tab === 'log' ? ' on' : ''}`}
            disabled={busy} onClick={() => {if(tab==='releases')loadStatus();setTab('log');}}>历史</button>
          <button type="button" className={`p-btn${tab === 'releases' ? ' on' : ''}`}
            disabled={busy} onClick={() => setTab('releases')}>包版本</button>
        </div>
        {tab !== 'releases' && <>
        {loading && <div className="p-empty">读取改动中…</div>}
        {status?.available === false && (
          <div className="p-empty">系统里没有 git —— 安装 git 并让它出现在 PATH 里后刷新。</div>
        )}
        {status?.available && !status.initialized && (
          <>
            <div className="p-empty">
              这个整合包还没有 Git 仓库。初始化后可提交配方、任务书和包清单的改动。
            </div>
            <button type="button" className="p-btn" disabled={busy} onClick={() => void init()}>
              {busy ? '初始化中…' : '初始化仓库'}
            </button>
          </>
        )}
        {error && <div role="alert" className="p-empty">{error}</div>}
        {statusError && <div role="alert" className="p-empty">{statusError}</div>}
        {tab === 'log' && logError && <div role="alert" className="p-empty">{logError}</div>}
        {clipboard.error && <div role="alert" className="p-empty">{clipboard.error}</div>}
        {notice && <div role="status" className="p-empty">{notice}</div>}
        </>}
      </div>

      {tab === 'releases' && <ReleasesPanel/>}

      {tab === 'commit' && status?.initialized && (
        <div className="p-section">
          <div className="p-title">改动 <span className="count">{changes.length}</span></div>
          {changes.length === 0 && <div className="p-empty">没有未提交的改动。</div>}
          {changes.map(c => (
            <div key={c.path} className="p-row click" onClick={() => toggle(c.path)}
              onContextMenu={e => context.open(e, [
                {label: selected.has(c.path) ? '取消选择文件' : '选择文件', disabled: busy, action: () => toggle(c.path)},
                {separator: true},
                {label: '查看差异', action: () => setDiffPath(c.path)},
                {label: '复制文件路径', icon: 'copy', action: () => { void clipboard.copy(c.path); }},
                {label: '复制变更状态', icon: 'copy', action: () => { void clipboard.copy(statusLabel(c.status)); }},
              ])}
              title={c.path}>
              <input type="checkbox" checked={selected.has(c.path)}
                aria-label={`选择 ${c.path}`} disabled={busy}
                onChange={() => toggle(c.path)} onClick={e => e.stopPropagation()}/>
              <span className="grow">{c.path}</span>
              <span className="sub">{statusLabel(c.status)}</span>
              <button type="button" className="p-btn" aria-label={'查看差异 '+c.path} onClick={event => {event.stopPropagation();setDiffPath(c.path);}}>查看差异</button>
            </div>
          ))}
          {changes.length > 0 && (
            <>
              <div className="p-row">
                <button type="button" className="p-btn"
                  disabled={busy} onClick={() => setSelected(new Set(changes.map(c => c.path)))}>全选</button>
                <button type="button" className="p-btn" disabled={busy} onClick={() => setSelected(new Set())}>清空</button>
              </div>
              <input className="p-input" style={{width: '100%'}} value={message}
                placeholder="提交说明…" aria-label="提交说明" disabled={busy} onChange={e => setMessage(e.target.value)}/>
              <div className="p-row">
                <span className="grow sub">
                  {selected.size === 0 ? '勾选要提交的文件' : `已选 ${selected.size} 个文件`}
                </span>
                <Button disabled={busy || loading || selected.size === 0 || !message.trim()} onClick={() => void commit()}>
                  {busy ? '提交中…' : '提交'}
                </Button>
              </div>
            </>
          )}
        </div>
      )}

      {tab === 'log' && (
        <div className="p-section">
          <div className="p-title">提交历史 <span className="count">{commits.length}</span></div>
          {logLoading && <div className="p-empty">读取历史中…</div>}
          {commits.length === 0 && !logLoading && !logError && <div className="p-empty">还没有提交记录。</div>}
          {commits.map(c => (
            <div key={c.hash} className="p-row vcs-history-row" title={`${c.author} · ${c.date}`} onContextMenu={e => context.open(e, [
              {label: '预览恢复历史内容', disabled: busy, action: () => setRestoreCommit({packId, hash: c.hash})},
              {separator: true},
              {label: '复制提交哈希', icon: 'copy', action: () => { void clipboard.copy(c.hash); }},
              {label: '复制提交说明', icon: 'copy', action: () => { void clipboard.copy(c.message); }},
              {label: '复制作者', icon: 'copy', action: () => { void clipboard.copy(c.author); }},
            ])}>
              <span className="sub" title={c.hash}>{c.hash.slice(0, 8)}</span>
              <span className="grow">{c.message}</span>
              <span className="sub">{c.date}</span>
              <span className="sub">{c.changedFiles} 个文件</span>
              <button className="p-btn" type="button" disabled={busy} onClick={() => setRestoreCommit({packId, hash: c.hash})}>预览恢复</button>
            </div>
          ))}
        </div>
      )}
      {context.menu}
      {diffPath&&<VcsDiffDialog key={packId+'\x00'+diffPath} packId={packId} path={diffPath} onClose={()=>setDiffPath(null)}/>}
      {backupPack === packId && <VcsBackupDialog key={packId} packId={packId} onClose={() => setBackupPack(null)} onRestored={path => {
        setBackupPack(null); setNotice(path === 'pack-log.json' ? '依赖选择已恢复，请检查模组并重新构建与部署。' : '备份已恢复为草稿，请在编辑器检查并应用。'); setError(null); loadStatus();
      }}/>}
      {conflictPack === packId && <VcsConflictDialog key={packId} packId={packId} onClose={() => setConflictPack(null)} onResolved={(count, imported) => {
        setConflictPack(null); setNotice(`已保存 ${count} 个文件的处理方式${imported ? `，其中 ${imported} 份已导入为草稿，请在编辑器检查并应用` : ''}。`);
        setError(null); loadStatus();
      }}/>}
      {restoreCommit?.packId === packId && <VcsRestoreDialog key={`${packId}:${restoreCommit.hash}`} packId={packId} commit={restoreCommit.hash}
        onClose={() => setRestoreCommit(null)} onRestored={(count, manifest) => {
          setRestoreCommit(null); setNotice(manifest ? `已恢复 ${count} 项所选内容。依赖选择已更新，请检查并重新构建与部署。` : `已恢复 ${count} 份草稿，请在编辑器检查并应用。`);
          loadStatus(); loadLog();
        }}/>}
    </div>
  );
}

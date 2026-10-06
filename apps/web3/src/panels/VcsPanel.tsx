import {useCallback, useEffect, useState} from 'react';
import {get, post} from '../api/http';
import {z} from 'zod';
import {useUrlState} from '../app/url';
import {Button} from '../ui/Button';

/* 版本管理（B7，形态对标 IDEA）：
   页签一 = Commit 工具窗口（改动列表 + 勾选 + message + 提交）
   页签二 = Git Log 工具窗口（提交历史）

   只跟踪清单与自建内容；模组 = 依赖，不跟踪（.gitignore 里排除）。
   后端先把包状态物化成 pack-log.json / content/**.json，git 才有东西可跟踪 ——
   没有物化就没有可提交对象，这是 B7 的第一层。 */

const changeSchema = z.object({path: z.string(), status: z.string()});
const statusSchema = z.object({
  available: z.boolean(),
  initialized: z.boolean(),
  dir: z.string(),
  branch: z.string(),
  changes: z.array(changeSchema),
  materialized: z.boolean(),
  error: z.string().optional(),
});
type VcsStatus = z.infer<typeof statusSchema>;

const commitSchema = z.object({
  hash: z.string(), author: z.string(), date: z.string(),
  message: z.string(), changedFiles: z.number(),
});

const STATUS_TEXT: Record<string, string> = {
  '??': '未跟踪', 'M ': '已修改', ' M': '已修改', 'MM': '已修改',
  'A ': '新增', 'D ': '删除', ' D': '删除', 'R ': '重命名', 'AM': '新增',
};

function statusLabel(code: string): string {
  return STATUS_TEXT[code] ?? (code.trim() === '' ? '' : `变更 ${code.trim()}`);
}

export function VcsPanel() {
  const {packId} = useUrlState();
  const [tab, setTab] = useState<'commit' | 'log'>('commit');
  const [status, setStatus] = useState<VcsStatus | null>(null);
  const [commits, setCommits] = useState<z.infer<typeof commitSchema>[]>([]);
  const [selected, setSelected] = useState<Set<string>>(new Set());
  const [message, setMessage] = useState('');
  const [error, setError] = useState<string | null>(null);
  const [busy, setBusy] = useState(false);

  const loadStatus = useCallback(() => {
    if (!packId) return;
    get(`/api/packs/${encodeURIComponent(packId)}/vcs/status`, statusSchema)
      .then(s => { setStatus(s); setError(s.error ?? null); })
      .catch(e => setError(e instanceof Error ? e.message : String(e)));
  }, [packId]);

  const loadLog = useCallback(() => {
    if (!packId) return;
    get(`/api/packs/${encodeURIComponent(packId)}/vcs/history?limit=30`, z.object({commits: z.array(commitSchema)}))
      .then(r => setCommits(r.commits))
      .catch(() => setCommits([]));
  }, [packId]);

  useEffect(() => { loadStatus(); }, [loadStatus]);
  useEffect(() => { if (tab === 'log') loadLog(); }, [tab, loadLog]);

  if (!packId) return null;

  const init = async () => {
    setBusy(true);
    try {
      await post(`/api/packs/${encodeURIComponent(packId)}/vcs/init`, {}, statusSchema);
      loadStatus();
    } catch (e) {
      setError(e instanceof Error ? e.message : String(e));
    } finally { setBusy(false); }
  };

  const commit = async () => {
    setBusy(true);
    try {
      await post(`/api/packs/${encodeURIComponent(packId)}/vcs/commit`,
        {message: message.trim(), paths: [...selected]}, statusSchema);
      setMessage(''); setSelected(new Set());
      loadStatus(); loadLog();
    } catch (e) {
      setError(e instanceof Error ? e.message : String(e));
    } finally { setBusy(false); }
  };

  const toggle = (p: string) => setSelected(prev => {
    const next = new Set(prev);
    if (next.has(p)) next.delete(p); else next.add(p);
    return next;
  });

  const changes = status?.changes ?? [];

  return (
    <div className="tp-body">
      <div className="p-section">
        <div className="p-row">
          <span className="grow" style={{fontWeight: 600}}>版本管理</span>
          {status?.initialized && status.branch && <span className="sub">{status.branch}</span>}
          <button type="button" className={`p-btn${tab === 'commit' ? ' on' : ''}`}
            onClick={() => setTab('commit')}>改动</button>
          <button type="button" className={`p-btn${tab === 'log' ? ' on' : ''}`}
            onClick={() => setTab('log')}>历史</button>
        </div>
        {!status?.available && (
          <div className="p-empty">系统里没有 git —— 安装 git 并让它出现在 PATH 里后刷新。</div>
        )}
        {status?.available && !status.initialized && (
          <>
            <div className="p-empty">
              这个实例目录还没有 git 仓库。初始化后，包清单（pack-log.json）与自建内容
              （content/）会被跟踪；模组与游戏文件按依赖处理，不进仓库。
            </div>
            <button type="button" className="p-btn" disabled={busy} onClick={() => void init()}>
              {busy ? '初始化中…' : '初始化仓库'}
            </button>
          </>
        )}
        {error && <div className="p-empty">{error}</div>}
      </div>

      {tab === 'commit' && status?.initialized && (
        <div className="p-section">
          <div className="p-title">改动 <span className="count">{changes.length}</span></div>
          {changes.length === 0 && <div className="p-empty">没有未提交的改动。</div>}
          {changes.map(c => (
            <div key={c.path} className="p-row click" onClick={() => toggle(c.path)}
              title={c.path}>
              <input type="checkbox" checked={selected.has(c.path)}
                onChange={() => toggle(c.path)} onClick={e => e.stopPropagation()}/>
              <span className="grow">{c.path}</span>
              <span className="sub">{statusLabel(c.status)}</span>
            </div>
          ))}
          {changes.length > 0 && (
            <>
              <div className="p-row">
                <button type="button" className="p-btn"
                  onClick={() => setSelected(new Set(changes.map(c => c.path)))}>全选</button>
                <button type="button" className="p-btn" onClick={() => setSelected(new Set())}>清空</button>
              </div>
              <input className="p-input" style={{width: '100%'}} value={message}
                placeholder="提交说明…" onChange={e => setMessage(e.target.value)}/>
              <div className="p-row">
                <span className="grow sub">
                  {selected.size === 0 ? '不勾选 = 提交全部改动' : `已选 ${selected.size} 个文件`}
                </span>
                <Button disabled={busy || !message.trim()} onClick={() => void commit()}>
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
          {commits.length === 0 && <div className="p-empty">还没有提交记录。</div>}
          {commits.map(c => (
            <div key={c.hash} className="p-row" title={`${c.author} · ${c.date}`}>
              <span className="sub">{c.hash}</span>
              <span className="grow">{c.message}</span>
              <span className="sub">{c.date}</span>
              <span className="sub">{c.changedFiles} 个文件</span>
            </div>
          ))}
        </div>
      )}
    </div>
  );
}

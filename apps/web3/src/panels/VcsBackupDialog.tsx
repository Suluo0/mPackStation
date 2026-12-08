import {useEffect, useId, useRef, useState} from 'react';
import {getVcsBackups, previewVcsBackup, restoreVcsBackup, vcsBackupDownloadUrl, type VcsBackup, type VcsBackupPreview} from '../api/vcs';
import {publishContentRestored} from '../app/contentEvents';
import {Modal} from '../ui/Modal';
import {Button} from '../ui/Button';

const originLabel = (origin: string) => origin === 'content.delete' || origin === 'quest.delete' ? '删除前'
  : origin === 'vcs.backup_restore' ? '恢复前' : '文件处理前';

/** The paper IDE uses one receipt list and an explicit before/after decision. */
export function VcsBackupDialog({packId, onClose, onRestored}: {
  packId: string; onClose: () => void; onRestored: (path: string) => void;
}) {
  const [items, setItems] = useState<VcsBackup[]>([]), [next, setNext] = useState<string | null>(null);
  const [query, setQuery] = useState(''), [searched, setSearched] = useState('');
  const [selected, setSelected] = useState<VcsBackup | null>(null);
  const [revision, setRevision] = useState<'latest' | 'applied'>('latest');
  const [preview, setPreview] = useState<VcsBackupPreview | null>(null);
  const [loading, setLoading] = useState(false), [previewLoading, setPreviewLoading] = useState(false), [busy, setBusy] = useState(false);
  const [listError, setListError] = useState<string | null>(null), [error, setError] = useState<string | null>(null);
  const alive = useRef(true), pending = useRef(false), listSeq = useRef(0), previewSeq = useRef(0);
  const dialog = useRef<HTMLDivElement>(null), titleId = useId();
  const load = (search: string, cursor = '') => {
    const seq = ++listSeq.current;
    setLoading(true); setListError(null);
    if (!cursor) { ++previewSeq.current; setSelected(null); setPreview(null); setError(null); setPreviewLoading(false); setRevision('latest'); }
    void getVcsBackups(packId, search, cursor).then(result => {
      if (!alive.current || seq !== listSeq.current) return;
      setItems(old => cursor ? [...old, ...result.items.filter(item => !old.some(v => v.id === item.id))] : result.items);
      setNext(result.next_cursor); setSearched(search);
    }).catch(e => { if (alive.current && seq === listSeq.current) setListError(e instanceof Error ? e.message : String(e)); })
      .finally(() => { if (alive.current && seq === listSeq.current) setLoading(false); });
  };
  const inspect = (item: VcsBackup, choice: 'latest' | 'applied') => {
    const seq = ++previewSeq.current;
    setSelected(item); setRevision(choice); setPreview(null); setPreviewLoading(true); setError(null);
    void previewVcsBackup(packId, item.id, choice).then(v => {
      if (alive.current && seq === previewSeq.current) setPreview(v);
    }).catch(e => { if (alive.current && seq === previewSeq.current) setError(e instanceof Error ? e.message : String(e)); })
      .finally(() => { if (alive.current && seq === previewSeq.current) setPreviewLoading(false); });
  };
  useEffect(() => {
    alive.current = true;
    const origin = document.activeElement instanceof HTMLElement ? document.activeElement : null;
    const trap = (event: KeyboardEvent) => {
      if (event.key !== 'Tab' || !dialog.current) return;
      const elements = [...dialog.current.querySelectorAll<HTMLElement>('button:not(:disabled), input:not(:disabled), select:not(:disabled), a[href], [tabindex="0"]')];
      const first = elements[0], last = elements.at(-1);
      if (!first) { event.preventDefault(); return; }
      if (!dialog.current.contains(document.activeElement) || document.activeElement === dialog.current) { event.preventDefault(); (event.shiftKey ? last : first)?.focus(); }
      else if (event.shiftKey && document.activeElement === first) { event.preventDefault(); last?.focus(); }
      else if (!event.shiftKey && document.activeElement === last) { event.preventDefault(); first.focus(); }
    };
    document.addEventListener('keydown', trap, {capture: true});
    dialog.current?.focus(); load('');
    return () => { alive.current = false; ++listSeq.current; ++previewSeq.current; document.removeEventListener('keydown', trap, {capture: true}); if (origin?.isConnected) origin.focus(); };
  }, [packId]);
  const close = () => { if (!pending.current) onClose(); };
  const restore = async () => {
    if (!selected || !preview?.file.supported || pending.current || previewLoading || error) return;
    pending.current = true; setBusy(true); setError(null);
    try {
      const result = await restoreVcsBackup(packId, selected.id, revision, preview.currentHash);
      if (alive.current) { publishContentRestored(packId, [result.restoredPath]); onRestored(result.restoredPath); }
    } catch (e) { if (alive.current) setError(e instanceof Error ? e.message : String(e)); }
    finally { if (alive.current) { pending.current = false; setBusy(false); dialog.current?.focus(); } }
  };
  return <Modal onClose={close} className="vcs-restore-modal">
    <div ref={dialog} role="dialog" aria-modal="true" aria-labelledby={titleId} tabIndex={-1} className="vcs-restore-dialog">
      <strong id={titleId}>内容备份</strong>
      <p className="sub">恢复会保存一份新草稿，当前已应用内容保留。未保存的编辑请先保存。已删除内容会重新创建。</p>
      {preview?.file.kind === 'manifest' && preview.file.supported && <p className="sub">这份备份会恢复包名、游戏版本及整套模组选择，移出后来加入的模组。游戏实例请重新构建与部署。</p>}
      <form className="vcs-backup-search" onSubmit={e => { e.preventDefault(); if (!pending.current) load(query.trim()); }}>
        <input className="p-input" aria-label="搜索备份名称或路径" placeholder="搜索名称或路径" value={query} disabled={busy} onChange={e => setQuery(e.target.value)}/>
        <Button disabled={busy || loading} onClick={() => load(query.trim())}>搜索</Button>
      </form>
      {listError && <div className="p-empty" role="alert">{listError}</div>}
      {error && <div className="p-empty" role="alert">{error}</div>}
      <div className="vcs-restore-scroll">
        {!loading && !listError && items.length === 0 && <div className="p-empty">{searched ? '没有匹配的备份。' : '还没有内容备份。'}</div>}
        {items.map(item => <div key={item.id} className="vcs-restore-file">
          <button className={`p-btn vcs-backup-row${selected?.id === item.id ? ' on' : ''}`} type="button" disabled={busy || loading}
            aria-pressed={selected?.id === item.id} onClick={() => inspect(item, 'latest')}>
            <span className="grow">{item.label}</span><span className="sub">{originLabel(item.origin)} · {item.side === 'external' ? '外部文件' : '工作台'}</span>
          </button>
          <div className="sub">{item.path} · {new Date(item.createdAt).toLocaleString()}</div>
        </div>)}
        {loading && <div className="p-empty" role="status">读取备份中…</div>}
        {next && <Button disabled={busy || loading} onClick={() => load(searched, next)}>加载更多</Button>}
        {selected && <div className="p-row vcs-backup-options">
          <label>恢复版本 <select aria-label="备份修订" value={revision} disabled={busy || previewLoading}
            onChange={e => inspect(selected, e.target.value as 'latest' | 'applied')}>
            <option value="latest">最新内容</option><option value="applied">已应用内容</option>
          </select></label>
          <a className="p-btn" href={vcsBackupDownloadUrl(packId, selected.id)} download>下载原始文件</a>
        </div>}
        {previewLoading && <div className="p-empty" role="status">读取备份内容中…</div>}
        {preview && <>
          {!preview.file.supported && <p className="sub">{preview.file.reason}</p>}
          {preview.file.recreate && <p className="sub">这份内容已删除，将重新创建为草稿。</p>}
          {preview.file.supported ? <div className="vcs-restore-compare" aria-label="备份内容比较">
            <section><div className="p-title">当前草稿</div><pre tabIndex={0}>{preview.file.recreate ? '内容已删除' : JSON.stringify(preview.file.before, null, 2)}</pre></section>
            <section><div className="p-title">所选备份</div><pre tabIndex={0}>{JSON.stringify(preview.file.after, null, 2)}</pre></section>
          </div> : <section><div className="p-title">备份原文</div><pre tabIndex={0} className="vcs-backup-raw">{preview.raw}</pre></section>}
        </>}
      </div>
      <div className="p-row vcs-restore-actions">
        <Button disabled={!selected || busy || previewLoading} onClick={() => selected && inspect(selected, revision)}>重新预览</Button>
        <span className="grow"/>
        <Button disabled={busy} onClick={close}>取消</Button>
        <Button variant="primary" disabled={busy || loading || previewLoading || !preview?.file.supported || !!error} onClick={() => void restore()}>{busy ? '恢复中…' : preview?.file.kind === 'manifest' ? '恢复依赖选择' : '恢复为草稿'}</Button>
      </div>
    </div>
  </Modal>;
}

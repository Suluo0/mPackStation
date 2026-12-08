import {useCallback, useEffect, useId, useRef, useState} from 'react';
import {previewVcsRestore, restoreVcs, type VcsRestorePreview} from '../api/vcs';
import {Modal} from '../ui/Modal';
import {Button} from '../ui/Button';
import {publishContentRestored} from '../app/contentEvents';

// Keep the workbench's compact paper palette. One file list and a before/after
// inspector support an explicit decision; actions remain outside the scroll area.
export function VcsRestoreDialog({packId, commit, onClose, onRestored}: {
  packId: string; commit: string; onClose: () => void; onRestored: (count: number, manifest: boolean) => void;
}) {
  const [preview, setPreview] = useState<VcsRestorePreview | null>(null);
  const [selected, setSelected] = useState<Set<string>>(new Set());
  const [inspected, setInspected] = useState<string | null>(null);
  const [loading, setLoading] = useState(true);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const alive = useRef(true), pending = useRef(false), sequence = useRef(0);
  const dialog = useRef<HTMLDivElement>(null);
  const titleId = useId();
  const load = useCallback(() => {
    const seq = ++sequence.current;
    setLoading(true); setError(null);
    previewVcsRestore(packId, commit).then(result => {
      if (!alive.current || sequence.current !== seq) return;
      setPreview(result); setSelected(new Set());
      setInspected(result.files.find(file => file.supported)?.path ?? null);
    }).catch(e => { if (alive.current && sequence.current === seq) setError(e instanceof Error ? e.message : String(e)); })
      .finally(() => { if (alive.current && sequence.current === seq) setLoading(false); });
  }, [packId, commit]);
  useEffect(() => {
    alive.current = true;
    const origin = document.activeElement instanceof HTMLElement ? document.activeElement : null;
    const trap = (event: KeyboardEvent) => {
      if (event.key !== 'Tab' || !dialog.current) return;
      const elements = [...dialog.current.querySelectorAll<HTMLElement>('button:not(:disabled), input:not(:disabled), [tabindex="0"]')];
      const first = elements[0], last = elements.at(-1);
      if (!first) { event.preventDefault(); return; }
      if (!dialog.current.contains(document.activeElement)) { event.preventDefault(); (event.shiftKey ? last : first)?.focus(); }
      else if (event.shiftKey && (document.activeElement === first || document.activeElement === dialog.current)) { event.preventDefault(); last?.focus(); }
      else if (!event.shiftKey && document.activeElement === last) { event.preventDefault(); first.focus(); }
    };
    document.addEventListener('keydown', trap, {capture: true});
    dialog.current?.focus(); load();
    return () => { alive.current = false; ++sequence.current; document.removeEventListener('keydown', trap, {capture: true}); if (origin?.isConnected) origin.focus(); };
  }, [load]);
  const restore = async () => {
    if (!preview || pending.current || selected.size === 0) return;
    pending.current = true; setBusy(true); setError(null);
    const paths = [...selected];
    const expected = Object.fromEntries(preview.files.filter(file => selected.has(file.path)).map(file => [file.path, file.currentRevision]));
    const hashes = Object.fromEntries(preview.files.filter(file => selected.has(file.path) && file.currentHash).map(file => [file.path, file.currentHash!]));
    try {
      const result = await restoreVcs(packId, preview.commit, paths, expected, hashes);
      if (alive.current) { publishContentRestored(packId, result.restoredPaths); onRestored(result.restoredPaths.length, result.restoredPaths.includes('pack-log.json')); }
    } catch (e) { if (alive.current) setError(e instanceof Error ? e.message : String(e)); }
    finally { if (alive.current) { pending.current = false; setBusy(false); dialog.current?.focus(); } }
  };
  const detail = preview?.files.find(file => file.path === inspected);
  const close = () => { if (!pending.current) onClose(); };
  return <Modal onClose={close} className="vcs-restore-modal">
    <div ref={dialog} role="dialog" aria-modal="true" aria-labelledby={titleId} tabIndex={-1} className="vcs-restore-dialog">
      <div className="p-row"><strong id={titleId} className="grow">恢复历史内容</strong><span className="sub">{commit.slice(0, 8)}</span></div>
      <p className="sub">历史内容将保存为新草稿，当前已应用的内容保留。所选文件有未提交改动时，请先提交。</p>
      {preview?.files.some(file => file.kind === 'manifest' && file.supported) && <p className="sub">选择依赖清单会恢复包名、游戏版本、模组和资源文件选择，移出后来加入的依赖。原文件可取回并校验后才会恢复；游戏实例请重新构建与部署。</p>}
      {preview?.files.some(file => file.recreate) && <p className="sub">已删除的内容会重新创建为草稿，请在恢复后检查并应用。</p>}
      {loading && <div className="p-empty" role="status">读取历史内容中…</div>}
      {error && <div role="alert" className="p-empty">{error}</div>}
      <div className="vcs-restore-scroll">
        {preview?.files.length === 0 && !loading && <div className="p-empty">这个提交没有开发内容。</div>}
        {preview?.files.map(file => <div key={file.path} className="vcs-restore-file">
          <label className="p-row">
            <input type="checkbox" aria-label={`恢复 ${file.label}`} checked={selected.has(file.path)} disabled={busy || loading || !file.supported}
              onChange={() => setSelected(previous => { const next = new Set(previous); if (next.has(file.path)) next.delete(file.path); else next.add(file.path); return next; })}/>
            <span className="grow">{file.label}</span>
            {file.supported && <span className="sub">{file.recreate ? '将重新创建' : file.changed ? '内容有变化' : '内容一致'}</span>}
            {file.supported && <button className="p-btn" type="button" disabled={busy} onClick={() => setInspected(file.path)}>查看</button>}
          </label>
          <div className="sub">{file.path}</div>
          {file.reason && <div className="sub">{file.reason}</div>}
        </div>)}
        {detail && <div className="vcs-restore-compare" aria-label={`内容比较 ${detail.label}`}>
          {([['当前草稿', detail.before], ['所选提交', detail.after]] as const).map(([label, value]) => <section key={label}>
            <div className="p-title">{label}</div><pre tabIndex={0} aria-label={label}>{label === '当前草稿' && detail.recreate ? '内容已删除' : JSON.stringify(value, null, 2)}</pre>
          </section>)}
        </div>}
      </div>
      <div className="p-row vcs-restore-actions">
        <button className="p-btn" type="button" disabled={busy || loading} onClick={load}>重新预览</button>
        <span className="grow sub">已选 {selected.size} 项</span>
        <Button disabled={busy} onClick={close}>取消</Button>
        <Button variant="primary" disabled={busy || loading || selected.size === 0 || !!error} onClick={() => void restore()}>{busy ? '恢复中…' : selected.has('pack-log.json') ? '恢复所选内容' : '恢复为草稿'}</Button>
      </div>
    </div>
  </Modal>;
}

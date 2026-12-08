import {useCallback, useEffect, useId, useRef, useState} from 'react';
import {getVcsConflicts, resolveVcsConflicts, type VcsConflictPreview, type VcsConflictDecision} from '../api/vcs';
import {Modal} from '../ui/Modal';
import {Button} from '../ui/Button';
import {publishContentRestored} from '../app/contentEvents';

// A compact file list and two snapshot columns, matching the history inspector.
// Each decision is explicit; no preselected overwrite or import action.
export function VcsConflictDialog({packId, onClose, onResolved}: {
  packId: string; onClose: () => void; onResolved: (count: number, imported: number) => void;
}) {
  const [preview, setPreview] = useState<VcsConflictPreview | null>(null);
  const [choices, setChoices] = useState<Record<string, VcsConflictDecision['choice']>>({});
  const [inspected, setInspected] = useState<string | null>(null);
  const [loading, setLoading] = useState(true), [busy, setBusy] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const alive = useRef(true), pending = useRef(false), sequence = useRef(0);
  const dialog = useRef<HTMLDivElement>(null), titleId = useId();
  const load = useCallback(() => {
    const seq = ++sequence.current;
    setLoading(true); setError(null);
    getVcsConflicts(packId).then(result => {
      if (!alive.current || sequence.current !== seq) return;
      setPreview(result); setChoices({}); setInspected(result.files[0]?.path ?? null);
    }).catch(e => {if (alive.current && sequence.current === seq) setError(e instanceof Error ? e.message : String(e));})
      .finally(() => {if (alive.current && sequence.current === seq) setLoading(false);});
  }, [packId]);
  useEffect(() => {
    alive.current = true;
    const origin = document.activeElement instanceof HTMLElement ? document.activeElement : null;
    const trap = (event: KeyboardEvent) => {
      if (event.key !== 'Tab' || !dialog.current) return;
      const elements = [...dialog.current.querySelectorAll<HTMLElement>('button:not(:disabled), input:not(:disabled), [tabindex="0"]')];
      const first = elements[0], last = elements.at(-1);
      if (!first) {event.preventDefault(); return;}
      if (!dialog.current.contains(document.activeElement)) {event.preventDefault(); (event.shiftKey ? last : first)?.focus();}
      else if (event.shiftKey && (document.activeElement === first || document.activeElement === dialog.current)) {event.preventDefault(); last?.focus();}
      else if (!event.shiftKey && document.activeElement === last) {event.preventDefault(); first.focus();}
    };
    document.addEventListener('keydown', trap, {capture: true}); dialog.current?.focus(); load();
    return () => {alive.current = false; ++sequence.current; document.removeEventListener('keydown', trap, {capture: true}); if (origin?.isConnected) origin.focus();};
  }, [load]);
  const resolve = async () => {
    if (!preview || pending.current || Object.keys(choices).length === 0) return;
    pending.current = true; setBusy(true); setError(null);
    const decisions = preview.files.filter(file => choices[file.path]).map(file => ({path: file.path,
      choice: choices[file.path], diskHash: file.diskHash, workspaceHash: file.workspaceHash}));
    try {
      const result = await resolveVcsConflicts(packId, decisions);
      if (alive.current) { publishContentRestored(packId, result.importedPaths); onResolved(result.resolvedPaths.length, result.importedPaths.length); }
    } catch (e) {if (alive.current) setError(e instanceof Error ? e.message : String(e));}
    finally {if (alive.current) {pending.current = false; setBusy(false); dialog.current?.focus();}}
  };
  const close = () => {if (!pending.current) onClose();};
  const detail = preview?.files.find(file => file.path === inspected);
  return <Modal onClose={close} className="vcs-restore-modal">
    <div ref={dialog} role="dialog" aria-modal="true" aria-labelledby={titleId} tabIndex={-1} className="vcs-restore-dialog">
      <strong id={titleId}>处理外部文件冲突</strong>
      <p className="sub">逐个选择保留工作台内容，或将外部内容导入为新草稿。处理前会保存两边快照；导入后请在编辑器检查并应用。</p>
      {loading && <div className="p-empty" role="status">读取冲突中…</div>}
      {error && <div role="alert" className="p-empty">{error}</div>}
      <div className="vcs-restore-scroll">
        {preview?.files.length === 0 && !loading && <div className="p-empty">没有外部文件冲突。</div>}
        {preview?.files.map(file => <div key={file.path} className="vcs-restore-file">
          <div className="p-row"><span className="grow">{file.label}</span>
            <button className="p-btn" type="button" disabled={busy || loading} onClick={() => setInspected(file.path)}>比较内容</button></div>
          <div className="sub">{file.path}</div>
          {file.reason && <div className="sub">{file.reason}</div>}
          <fieldset disabled={busy || loading} className="vcs-conflict-choices" aria-label={`处理 ${file.label}`}>
            <legend>处理方式</legend>
            <label><input type="radio" name={`${titleId}:${file.path}`} checked={!choices[file.path]} onChange={() => setChoices(previous => {
              const next = {...previous}; delete next[file.path]; return next;
            })}/>暂不处理</label>
            <label><input type="radio" name={`${titleId}:${file.path}`} checked={choices[file.path] === 'workspace'}
              onChange={() => setChoices(previous => ({...previous, [file.path]: 'workspace'}))}/>{file.workspaceHash === '' ? '确认删除文件' : '保留工作台'}</label>
            <label><input type="radio" name={`${titleId}:${file.path}`} checked={choices[file.path] === 'external'} disabled={!file.canImport}
              onChange={() => setChoices(previous => ({...previous, [file.path]: 'external'}))}/>导入外部草稿</label>
          </fieldset>
        </div>)}
        {detail && <div className="vcs-restore-compare" aria-label={`冲突比较 ${detail.label}`}>
          <section><div className="p-title">工作台内容</div><pre tabIndex={0} aria-label="工作台内容">{detail.workspaceHash === '' ? '工作台内容已删除' : detail.workspace}</pre></section>
          <section><div className="p-title">外部文件</div><pre tabIndex={0} aria-label="外部文件">{detail.diskExists ? detail.external : '文件已删除'}</pre></section>
        </div>}
      </div>
      <div className="p-row vcs-restore-actions">
        <button className="p-btn" type="button" disabled={busy || loading} onClick={load}>重新检查</button>
        <span className="grow sub">已选 {Object.keys(choices).length} 项</span>
        <Button disabled={busy} onClick={close}>取消</Button>
        <Button variant="primary" disabled={busy || loading || Object.keys(choices).length === 0} onClick={() => void resolve()}>{busy ? '处理中…' : '确认处理'}</Button>
      </div>
    </div>
  </Modal>;
}

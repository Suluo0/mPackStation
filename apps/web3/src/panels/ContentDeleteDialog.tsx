import {useEffect, useId, useRef, useState} from 'react';
import {deleteContent, deleteQuest, getContent, getQuest} from '../api/content';
import {Modal} from '../ui/Modal';
import {Button} from '../ui/Button';
import {contentChangedEvent, type DeletedContent} from '../app/contentEvents';

/** A freshly read revision is explicitly confirmed; stale/failed decisions stay open. */
export function ContentDeleteDialog({packId, id, quest = false, onClose}: {
  packId: string; id: string; quest?: boolean; onClose: () => void;
}) {
  const [current, setCurrent] = useState<{title: string; revision: number; revisionId: string; applied: boolean} | null>(null);
  const [error, setError] = useState<string | null>(null);
  const [busy, setBusy] = useState(false);
  const [reload, setReload] = useState(0);
  const pending = useRef(false), alive = useRef(true), dialog = useRef<HTMLDivElement>(null);
  const titleId = useId();
  useEffect(() => {
    alive.current = true;
    const origin = document.activeElement instanceof HTMLElement ? document.activeElement : null;
    const trap = (event: KeyboardEvent) => {
      if (event.key !== 'Tab' || !dialog.current) return;
      const elements = [...dialog.current.querySelectorAll<HTMLElement>('button:not(:disabled)')];
      const first = elements[0], last = elements.at(-1);
      if (!first) { event.preventDefault(); return; }
      if (!dialog.current.contains(document.activeElement) || document.activeElement === dialog.current) { event.preventDefault(); (event.shiftKey ? last : first)?.focus(); }
      else if (event.shiftKey && document.activeElement === first) { event.preventDefault(); last?.focus(); }
      else if (!event.shiftKey && document.activeElement === last) { event.preventDefault(); first.focus(); }
    };
    document.addEventListener('keydown', trap, {capture: true});
    dialog.current?.focus();
    return () => { alive.current = false; document.removeEventListener('keydown', trap, {capture: true}); if (origin?.isConnected) origin.focus(); };
  }, []);
  useEffect(() => {
    let active = true;
    setCurrent(null); setError(null);
    const load = async () => {
      if (quest) {
        const book = await getQuest(packId);
        if (book.id !== id) throw new Error('任务书已经变化，请重新选择。');
        return {title: book.revision.draft.book?.title || '任务书', revision: book.revision.revision, revisionId: book.revision.id, applied: !!book.activeRevisionId};
      }
      const result = await getContent(packId, id);
      if (!result.revision) throw new Error('文档没有可删除的修订。');
      return {title: result.document.title, revision: result.revision.revision, revisionId: result.revision.id, applied: !!result.document.activeRevisionId};
    };
    void load().then(v => { if (active) setCurrent(v); }).catch(e => { if (active) setError(e instanceof Error ? e.message : String(e)); });
    return () => { active = false; };
  }, [packId, id, quest, reload]);
  const close = () => { if (!pending.current) onClose(); };
  const remove = async () => {
    if (!current || pending.current) return;
    pending.current = true; setBusy(true); setError(null);
    try {
      const result = await (quest ? deleteQuest : deleteContent)(packId, id, current.revision, current.revisionId);
      if (result.deletedId !== id) throw new Error('删除回执不匹配，请重新查看内容。');
      if (alive.current) {
        window.dispatchEvent(new CustomEvent<DeletedContent>(contentChangedEvent, {detail: {packId, id, quest}}));
        onClose();
      }
    } catch (e) { if (alive.current) setError(e instanceof Error ? e.message : String(e)); }
    finally { if (alive.current) { pending.current = false; setBusy(false); dialog.current?.focus(); } }
  };
  return <Modal onClose={close} className="content-delete-modal">
    <div ref={dialog} role="dialog" aria-modal="true" aria-labelledby={titleId} tabIndex={-1}>
      <div id={titleId} className="p-title">{quest ? '删除整本任务书' : '删除文档'}</div>
      {current && <>
        <p className="content-delete-name">{current.title}</p>
        <p className="sub">{quest ? '全部章节、任务和工作台修订' : '文档及其工作台修订'}将被删除。未保存的编辑也会丢弃。</p>
        {current.applied && <p className="sub">这份内容已应用，删除后将不再进入新的构建。</p>}
        <p className="sub">删除前会保留内容快照；已提交的内容可从 Git 历史恢复。删除文件可在版本管理中单独勾选提交。</p>
      </>}
      {!current && !error && <p className="p-empty" role="status">读取内容中…</p>}
      {error && <p className="p-empty" role="alert">{error}</p>}
      <div className="mm-actions">
        {error && <Button disabled={busy} onClick={() => setReload(v => v + 1)}>重新查看</Button>}
        <Button disabled={busy} onClick={close}>取消</Button>
        <Button variant="primary" disabled={!current || busy || !!error} onClick={() => void remove()}>{busy ? '删除中…' : '确认删除'}</Button>
      </div>
    </div>
  </Modal>;
}

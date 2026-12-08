import {createContext, useCallback, useContext, useEffect, useMemo, useRef, useState, type ReactNode} from 'react';
import {createWorkbenchFolder, deleteEmptyWorkbenchFolder, listWorkbenchFolders, renameWorkbenchFolder,
  type FolderArea, type WorkbenchFolder} from '../api/folders';
import {SERVICE_RECONNECTED} from './serviceConnection';
import {Modal} from '../ui/Modal';
import {Button} from '../ui/Button';
import {ApiError} from '../api/http';

type FolderActions = {
  folders: WorkbenchFolder[]; ready: boolean; refresh: () => void;
  create: (area: FolderArea, parentId?: string | null, after?: (folder: WorkbenchFolder) => Promise<void>) => void;
  rename: (folder: WorkbenchFolder) => void;
  remove: (folder: WorkbenchFolder) => void;
};
const Context = createContext<FolderActions | null>(null);
export const useWorkbenchFoldersOptional = () => useContext(Context);
export function useWorkbenchFolders() {
  const value = useWorkbenchFoldersOptional();
  if (!value) throw new Error('WorkbenchFolderProvider missing');
  return value;
}

type Dialog = {kind: 'create'; area: FolderArea; parentId: string | null; after?: (folder: WorkbenchFolder) => Promise<void>}
  | {kind: 'rename' | 'delete'; folder: WorkbenchFolder};

// A keyed scope owns the request and dialog. Switching packs cannot publish an
// old result or leave an old dialog acting on the newly selected project.
export function WorkbenchFolderProvider({packId, children}: {packId: string | null; children: ReactNode}) {
  return <FolderScope key={packId ?? ''} packId={packId}>{children}</FolderScope>;
}
function FolderScope({packId, children}: {packId: string | null; children: ReactNode}) {
  const [folders, setFolders] = useState<WorkbenchFolder[]>([]);
  const [ready, setReady] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const [generation, setGeneration] = useState(0);
  const [dialog, setDialog] = useState<Dialog | null>(null);
  const alive = useRef(false);
  const refresh = useCallback(() => setGeneration(v => v + 1), []);
  useEffect(() => { alive.current = true; return () => { alive.current = false; }; }, []);
  useEffect(() => {
    if (!packId) return;
    const request = new AbortController();
    void listWorkbenchFolders(packId, request.signal).then(items => {
      if (!request.signal.aborted) { setFolders(items); setReady(true); setError(null); }
    }).catch(() => {
      if (!request.signal.aborted) { setReady(false); setError('暂时无法读取目录。'); }
    });
    return () => request.abort();
  }, [packId, generation]);
  useEffect(() => {
    window.addEventListener(SERVICE_RECONNECTED, refresh);
    return () => window.removeEventListener(SERVICE_RECONNECTED, refresh);
  }, [refresh]);
  const value = useMemo<FolderActions>(() => ({folders, ready, refresh,
    create: (area, parentId = null, after) => setDialog({kind: 'create', area, parentId, after}),
    rename: folder => setDialog({kind: 'rename', folder}),
    remove: folder => setDialog({kind: 'delete', folder}),
  }), [folders, ready, refresh]);
  const save = async (name: string, created?: WorkbenchFolder): Promise<WorkbenchFolder | undefined> => {
    if (!packId || !dialog) throw new Error('请选择一个项目。');
    if (dialog.kind === 'delete') {
      await deleteEmptyWorkbenchFolder(packId, dialog.folder.id);
      if (alive.current) setFolders(rows => rows.filter(row => row.id !== dialog.folder.id));
      return;
    }
    const folder = dialog.kind === 'create'
      ? created ?? await createWorkbenchFolder(packId, dialog.area, dialog.parentId, name)
      : await renameWorkbenchFolder(packId, dialog.folder.id, name);
    if (alive.current) setFolders(rows => [...rows.filter(row => row.id !== folder.id), folder]);
    return folder;
  };
  return <Context.Provider value={value}>
    {error && <div className="p-empty" role="alert">{error} <button type="button" className="p-btn" onClick={refresh}>重试</button></div>}
    {children}
    {dialog && <FolderDialog key={dialog.kind === 'create' ? `${dialog.area}:${dialog.parentId}` : dialog.folder.id}
      dialog={dialog} parent={folders.find(row => row.id === (dialog.kind === 'create' ? dialog.parentId : null))}
      onSave={save} onClose={() => setDialog(null)} isAlive={() => alive.current}/>}
  </Context.Provider>;
}

function FolderDialog({dialog, parent, onSave, onClose, isAlive}: {
  dialog: Dialog; parent?: WorkbenchFolder;
  onSave: (name: string, created?: WorkbenchFolder) => Promise<WorkbenchFolder | undefined>;
  onClose: () => void; isAlive: () => boolean;
}) {
  const [name, setName] = useState(dialog.kind === 'rename' ? dialog.folder.name : '');
  const [pending, setPending] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const created = useRef<WorkbenchFolder | undefined>(undefined);
  const submitting = useRef(false);
  const close = () => { if (!submitting.current) onClose(); };
  const submit = async () => {
    if (submitting.current || (dialog.kind !== 'delete' && !name.trim())) return;
    submitting.current = true; setPending(true); setError(null);
    try {
      const folder = await onSave(name.trim(), created.current);
      if (dialog.kind === 'create' && folder) {
        created.current = folder;
        if (isAlive()) await dialog.after?.(folder);
      }
      if (isAlive()) onClose();
    } catch (e) {
      if (isAlive()) setError(created.current ? '目录已创建，模组移入未完成。可以重试。'
        : e instanceof ApiError && e.code === 'conflict' ? dialog.kind === 'delete'
          ? '目录里还有内容，请先移出内容或删除子目录。' : '名称已被使用，或目录数量已达上限。'
        : e instanceof ApiError && e.code === 'invalid_argument' ? '请检查目录名称和层级。名称不能包含斜杠或控制字符。'
        : e instanceof ApiError && e.status === 404 ? '目录已不存在，请关闭弹窗后重试。'
        : '操作未完成，请重试。');
    } finally {
      submitting.current = false;
      if (isAlive()) setPending(false);
    }
  };
  const title = dialog.kind === 'create' ? parent ? `在「${parent.name}」下新建目录` : '新建目录'
    : dialog.kind === 'rename' ? '重命名目录' : `删除目录「${dialog.folder.name}」？`;
  return <Modal onClose={close}>
    <form onSubmit={e => {e.preventDefault(); void submit();}}>
      <div className="p-title">{title}</div>
      {dialog.kind === 'delete' ? <p>只可删除空目录。</p>
        : <input className="p-input" aria-label="目录名称" autoFocus maxLength={128}
          placeholder="目录名称，如：科技、主线、优化" value={name} disabled={pending || !!created.current}
          onChange={e => setName(e.target.value)}/>}
      {error && <div className="p-empty" role="alert">{error}</div>}
      <div className="mm-actions">
        <Button disabled={pending} onClick={close}>取消</Button>
        <Button variant={dialog.kind === 'delete' ? 'danger' : 'primary'} loading={pending}
          disabled={dialog.kind !== 'delete' && !name.trim()} onClick={() => void submit()}>
          {created.current ? '重试移入' : dialog.kind === 'create' ? '创建' : dialog.kind === 'rename' ? '保存' : '删除'}
        </Button>
      </div>
    </form>
  </Modal>;
}

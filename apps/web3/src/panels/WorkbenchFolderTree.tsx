import {useMemo, useState, type ReactNode} from 'react';
import type {FolderArea, WorkbenchFolder} from '../api/folders';
import {useWorkbenchFolders} from '../app/WorkbenchFolders';
import {Icon} from '../ui/Icon';
import {useContextMenu} from '../ui/useContextMenu';
import {useCopyText} from '../ui/useCopyText';
import type {MenuItem} from '../ui/ContextMenu';

export function WorkbenchFolderTree({area, members, onContextMenu}: {
  area: FolderArea;
  members?: (folder: WorkbenchFolder) => ReactNode;
  onContextMenu?: (event: React.MouseEvent, folder: WorkbenchFolder) => void;
}) {
  const {folders, create, rename, remove, ready} = useWorkbenchFolders();
  const [closed, setClosed] = useState<Set<string>>(new Set());
  const menu = useContextMenu();
  const clipboard = useCopyText();
  const children = useMemo(() => {
    const map = new Map<string | null, WorkbenchFolder[]>();
    for (const f of folders) if (f.area === area) {
      const group = map.get(f.parentId) ?? [];
      group.push(f); map.set(f.parentId, group);
    }
    for (const group of map.values()) group.sort((a, b) => a.name.localeCompare(b.name, 'zh') || a.id.localeCompare(b.id));
    return map;
  }, [folders, area]);
  const toggle = (id: string) => setClosed(prev => { const next = new Set(prev); if (next.has(id)) next.delete(id); else next.add(id); return next; });
  const rows = (parent: string | null, ancestors: Set<string>): ReactNode => (children.get(parent) ?? []).map(f => {
    if (ancestors.has(f.id) || ancestors.size >= 16) return null;
    const next = new Set(ancestors).add(f.id);
    const items: MenuItem[] = [
      {label: '新建目录…', icon: 'folderPlus', disabled: !ready, action: () => create(area, f.id)},
      {label: '重命名目录…', icon: 'wrench', disabled: !ready, action: () => rename(f)},
      {label: '复制目录名称', icon: 'copy', action: () => {void clipboard.copy(f.name);}},
      {label: '删除空目录…', icon: 'trash', danger: true, disabled: !ready || (children.get(f.id)?.length ?? 0) > 0, action: () => remove(f)},
    ];
    return <div key={f.id} className="workbench-folder" data-folder-id={f.id}>
      <button type="button" className="nav-branch sub" aria-expanded={!closed.has(f.id)}
        onClick={() => toggle(f.id)} onContextMenu={e => onContextMenu ? onContextMenu(e, f) : menu.open(e, items)}>
        <Icon name={closed.has(f.id) ? 'caretRight' : 'caretDown'} size={12}/>
        <Icon name="folder" size={13}/><span className="grow">{f.name}</span>
      </button>
      {!closed.has(f.id) && <div className="workbench-folder-children">
        {members?.(f)}{rows(f.id, next)}
        {!members && !(children.get(f.id)?.length) && <div className="p-empty">空目录</div>}
      </div>}
    </div>;
  });
  return <>{rows(null, new Set())}{menu.menu}{clipboard.error && <div role="alert" className="p-empty">{clipboard.error}</div>}</>;
}

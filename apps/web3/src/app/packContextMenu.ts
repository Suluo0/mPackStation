import {useRef, useState, type MouseEvent} from 'react';
import {openPackDirectory} from '../api/packs';
import {useContextMenu} from '../ui/useContextMenu';
import {useCopyText} from '../ui/useCopyText';
import type {MenuItem} from '../ui/ContextMenu';

/** 包标题、项目根节点和选择列表共用同一份对象操作。 */
export function usePackContextMenu() {
  const context = useContextMenu();
  const clipboard = useCopyText();
  const [error, setError] = useState<string | null>(null);
  const opening = useRef(false);
  const openDirectory = async (id: string) => {
    if (opening.current) return;
    opening.current = true;
    setError(null);
    clipboard.clearError();
    try { await openPackDirectory(id); }
    catch (e) { setError(e instanceof Error ? e.message : String(e)); }
    finally { opening.current = false; }
  };
  const open = (e: MouseEvent, pack: {id: string; name: string}, extra: MenuItem[] = []) => context.open(e, [
    {label: '复制整合包名称', icon: 'copy', action: () => { setError(null); void clipboard.copy(pack.name); }},
    {label: '在文件浏览器中打开', icon: 'folder', disabled: opening.current, action: () => { void openDirectory(pack.id); }},
    ...(extra.length ? [{separator: true} as const, ...extra] : []),
  ]);
  return {open, menu: context.menu, error: error ?? clipboard.error};
}

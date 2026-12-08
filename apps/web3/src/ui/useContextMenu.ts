import {createElement, useCallback, useState, type MouseEvent as ReactMouseEvent, type ReactNode} from 'react';
import {ContextMenu, type MenuItem, type MenuState} from './ContextMenu';

type OpenFn = (
  e: ReactMouseEvent,
  items: MenuItem[] | ((e: ReactMouseEvent) => MenuItem[]),
) => void;

/** 调用方唯一入口。用法：`onContextMenu={e => open(e, buildItems())}` + `{menu}`。
    条目可以传函数（需要用到事件或那一刻的最新 state 时用），也可以直接传数组。 */
export function useContextMenu(): {open: OpenFn; close: () => void; menu: ReactNode} {
  const [state, setState] = useState<MenuState | null>(null);
  const close = useCallback(() => setState(null), []);
  const open: OpenFn = useCallback((e, items) => {
    e.preventDefault();
    e.stopPropagation();
    setState({x: e.clientX, y: e.clientY, items: typeof items === 'function' ? items(e) : items});
  }, []);
  const menu = state ? createElement(ContextMenu, {...state, onClose: close}) : null;
  return {open, close, menu};
}

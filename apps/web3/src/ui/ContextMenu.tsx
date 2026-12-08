import {useEffect, useLayoutEffect, useRef, useState} from 'react';
import {createPortal} from 'react-dom';
import {Icon} from './Icon';

/* 右键菜单：全站唯一实现。任何界面要菜单，都用 useContextMenu() 拿到 open + menu，
   自己只负责按光标下的对象给出条目文本与动作 —— 不再各写一套 x/y state。

   三条硬约束，都是踩过的坑，改这个文件时必须保住：

   1. 必须走 portal（document.body）。曾经直接渲染在调用方 DOM 子树里，
      任务书画布宿主（.qc-host）对左键无条件 setPointerCapture，
      菜单项的 click 被重定向到宿主，表现为「要双击才触发、菜单不消失」。
      portal 出去后菜单不再经过任何捕获型宿主，这一类问题整体消失。

   2. Esc 必须由菜单独占。全局快捷键里 Esc = 「回上一态」，两边的 keydown
      监听一个在 document、一个在 window，本来就都会收到 —— 结果是关掉菜单的
      同时把当前视图也切走了。在捕获阶段 stopPropagation 截住。

   3. 根节点 onPointerDown stopPropagation：防宿主捕获指针 / 防触发画布拖拽；
      onContextMenu preventDefault：在菜单上再右键时别让宿主又开一个菜单。

   外点检测用 ref.contains —— 子菜单挂在同一个根 div 里（不用二级 portal），
   点子菜单里的项仍算「内部」，不会先把菜单关掉。 */

/** 分隔线。判别联合而不是「label 可选」—— 分隔项本来就没有文本，
    让类型表达出来，调用方就不用再写 `{separator: true, label: '', action: () => {}}`。 */
export type MenuSeparator = {separator: true};

export type MenuEntry = {
  label: string;
  action?: () => void;
  /** 图标语义名，走 Icon。不传则只有文字。 */
  icon?: string;
  danger?: boolean;
  disabled?: boolean;
  /** 子菜单。有 submenu 时不执行 action，悬停展开下一级；结构相同，可再嵌。 */
  submenu?: MenuItem[];
};

export type MenuItem = MenuEntry | MenuSeparator;

export type MenuState = {x: number; y: number; items: MenuItem[]};

type BackHandlers = Map<HTMLElement, () => void>;

export function ContextMenu({x, y, items, onClose}: MenuState & {onClose: () => void}) {
  const host = useRef<HTMLDivElement>(null);
  const back = useRef<BackHandlers>(new Map());
  const close = useRef(onClose);
  close.current = onClose;

  useLayoutEffect(() => {
    const previous = document.activeElement instanceof HTMLElement ? document.activeElement : null;
    const el = host.current;
    return () => {
      if (previous?.isConnected && (document.activeElement === document.body || el?.contains(document.activeElement))) previous.focus({preventScroll: true});
    };
  }, []);

  useEffect(() => {
    const outside = (event: MouseEvent) => {
      if (!host.current?.contains(event.target as Node)) close.current();
    };
    const keydown = (event: KeyboardEvent) => {
      const focused = document.activeElement as HTMLElement | null;
      const ownsFocus = !!focused && host.current?.contains(focused);
      if (ownsFocus) event.stopPropagation();
      if (!['Escape', 'Tab', 'ArrowDown', 'ArrowUp', 'ArrowLeft', 'ArrowRight', 'Home', 'End', 'Enter', ' '].includes(event.key)) return;
      event.stopPropagation(); event.preventDefault();
      if (event.key === 'Escape' || event.key === 'Tab') { close.current(); return; }
      const layer = focused?.closest<HTMLElement>('[role="menu"]');
      if (!layer || !ownsFocus) return;
      const buttons = [...layer.querySelectorAll<HTMLButtonElement>('[role="menuitem"]:not(:disabled)')]
        .filter(button => button.closest('[role="menu"]') === layer);
      const current = buttons.findIndex(button => button === focused);
      if (['ArrowDown', 'ArrowUp', 'Home', 'End'].includes(event.key)) {
        if (!buttons.length) return;
        const index = event.key === 'Home' ? 0 : event.key === 'End' ? buttons.length - 1
          : (current + (event.key === 'ArrowDown' ? 1 : -1) + buttons.length) % buttons.length;
        buttons[index]?.focus(); return;
      }
      if (event.key === 'ArrowLeft') { back.current.get(layer)?.(); return; }
      if (event.key === 'ArrowRight' && focused?.getAttribute('aria-haspopup') === 'menu') focused.click();
      if (event.key === 'Enter' || event.key === ' ') focused?.click();
    };
    const resize = () => close.current();
    document.addEventListener('mousedown', outside);
    document.addEventListener('keydown', keydown, {capture: true});
    window.addEventListener('resize', resize);
    return () => {
      document.removeEventListener('mousedown', outside);
      document.removeEventListener('keydown', keydown, {capture: true});
      window.removeEventListener('resize', resize);
    };
  }, []);

  return createPortal(
    <div ref={host} onClick={event => event.stopPropagation()}
      onPointerDown={event => event.stopPropagation()}
      onContextMenu={event => { event.preventDefault(); event.stopPropagation(); }}>
      <MenuLayer items={items} x={x} y={y} autoFocus back={back.current} onClose={() => close.current()}/>
    </div>, document.body,
  );
}

/** Every depth has its own expansion and position; scrolling a layer closes
 * its children so a fixed submenu cannot detach from an offscreen anchor. */
function MenuLayer({items, x = 8, y = 8, anchor, autoFocus, back, onBack, onClose}: {
  items: MenuItem[]; x?: number; y?: number; anchor?: HTMLElement; autoFocus: boolean;
  back: BackHandlers; onBack?: () => void; onClose: () => void;
}) {
  const ref = useRef<HTMLDivElement>(null);
  const [at, setAt] = useState<{left: number; top: number} | null>(null);
  const [open, setOpen] = useState<{index: number; autoFocus: boolean} | null>(null);
  const focusedOnce = useRef(false);
  useLayoutEffect(() => { setOpen(null); focusedOnce.current = false; }, [items]);
  useLayoutEffect(() => {
    const element = ref.current;
    if (!element) return;
    const rect = element.getBoundingClientRect();
    const target = anchor?.getBoundingClientRect();
    const pad = 8;
    const left = target ? (target.right + rect.width <= window.innerWidth - pad ? target.right - 2 : target.left - rect.width + 2) : x;
    const top = target ? target.top - 4 : y;
    setAt({left: Math.max(pad, Math.min(left, window.innerWidth - rect.width - pad)),
      top: Math.max(pad, Math.min(top, window.innerHeight - rect.height - pad))});
  }, [x, y, anchor, items]);
  useLayoutEffect(() => {
    if (!at || !autoFocus || focusedOnce.current) return;
    focusedOnce.current = true;
    ref.current?.querySelector<HTMLButtonElement>('[role="menuitem"]:not(:disabled)')?.focus({preventScroll: true});
  }, [at, autoFocus]);
  useLayoutEffect(() => {
    const element = ref.current;
    if (!element || !onBack) return;
    back.set(element, onBack);
    return () => { back.delete(element); };
  }, [back, onBack]);

  return <div ref={ref} className={`ctx-menu${anchor ? ' ctx-menu-sub' : ''}`} role="menu"
    style={{position: 'fixed', left: at?.left ?? x, top: at?.top ?? y, visibility: at ? 'visible' : 'hidden'}}
    onScroll={() => setOpen(null)}>
    {items.map((item, index) => {
      if ('separator' in item) return <div key={index} className="ctx-menu-sep" role="separator"/>;
      if (item.submenu?.length) {
        const expanded = open?.index === index;
        return <div key={index} className="ctx-sub-wrap"
          onMouseEnter={() => { if (!item.disabled) setOpen(previous => previous?.index === index ? previous : {index, autoFocus: false}); }}
          onMouseLeave={() => setOpen(previous => previous?.index === index ? null : previous)}>
          <button type="button" role="menuitem" tabIndex={-1} disabled={item.disabled}
            className={`ctx-menu-item ctx-has-sub${expanded ? ' open' : ''}`}
            aria-haspopup="menu" aria-expanded={expanded}
            onFocus={() => setOpen(previous => previous?.index === index ? previous : null)}
            onClick={event => {
              if (expanded) {
                event.currentTarget.parentElement?.querySelector<HTMLButtonElement>('[role="menu"] [role="menuitem"]:not(:disabled)')?.focus({preventScroll: true});
              } else setOpen({index, autoFocus: true});
            }}>
            {item.icon && <Icon name={item.icon} size={13}/>}<span className="grow">{item.label}</span><Icon name="caretRight" size={12}/>
          </button>
          {expanded && ref.current && <MenuLayer items={item.submenu}
            anchor={ref.current.children[index]?.querySelector<HTMLButtonElement>(':scope > button') ?? undefined}
            autoFocus={open.autoFocus} back={back} onClose={onClose}
            onBack={() => {
              const button = ref.current?.children[index]?.querySelector<HTMLButtonElement>(':scope > button');
              setOpen(null); button?.focus({preventScroll: true});
            }}/>}
        </div>;
      }
      return <button key={index} type="button" role="menuitem" tabIndex={-1} disabled={item.disabled}
        className={`ctx-menu-item${item.danger ? ' danger' : ''}`}
        onMouseEnter={() => setOpen(null)} onFocus={() => setOpen(null)}
        onClick={() => { item.action?.(); onClose(); }}>
        {item.icon && <Icon name={item.icon} size={13}/>}<span className="grow">{item.label}</span>
      </button>;
    })}
  </div>;
}

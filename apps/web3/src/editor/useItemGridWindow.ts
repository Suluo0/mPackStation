import {useLayoutEffect, useRef, useState, type RefObject} from 'react';
import {itemGridWindow} from './virtualRows';

export function useItemGridWindow(ref: RefObject<HTMLDivElement | null>, items: readonly unknown[], options?: {scope: string; start: number; table?: boolean}) {
  const scope = options?.scope, start = options?.start ?? 0, table = !!options?.table;
  const previous = useRef({scope, start});
  const [windowRows, setWindowRows] = useState(() => ({...itemGridWindow(items.length, 68, 400, 0), leading: 0}));
  useLayoutEffect(() => {
    const grid = ref.current;
    const scroller = grid?.closest<HTMLElement>('.ed-scroll');
    if (!grid || !scroller) return;
    // A new filter starts at its first result; changing the selected item keeps scroll position.
    const columns = table ? 1 : itemGridWindow(0, grid.clientWidth, 0, 0).columns;
    const stride = table ? grid.querySelector('tbody tr')?.getBoundingClientRect().height ?? 28 : 66;
    if (options && previous.current.scope === scope) {
      scroller.scrollTop -= (Math.floor(start / columns) - Math.floor(previous.current.start / columns)) * stride;
    } else scroller.scrollTop = 0;
    previous.current = {scope, start};
    let frame = 0;
    const measure = () => {
      frame = 0;
      const top = grid.getBoundingClientRect().top - scroller.getBoundingClientRect().top - scroller.clientTop;
      const columns = table ? 1 : itemGridWindow(0, grid.clientWidth, 0, 0).columns;
      const leading = start % columns;
      const next = {...itemGridWindow(items.length + leading, grid.clientWidth, scroller.clientHeight, -top), leading};
      setWindowRows(previous => previous.start === next.start && previous.end === next.end
        && previous.columns === next.columns && previous.totalHeight === next.totalHeight && previous.leading === next.leading ? previous : next);
    };
    const schedule = () => { if (!frame) frame = requestAnimationFrame(measure); };
    const resize = new ResizeObserver(schedule);
    resize.observe(grid);
    resize.observe(scroller);
    scroller.addEventListener('scroll', schedule, {passive: true});
    measure();
    return () => {
      resize.disconnect();
      scroller.removeEventListener('scroll', schedule);
      if (frame) cancelAnimationFrame(frame);
    };
  }, [items, ref, scope, start, table]);
  return windowRows;
}

import {useContext, useEffect, useLayoutEffect, useMemo, useReducer, useRef, type KeyboardEvent} from 'react';
import {CatalogItemWindow, catalogWindowMaxPages, type CatalogWindowState} from '../app/catalogItemWindow';
import {useCatalog} from '../app/CatalogState';
import type {CatalogNameResolution} from '../api/catalogDetail';
import {PublishedItemIcon} from '../app/PublishedItemIcon';
import {hoverProps, setHoverTarget} from '../app/hoverTarget';
import {UrlPendingContext} from '../app/urlPatchContext';
import {GRID_KEYS, gridKeySelection} from './gridKeyboard';
import {useItemGridWindow} from './useItemGridWindow';

type Props = {pack: string; scope: string; window: CatalogItemWindow; state: CatalogWindowState; view: 'grid' | 'table'; selectedId: string | null;
  onSelect: (id: string) => void; onQuick: (id: string, anchor: {x: number; y: number}) => void;
  onOpen: (id: string) => void; onContextMenu: (event: React.MouseEvent, id: string, displayName?: string) => void};

/** Both views share one bounded data window; scrolling never selects an item. */
export function PagedItemList(props: Props) {
  const {pack, scope, window: dataWindow, state, view, selectedId} = props;
  const listRef = useRef<HTMLDivElement>(null);
  const rows = useItemGridWindow(listRef, state.items, {scope: `${scope}:${view}`, start: state.start, table: view === 'table'});
  const {resourceClient} = useCatalog();
  const {generation, items} = state;
  const icons = useMemo(() => new Map<string, CatalogNameResolution>(), [resourceClient, generation]);
  const [, redraw] = useReducer((v: number) => v + 1, 0);
  useEffect(() => {
    const list = listRef.current;
    if (!list || !resourceClient || !generation || !items.length) return;
    const members = new Map(items.map(row => [row.id, row.keyId]));
    for (const id of icons.keys()) if (!members.has(id)) icons.delete(id);
    const controller = new AbortController();
    const {signal} = controller;
    const visible = new Set<string>();
    let loading = false;
    const load = async () => {
      if (loading) return;
      loading = true;
      try {
        while (visible.size && !signal.aborted) {
          const ids = [...visible].slice(0, 16);
          for (const id of ids) visible.delete(id);
          const result = await resourceClient.names(generation, ids, 'item_model', signal);
          if (signal.aborted) return;
          for (const entry of result.resolved) {
            if (members.get(entry.id) === entry.keyId) icons.set(entry.id, entry);
          }
          redraw();
        }
      } catch {
        // Keep the readable label on cancellation or an unavailable icon.
        // Re-entering the viewport retries an unresolved batch.
      } finally {
        loading = false;
      }
    };
    const observer = new IntersectionObserver(entries => {
      for (const entry of entries) {
        const id = (entry.target as HTMLElement).dataset.itemId;
        if (!id || !members.has(id) || icons.has(id)) continue;
        if (entry.isIntersecting) visible.add(id);
        else visible.delete(id);
      }
      void load();
    }, {root: list.closest('.ed-scroll')});
    for (const cell of list.querySelectorAll('[data-item-id]')) observer.observe(cell);
    return () => { observer.disconnect(); controller.abort(); };
  }, [generation, icons, items, resourceClient, rows.start, rows.end, view]);
  const navigation = useContext(UrlPendingContext);
  const current = useRef({props, rows, navigation});
  useLayoutEffect(() => { current.current = {props, rows, navigation}; });
  useLayoutEffect(() => {
    const scroller = listRef.current?.closest<HTMLElement>('.ed-scroll');
    if (scroller && state.generation && state.position) scroller.scrollTop = state.position === 'last' ? scroller.scrollHeight : 0;
  }, [state.generation, state.position, rows.totalHeight]);
  const keyboard = useRef({keys: [] as string[], frame: 0, busy: false, epoch: 0, unsubscribe: null as (() => void) | null});
  useEffect(() => () => {
    const pending = keyboard.current;
    pending.epoch++; pending.keys = []; pending.busy = false;
    cancelAnimationFrame(pending.frame); pending.frame = 0;
    pending.unsubscribe?.(); pending.unsubscribe = null;
    setHoverTarget(null);
  }, [scope, view]);

  useEffect(() => {
    const list = listRef.current, scroller = list?.closest<HTMLElement>('.ed-scroll');
    if (!list || !scroller) return;
    let frame = 0;
    const check = () => {
      frame = 0;
      const s = dataWindow.getSnapshot();
      if (s.loading || s.error || !s.generation) return;
      // A huge viewport must not turn "fill the screen" into a full-catalog walk.
      if (s.retainedPages === catalogWindowMaxPages && scroller.scrollHeight <= scroller.clientHeight + 1) return;
      if (scroller.scrollTop <= 100 && s.hasPrevious) void dataWindow.previous().catch(() => {});
      else if (scroller.scrollHeight - scroller.scrollTop - scroller.clientHeight <= 132 && s.hasNext) void dataWindow.next().catch(() => {});
    };
    const schedule = () => { if (!frame) frame = requestAnimationFrame(check); };
    scroller.addEventListener('scroll', schedule, {passive: true});
    const resize = new ResizeObserver(schedule); resize.observe(scroller);
    schedule();
    return () => { scroller.removeEventListener('scroll', schedule); resize.disconnect(); cancelAnimationFrame(frame); };
  }, [dataWindow, state, view]);

  const scheduleKeys = () => {
    const queue = keyboard.current;
    if (queue.frame || queue.busy || queue.unsubscribe || !queue.keys.length) return;
    queue.frame = requestAnimationFrame(() => {
      queue.frame = 0;
      const {props: p, rows: r, navigation: nav} = current.current;
      const list = listRef.current;
      if (!list || !(list === document.activeElement || list.contains(document.activeElement))) { queue.keys = []; return; }
      if (nav.isPending()) { queue.unsubscribe = nav.whenSettled(() => { queue.unsubscribe = null; scheduleKeys(); }); return; }
      const s = p.window.getSnapshot();
      const local = s.items.findIndex(item => item.id === p.selectedId);
      const result = gridKeySelection(s.total, p.view === 'table' ? 1 : r.columns, local < 0 ? s.start : s.start + local, queue.keys);
      queue.keys = [];
      if (result.index < 0) return;
      queue.busy = true;
      const epoch = queue.epoch;
      list.focus({preventScroll: true});
      void p.window.itemAt(result.index).then(item => {
        if (!item || queue.epoch !== epoch || current.current.props.window !== p.window || current.current.props.scope !== p.scope) return;
        p.onSelect(item.id);
        requestAnimationFrame(() => {
          if (queue.epoch !== epoch) return;
          const now = current.current, currentList = listRef.current;
          const scroller = currentList?.closest<HTMLElement>('.ed-scroll');
          if (!currentList || !scroller) return;
          if (now.props.view === 'table') {
            const row = [...currentList.querySelectorAll<HTMLElement>('[data-item-id]')].find(el => el.dataset.itemId === item.id);
            row?.scrollIntoView({block: 'nearest'});
          } else {
            const index = now.props.state.items.findIndex(it => it.id === item.id);
            const origin = currentList.getBoundingClientRect().top - scroller.getBoundingClientRect().top - scroller.clientTop + scroller.scrollTop;
            const top = origin + Math.floor((index + now.rows.leading) / now.rows.columns) * now.rows.stride;
            if (top < scroller.scrollTop) scroller.scrollTop = top;
            else if (top + now.rows.stride > scroller.scrollTop + scroller.clientHeight) scroller.scrollTop = top + now.rows.stride - scroller.clientHeight;
          }
        });
        if (result.open) p.onOpen(item.id);
      }).catch(() => {}).finally(() => { if (queue.epoch === epoch) { queue.busy = false; scheduleKeys(); } });
    });
  };
  const onKeyDown = (event: KeyboardEvent) => {
    if (!GRID_KEYS.has(event.key)) return;
    if (event.key === 'Enter' && !selectedId && !keyboard.current.keys.length) return;
    event.preventDefault();
    // Bound queued input while a page is pending; repeated navigation still carries selection.
    if (keyboard.current.keys.length < 128) keyboard.current.keys.push(event.key);
    scheduleKeys();
  };
  const pick = (event: React.MouseEvent<HTMLElement>, id: string) => {
    props.onSelect(id);
    const rect = event.currentTarget.getBoundingClientRect();
    props.onQuick(id, {x: rect.left, y: rect.bottom});
  };
  const icon = (item: CatalogWindowState['items'][number]) => {
    const resolved = icons.get(item.id);
    return resolved ? <PublishedItemIcon pack={pack} generation={generation} item={resolved}/>
      : <span className="row-icon" aria-hidden="true">{item.displayName.slice(0, 1)}</span>;
  };

  if (view === 'table') return <div ref={listRef} tabIndex={0} role="grid" aria-label="物品表格" aria-rowcount={state.total} onKeyDown={onKeyDown} {...hoverProps()}>
    <table className="ed-table"><thead><tr><th className="ed-th-icon"/><th style={{width: '36%'}}>名称</th><th>ID</th><th style={{width: 120}}>来源</th></tr></thead>
      <tbody>{state.items.map((item, index) => <tr key={item.keyId} data-item-id={item.id} data-hover-item={item.id} aria-rowindex={state.start + index + 1}
        className={`click${selectedId === item.id ? ' on' : ''}`} onClick={e => pick(e, item.id)} onContextMenu={e => props.onContextMenu(e, item.id, item.displayName)}>
        <td className="ed-td-icon">{icon(item)}</td><td>{item.displayName}</td><td className="mono">{item.id}</td><td className="mono">{item.id.split(':')[0]}</td>
      </tr>)}</tbody></table></div>;

  return <div className="ig-wrap"><div className="ig-grid" ref={listRef} tabIndex={0} role="grid" aria-label="物品网格"
    aria-rowcount={Math.ceil(state.total / rows.columns)} aria-colcount={rows.columns} style={{height: rows.totalHeight}} onKeyDown={onKeyDown} {...hoverProps()}>
    <div className="ig-window" style={{top: rows.offset, gridTemplateColumns: `repeat(${rows.columns}, minmax(0, 1fr))`}}>
      {Array.from({length: rows.end - rows.start}, (_, offset) => {
        const local = rows.start + offset - rows.leading, item = state.items[local];
        if (!item) return <span key={`padding-${offset}`} aria-hidden="true"/>;
        return <button type="button" key={item.keyId} data-item-id={item.id} data-hover-item={item.id} role="gridcell"
          aria-rowindex={Math.floor((state.start + local) / rows.columns) + 1} aria-colindex={(state.start + local) % rows.columns + 1}
          className={`ig-tile${selectedId === item.id ? ' on' : ''}`} title={`${item.displayName}\n${item.id}\n单击速览配方 · R 看合成 · U 看用途`}
          onClick={e => pick(e, item.id)} onContextMenu={e => props.onContextMenu(e, item.id, item.displayName)}>
          <span className="ig-icon">{icon(item)}</span><span className="ig-name">{item.displayName}</span>
        </button>;
      })}
    </div></div></div>;
}

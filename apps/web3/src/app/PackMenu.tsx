import {useEffect, useRef, useState} from 'react';
import {fetchDashboard, type DashboardPack} from '../api/dashboard';
import {loaderLabel} from '../api/packs';
import {useUrlPatch, useUrlState} from '../app/url';
import {usePackSummary} from '../app/PackSummaryState';
import {Icon} from '../ui/Icon';
import {usePackContextMenu} from './packContextMenu';

/* 左上角包名菜单（现代 IDEA 的项目名位置，取代品牌字样 + 右上角⚙）：
   包列表（健康点）+ 新建/导入 + 编辑器设置。
   按钮文案 = 包名 · MC 版本 · 加载器（如「验证包-0025 · 1.21.1 · Fabric」）。 */
export function PackMenu() {
  const {packId} = useUrlState();
  const patch = useUrlPatch();
  const {pack: summaryPack, tasks} = usePackSummary();
  const [open, setOpen] = useState(false);
  const [packs, setPacks] = useState<DashboardPack[] | null>(null);
  const ref = useRef<HTMLDivElement>(null);
  const context = usePackContextMenu();
  const [error, setError] = useState<string | null>(null);
  // Completed imports may create a pack while this menu is already open.
  const completedImports = tasks.filter(t => t.type === 'import-pack' && t.status === 'success')
    .map(t => t.id).sort().join(',');

  useEffect(() => {
    if (!open) return;
    let active = true;
    setError(null);
    void fetchDashboard().then(d => { if (active) setPacks(d.packs); })
      .catch(() => { if (active) setError('整合包列表加载失败，请关闭后重新打开。'); });
    return () => { active = false; };
  }, [open, completedImports]);

  useEffect(() => {
    if (!open) return;
    const onDoc = (e: MouseEvent) => {
      if (!ref.current?.contains(e.target as Node)) setOpen(false);
    };
    document.addEventListener('mousedown', onDoc);
    return () => document.removeEventListener('mousedown', onDoc);
  }, [open]);

  const current = summaryPack ?? packs?.find(p => p.id === packId) ?? null;
  const pendingOf = (p: DashboardPack) => p.conflicts.pending + p.alerts.crashes + p.alerts.updatable;
  const rows = packs ?? [];
  const selectPack = (id: string | null) => {
    patch({pack: id, mode: null, tool: null, panel: null, type: null, doc: null, node: null, ns: null,
      src: null, item: null, focus: null, fid: null, f: null, fmode: null, fs: null, q: null,
      chap: null, qscope: null, ck: null, r: null, rkey: null, rpath: null, rd: null, rv: null});
    setOpen(false);
  };

  return (
    <div ref={ref} style={{position: 'relative'}}>
      <button type="button" className="pack-switcher" onClick={() => setOpen(v => !v)}
        onContextMenu={e => { if (current) context.open(e, current); }}
        title={current
          ? `${current.name} · ${current.mcVersion} · ${loaderLabel(current.loader)}`
          : '选择整合包'}>
        <span className="ps-name">{current ? current.name : '选择整合包'}</span>
        {current && <span className="ps-sep">·</span>}
        {current && <span className="ps-sub">{current.mcVersion}</span>}
        {current && <span className="ps-sep">·</span>}
        {current && <span className="ps-sub">{loaderLabel(current.loader)}</span>}
        <Icon name="caretDown" size={14}/>
      </button>
      {open && (
        <div className="ps-menu">
          {error && <div className="ps-empty" role="alert">{error}</div>}
          {packs === null && !error && <div className="ps-empty">载入中…</div>}
          {packs !== null && rows.length === 0 && (
            <div className="ps-empty">还没有整合包。</div>
          )}
          {rows.map(p => (
            <div key={p.id} className="ps-item"
              onContextMenu={e => context.open(e, p)}
              style={p.id === packId ? {background: 'var(--mc-primary-bg)'} : undefined}
              onClick={() => selectPack(p.id)}>
              <span className="dot" style={{background: pendingOf(p) > 0 ? 'var(--mc-orange)' : 'var(--mc-success)'}}/>
              <span>{p.name}</span>
              <span className="meta">MC {p.mcVersion} · {p.modCount.total} 模组{pendingOf(p) > 0 ? ` · 待处理 ${pendingOf(p)}` : ''}</span>
            </div>
          ))}
          <div className="ps-filter" style={{gap: 4}}>
            <button type="button" className="p-btn" onClick={() => selectPack(null)}>
              新建 / 导入整合包
            </button>
            <button type="button" className="p-btn" onClick={() => { patch({settings: '1'}); setOpen(false); }}>
              编辑器设置…
            </button>
          </div>
        </div>
      )}
      {context.error && <div className="ps-menu" role="alert">{context.error}</div>}
      {context.menu}
    </div>
  );
}

import {useEffect, useState} from 'react';
import {listModContent, type ModContentItem} from '../api/modContent';
import {useCatalog} from '../app/CatalogState';
import {useCatalogItemWindow} from '../app/useCatalogItemWindow';
import {PagedItemList} from './PagedItemList';
import {FilterBuilder} from './FilterBuilder';
import {useUrlPatch, useUrlState} from '../app/url';
import {useItemContextMenu} from '../app/itemContextMenu';
import {ItemQuickView} from './ItemGrid';
import {Icon} from '../ui/Icon';
import {AdvancementBrowser} from './AdvancementBrowser';
import {catalogNeedsSearchPreparation} from '../api/catalog';
import {isQualifiedRecipeItem} from '../api/archive';
import {ModRecipeSearch} from '../panels/ModRecipeSearch';
import {noteIndexSearchActivity} from '../api/indexActivity';
import {WorldgenBrowser} from './WorldgenBrowser';

/* 索引态（3A 升级）：网格（图标 + 方向键走格，Enter 进关系）/ 表格两视图（D-3B 决策）。
   搜索框在来源面板的放大镜里（?q= 仍是单一事实源，这里只显示与清除）。 */
const CAP_STEP = 200;

export function ModeIndex() {
  const {q, ns, type, src, view} = useUrlState();
  if(type==='advancement'&&src)return <AdvancementBrowser modId={src} ns={ns}/>;
  if(type==='worldgen'&&src)return <WorldgenBrowser modId={src} ns={ns}/>;
  if (type && src && type !== 'item' && type !== 'item_model' && type !== 'item_icon') {
    return <ModContentTable modId={src} kind={type} ns={ns}/>;
  }
  return <CatalogTable q={q} ns={ns} view={view}/>;
}

function CatalogTable({q, ns, view}: {q: string; ns: string | null; view: 'grid' | 'table'}) {
  const patch = useUrlPatch();
  const {packId, f, fmode, sort, dir, fs} = useUrlState();
  const {rebuild, locale, setLocale} = useCatalog();
  const {window: dataWindow, state, scope} = useCatalogItemWindow({q, ns: ns ?? undefined, f: f ?? undefined,
    fmode: fmode === 'or' ? 'or' : 'and', sort: sort === 'id' || sort === 'name' || sort === 'type' ? sort : 'def',
    dir: dir === 'desc' ? 'desc' : 'asc'});
  const itemMenu = useItemContextMenu();
  const {focus, setFocus, quick, setQuick} = itemMenu;
  const openItemMenu = itemMenu.open;
  const cold = catalogNeedsSearchPreparation(state?.errorCode, state?.stale);
  const broad = !ns && !f;
  const exactItem = isQualifiedRecipeItem(q.trim()) ? q.trim() : null;
  const openItemRelations = (direction: 'in' | 'out') => {
    if (exactItem) setFocus({kind: 'item', id: exactItem}, {mode: 'graph', patch: {rd: direction === 'in' ? 'in' : null, r: null, rkey: null, rpath: null}});
  };
  const items = state?.items ?? [];
  const totals = state?.totals;
  const loading = !!dataWindow && (!state?.generation && !state?.error || !!state?.loading);

  return (
    <>
      <div className="ed-toolbar">
        <span className="title">索引</span>
        {/* 简单搜索：JEI 式前缀（#标签 @来源 /正则 裸词），始终可见 */}
        <input className="p-input ed-search" value={q} aria-label="索引搜索" placeholder="搜模组、物品或 #标签…"
          onChange={e => {if(e.target.value.trim())noteIndexSearchActivity(); patch({q: e.target.value || null});}}/>
        {q && (
          <button type="button" className="ctx-clear" style={{color: 'var(--mc-muted)'}}
            aria-label="清除搜索" onClick={() => patch({q: null})}>✕</button>
        )}
        {ns && (
          <span className="q-chip" title="来源面板里点模组名设置的快捷筛选">
            来源 {ns}
            <button type="button" className="ctx-clear" style={{color: 'var(--mc-text-2)'}}
              aria-label="清除来源" onClick={() => patch({ns: null, type: null})}>✕</button>
          </span>
        )}
        {/* 高级搜索默认收起来：普通搜索只留一个漏斗图标，点开才展开复杂过滤器。
            以前那个常驻的「高级」开关白占地方，而且一进索引就摊着多条件面板的入口。 */}
        <button type="button" className={`p-btn${fs === '1' ? ' on-view' : ''}`}
          title={fs === '1' ? '收起高级搜索' : '高级搜索（多条件组合）'}
          aria-pressed={fs === '1'}
          onClick={() => patch({fs: fs === '1' ? null : '1'})}>
          <Icon name="filter" size={12}/>
        </button>
        {fs === '1' && (
          <span className="q-chip" title="高级搜索已开启">
            高级<button type="button" className="ctx-clear" style={{color: 'var(--mc-text-2)'}}
              aria-label="关闭高级搜索" onClick={() => patch({fs: null})}>✕</button>
          </span>
        )}
        {fs === '1' && <FilterBuilder/>}
        <select className="p-input" value={locale} aria-label="目录语言" onChange={event=>setLocale(event.target.value)} style={{width:98}}>
          <option value="zh_cn">简体中文</option>
          <option value="en_us">English</option>
        </select>
        <select className="p-input" value={sort} onChange={e => patch({sort: e.target.value === 'def' ? null : e.target.value})} style={{width: 92}} title="排序">
          <option value="def">默认排序</option>
          <option value="name">按名称</option>
          <option value="id">按 ID</option>
          <option value="type">按类型</option>
        </select>
        {/* 方向切换：只显示一个箭头，升/降序切换时旧箭头滑出、新箭头滑入（.dir-arrow 动效），
            当前显示的箭头本身就是排序状态。两个 icon 都保留在 DOM 里，靠 data-dir 决定谁在位。 */}
        <button type="button" className="dir-btn"
          title={dir === 'asc' ? '当前：升序，点击切到降序' : '当前：降序，点击切到升序'}
          aria-label={dir === 'asc' ? '当前升序，点击切到降序' : '当前降序，点击切到升序'}
          onClick={() => patch({dir: dir === 'asc' ? 'desc' : null})}>
          <span className="dir-arrow" data-dir={dir}>
            <span className="dir-a dir-down"><Icon name="sortdown" size={13}/></span>
            <span className="dir-a dir-up"><Icon name="sortup" size={13}/></span>
          </span>
        </button>
        <span className="grow"/>
        {/* 计数口径写全：1330 是目录里的**全部**物品（原矿、方块、掉落这些不可合成的都在里面），
            所以它必然大于配方数；可合成的输出只有 837 个，配方 1290 条 ——
            1290 > 837 才对。只写「物品 / 配方」两个数会看成「配方比物品少，是不是漏了」。
            末尾的 r14751 是目录版本号（只增计数器），和数据量无关，已去掉。 */}
        <span className="ed-count" title="物品 = 目录全部物品（含不可合成）；可合成 = 有配方输出的物品种数；配方 = 配方条目数（同一物品可能有多条）">
          物品 {state?.generation ? state.total : '…'}{totals ? ` / ${totals.items}` : ''}
          {totals && ` · 可合成 ${totals.craftableItems} · 配方 ${totals.recipes}`}
        </span>
        <span className="view-switch">
          <button type="button" className={`p-btn${view === 'grid' ? ' on-view' : ''}`} onClick={() => patch({view: null})}>网格</button>
          <button type="button" className={`p-btn${view === 'table' ? ' on-view' : ''}`} onClick={() => patch({view: 'table'})}>表格</button>
        </span>
        {loading && <span className="sub" role="status">正在加载物品…</span>}
      </div>
      {itemMenu.error && <div className="p-empty" role="alert">{itemMenu.error}</div>}
      <div className="ed-scroll">
        {packId && exactItem && <section aria-label="按物品 ID 查看配方">
          <span className="sub">{exactItem}</span>{' '}
          <button type="button" className="p-btn" onClick={() => openItemRelations('out')}>查看合成 <kbd>R</kbd></button>{' '}
          <button type="button" className="p-btn" onClick={() => openItemRelations('in')}>查看用途 <kbd>U</kbd></button>
        </section>}
        <ModRecipeSearch query={q} archiveFallback={broad && cold} requireBroadIntent={!!exactItem}
          semanticSearch={broad && (cold || !!state?.generation && !state.error)} generation={state?.generation || undefined}/>
        {!dataWindow && <div className="ed-placeholder">选择一个整合包查看物品。</div>}
        {state?.error && <div className="p-empty" role="alert">{state.error}
          <button type="button" className="p-btn" onClick={() => void dataWindow?.retry().catch(() => {})}>重试</button>
          <button type="button" className="p-btn" onClick={() => void rebuild().catch(() => {})}>重新解析</button>
        </div>}
        {state?.stale && <div className="p-empty">内容有变化，当前显示上次解析结果。</div>}
        {state?.generation && state.completeness !== 'complete' && <div className="p-empty">部分内容尚未解析完成。</div>}
        {dataWindow && state && <PagedItemList pack={packId ?? ''} scope={scope} window={dataWindow} state={state} view={view}
          selectedId={focus?.kind === 'item' ? focus.id : null}
          onSelect={id => setFocus({kind: 'item', id})}
          onQuick={(id, anchor) => setQuick({id, x: anchor.x, y: anchor.y})}
          onContextMenu={openItemMenu}
          onOpen={id => { setFocus({kind: 'item', id}); patch({mode: 'graph'}); }}/>}
        {quick && (
          <ItemQuickView packId={packId ?? ''} itemId={quick.id} anchor={quick}
            onClose={() => setQuick(null)}
            onOpenGraph={(id, rd, recipeKey) => {
              /* 焦点 + 透镜 + 方向一次写完，别分两次导航。 */
              setFocus({kind: 'item', id}, {patch: {mode: 'graph', rd: rd === 'in' ? 'in' : null, r: null, rkey: recipeKey ?? null, rpath: null}});
              setQuick(null);
            }}/>
        )}
        {state?.generation && items.length === 0 && !loading && !state.error && <div className="ed-placeholder">
          当前物品目录{ns ? `（来源 ${ns}）` : ''}没有找到匹配「{q}」的物品。
          {ns && q && <button type="button" className="p-btn" onClick={() => patch({ns: null, type: null})}>在全部来源中搜索</button>}
          <div>支持 ID、中文名、英文名、拼音和来源缩写。</div>
        </div>}
        {state?.generation && items.length > 0 && <div className="ed-window-nav" style={{padding: '10px 4px', display: 'flex', gap: 8, alignItems: 'center'}}>
          <span className="sub">第 {state.start + 1}—{state.start + items.length} 项 / 共 {state.total} 项</span>
          <button type="button" className="p-btn" disabled={!!state.loading || !state.hasPrevious} onClick={() => void dataWindow?.open().catch(() => {})}>最前面</button>
          <button type="button" className="p-btn" disabled={!!state.loading || !state.hasPrevious} onClick={() => void dataWindow?.previous().catch(() => {})}>加载更前</button>
          <button type="button" className="p-btn" disabled={!!state.loading || !state.hasNext} onClick={() => void dataWindow?.next().catch(() => {})}>加载更多</button>
          <button type="button" className="p-btn" disabled={!!state.loading || !state.hasNext} onClick={() => void dataWindow?.open(true).catch(() => {})}>最后面</button>
        </div>}
      </div>

      {itemMenu.menu}
    </>
  );
}

/* 模组解析内容面（来源树下钻进入）：某模组某类 kind 的解析条目。
   ?src= 是内部模组 id（内容 API 路径参数），?ns= 是目录命名空间（显示用）。 */
function ModContentTable({modId, kind, ns}: {modId: string; kind: string; ns: string | null}) {
  const {packId} = useUrlState();
  const patch = useUrlPatch();
  const [items, setItems] = useState<ModContentItem[]>([]);
  const [total, setTotal] = useState(0);
  const [error, setError] = useState<string | null>(null);
  const [cap, setCap] = useState(CAP_STEP);

  useEffect(() => {
    if (!packId) return;
    listModContent(packId, modId, {kind, limit: 1000})
      .then(r => { setItems(r.items); setTotal(r.total); setError(null); })
      .catch(e => setError(e instanceof Error ? e.message : String(e)));
  }, [packId, modId, kind]);

  return (
    <>
      <div className="ed-toolbar">
        <span className="title">索引</span>
        <span className="sub">{ns ?? modId} · {kind} · {total} 条{total > items.length ? `（取前 ${items.length}）` : ''}</span>
        <span className="grow"/>
        <button type="button" className="p-btn" onClick={() => patch({type: null})}>看物品目录</button>
        <button type="button" className="p-btn" onClick={() => patch({type: null, ns: null, src: null})}>清除来源</button>
      </div>
      <div className="ed-scroll">
        {error && <div className="ed-placeholder"><b>{error}</b></div>}
        {!error && items.length === 0 && (
          <div className="ed-placeholder">这个模组没有 {kind} 类解析内容。回来源树重新解析试试。</div>
        )}
        {!error && items.length > 0 && (
          <table className="ed-table">
            <thead>
              <tr><th style={{width: '34%'}}>key</th><th>路径</th><th style={{width: 90}}>动态</th></tr>
            </thead>
            <tbody>
              {items.slice(0, cap).map(it => (
                <tr key={it.id} title={it.parseError ?? ''}>
                  <td className="mono">{it.key || it.id}</td>
                  <td className="mono">{it.path}</td>
                  <td>{it.isDynamic ? <span className="sub">动态/特殊</span> : ''}</td>
                </tr>
              ))}
            </tbody>
          </table>
        )}
        {!error && items.length > cap && (
          <div style={{padding: '10px 4px'}}>
            <button type="button" className="p-btn" onClick={() => setCap(c => c + CAP_STEP)}>显示更多（{items.length - cap}）</button>
          </div>
        )}
      </div>
    </>
  );
}

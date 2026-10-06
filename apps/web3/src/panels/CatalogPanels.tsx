import {useMemo, useState} from 'react';
import {useUrlPatch, useUrlState} from '../app/url';
import {useCatalog} from '../app/CatalogContext';
import {usePackSummary} from '../app/PackSummaryContext';
import {SearchInput} from '../ui/SearchInput';

/* 物品管理 / 配方管理（D1 的菜单层级调整）。
   数据来自物品目录（pack_catalog_items / pack_catalog_recipes），不是模组清单 ——
   模组清单回答「包里装了什么」，这两个面板回答「这些内容合起来给了你什么物品、
   能合成什么」。以前它们根本没有入口，目录建好了也看不见。 */

function itemLabel(id: string): string {
  const short = id.includes(':') ? id.split(':')[1] : id;
  return short.replace(/[_-]/g, ' ');
}

/* 目录条目的名字有三层来源：解析出的显示名 > 本地化名表 > id 本身的人话形式。
   物品 id 直接铺到界面上是工程口径，用户看不懂（2026-10-05 反馈同口径）。 */
function itemName(it: {displayName?: string; names?: {name: string}[]; id: string}): string {
  if (it.displayName) return it.displayName;
  const named = (it.names ?? []).find(n => !!n.name);
  if (named) return named.name;
  return itemLabel(it.id);
}

/* 配方的产物在 refs 里（role='output'），不是顶层字段 ——
   结构化失败的配方没有 output 边，这时要如实说「未结构化」，不能假装没产物。 */
function recipeOutput(r: {refs?: {role: string; id: string}[]}): string {
  return (r.refs ?? []).find(x => x.role === 'output')?.id ?? '';
}

export function ItemsPanel() {
  const {packId} = useUrlState();
  const patch = useUrlPatch();
  const {catalog} = useCatalog();
  const {pack} = usePackSummary();
  const [q, setQ] = useState('');

  const items = useMemo(() => catalog?.items ?? [], [catalog]);
  const shown = useMemo(() => {
    const needle = q.trim().toLowerCase();
    if (!needle) return items.slice(0, 300);
    return items.filter(it => it.id.toLowerCase().includes(needle)
      || itemName(it).toLowerCase().includes(needle)).slice(0, 300);
  }, [items, q]);

  if (!packId) return null;

  return (
    <div className="tp-body">
      <div className="p-section">
        <div className="p-title">物品 <span className="count">{items.length}</span></div>
        <SearchInput value={q} onChange={setQ} onSubmit={() => undefined}
          placeholder="物品 id / 中文名…" busy={false}/>
        {items.length === 0 && (
          <div className="p-empty">
            目录里还没有物品 —— 到「构建」面板点「工作台内容重建」。
            {pack ? `（当前包 ${pack.mcVersion}）` : ''}
          </div>
        )}
        {items.length > 0 && shown.length === 0 && <div className="p-empty">没有命中的物品。</div>}
        {shown.map(it => (
          <div key={it.id} className="p-row click"
            title={`${it.id}\n点击 = 在索引里看它参与的配方`}
            onClick={() => patch({ns: it.id.includes(':') ? it.id.split(':')[0] : null,
              mode: 'index', type: 'item'})}>
            <span className="grow">{itemName(it)}</span>
            <span className="sub">{it.id.includes(':') ? it.id.split(':')[0] : ''}</span>
          </div>
        ))}
        {shown.length >= 300 && <div className="p-empty">只显示前 300 条，用搜索缩小范围。</div>}
      </div>
    </div>
  );
}

export function RecipesPanel() {
  const {packId} = useUrlState();
  const patch = useUrlPatch();
  const {catalog} = useCatalog();
  const [q, setQ] = useState('');

  const recipes = useMemo(() => catalog?.recipes ?? [], [catalog]);
  const shown = useMemo(() => {
    const needle = q.trim().toLowerCase();
    const rows = recipes.map(r => {
      const out = recipeOutput(r);
      return {r, out: out.toLowerCase(), outLabel: out ? itemLabel(out) : ''};
    });
    if (!needle) return rows.slice(0, 300);
    return rows.filter(x => x.out.includes(needle) || x.outLabel.toLowerCase().includes(needle)).slice(0, 300);
  }, [recipes, q]);

  if (!packId) return null;

  return (
    <div className="tp-body">
      <div className="p-section">
        <div className="p-title">配方 <span className="count">{recipes.length}</span></div>
        <SearchInput value={q} onChange={setQ} onSubmit={() => undefined}
          placeholder="产物物品 id / 名称…" busy={false}/>
        {recipes.length === 0 && (
          <div className="p-empty">目录里还没有配方 —— 到「构建」面板点「工作台内容重建」。</div>
        )}
        {recipes.length > 0 && shown.length === 0 && <div className="p-empty">没有命中的配方。</div>}
        {shown.map(({r, outLabel}) => (
          <div key={r.id} className="p-row click"
            title={`产物 ${recipeOutput(r) || '（未结构化）'}\n点击 = 在索引里看这个物品`}
            onClick={() => patch({ns: recipeOutput(r).includes(':')
              ? recipeOutput(r).split(':')[0] : null, mode: 'index', type: 'item'})}>
            <span className="grow">{outLabel || '未结构化配方'}</span>
            <span className="sub">{r.type ?? ''}</span>
          </div>
        ))}
        {shown.length >= 300 && <div className="p-empty">只显示前 300 条，用搜索缩小范围。</div>}
      </div>
    </div>
  );
}

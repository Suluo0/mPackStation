import {useEffect, useRef} from 'react';
import type {CatalogItem} from '../api/catalog';
import {iconReasonText} from './iconReason';
import {hoverProps, setHoverTarget} from '../app/hoverTarget';
import {useItemGridWindow} from './useItemGridWindow';
import {useGridKeyboard} from './useGridKeyboard';
import {iconUrl} from './recipeUtils';

/* 物品网格（3A）：图标 + 名称，方向键走格（焦点即选中，URL 同步），
   单击立刻出速览浮层，Enter 进关系态。图标仅对 iconStatus==='ready' 的物品请求，
   缺失的用首字占位并挂上渲染器给的原因。 */
export function ItemGrid({packId, items, selectedId, onSelect, onQuick, onOpen, onContextMenu, generation}: {
  packId: string;
  items: CatalogItem[];
  generation?: string;
  selectedId: string | null;
  onSelect: (id: string) => void;
  onQuick: (id: string, anchor: {x: number; y: number}) => void;
  onOpen: (id: string) => void;
  /* 右键格子 = 对这个物品的动作（看合成/看用途/复制 id…）。由索引态提供，
     因为菜单里那些动作要改 URL，属于页面级的事，不是网格自己的。 */
  onContextMenu?: (e: React.MouseEvent, id: string) => void;
}) {
  const gridRef = useRef<HTMLDivElement>(null);
  const windowRows = useItemGridWindow(gridRef, items);

  const onKeyDown=useGridKeyboard(gridRef,{scope:packId,items,selectedId,
    columns:windowRows.columns,stride:windowRows.stride,onSelect,onOpen});

  /* 网格被卸载（切态、切来源）时撤掉悬停登记，别让 R/U 打在一个看不见的物品上。 */
  useEffect(() => () => setHoverTarget(null), []);

  /* 网格上刻意不挂滚轮。曾经把滚轮映射成「在物品间前后移动」（模仿 JEI 的物品列表），
     代价是首屏一滚鼠标、高亮框就自己跳 —— 用户没点任何东西，滚轮本该用来翻页浏览。
     焦点框（.ig-tile.on）只由显式操作产生：点格子，或按方向键走格。
     关系态槽位的滚轮轮换是另一回事：那个槽确实有多个并列候选可换，拦它是有明确
     对象的，见 RecipeCard.SlotCell —— 不要因为这里删了就顺手把那里也删掉。 */
  if (items.length === 0) {
    return <div className="ed-placeholder">没有匹配的物品。</div>;
  }

  return (
    <div className="ig-wrap">
      <div className="ig-grid" ref={gridRef} tabIndex={0} role="grid" aria-label="物品网格"
        aria-rowcount={Math.ceil(items.length / windowRows.columns)} aria-colcount={windowRows.columns}
        style={{height: windowRows.totalHeight}} onKeyDown={onKeyDown} {...hoverProps()}>
        <div className="ig-window" style={{top: windowRows.offset,
          gridTemplateColumns: `repeat(${windowRows.columns}, minmax(0, 1fr))`}}>
        {items.slice(windowRows.start, windowRows.end).map(it => {
          const ready = it.iconStatus === 'ready';
          const on = selectedId === it.id;
          const why = iconReasonText(it.iconReason);
          return (
            <button type="button" key={it.id} data-item-id={it.id}
              data-hover-item={it.id}
              className={`ig-tile${on ? ' on' : ''}`}
              title={`${it.displayName}\n${it.id}`
                + `\n单击速览配方 · R 看合成 · U 看用途`
                + (ready ? '' : `\n没有图标：${why || '目录里没有这一项'}`)}
              onClick={e => {
                /* 第一下单击就出速览 —— 先选中、再双击是多余的一步。 */
                onSelect(it.id);
                const r = e.currentTarget.getBoundingClientRect();
                onQuick(it.id, {x: r.left, y: r.bottom});
              }}
              onContextMenu={e => onContextMenu?.(e, it.id)}>
              <span className="ig-icon">
                {ready
                  ? <img src={iconUrl(packId, it.id, generation ?? it.generation)} alt="" loading="lazy"/>
                  : <span className="ig-ph" title={why}>{it.displayName.slice(0, 1)}</span>}
              </span>
              <span className="ig-name">{it.displayName}</span>
            </button>
          );
        })}
        </div>
      </div>
    </div>
  );
}

export {ItemQuickView} from './PublishedItemQuickView';

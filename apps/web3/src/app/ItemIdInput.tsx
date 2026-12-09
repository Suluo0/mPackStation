import {useEffect, useRef, useState} from 'react';
import {noteIndexSearchActivity} from '../api/indexActivity';
import {useCatalog} from './CatalogState';
import {useCatalogSearch} from './useCatalogSearch';
import {PublishedItemIcon} from './PublishedItemIcon';

/* 物品 ID 输入框（共享组件）：输入即搜的下拉选择。

   下拉打开后才请求最多十二条候选；关闭、输入变化及切包会释放旧请求。

   行首带图标：光看名字分不出「橡木木板」和「云杉木板」（StubItemSearch
   同一条结论），图标是最快的区分手段。

   键盘：↑↓ 移动高亮，Enter 采纳高亮项（无高亮则保留手输值），
   Esc 关闭下拉。点选行用 onMouseDown（抢在 blur 关闭之前）。

   手输了一个目录里不存在的 ID 时，下拉给一条提示，别让用户以为搜不到 = 输对了。 */
export function ItemIdInput({value, onChange, placeholder}: {
  value: string;
  onChange: (v: string) => void;
  placeholder?: string;
}) {
  const {packId} = useCatalog();
  const [open, setOpen] = useState(false);
  const [hi, setHi] = useState(-1);
  const blurTimer = useRef<number | null>(null);

  const {result, loading, error} = useCatalogSearch(value, 12, open && !!value.trim());
  const hits = result?.hits ?? [];
  const unknown = value.trim() !== '' && !!result && hits.length === 0 && !loading && !error;
  useEffect(() => () => { if (blurTimer.current !== null) window.clearTimeout(blurTimer.current); }, []);

  const adopt = (id: string) => {
    onChange(id);
    setOpen(false);
    setHi(-1);
  };

  return (
    <span className="si-wrap">
      <input
        className="p-input"
        value={value}
        placeholder={placeholder}
        role="combobox" aria-expanded={open && (hits.length > 0 || unknown || loading || !!error)}
        onChange={e => { if(packId&&e.target.value.trim())noteIndexSearchActivity(); onChange(e.target.value.trim()); setOpen(true); setHi(-1); }}
        onFocus={() => { if (blurTimer.current !== null) { window.clearTimeout(blurTimer.current); blurTimer.current = null; } setOpen(true); }}
        onBlur={() => { blurTimer.current = window.setTimeout(() => setOpen(false), 150); }}
        onKeyDown={e => {
          if (!open || hits.length === 0) {
            if (e.key === 'Escape') setOpen(false);
            return;
          }
          if (e.key === 'ArrowDown') { e.preventDefault(); setHi(h => Math.min(h + 1, hits.length - 1)); }
          else if (e.key === 'ArrowUp') { e.preventDefault(); setHi(h => Math.max(h - 1, -1)); }
          else if (e.key === 'Enter') { e.preventDefault(); adopt((hits[hi] ?? hits[0]).id); }
          else if (e.key === 'Escape') { setOpen(false); setHi(-1); }
        }}/>
      {open && (hits.length > 0 || unknown || loading || !!error) && (
        <div className="si-dd head-dd" role="listbox">
          {hits.map((item, i) => (
            <div key={item.id}
              role="option" aria-selected={i === hi}
              className={`p-row click${i === hi ? ' on' : ''}`}
              style={i === hi ? {background: 'var(--mc-hover)'} : undefined}
              onMouseDown={e => { e.preventDefault(); adopt(item.id); }}
              onMouseEnter={() => setHi(i)}>
              {packId && result && <PublishedItemIcon pack={packId} generation={result.generation} item={item}/>}
              <span className="grow">{item.displayName}</span>
              <span className="sub">{item.id}</span>
            </div>
          ))}
          {loading && <div className="p-row na"><span className="sub">正在查找物品…</span></div>}
          {error && <div className="p-row na"><span className="sub">{error}</span></div>}
          {unknown && (
            <div className="p-row na">
              <span className="sub">目录里没有「{value.trim()}」—— 检查拼写，或先在索引态确认该物品已解析。</span>
            </div>
          )}
        </div>
      )}
    </span>
  );
}

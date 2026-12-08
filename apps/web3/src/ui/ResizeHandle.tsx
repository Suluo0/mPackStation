import {useRef, useState} from 'react';

/** 两块区域之间的分隔条：指针捕获避免拖出边界后失效，键盘也可调整。 */
export function ResizeHandle({orientation, value, min, max, onChange, label, className = '', reverse = false}: {
  orientation: 'vertical' | 'horizontal';
  value: number; min: number; max: number;
  onChange: (value: number) => void;
  label: string; className?: string;
  /** 右侧区域向左拖动时增大。 */
  reverse?: boolean;
}) {
  const start = useRef<{pointer: number; at: number; value: number} | null>(null);
  const [dragging, setDragging] = useState(false);
  const clamp = (v: number) => Math.min(max, Math.max(min, v));
  return <div role="separator" tabIndex={0} aria-label={label}
    aria-orientation={orientation} aria-valuemin={min} aria-valuemax={max} aria-valuenow={Math.round(value)}
    className={`resize-handle ${className}`} data-dragging={dragging}
    onDoubleClick={() => onChange(min)}
    onPointerDown={e => {
      if (e.button !== 0) return;
      e.preventDefault();
      e.currentTarget.focus();
      e.currentTarget.setPointerCapture(e.pointerId);
      start.current = {pointer: e.pointerId, at: orientation === 'vertical' ? e.clientX : e.clientY, value};
      setDragging(true);
    }}
    onPointerMove={e => {
      const s = start.current;
      if (!s || s.pointer !== e.pointerId) return;
      const delta = orientation === 'vertical' ? e.clientX - s.at : s.at - e.clientY;
      onChange(clamp(s.value + (reverse ? -delta : delta)));
    }}
    onLostPointerCapture={() => { start.current = null; setDragging(false); }}
    onPointerCancel={() => { start.current = null; setDragging(false); }}
    onPointerUp={e => {
      if (e.currentTarget.hasPointerCapture(e.pointerId)) e.currentTarget.releasePointerCapture(e.pointerId);
      start.current = null; setDragging(false);
    }}
    onKeyDown={e => {
      const step = e.shiftKey ? 40 : 10;
      const decrease = orientation === 'vertical' ? 'ArrowLeft' : 'ArrowDown';
      const increase = orientation === 'vertical' ? 'ArrowRight' : 'ArrowUp';
      if (![decrease, increase, 'Home', 'End'].includes(e.key)) return;
      e.preventDefault(); e.stopPropagation();
      const delta = (e.key === increase ? step : -step) * (reverse ? -1 : 1);
      onChange(e.key === 'Home' ? min : e.key === 'End' ? max : clamp(value + delta));
    }}/>
}

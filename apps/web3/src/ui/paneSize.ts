import {useCallback, useEffect, useState} from 'react';

export function useWorkspaceBounds() {
  const [bounds, setBounds] = useState(() => ({width: window.innerWidth, height: window.innerHeight}));
  useEffect(() => {
    const update = () => setBounds({width: window.innerWidth, height: window.innerHeight});
    window.addEventListener('resize', update);
    return () => window.removeEventListener('resize', update);
  }, []);
  return bounds;
}

/** 观察实际宿主，主侧栏调整时内部边界也随之更新。 */
export function usePaneBounds() {
  const [element, ref] = useState<HTMLDivElement | null>(null);
  const [width, setWidth] = useState(0);
  useEffect(() => {
    if (!element) return;
    const update = () => setWidth(element.clientWidth);
    update();
    const observer = new ResizeObserver(update);
    observer.observe(element);
    return () => observer.disconnect();
  }, [element]);
  return {ref, width};
}

/** 缩窄窗口只限制显示尺寸，保留用户期望，重新展开时可恢复。 */
export function usePaneSize(key: string | undefined, min: number, limit: number, initial = min) {
  const max = Math.max(min, limit);
  const [desired, setDesired] = useState<number | null>(() => {
    try {
      const stored = key ? localStorage.getItem(key) : null;
      const size = stored == null ? NaN : Number(stored);
      return Number.isFinite(size) && size >= min ? size : null;
    } catch { return null; }
  });
  const resize = useCallback((size: number) => {
    if (!Number.isFinite(size)) return;
    const next = Math.min(max, Math.max(min, size));
    setDesired(next);
    if (key) {
      try { localStorage.setItem(key, String(next)); } catch { /* 当前会话仍可调整 */ }
    }
  }, [key, max, min]);
  return {value: Math.min(max, Math.max(min, desired ?? initial)), min, max, resize};
}

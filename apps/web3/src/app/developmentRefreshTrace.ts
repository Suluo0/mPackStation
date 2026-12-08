type ViteHotContext = NonNullable<ImportMeta['hot']>;

export const refreshTraceKey = 'web3.refreshTrace.v1';
const maxEntries = 40;
type TraceKind = 'document-start' | 'module-update' | 'full-reload-request' | 'module-invalidated' | 'dev-disconnected' | 'dev-connected';
type Detail = Record<string, string | number | string[]>;
type Entry = {at: string; kind: TraceKind; detail: Detail};
type Storage = Pick<globalThis.Storage, 'getItem' | 'setItem'>;
const kinds: TraceKind[] = ['document-start', 'module-update', 'full-reload-request', 'module-invalidated', 'dev-disconnected', 'dev-connected'];

/** A bounded, tab-local trace. Storage failures must never affect the workbench. */
export function createRefreshRecorder(storage: Storage, now = () => new Date()) {
  return (kind: TraceKind, detail: Detail = {}) => {
    try {
      const raw = storage.getItem(refreshTraceKey);
      let previous: Entry[] = [];
      if (raw && raw.length <= 32768) {
        try {
          const parsed: unknown = JSON.parse(raw);
          if (Array.isArray(parsed)) previous = parsed.filter((e): e is Entry =>
            !!e && typeof e === 'object' && typeof e.at === 'string' && kinds.includes(e.kind) &&
            !!e.detail && typeof e.detail === 'object').slice(-(maxEntries - 1));
        } catch { /* Corrupt diagnostic data is disposable. */ }
      }
      const safe = Object.fromEntries(Object.entries(detail).slice(0, 6).map(([key, value]) => [key.slice(0, 40),
        Array.isArray(value) ? value.slice(0, 12).map(path => path.slice(0, 200)) : typeof value === 'string' ? value.slice(0, 400) : value]));
      const entries = [...previous, {at: now().toISOString(), kind, detail: safe}];
      let encoded = JSON.stringify(entries);
      while (encoded.length > 32768 && entries.length > 1) { entries.shift(); encoded = JSON.stringify(entries); }
      storage.setItem(refreshTraceKey, encoded);
    } catch { /* Disabled or full session storage is not a product failure. */ }
  };
}

/** Only installed by the development entry; no timers, requests or UI controls. */
export function installDevelopmentRefreshTrace(hot: ViteHotContext) {
  let saved: globalThis.Storage;
  try { saved = window.sessionStorage; }
  catch { return () => {}; }
  const save = createRefreshRecorder(saved);
  const record = (kind: TraceKind, detail: Detail = {}) => {
    save(kind, detail);
    try {
      // Inspector-readable evidence, without adding anything to the product UI.
      document.documentElement.setAttribute('data-development-refresh-trace', saved.getItem(refreshTraceKey) ?? '[]');
    } catch { /* Inspection must not affect the page. */ }
  };
  const navigation = performance.getEntriesByType('navigation')[0] as PerformanceNavigationTiming | undefined;
  record('document-start', {navigation: navigation?.type ?? 'unknown', timeOrigin: performance.timeOrigin});
  const update = (payload: {updates: {path: string}[]}) => record('module-update', {paths: payload.updates.map(v => v.path.split('?')[0])});
  const reload = (payload: {path?: string; triggeredBy?: string}) => record('full-reload-request', {path: payload.path ?? '', triggeredBy: payload.triggeredBy ?? ''});
  const invalidated = (payload: {path: string; firstInvalidatedBy: string}) => record('module-invalidated', {path: payload.path, firstInvalidatedBy: payload.firstInvalidatedBy});
  const connected = () => record('dev-connected');
  const disconnected = () => record('dev-disconnected');
  hot.on('vite:afterUpdate', update);
  hot.on('vite:beforeFullReload', reload);
  hot.on('vite:invalidate', invalidated);
  hot.on('vite:ws:connect', connected);
  hot.on('vite:ws:disconnect', disconnected);
  return () => {
    hot.off('vite:afterUpdate', update); hot.off('vite:beforeFullReload', reload);
    hot.off('vite:invalidate', invalidated); hot.off('vite:ws:connect', connected); hot.off('vite:ws:disconnect', disconnected);
    document.documentElement.removeAttribute('data-development-refresh-trace');
  };
}

import {StrictMode, useEffect, useMemo, useState} from 'react';
import {createRoot} from 'react-dom/client';
import {MemoryRouter} from './fixtureRouter';
import {Ctx, type CatalogState} from '../app/CatalogState';
import {CatalogResourceClient} from '../app/catalogResourceClient';
import {ModeIndex} from '../editor/ModeIndex';
import {useUrlPatch, useUrlState} from '../app/url';
import '../styles/tokens.css';
import '../styles/themes.css';
import '../styles/base.css';
import '../editor/editor.css';
import '../panels/panels.css';

// No project data or server writes: generate only each requested page, not all 10,017 rows.
const count = 10017, generation = 'window-fixture';
const envelope = {generation, stale: false, completeness: 'complete'};
const icon = {status: 'none', mime: '', width: 0, height: 0, rendererVersion: '', inputSha256: '', reason: ''};
const idAt = (i: number) => i === 0 ? 'minecraft:bamboo_door' : `fixture:item_${String(i).padStart(5, '0')}`;
const nameAt = (i: number) => i === 0 ? '竹门' : `物品 ${i}`;
const indexOf = (id: string) => id === 'minecraft:bamboo_door' ? 0 : Number(id.split('_').pop());
let fail = false, hold = false;
const waiting: (() => void)[] = [];
const requests: {path: string; query: Record<string, string>}[] = [];
const originalFetch = window.fetch;
window.fetch = async input => {
  const url = new URL(String(input), location.origin);
  requests.push({path: url.pathname, query: Object.fromEntries(url.searchParams)});
  if (requests.length > 100) requests.shift();
  if (hold) await new Promise<void>(resolve => waiting.push(resolve));
  if (fail) return new Response(JSON.stringify({error: {code: 'fixture_failure', message: '读取失败（回归夹具）'}}), {status: 503});
  let body: unknown;
  if (url.pathname.endsWith('/stats')) body = {...envelope, items: count, recipes: 40000, craftableItems: 5000};
  else if (url.pathname.endsWith('/names')) body = {...envelope, locale: 'zh_cn', kind: 'item_model', registry: 'item', missing: [],
    resolved: (url.searchParams.get('ids') ?? '').split(',').map(id => { const i = indexOf(id); return {id, keyId: `key-${i}`, displayName: nameAt(i), resolvedLocale: 'zh_cn', icon}; })};
  else if (url.pathname.endsWith('/resources')) {
    const total = url.searchParams.get('q') === 'empty' ? 0 : count;
    const limit = Number(url.searchParams.get('limit') ?? 200);
    const cursor = url.searchParams.get('cursor')?.split(':');
    let start = url.searchParams.get('seek') === 'last' ? Math.max(0, total - limit) : 0;
    let length = limit;
    if (cursor) { const at = Number(cursor[1]); start = cursor[0] === 'next' ? at : Math.max(0, at - limit); if (cursor[0] === 'previous') length = at - start; }
    const end = Math.min(total, start + length);
    body = {...envelope, locale: 'zh_cn', total, nextCursor: end < total ? `next:${end}` : '', previousCursor: start ? `previous:${start}` : '',
      resources: Array.from({length: end - start}, (_, n) => { const i = start + n; return {keyId: `key-${i}`, id: idAt(i), kind: 'item_model', registry: 'item', displayName: nameAt(i), resolvedLocale: 'zh_cn', type: '', availability: 'available', sourceId: 'fixture', sourceName: 'Fixture', definitionId: `def-${i}`, definitionPath: `models/${i}.json`, relations: []}; })};
  } else return new Response('{}', {status: 404});
  return new Response(JSON.stringify(body), {status: 200, headers: {'Content-Type': 'application/json'}});
};

function Fixture() {
  const {packId} = useUrlState(), patch = useUrlPatch();
  const client = useMemo(() => new CatalogResourceClient(packId ?? 'fixture', 'zh_cn'), [packId]);
  useEffect(() => { client.invalidate(); return () => client.dispose(); }, [client]);
  const [record, setRecord] = useState('');
  const state = useMemo<CatalogState>(() => ({packId, resourceClient: client, catalog: null, status: null, locale: 'zh_cn', setLocale: () => {},
    itemById: new Map(), tagById: new Map(), recipesByInput: new Map(), recipesByOutput: new Map(), unstructuredByMention: new Map(), namespaces: [],
    reload: async () => client.invalidate(), rebuild: async () => client.invalidate(), refreshing: false, error: null}), [client, packId]);
  return <Ctx.Provider value={state}><main style={{height: '100vh', display: 'flex', flexDirection: 'column'}}>
    <div style={{padding: 10, display: 'flex', gap: 8, flexWrap: 'wrap'}}>
      <button onClick={() => { fail = true; client.invalidate(); }}>启用读取失败</button>
      <button onClick={() => { fail = false; hold = false; waiting.splice(0).forEach(resolve => resolve()); client.invalidate(); }}>恢复读取</button>
      <button onClick={() => { hold = true; client.invalidate(); }}>挂起读取</button>
      <button onClick={() => { hold = false; waiting.splice(0).forEach(resolve => resolve()); }}>释放读取</button>
      <button onClick={() => patch({pack: packId === 'fixture-a' ? 'fixture-b' : 'fixture-a', q: null})}>切换项目</button>
      <button onClick={() => patch({q: 'empty'})}>空结果</button>
      <button onClick={() => patch({q: null})}>清除筛选</button>
      <button onClick={() => setRecord(JSON.stringify({requests, cache: client.stats(), tiles: document.querySelectorAll('.ig-tile').length, rows: document.querySelectorAll('.ed-table tbody tr').length}))}>记录窗口</button>
    </div>
    <output aria-label="窗口回归记录" style={{maxHeight: 120, overflow: 'auto'}}>{record}</output>
    <div className="editor" style={{flex: 1, minHeight: 0}}><ModeIndex/></div>
  </main></Ctx.Provider>;
}
const root = createRoot(document.getElementById('root')!);
root.render(<StrictMode><MemoryRouter initialEntries={['/?pack=fixture-a']}><Fixture/></MemoryRouter></StrictMode>);
if (import.meta.hot) import.meta.hot.dispose(() => { root.unmount(); window.fetch = originalFetch; });

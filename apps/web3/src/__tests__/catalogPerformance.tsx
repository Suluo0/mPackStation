import {useState} from 'react';
import {createRoot} from 'react-dom/client';
import {BrowserRouter} from './fixtureRouter';
import {CatalogProvider} from '../app/CatalogContext';
import {Ctx as PackCtx, type PackSummary} from '../app/PackSummaryState';
import {useUrlPatch, useUrlState} from '../app/url';
import {useHotkeys} from '../app/useHotkeys';
import {ModeIndex} from '../editor/ModeIndex';
import {ModeGraph} from '../editor/ModeGraph';
import {EditorHeader} from '../editor/EditorHeader';
import {CatalogSearchResults} from '../panels/CatalogSearchResults';
import '../panels/panels.css';
import type {ItemCatalog, CatalogRecipeRef} from '../api/catalog';
import {compactFixture} from './compactCatalogFixture';
import '../styles/tokens.css';
import '../styles/themes.css';
import '../styles/base.css';
import '../ui/ui.css';
import '../editor/editor.css';

const items: ItemCatalog['items'] = Array.from({length: 38235}, (_, i) => ({
  id: i === 0 ? 'minecraft:bamboo_door' : i === 1 ? 'minecraft:bamboo_planks' : `fixture:item_${i}`,
  displayName: i === 0 ? '竹门' : i === 1 ? '竹板' : `测试物品 ${i}`,
  resolvedLocale: 'zh_cn', evidence: 'model', modelPath: '', iconStatus: 'missing', iconReason: 'fixture',
  names: [], tags: ['fixture:browse'],
}));
const doorRefs: CatalogRecipeRef[] = [
  ...[0, 1, 3, 4, 6, 7].map(slot => ({role: 'input' as const, kind: 'item' as const, id: 'minecraft:bamboo_planks', slot, alternative: 0, count: 1})),
  {role: 'output', kind: 'item', id: 'minecraft:bamboo_door', slot: 0, alternative: 0, count: 3},
];
const catalog: ItemCatalog = {revision: 1, builtAt: 1, locale: 'zh_cn', availableLocales: ['zh_cn', 'en_us'], warnings: [], items, blocks: [], tags: [],
  recipes: [{id: 'minecraft:bamboo_door', type: 'minecraft:crafting_shaped', status: 'parsed', diagnostics: [],
    payload: {pattern: ['##', '##', '##']}, refs: doorRefs},
    ...Array.from({length: 19334}, (_, i) => ({id: `fixture:unsupported_${i}`, type: 'fixture:machine', status: 'unsupported', diagnostics: [], refs: [], payload: {type: 'fixture:machine'}}))],
};
// This fixture never calls the real API or writes project data.
window.fetch = async (input, options) => {
  if (options?.signal?.aborted) throw new DOMException('Aborted', 'AbortError');
  const url = new URL(String(input), location.origin);
  if (url.pathname.endsWith('/catalog/status')) return new Response(JSON.stringify({sourceRevision: 1, builtRevision: 1, status: 'succeeded', builtAt: 1, lastError: '', warnings: [], stale: false}));
  if (url.pathname.endsWith('/catalog') && url.searchParams.get('view') === 'workbench-compact') return new Response(JSON.stringify(compactFixture(catalog)));
  if (url.pathname.includes('/catalog/items/')) return new Response(JSON.stringify({...items[0], names: [{locale: 'zh_cn', name: '竹门', key: '', source: 'fixture'}, {locale: 'fr_fr', name: 'Porte en bambou', key: '', source: 'fixture'}]}));
  throw new Error(`Unexpected fixture request: ${url.pathname}`);
};
const summary: PackSummary = {packId: 'fixture-perf', anchorPackId: 'fixture-perf', pack: null, health: null, locks: [], pendingConflicts: [], tasks: [], score: 0, alertCount: 0, loading: false, error: null, refresh: () => {}};

function Fixture() {
  const {mode, q} = useUrlState();
  const patch = useUrlPatch();
  const [narrow, setNarrow] = useState(false);
  useHotkeys();
  return <div style={{height: '100vh', display: 'flex', flexDirection: 'column'}}>
    <div style={{padding: 8, display: 'flex', gap: 8}}>
      <span>38,235 物品 · 19,334 未结构化配方</span>
      <button onClick={() => patch({pack: 'fixture-perf', mode: null, view: null, q: null})}>全部物品</button>
      <button onClick={() => patch({mode: null, view: null, q: 'minecraft:bamboo_door'})}>只看竹门</button>
      <button onClick={() => patch({q: '#browse'})}>标签搜索</button>
      <button onClick={() => setNarrow(v => !v)}>调整网格宽度</button>
    </div>
    {q && <aside style={{maxHeight: 180, overflow: 'auto'}} aria-label="搜索结果预览"><CatalogSearchResults q={q}/></aside>}
    <div className="editor" style={{width: narrow ? 420 : '100%', maxWidth: 1100, alignSelf: 'center'}}>
      <EditorHeader/>{mode === 'graph' ? <ModeGraph/> : <ModeIndex/>}
    </div>
  </div>;
}
createRoot(document.getElementById('root')!).render(<BrowserRouter><PackCtx.Provider value={summary}><CatalogProvider><Fixture/></CatalogProvider></PackCtx.Provider></BrowserRouter>);

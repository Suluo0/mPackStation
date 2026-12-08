/** Actual PackMenu regression, with no requests reaching the shared service. */
import {useState} from 'react';
import {createRoot} from 'react-dom/client';
import {MemoryRouter} from './fixtureRouter';
import {PackMenu} from '../app/PackMenu';
import {Ctx, type PackSummary} from '../app/PackSummaryState';
import type {Task} from '../api/tasks';
import {initTheme} from '../app/theme';
import '../styles/tokens.css';
import '../styles/themes.css';
import '../styles/base.css';
import '../app/frame.css';
import '../ui/ui.css';

let imported = false;
let failRead = false;
const date = '2026-10-08T00:00:00Z';
const pack = (id: string, name: string) => ({id, name, iconUrl: null, mcVersion: '1.21.1',
  loader: 'neoforge', packVersion: '1.0.0', modCount: {total: 194, installed: 194, selected: 194},
  conflicts: {resolved: 0, pending: 0}, edits: {recipes: 0, structures: 0, ores: 0, quests: 0},
  alerts: {crashes: 0, updatable: 0}, lastEditedAt: date, createdAt: date});
window.fetch = async (input, init) => {
  const url = new URL(input instanceof Request ? input.url : String(input), location.href);
  const method = init?.method ?? (input instanceof Request ? input.method : 'GET');
  if (method !== 'GET' || url.pathname !== '/api/dashboard') throw new Error('夹具禁止共享后端请求');
  if (failRead) return new Response(JSON.stringify({message: 'fixture failure'}), {status: 503});
  return new Response(JSON.stringify({packs: [pack('old', '原有项目'), ...(imported ? [pack('new', '新导入项目')] : [])],
    lastEditedPackId: null, todayResolvedCount: 0}), {status: 200, headers: {'Content-Type': 'application/json'}});
};

function Fixture() {
  const [tasks, setTasks] = useState<Task[]>([]);
  const summary: PackSummary = {packId: null, anchorPackId: null, pack: null, health: null,
    locks: [], pendingConflicts: [], tasks, score: 100, alertCount: 0, loading: false, error: null, refresh: () => {}};
  return <Ctx.Provider value={summary}>
    <div style={{padding: 30}}>
      <PackMenu/>
      <div style={{marginTop: 300}} onMouseDown={e => e.stopPropagation()}>
        <button onClick={() => { imported = true; setTasks([{id: 'import-1', type: 'import-pack', title: 'Import pack',
          packId: null, packName: null, status: 'success', progress: 100, error: null, startedAt: date, finishedAt: date}]); }}>完成夹具导入</button>
        <button onClick={() => { failRead = true; }}>模拟列表失败</button>
        <button onClick={() => { failRead = false; }}>恢复列表读取</button>
      </div>
    </div>
  </Ctx.Provider>;
}
initTheme();
createRoot(document.getElementById('root')!).render(<MemoryRouter><Fixture/></MemoryRouter>);

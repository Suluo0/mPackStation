import {StrictMode, useState} from 'react';
import {createRoot} from 'react-dom/client';
import {MemoryRouter} from './fixtureRouter';
import {NavTree} from '../app/NavTree';
import {useUrlPatch, useUrlState} from '../app/url';
import {Ctx as SummaryContext, type PackSummary} from '../app/PackSummaryState';
import {Ctx as CatalogContext, type CatalogState} from '../app/CatalogState';
import {modSchema} from '../api/mods';
import type {WorkbenchFolder} from '../api/folders';
import {initTheme} from '../app/theme';
import '../styles/tokens.css';
import '../styles/themes.css';
import '../styles/base.css';
import '../app/frame.css';
import '../ui/ui.css';
import '../panels/panels.css';

// All transport is local to this fixture. No fallback reaches the shared API.
const storage = 'mpack-folder-ui-fixture-v1';
type Database = Record<string, {folders: WorkbenchFolder[]; category: string}>;
let db: Database = JSON.parse(sessionStorage.getItem(storage) ?? '{}');
const pack = (id: string) => db[id] ??= {folders: [], category: ''};
let record: (line: string) => void = () => {};
let renderDatabase: (text: string) => void = () => {};
let failCreate = false, failMove = false;
let pauseRead = false, releaseRead: (() => void) | null = null;
let sequence = 0;
const persist = () => {sessionStorage.setItem(storage, JSON.stringify(db)); renderDatabase(JSON.stringify(db));};
const response = (data: unknown, status = 200) => new Response(JSON.stringify(data), {status, headers: {'content-type': 'application/json'}});
const error = (code: string, status: number) => response({error: {code, message: '夹具错误'}}, status);
const date = '2026-10-09T00:00:00Z';
const mod = (id: string) => modSchema.parse({id: 'fixture-mod', canonicalModId: 'fixture', selectionId: 'fixture-selection', packId: id,
  source: 'local', projectId: null, versionId: null, displayName: '验收模组', fileName: 'fixture.jar', sha1: null,
  status: 'disabled', required: false, mirrorSource: null, mirrorProjectId: null, origin: 'manual',
  addedAt: date, updatedAt: date, category: pack(id).category, nameZh: null, description: null, contentKinds: {}});
window.fetch = async (input, init) => {
  const url = new URL(input instanceof Request ? input.url : String(input), location.href);
  const method = init?.method ?? 'GET';
  const body = init?.body ? JSON.parse(String(init.body)) : null;
  record(`${method} ${url.pathname} ${body ? JSON.stringify(body) : ''}`);
  const match = url.pathname.match(/^\/api\/packs\/(fixture-[ab])\/folders(?:\/([^/]+))?$/);
  if (match) {
    const current = pack(match[1]), id = match[2];
    if (method === 'GET') {
      const copy = current.folders.map(f => ({...f}));
      if (pauseRead) {pauseRead = false; await new Promise<void>(resolve => {releaseRead = resolve;});}
      return response({items: copy, total: copy.length, next_cursor: null});
    }
    if (method === 'POST') {
      if (failCreate) {failCreate = false; return error('conflict',409);}
      if (current.folders.some(f => f.area === body.area && f.parentId === body.parentId && f.name === body.name)) return error('conflict',409);
      const parent = body.parentId ? current.folders.find(f => f.id === body.parentId && f.area === body.area) : null;
      if (body.parentId && !parent) return error('pack_not_found',404);
      const newId = `wdir-fixture-${Date.now()}-${++sequence}`;
      const folder = {id: newId, area: body.area, parentId: body.parentId, name: body.name,
        ...(body.area === 'mods' ? {categoryKey: newId} : {})};
      current.folders.push(folder); persist(); return response(folder,201);
    }
    const folder = current.folders.find(f => f.id === id);
    if (!folder) return error('pack_not_found',404);
    if (method === 'PATCH') {folder.name = body.name; persist(); return response(folder);}
    if (method === 'DELETE') {
      if (current.folders.some(f => f.parentId === id) || current.category === folder.categoryKey) return error('conflict',409);
      current.folders = current.folders.filter(f => f.id !== id); persist(); return new Response(null,{status:204});
    }
  }
  const mods = url.pathname.match(/^\/api\/packs\/(fixture-[ab])\/mods(?:\/fixture-mod)?$/);
  if (mods && method === 'GET') return response({items:[mod(mods[1])],total:1,next_cursor:null});
  if (mods && method === 'PATCH') {
    if (failMove) {failMove = false; return error('conflict',409);}
    if (body.category?.startsWith('wdir-') && !pack(mods[1]).folders.some(f => f.categoryKey === body.category)) return error('pack_not_found',404);
    pack(mods[1]).category = body.category; persist(); return response(mod(mods[1]));
  }
  if (method === 'GET' && url.pathname.endsWith('/assets')) return response({items:[],total:0,next_cursor:null});
  if (method === 'GET' && url.pathname.endsWith('/content')) return response({items:[],total:0,next_cursor:null});
  if (method === 'GET' && url.pathname.endsWith('/quests')) return error('quest_book_not_found',404);
  throw new Error(`夹具禁止未声明请求 ${method} ${url.pathname}`);
};

function Fixture() {
  const {packId} = useUrlState();
  const patch = useUrlPatch();
  const [mount, setMount] = useState(0);
  const [calls,setCalls] = useState<string[]>([]);
  const [database,setDatabase] = useState(JSON.stringify(db));
  record = line => setCalls(rows => [...rows,line]); renderDatabase = setDatabase;
  const summary: PackSummary = {packId,anchorPackId:packId,pack:{id:packId!,name:`目录验收 ${packId}`,iconUrl:null,
    mcVersion:'1.21.1',loader:'neoforge',packVersion:'0.1.0',modCount:{total:1,installed:0,selected:0},
    conflicts:{resolved:0,pending:0},edits:{recipes:0,structures:0,ores:0,quests:0},alerts:{crashes:0,updatable:0},lastEditedAt:date,createdAt:date},
    health:null,locks:[],pendingConflicts:[],tasks:[],score:100,alertCount:0,loading:false,error:null,refresh:()=>{}};
  const catalog: CatalogState = {packId,resourceClient:null,catalog:null,status:null,locale:'zh_cn',setLocale:()=>{},itemById:new Map(),tagById:new Map(),
    recipesByOutput:new Map(),recipesByInput:new Map(),unstructuredByMention:new Map(),namespaces:[],reload:async()=>{},rebuild:async()=>{},refreshing:false,error:null};
  return <SummaryContext.Provider value={summary}><CatalogContext.Provider value={catalog}>
    <div style={{padding:12,display:'flex',gap:16,height:'95vh'}}>
      <div style={{width:360,border:'1px solid var(--mc-line)',display:'flex'}}><NavTree key={mount}/></div>
      <div style={{flex:1,minWidth:0,overflow:'auto'}}>
        <h2>目录验收夹具 · 不写共享项目</h2>
        <button onClick={()=>setMount(v=>v+1)}>重新挂载目录树</button>
        <button onClick={()=>patch({pack:packId==='fixture-a'?'fixture-b':'fixture-a'})}>切换项目</button>
        <button onClick={()=>{failCreate=true;}}>下次创建失败</button>
        <button onClick={()=>{failMove=true;}}>下次移入失败</button>
        <button onClick={()=>{pauseRead=true;setMount(v=>v+1);}}>暂停下一次目录读取</button>
        <button onClick={()=>{releaseRead?.();releaseRead=null;}}>释放暂停读取</button>
        <button onClick={()=>{db={};persist();setMount(v=>v+1);}}>重置夹具</button>
        <p>当前项目：{packId}</p><pre aria-label="夹具目录与成员">{database}</pre>
        <pre aria-label="请求记录">{calls.join('\n')}</pre>
      </div>
    </div>
  </CatalogContext.Provider></SummaryContext.Provider>;
}
initTheme();
const fixtureRoot = createRoot(document.getElementById('root')!);
fixtureRoot.render(<StrictMode><MemoryRouter initialEntries={['/?pack=fixture-a']}><Fixture/></MemoryRouter></StrictMode>);
if (import.meta.hot) import.meta.hot.dispose(()=>fixtureRoot.unmount());

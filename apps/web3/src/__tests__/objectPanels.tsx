import {useState} from 'react';
import {createRoot} from 'react-dom/client';
import {MemoryRouter} from './fixtureRouter';
import {Ctx as SummaryContext, type PackSummary} from '../app/PackSummaryState';
import {Ctx as CatalogContext, type CatalogState} from '../app/CatalogState';
import {useUrlPatch, useUrlState} from '../app/url';
import {SourcesPanel} from '../panels/SourcesPanel';
import {StorePanel} from '../panels/StorePanel';
import {ReleasesPanel} from '../panels/ReleasesPanel';
import {VcsPanel} from '../panels/VcsPanel';
import {IconRail} from '../app/IconRail';
import {ToolPanel} from '../panels/ToolPanel';
import {PackAssetsPanel} from '../panels/PackAssetsPanel';
import {QuestPanel} from '../panels/QuestPanel';
import {ContentPanel} from '../panels/ContentPanel';
import {ModeEdit} from '../editor/ModeEdit';
import {RunBar} from '../dock/RunBar';
import {modSchema} from '../api/mods';
import {questBookSchema} from '../api/content';
import type {Task} from '../api/tasks';
import {initTheme} from '../app/theme';
import '../styles/tokens.css';
import '../styles/themes.css';
import '../styles/base.css';
import '../app/frame.css';
import '../ui/ui.css';
import '../panels/panels.css';
import '../editor/editor.css';

// Production panels, isolated transport. No request reaches the shared service;
// only the parse submission is allowed, and it returns an in-memory task.
const date = '2026-10-07T00:00:00Z';
let record: (line: string) => void = () => {};
let copied: (text: string) => void = () => {};
let taskStatus: Task['status'] = 'running';
let nextTask = 0;
let delaySubmission = false;
let release: (() => void) | null = null;
let liveSession = false;
let historyFails = false;
let releaseHistory: (() => void) | null = null;
let delayHistory = false;
const logLines = Array.from({length: 2505}, (_, index) => ({seq: index + 1, at: index * 1000,
  stream: 'stdout', level: ['TRACE', 'DEBUG', 'INFO', 'WARN', 'ERROR', 'FATAL', 'RAW', 'CUSTOM'][index % 8],
  text: index === 4 ? '早期关键字 NEEDLE 模组冲突' : `测试输出 ${index + 1}`}));
const streams: Array<{emit: (event: string, data?: unknown) => void}> = [];
const response = (body: unknown, status = 200) => new Response(JSON.stringify(body), {status, headers: {'content-type': 'application/json'}});
const page = (items: unknown[]) => ({items, total: items.length, next_cursor: null});
let vcsFailure: 'none' | 'legacy' | 'http' = 'none';
let vcsHistoryFails = false;
let vcsDelay = false;
let vcsPreviewFails = false;
let vcsRecreate = false;
let vcsManifest: 'unsupported' | 'current' | 'legacy' = 'unsupported';
let restoredAssets = false;
let restoreDelay = false;
let releaseRestore: (() => void) | null = null;
let releaseVcs: (() => void) | null = null;
let conflictEnabled = false, conflictFails = false, conflictDelay = false;
let deleteFails = false, deleteDelay = false, deletedDocument = false, deletedQuest = false;
let releaseDelete: (() => void) | null = null;
let backupFails = false, backupDelay = false, backupRecreate = false;
let releaseBackup: (() => void) | null = null;
let contentCount = 3, contentRevision = 2;
const backupFixtures = [
  {id: 'backup-workspace', path: 'content/fixture-content.json', label: '中文配方备份 · 最新与已应用内容', side: 'workspace', origin: 'content.delete', createdAt: date},
  {id: 'backup-raw', path: 'pack-log.json', label: '旧版依赖清单', side: 'external', origin: 'vcs.resolve', createdAt: date},
];
const documentFixture = (packId: string) => ({id: 'fixture-content', packId, kind: 'recipe', slug: 'fixture-recipe',
  title: '需要确认删除的中文配方 · 已应用', activeRevisionId: 'fixture-content-active', createdAt: date, updatedAt: date});
let releaseConflict: (() => void) | null = null;
let conflictFiles = [
  {path: 'content/中文配方.json', label: '中文配方', kind: 'recipe', diskHash: 'e'.repeat(64), workspaceHash: 'a'.repeat(64), diskExists: true, canImport: true, reason: '', workspace: '{"output":{"item":"minecraft:iron_nugget","count":2}}', external: '{"output":{"item":"minecraft:iron_nugget","count":3}}'},
  {path: 'pack-log.json', label: '整合包与模组依赖清单', kind: 'manifest', diskHash: '', workspaceHash: 'b'.repeat(64), diskExists: false, canImport: false, reason: '外部文件已删除，可选择用工作台内容重新生成', workspace: '{"name":"测试整合包"}', external: ''},
];
let vcsChanges = [{path: 'content/中文配方.json', status: ' M'}, {path: 'pack-log.json', status: '??'}];
const vcsState = () => ({available: true, initialized: true, dir: 'D:/fixture', branch: 'fixture', materialized: true, changes: vcsChanges});
const mod = (packId: string) => modSchema.parse({id: 'fixture-mod', canonicalModId: 'fixture', selectionId: 'fixture-selection',
  packId, source: 'modrinth', projectId: 'fixture-project', versionId: 'fixture-version', displayName: '验收模组',
  fileName: 'fixture.jar', sha1: null, status: 'installed', required: true, mirrorSource: null, mirrorProjectId: null,
  origin: 'manual', addedAt: date, updatedAt: date, nameZh: null, description: '用于解析状态边界验收。',
  contentKinds: taskStatus === 'success' ? {recipe: 1} : {}});
window.fetch = async (input, init) => {
  const url = new URL(input instanceof Request ? input.url : String(input), window.location.href);
  const method = init?.method ?? 'GET';
  record(`${method} ${url.pathname}${url.search}`);
  const backupMatch = url.pathname.match(/\/vcs\/backups\/([^/]+)(\/restore)?$/);
  if (method === 'GET' && url.pathname.endsWith('/vcs/backups')) {
    const q = url.searchParams.get('q') ?? '';
    const items = backupFixtures.filter(item => (item.label + item.path).includes(q));
    return response({items: url.searchParams.get('cursor') ? items.slice(1) : items.slice(0, 1), next_cursor: !url.searchParams.get('cursor') && items.length > 1 ? 'fixture-next' : null});
  }
  if (backupMatch && method === 'GET') {
    const backup = backupFixtures.find(item => item.id === backupMatch[1])!;
    const revision = url.searchParams.get('revision') ?? 'latest';
    const supported = backup.id !== 'backup-raw';
    return response({backup, revision, activeAvailable: supported, currentHash: `${contentRevision}`.padStart(64, '0'), raw: '{"format":0,"legacy":true}',
      file: {path: backup.path, label: backup.label, kind: supported ? 'recipe' : 'file', supported, recreate: backupRecreate, changed: true,
        currentRevision: backupRecreate ? 0 : contentRevision, reason: supported ? '' : '旧版依赖清单暂不能自动恢复，可下载原始文件',
        before: backupRecreate ? null : {output: {count: contentCount}}, after: supported ? {output: {count: revision === 'applied' ? 2 : 1}} : null}});
  }
  if (backupMatch && method === 'POST') {
    const body = JSON.parse(String(init?.body)); record(`备份恢复 ${JSON.stringify(body)}`);
    if (backupDelay) await new Promise<void>(resolve => {releaseBackup = resolve;});
    if (backupFails) return response({error: {code: 'vcs_backup_stale', message: '预览后内容已变化，请重新预览（夹具）'}}, 409);
    contentCount = body.revision === 'applied' ? 2 : 1; contentRevision++; deletedDocument = false;
    return response({restoredPath: 'content/fixture-content.json', exportPending: true});
  }
  if (method === 'DELETE') {
    record(`删除版本 ${new Headers(init?.headers).get('If-Match')} / ${url.searchParams.get('revisionId')}`);
    if (deleteDelay) await new Promise<void>(resolve => {releaseDelete = resolve;});
    if (deleteFails) return response({error: {code: 'content_delete_stale', message: '内容已经变化，请重新查看后再删除（夹具）'}}, 409);
    const isQuest = url.pathname.includes('/quests/');
    if (isQuest) deletedQuest = true; else deletedDocument = true;
    return response({deletedId: isQuest ? 'fixture-book' : 'fixture-content', exportPending: true});
  }
  if (method === 'GET' && url.pathname.endsWith('/vcs/conflicts')) {
    if (conflictFails) return response({error: {code: 'vcs_conflicts_unavailable', message: '冲突读取失败（夹具）'}}, 409);
    return response({files: conflictEnabled ? conflictFiles : []});
  }
  if (method === 'POST' && url.pathname.endsWith('/vcs/conflicts/resolve')) {
    const body = JSON.parse(String(init?.body)); record(`冲突决策 ${JSON.stringify(body)}`);
    if (conflictDelay) await new Promise<void>(resolve => {releaseConflict = resolve;});
    if (vcsFailure !== 'none') return response({error: {code: 'vcs_resolution_stale', message: '预览后文件已变化，请重新检查冲突（夹具）'}}, 409);
    conflictFiles = conflictFiles.filter(file => !body.decisions.some((decision: {path: string}) => decision.path === file.path));
    conflictEnabled = conflictFiles.length > 0;
    return response({resolvedPaths: body.decisions.map((d: {path: string}) => d.path), importedPaths: body.decisions.filter((d: {choice: string}) => d.choice === 'external').map((d: {path: string}) => d.path), exportPending: true, warning: ''});
  }
  if (method === 'POST' && url.pathname.endsWith('/vcs/restore/preview')) {
    if (vcsPreviewFails) return response({error: {code: 'vcs_snapshot_unavailable', message: '历史内容读取失败（夹具）'}}, 409);
    if (vcsDelay) await new Promise<void>(resolve => { releaseVcs = resolve; });
    const {commit} = JSON.parse(String(init?.body));
    return response({commit, files: [
      {path: 'content/中文配方.json', label: '中文配方', kind: 'recipe', supported: true, recreate: vcsRecreate, changed: true, currentRevision: vcsRecreate ? 0 : 2, reason: '', before: vcsRecreate ? null : {output: {item: 'minecraft:iron_nugget', count: 2}}, after: {output: {item: 'minecraft:iron_nugget', count: 1}}},
      {path: 'quests/book.json', label: '任务书', kind: 'quest', supported: true, recreate: vcsRecreate, changed: true, currentRevision: vcsRecreate ? 0 : 2, reason: '', before: vcsRecreate ? null : {nodes: [{title: '最新节点'}]}, after: {nodes: [{title: '历史节点'}]}},
      {path: 'pack-log.json', label: '整合包与依赖清单', kind: vcsManifest === 'unsupported' ? 'file' : 'manifest', supported: vcsManifest !== 'unsupported', changed: true, currentRevision: 0, currentHash: 'c'.repeat(64),
        reason: vcsManifest === 'unsupported' ? '清单不完整，不能恢复' : vcsManifest === 'legacy' ? '旧清单按已验证身份转换；未记录的资源文件保持当前选择' : '',
        before: {format: 3, assets: [{path: 'resourcepacks/current.zip', sha1: 'b'.repeat(40)}]},
        after: vcsManifest === 'legacy' ? {format: 2, mods: []} : {format: 3, assets: [{path: 'resourcepacks/original.zip', sha1: 'a'.repeat(40)}]}},
    ]});
  }
  if (method === 'POST' && url.pathname.endsWith('/vcs/restore')) {
    const body = JSON.parse(String(init?.body));
    record(`确认恢复 ${JSON.stringify(body)}`);
    if (restoreDelay) await new Promise<void>(resolve => { releaseRestore = resolve; });
    if (vcsFailure !== 'none') return response({error: {code: 'vcs_restore_stale', message: '预览后内容已经变化，请重新预览（夹具）'}}, 409);
    if (body.paths.includes('pack-log.json') && vcsManifest === 'current') restoredAssets = true;
    for (const path of body.paths) if (!vcsChanges.some(change => change.path === path)) vcsChanges.push({path, status: ' M'});
    return response({commit: body.commit, restoredPaths: body.paths, exportPending: true});
  }
  if (method === 'POST' && url.pathname.endsWith('/vcs/commit')) {
    const body = JSON.parse(String(init?.body));
    record(`勾选提交 ${JSON.stringify(body)}`);
    if (vcsDelay) await new Promise<void>(resolve => { releaseVcs = resolve; });
    if (vcsFailure === 'legacy') return response({...vcsState(), error: '提交被拒绝（旧响应夹具）'});
    if (vcsFailure === 'http') return response({error: {code: 'vcs_commit_failed', message: '提交被拒绝（夹具）'}}, 409);
    vcsChanges = vcsChanges.filter(change => !body.paths.includes(change.path));
    return response(vcsState());
  }
  if (method === 'POST' && /^\/api\/packs\/fixture-[ab]\/mods\/fixture-mod\/content\/parse$/.test(url.pathname)) {
    const taskId = `fixture-task-${++nextTask}`;
    if (delaySubmission) await new Promise<void>(resolve => { release = resolve; });
    return response({taskId, status: 'queued'});
  }
  if (method === 'PUT' && url.pathname.endsWith('/quests/draft')) return response({error: {code: 'revision_conflict', message: '任务书已被修改，请重新加载（夹具）'}}, 409);
  if (method !== 'GET') throw new Error('验收夹具禁止真实写入');
  if (url.pathname.endsWith('/folders')) return response(page([]));
  const packId = url.pathname.includes('fixture-b') ? 'fixture-b' : 'fixture-a';
  if (url.pathname.endsWith('/assets')) return response(page([{id: 'fixture-asset', kind: 'resourcepack', name: restoredAssets ? 'original.zip' : 'current.zip', path: restoredAssets ? 'resourcepacks/original.zip' : 'resourcepacks/current.zip', sha1: (restoredAssets ? 'a' : 'b').repeat(40), sizeBytes: 20}]));
  if (url.pathname.endsWith('/content')) return response(page(deletedDocument ? [] : [documentFixture(packId)]));
  if (url.pathname.endsWith('/content/fixture-content')) return deletedDocument ? response({error: {code: 'content_not_found', message: '文档不存在'}}, 404)
    : response({document: documentFixture(packId), revision: {id: contentRevision === 2 ? 'fixture-content-latest' : `fixture-content-latest-${contentRevision}`, documentId: 'fixture-content', state: 'draft', sourceRevisionId: null, revision: contentRevision, payload: {schema_version: 1, output: {count: contentCount}}, createdAt: date}});
  if (url.pathname.endsWith('/quests') && deletedQuest) return response({error: {code: 'quest_book_not_found', message: '任务书不存在'}}, 404);
  if (url.pathname.endsWith('/quests')) return response(questBookSchema.parse({id: 'fixture-book', packId, activeRevisionId: null,
    revision: {id: 'fixture-revision', questBookId: 'fixture-book', state: 'draft', revision: 1, createdAt: date,
      draft: {book: {title: '验收任务书'}, chapters: [
        {id: 'first', title: '第一章', description: '', coverColor: '', position: 0},
        {id: 'last', title: '最后一章', description: '', coverColor: '', position: 1}], nodes: [], edges: []}}}));
  if (url.pathname.endsWith('/mods')) return response(page([mod(packId)]));
  if (url.pathname.endsWith('/content/run')) {
    if (taskStatus === 'running') return response({error: {code: 'not_found', message: '尚未解析'}}, 404);
    return response({run: {status: taskStatus === 'success' ? 'succeeded' : 'failed', parsedCount: taskStatus === 'success' ? 1 : 0,
      dynamicCount: 0, errorCount: 0, totalFiles: 1, errorMessage: taskStatus === 'failed' ? '归档不可用（夹具）' : ''}});
  }
  if (url.pathname.startsWith('/api/tasks/')) return response({id: url.pathname.split('/').pop(), type: 'mod.content.parse', title: '验收解析',
    packId, packName: '验收整合包', status: taskStatus, progress: taskStatus === 'success' ? 100 : 10,
    error: taskStatus === 'failed' ? '归档不可用（夹具）' : null, startedAt: date, finishedAt: null});
  if (url.pathname.endsWith('/mod-recommendations')) return response(page([{name: '兼容补丁', reason: '修复配方兼容', provider: 'modrinth', projectId: 'compat-project'}]));
  if (url.pathname.endsWith('/mod-search')) return response({items: [{provider: 'modrinth', id: 'search-project', name: '搜索模组', slug: 'search-mod', summary: '搜索模组简介'}],
    fallback: [{provider: 'modrinth', id: 'other-loader', name: '其他加载器模组', loaders: ['fabric']}], errors: null, total: 1, next_cursor: null});
  if (url.pathname.endsWith('/mod-versions')) return response(page([{id: 'search-version', name: '搜索版本', versionNumber: '2.0', gameVersions: ['1.21.1'], loaders: ['neoforge']}]));
  if (url.pathname.endsWith('/versions')) return response(page([{id: 'pack-version', packId, version: '0.2.0', channel: 'release', changelog: '', source: '', lockId: '', createdAt: date, updatedAt: date}]));
  if (url.pathname.endsWith('/vcs/status')) return conflictEnabled ? response({error: {code: 'vcs_external_changes', message: '检测到外部修改，未覆盖文件（夹具）'}}, 409) : response(vcsState());
  if (url.pathname.endsWith('/vcs/history')) return vcsHistoryFails ? response({error: {code: 'vcs_history_failed', message: '历史读取失败（Git 夹具）'}}, 409)
    : response({commits: [{hash: 'a'.repeat(40), author: 'Fixture', date, message: '新增配方', changedFiles: 1}]});
  if (url.pathname === '/api/run-sessions') return response({sessions: [{id: 'fixture-session', packId, minecraftDir: 'D:/fixture/instance', versionId: '1.21.1', pid: 0, status: liveSession ? 'running' : 'exited', startedAt: 0}]});
  if (url.pathname.endsWith('/log')) {
    if (delayHistory) await new Promise<void>(resolve => { releaseHistory = resolve; });
    if (historyFails) return response({error: {code: 'fixture_error', message: '历史读取失败（夹具）'}}, 500);
    const since = Number(url.searchParams.get('since'));
    return response({lines: logLines.filter(line => line.seq > since).slice(-Number(url.searchParams.get('limit')))});
  }
  throw new Error(`夹具未声明读取：${url.pathname}`);
};
window.EventSource = class {
  listeners = new Map<string, EventListener>();
  closed = false;
  constructor() { streams.push(this); }
  addEventListener(event: string, listener: EventListener) { this.listeners.set(event, listener); }
  emit(event: string, data?: unknown) { if (!this.closed) this.listeners.get(event)?.(new MessageEvent(event, {data: JSON.stringify(data)})); }
  close() { this.closed = true; }
} as unknown as typeof EventSource;
const catalog: CatalogState = {packId: 'fixture-a', resourceClient: null, catalog: null, status: null, locale: 'zh_cn', setLocale: () => {},
  itemById: new Map(), tagById: new Map(), recipesByOutput: new Map(), recipesByInput: new Map(), unstructuredByMention: new Map(),
  namespaces: [], reload: async () => {}, rebuild: async () => {}, refreshing: false, error: null};
const refresh = () => {};
function Fixture() {
  const {packId} = useUrlState();
  const patch = useUrlPatch();
  const [panel, setPanel] = useState('来源');
  const [versionWidth,setVersionWidth] = useState(330);
  const [requests, setRequests] = useState<string[]>([]);
  const [clipboardCall, setClipboardCall] = useState('尚未调用');
  copied = text => setClipboardCall(text);
  record = line => setRequests(prev => [...prev, line]);
  const summary: PackSummary = {packId, anchorPackId: packId, pack: null, health: null, locks: [], pendingConflicts: [], tasks: [], score: 100,
    alertCount: 0, loading: false, error: null, refresh};
  return <SummaryContext.Provider value={summary}><CatalogContext.Provider value={catalog}>
    <main style={{padding: 12, fontFamily: 'var(--mc-font-ui)', color: 'var(--mc-text)'}}>
      <h3>对象面板验收 · {packId}</h3>
      {(panel === 'Git' || panel === '备份编辑') && <div aria-label="恢复夹具控制" style={{position: 'fixed', right: 8, top: 8, zIndex: 10000, background: 'var(--mc-fill)', border: '1px solid var(--mc-line)', padding: 4, maxWidth: 320}}>
        <span>仅测试：</span>
        <button onClick={() => {vcsManifest = 'current';}}>完整依赖历史</button>
        <button onClick={() => {vcsManifest = 'legacy';}}>旧清单历史</button>
        <button onClick={() => {backupFails = true;}}>备份恢复过期</button>
        <button onClick={() => {backupFails = false;}}>备份恢复成功</button>
        <button onClick={() => {backupRecreate = true;}}>备份对象已删除</button>
        <button onClick={() => {backupDelay = true;}}>延迟备份恢复</button>
        <button onClick={() => {backupDelay = false; releaseBackup?.(); releaseBackup = null;}}>释放备份恢复</button>
        <button onClick={() => { restoreDelay = true; }}>延迟恢复请求</button>
        <button onClick={() => { restoreDelay = false; releaseRestore?.(); releaseRestore = null; }}>释放恢复请求</button>
        <button onClick={() => patch({pack: packId === 'fixture-a' ? 'fixture-b' : 'fixture-a'})}>切换测试项目</button>
        <button onClick={() => {conflictDelay = true;}}>延迟冲突处理</button>
        <button onClick={() => {conflictDelay = false; releaseConflict?.(); releaseConflict = null;}}>释放冲突处理</button>
      </div>}
      <div>
        <button onClick={() => { vcsFailure = 'http'; }}>Git 提交拒绝</button>
        <button onClick={() => { vcsFailure = 'legacy'; }}>Git 旧响应失败</button>
        <button onClick={() => { vcsFailure = 'none'; }}>Git 提交成功</button>
        <button onClick={() => { vcsDelay = true; }}>延迟 Git 提交</button>
        <button onClick={() => { vcsDelay = false; releaseVcs?.(); releaseVcs = null; }}>释放 Git 提交</button>
        <button onClick={() => { vcsHistoryFails = true; }}>Git 历史失败</button>
        <button onClick={() => { vcsHistoryFails = false; }}>Git 历史恢复</button>
        <button onClick={() => { vcsPreviewFails = true; }}>Git 预览失败</button>
        <button onClick={() => { vcsPreviewFails = false; }}>Git 预览恢复</button>
        <button onClick={() => {vcsRecreate = true;}}>历史对象已删除</button>
        <button onClick={() => {conflictEnabled = true;}}>Git 外部冲突</button>
        <button onClick={() => {conflictFails = true;}}>冲突读取失败</button>
        <button onClick={() => {conflictFails = false;}}>冲突读取恢复</button>
      </div>
      <p>使用实际面板；所有请求在本页拦截，不写共享项目。</p>
      <div style={{display: 'flex', gap: 4, flexWrap: 'wrap'}}>{['来源', '商店', '包版本', 'Git', '版本入口', '运行', '章节', '自建内容', '备份编辑'].map(label =>
        <button key={label} type="button" onClick={() => {if(label==='版本入口')patch({tool:'vcs',panel:'1'});setPanel(label);}}>{label}</button>)}</div>
      {panel === '版本入口' && <button onClick={()=>patch({tool:'releases',panel:'1'})}>旧包版本链接</button>}
      <div style={{display: 'flex', gap: 4, flexWrap: 'wrap', marginBlock: 8}}>
        <button onClick={() => { taskStatus = 'failed'; }}>任务失败</button>
        <button onClick={() => {deleteFails = true;}}>删除过期</button>
        <button onClick={() => {deleteFails = false;}}>删除成功</button>
        <button onClick={() => {deleteDelay = true;}}>延迟删除</button>
        <button style={deleteDelay ? {position: 'fixed', right: 8, top: 8, zIndex: 10000} : undefined}
          onClick={() => {deleteDelay = false; releaseDelete?.(); releaseDelete = null;}}>释放删除</button>
        <button onClick={() => { taskStatus = 'running'; }}>任务运行中</button>
        <button onClick={() => { taskStatus = 'success'; }}>任务成功</button>
        <button onClick={() => { delaySubmission = true; }}>延迟提交响应</button>
        <button onClick={() => { release?.(); release = null; delaySubmission = false; }}>释放提交响应</button>
        <button onClick={() => patch({pack: packId === 'fixture-a' ? 'fixture-b' : 'fixture-a'})}>切换整合包</button>
        <button onClick={() => patch({pack: null})}>清除整合包</button>
        <button onClick={() => { liveSession = true; delayHistory = true; }}>实时会话与延迟历史</button>
        <button onClick={() => { delayHistory = false; releaseHistory?.(); releaseHistory = null; }}>释放历史响应</button>
        <button onClick={() => { streams.forEach(stream => stream.emit('line', {...logLines[0], seq: 3000, level: 'INFO', text: '先到的实时日志'})); }}>发送实时日志</button>
        <button onClick={() => { historyFails = true; }}>历史读取失败</button>
        <button onClick={() => { historyFails = false; }}>历史读取恢复</button>
        <button onClick={() => { streams.forEach(stream => stream.emit('error')); }}>实时断开</button>
        <button onClick={() => { streams.forEach(stream => stream.emit('open')); }}>实时重连</button>
        <button onClick={() => { streams.forEach(stream => stream.emit('line', {seq: 'invalid'})); }}>无效实时日志</button>
        <button onClick={() => Object.defineProperty(navigator, 'clipboard', {configurable: true, value: {
          writeText: async (text: string) => { copied(text); },
        }})}>记录复制目标</button>
        <button onClick={() => Object.defineProperty(navigator, 'clipboard', {configurable: true, value: {
          writeText: async () => { throw new Error('fixture permission denied'); },
        }})}>复制权限拒绝</button>
      </div>
      <section aria-label="实际面板" style={{width: 'min(440px, 100%)', border: '1px solid var(--mc-border)', minHeight: 180,
        ...(panel === '备份编辑' ? {width: 'min(900px, 100%)'} : {}),
        ...(panel === '运行' ? {height: 220, display: 'flex', overflow: 'hidden'} : {})}}>
        {panel === '版本入口' ? <div style={{display:'flex',height:500}}><IconRail/><ToolPanel width={versionWidth} minWidth={200} maxWidth={390} onResize={setVersionWidth}/></div>
          : panel === '来源' ? <SourcesPanel/> : panel === '商店' ? <StorePanel/> : panel === '包版本' ? <ReleasesPanel/>
          : panel === '备份编辑' ? <><VcsPanel/><div style={{width: 'min(900px, calc(100vw - 26px))', height: 500}}><ModeEdit/></div></>
          : panel === 'Git' ? <><VcsPanel/><section aria-label="资源引用验收"><PackAssetsPanel/></section></> : panel === '章节' ? <QuestPanel/> : panel === '自建内容' ? <ContentPanel/> : <RunBar packId={packId}/>}</section>
      <input aria-label="粘贴验收" placeholder="粘贴验收" style={{marginTop: 8, width: 'min(440px, 100%)'}}/>
      <p>复制目标：{clipboardCall}</p>
      <pre aria-label="请求记录" style={{fontSize: 11, whiteSpace: 'pre-wrap', overflowWrap: 'anywhere'}}>{requests.join('\n')}</pre>
    </main>
  </CatalogContext.Provider></SummaryContext.Provider>;
}
initTheme();
const fixtureRoot = createRoot(document.getElementById('root')!);
fixtureRoot.render(<MemoryRouter initialEntries={['/?pack=fixture-a']}><Fixture/></MemoryRouter>);
if (import.meta.hot) import.meta.hot.dispose(() => fixtureRoot.unmount());

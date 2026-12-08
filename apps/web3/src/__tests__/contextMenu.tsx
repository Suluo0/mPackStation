import {useState} from 'react';
import {createRoot} from 'react-dom/client';
import {usePackContextMenu} from '../app/packContextMenu';
import {useContentContextMenu} from '../app/contentContextMenu';
import {useContextMenu} from '../ui/useContextMenu';
import {packDirectoryOpenSchema} from '../api/packs';
import responseFixture from '../api/fixtures/pack-directory-open.json';
import type {ContentDocument} from '../api/content';
import {initTheme} from '../app/theme';
import '../styles/tokens.css';
import '../styles/themes.css';
import '../styles/base.css';
import '../ui/ui.css';

// Uses production hooks/adapters; every request is intercepted in this isolated
// fixture. It cannot open OS windows, write shared project data or contact APIs.
const success = packDirectoryOpenSchema.parse(responseFixture);
let recordRequest: (path: string) => void = () => {};
window.fetch = async (input, init) => {
  const path = String(input);
  recordRequest(`${init?.method ?? 'GET'} ${path}`);
  if (init?.method !== 'POST' || !path.endsWith('/directory/open')) throw new Error('夹具禁止访问实际服务');
  if (path === '/api/packs/pack-other/directory/open') {
    return new Response(JSON.stringify({...success, packId: 'pack-other'}), {status: 200, headers: {'content-type': 'application/json'}});
  }
  if (path === '/api/packs/pack-missing/directory/open') {
    return new Response(JSON.stringify({error: {code: 'pack_directory_missing', message: '整合包目录不存在或不可访问，请检查实例目录'}}), {status: 404, headers: {'content-type': 'application/json'}});
  }
  throw new Error('夹具不允许未知目录请求');
};

const document: ContentDocument = {
  id: 'doc-menu-fixture', packId: 'pack-other', title: '测试配方文档', slug: 'recipe-menu-fixture', kind: 'recipe',
  activeRevisionId: null, createdAt: '2026-10-07T00:00:00Z', updatedAt: '2026-10-07T00:00:00Z',
};

function Fixture() {
  const packs = usePackContextMenu();
  const [opened, setOpened] = useState<string | null>(null);
  const docs = useContentContextMenu(setOpened);
  const nested = useContextMenu();
  const [selected, setSelected] = useState('无');
  const [requests, setRequests] = useState<string[]>([]);
  recordRequest = path => setRequests(old => [...old, path]);
  return <main style={{padding: 20, maxWidth: 600, color: 'var(--mc-text)', fontFamily: 'var(--mc-font-ui)'}}>
    <h2>对象菜单验收夹具</h2>
    <p>仅验证菜单与接口适配，不保存到项目、不打开系统窗口。</p>
    <p>当前项目：pack-current；右键第二个包操作应发送 pack-other。</p>
    <button type="button" onContextMenu={e => packs.open(e, {id: 'pack-other', name: '另一个包'})}>另一个包</button>{' '}
    <button type="button" onContextMenu={e => packs.open(e, {id: 'pack-missing', name: '目录失效的包'})}>目录失效的包</button>{' '}
    <button type="button" onContextMenu={e => docs.open(e, document)}>测试配方文档</button>
    <button type="button" onContextMenu={e => nested.open(e, [
      {label: '禁用项', disabled: true},
      {label: '第一层', submenu: [
        {label: '子层禁用项', disabled: true},
        {label: '第二层', submenu: [
          {label: '最终操作', action: () => setSelected('最终操作')},
          {label: '超长字段 '.repeat(15), action: () => setSelected('超长字段')},
        ]},
      ]},
      ...Array.from({length: 80}, (_, index) => ({label: `菜单操作 ${index + 1}`, action: () => setSelected(`菜单操作 ${index + 1}`)})),
    ])}>长菜单与多层菜单</button>
    <p>已执行菜单操作：{selected}</p>
    {packs.error && <p role="alert">{packs.error}</p>}
    {docs.error && <p role="alert">{docs.error}</p>}
    <p>已打开文档：{opened ?? '无'}</p>
    <pre aria-label="请求记录">{requests.join('\n') || '无请求'}</pre>
    <button type="button" onClick={() => Object.defineProperty(navigator, 'clipboard', {configurable: true, value: {writeText: async () => { throw new Error('fixture permission denied'); }}})}>模拟剪贴板拒绝</button>
    {packs.menu}{docs.menu}{nested.menu}
  </main>;
}
initTheme();
createRoot(globalThis.document.getElementById('root')!).render(<Fixture/>);

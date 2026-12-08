/** 独立浏览器夹具：渲染实际 ModeQuest，不创建或修改共享实例任务书。
 * 仅拦截夹具包的读取；所有写请求直接拒绝，不进入开发后端。
 * 入口：/tests/pane-layout.html；不由产品入口导入。
 */
import {createRoot} from 'react-dom/client';
import {MemoryRouter} from './fixtureRouter';
import {Ctx, type CatalogState} from '../app/CatalogState';
import {ModeQuest} from '../editor/ModeQuest';
import {questBookSchema, type QuestBook} from '../api/content';
import {initTheme} from '../app/theme';
import '../styles/tokens.css';
import '../styles/themes.css';
import '../styles/base.css';
import '../app/frame.css';
import '../ui/ui.css';
import '../editor/editor.css';

const fixture: QuestBook = questBookSchema.parse({
  id: 'layout-book', packId: 'layout-fixture', activeRevisionId: null,
  revision: {
    id: 'layout-revision', questBookId: 'layout-book', state: 'draft', revision: 1,
    createdAt: '2026-10-07T00:00:00Z',
    draft: {
      book: {title: '布局验证'},
      chapters: [{id: 'chapter', title: '开始', description: '', coverColor: '', position: 0}],
      nodes: [{id: 'starter', chapterId: 'chapter', title: '开始旅程', description: '检查画布与属性栏的布局。', icon: '', x: 0, y: 0}],
      edges: [],
    },
  },
});
window.fetch = async (input, init) => {
  const url = new URL(input instanceof Request ? input.url : String(input), window.location.href);
  const method = init?.method ?? (input instanceof Request ? input.method : 'GET');
  if (method === 'GET' && url.pathname === '/api/packs/layout-fixture/quests') {
    return new Response(JSON.stringify(fixture), {status: 200, headers: {'Content-Type': 'application/json'}});
  }
  throw new Error('布局夹具禁止向共享后端提交请求');
};
const catalog: CatalogState = {
  packId: 'layout-fixture', resourceClient: null, catalog: null, status: null, locale: 'zh_cn', setLocale: () => {},
  itemById: new Map(), tagById: new Map(), recipesByOutput: new Map(), recipesByInput: new Map(),
  unstructuredByMention: new Map(), namespaces: [], reload: async () => {}, rebuild: async () => {}, refreshing: false, error: null,
};
initTheme();
createRoot(document.getElementById('root')!).render(
  <MemoryRouter initialEntries={['/?pack=layout-fixture&mode=quest&node=starter']}>
    <Ctx.Provider value={catalog}>
      <div style={{height: '100vh', display: 'flex', flexDirection: 'column'}}>
        <header className="ed-toolbar"><span className="title">布局验证夹具</span><span className="sub">使用实际任务书编辑器 · 不保存到项目</span></header>
        <main className="editor" style={{flex: 1, minHeight: 0, display: 'flex', flexDirection: 'column'}}><ModeQuest/></main>
      </div>
    </Ctx.Provider>
  </MemoryRouter>,
);

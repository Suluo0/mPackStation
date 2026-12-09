import {useCallback, useEffect, useMemo, useRef, useState, type ReactNode} from 'react';
import {
  listContentSources, removeMod, resolvePack, updateMod, type Mod,
} from '../api/mods';
import {
  getModContentRun,
  type ModContentRun,
} from '../api/modContent';
import {useUrlPatch, useUrlState} from '../app/url';
import {ApiError} from '../api/http';
import {SERVICE_RECONNECTED} from '../app/serviceConnection';
import {ModParsingContext, useModParsing, useModParsingContext} from '../app/modParsing';
import {useContentTaskRefresh} from '../app/contentTaskRefresh';
import {packAssetsChanged, reclassifyResourcepack} from '../api/packAssets';
import {useNavRootSlot} from '../app/navRootSlot';
import {createPortal} from 'react-dom';
import {usePackSummary} from '../app/PackSummaryState';
import {contentChangedEvent, type DeletedContent} from '../app/contentEvents';
import {useCatalogRead} from '../app/useCatalogRead';
import {noteIndexSearchActivity} from '../api/indexActivity';
import {CatalogSearchResults} from './CatalogSearchResults';
import {Icon} from '../ui/Icon';
import {useContextMenu} from '../ui/useContextMenu';
import {useCopyText} from '../ui/useCopyText';
import type {MenuItem} from '../ui/ContextMenu';
import {WorkbenchFolderProvider, useWorkbenchFolders, useWorkbenchFoldersOptional} from '../app/WorkbenchFolders';
import {WorkbenchFolderTree} from './WorkbenchFolderTree';
import type {WorkbenchFolder} from '../api/folders';
import {Modal} from '../ui/Modal';
import {ModDescriptionRow} from './ModDescriptionRow';
import {ArchiveBrowser} from './ArchiveBrowser';
import {indexArchiveContent} from '../api/archive';
import './panels.css';

/* 菜单分隔线。抽成常量是因为三元表达式里写 `{separator: true}` 会被推断成
   `{separator: boolean}`，对不上判别联合的 MenuSeparator。 */
const SEP: MenuItem = {separator: true};

/* 来源面板 = 包的项目树（第三轮反馈修订）：
   - 原版 Minecraft 是第一个来源行（includeBuiltin），点击 = 索引态看它贡献的全部物品；
   - 模组行展开 = 解析状态 + 内容分组：「玩法内容」（会改游戏的）在前，
     「资源」（系统用来生成图标/翻译的模组自带文件）折叠在后；
   - 点任何内容类型 → 索引态 ?ns=&type= 浏览解析条目。
   模组目录通过独立记录组织，成员仍由稳定 categoryKey 关联。 */
export function SourcesPanel() {
  const {packId} = useUrlState();
  const folders = useWorkbenchFoldersOptional();
  return folders ? <SourceTree/> : <WorkbenchFolderProvider packId={packId}><SourceTree/></WorkbenchFolderProvider>;
}

/* 章节面板已挪到 QuestPanel.tsx（第九轮反馈：它要能增删改，不该再是只读列表，
   也不该继续寄居在 600 行的来源面板里）。这里不再导出 QuestChaptersPanel。 */

const DOT: Record<string, string> = {installed: 'var(--mc-success)', pending: 'var(--mc-orange)', disabled: 'var(--mc-muted)'};

const KIND_LABELS: Record<string, string> = {
  recipe: '配方', item_model: '物品模型', item_icon: '物品图标', texture: '纹理',
  lang: '语言', ammo_definition: '机器配方', structure: '结构', terrain: '地形',
  loot: '战利品', loot_table: '战利品', worldgen: '群系与地形', advancement: '进度', tag: '标签', metadata: '元数据',
};
const kindLabel = (k: string) => KIND_LABELS[k] ?? k;

/* 玩法内容 vs 资源（第三轮反馈：资源类是模组自带文件，系统用它生成图标与翻译，
   不是作者要编辑的东西 → 折叠到第二组）。未知 kind 默认按玩法内容对待。 */
const RESOURCE_KINDS = new Set(['texture', 'item_icon', 'metadata']);
/* 前端不展示的内部口径种类（数据照常入库，只是不渲染）：metadata = 模组自述，
   lang = 语言文件（译名生成的原料，对用户没有信息量）。 */
const HIDDEN_KINDS = new Set(['metadata', 'lang']);

function SourceTree() {
  const {packId, ns, q} = useUrlState();
  const patch = useUrlPatch();
  const {refresh} = usePackSummary();
  const folders = useWorkbenchFolders();
  /* 包名那一行的动作插槽（app/navRootSlot.ts）。面板不在树里渲染时为 null。 */
  const slot = useNavRootSlot();
  const [mods, setMods] = useState<Mod[]>([]);
  const packScope = useRef(packId);
  packScope.current = packId;
  const loadSequence = useRef(0);
  const [error, setError] = useState<string | null>(null);
  /* C6：展开是**多选**集合，不是手风琴。以前是 `string | null`，展开第二个模组
     会把第一个收回 —— 对照两个模组的内容时根本没法用（2026-10-06 用户口径）。 */
  const [expanded, setExpanded] = useState<Set<string>>(new Set());
  const toggleExpanded = (id: string) => setExpanded(prev => {
    const next = new Set(prev);
    if (next.has(id)) next.delete(id); else next.add(id);
    return next;
  });
  /* 本地物品搜索；新增模组统一打开商店。 */
  const [mode, setMode] = useState<'search' | null>(() => (q ? 'search' : null));
  /* 右键菜单：这层只按「光标下是什么」给出条目，坐标/关闭/Esc/出视口翻转
     全在 ui/ContextMenu 里，本文件不再存 x/y。 */
  const modMenu = useContextMenu();
  const groupMenu = useContextMenu();
  const blankMenu = useContextMenu();
  const builtinMenu = useContextMenu();
  const clipboard = useCopyText();
  const copyItems = (m: Mod): MenuItem[] => [
    {label: '复制模组名称', icon: 'copy', action: () => { setError(null); void clipboard.copy(m.nameZh || m.displayName); }},
    {label: '复制模组 ID', icon: 'copy', disabled: !m.canonicalModId, action: () => { setError(null); void clipboard.copy(m.canonicalModId); }},
    {label: '复制文件名', icon: 'copy', disabled: !m.fileName, action: () => { setError(null); void clipboard.copy(m.fileName); }},
  ];
  const perform = async (action: () => Promise<unknown>) => {
    setError(null);
    clipboard.clearError();
    try { await action(); }
    catch (e) { setError(e instanceof Error ? e.message : String(e)); }
  };

  /* 本体（builtin）的右键：它不能被停用也不能被移除，所以只给「看什么」的动作。
     展开能力仍走行首的箭头 —— 原版也解析出了配方/结构/物品，和模组一样能下钻。 */
  const builtinItems = (m: Mod): MenuItem[] => [
    ...copyItems(m), SEP,
    {label: '浏览它贡献的全部物品', icon: 'search',
      action: () => patch({ns: m.canonicalModId || 'minecraft', mode: 'index', type: null})},
    {separator: true},
    {label: expanded.has(m.id) ? '收起解析内容' : '展开解析内容', icon: 'layers',
      action: () => toggleExpanded(m.id)},
  ];

  const modItems = (m: Mod): MenuItem[] => [
    ...copyItems(m), SEP,
    /* 停启用在右键里：行上挂「停用 / ✕」两个按钮，每多一个模组就多两个
       可误点的靶子（移除尤其不可撤销），而这两个动作的使用频率远低于浏览。 */
    {
      label: `${m.status === 'disabled' ? '启用' : '停用'} ${m.displayName}`,
      icon: m.status === 'disabled' ? 'play' : 'pause',
      disabled: m.status === 'pending',
      action: () => { void perform(() => toggleMod(m)); },
    },
    {label: `重新解析 ${m.displayName}`, icon: 'refresh', disabled: parsing.active(m.id), action: () => {
      setExpanded(prev => new Set(prev).add(m.id));
      void parsing.submit(m.id, true).then(accepted => {
        if (accepted && packScope.current === packId) patch({dock: '1', dtab: 'log'});
      });
    }},
    /* 编辑描述：用户自己的备忘（"为什么加它""给哪个玩法用"），展示时优先于
       平台元数据。隔了几周忘了这模组是干嘛的，这句话就是答案（2026-10-05）。 */
    {label: `编辑描述…`, icon: 'settings', action: () => setDescEdit(m)},
    ...(!m.canonicalModId && m.fileName.toLowerCase().endsWith('.zip') ? [{label: '归为资源包', icon: 'folder', action: () => { void perform(async () => {
      if (!packId) return;
      await reclassifyResourcepack(packId, m.id); load(); await refresh();
    }); }}] : []),
    /* 原挂在模组行的单击上，会让人「点一下就莫名筛走一屏」——挪进右键（2026-10-05）。 */
    {label: '只看它贡献的物品', icon: 'search',
      action: () => patch({ns: m.canonicalModId, src: null, mode: 'index', type: null})},
    {separator: true},
    /* 归类：现有分类 → 新建 → 取消归类。子菜单而不是平铺，是因为分类会长；
       顺序按「最常用的动作在最近的地方」排。 */
    {label: '移动到目录', icon: 'folder', submenu: [
      ...categories.map(({folder, label}) => ({
        label,
        disabled: !folders.ready || (m.category ?? '').trim() === folder.categoryKey,
        action: () => { void moveToCategory([m], folder.categoryKey!); },
      })),
      ...(categories.length ? [SEP] : []),
      {label: '新建目录并移入…', icon: 'folderPlus', disabled: !folders.ready, action: () => askNewCategory([m])},
      {
        label: '取消归类（回到未分类）',
        disabled: !(m.category ?? '').trim(),
        action: () => { void moveToCategory([m], ''); },
      },
    ]},
    {separator: true},
    {label: '从包中移除', icon: 'trash', danger: true, action: () => { void perform(() => remove(m)); }},
  ];

  const groupItems = (folder: WorkbenchFolder): MenuItem[] => [
    {label: '新建目录…', icon: 'folderPlus', disabled: !folders.ready, action: () => folders.create('mods', folder.id)},
    {label: '重命名目录…', icon: 'wrench', disabled: !folders.ready, action: () => {setCatOpen(false); folders.rename(folder);}},
    {label: '复制目录名称', icon: 'copy', action: () => {void clipboard.copy(folder.name);}},
    {label: '移出此目录的模组', icon: 'folder', disabled: modsInCategory(folder.categoryKey!).length === 0,
      action: () => {void moveToCategory(modsInCategory(folder.categoryKey!), '');}},
    {label: '删除空目录…', icon: 'trash', danger: true,
      disabled: !folders.ready || modsInCategory(folder.categoryKey!).length > 0 || folders.folders.some(f => f.parentId === folder.id),
      action: () => folders.remove(folder)},
  ];
  const newItems = (): MenuItem[] => [
    {label: '新建目录…', icon: 'folderPlus', disabled: !folders.ready, action: () => folders.create('mods')},
    {label: '添加模组…', icon: 'store', action: () => patch({tool: 'store'})},
  ];
  const [catOpen, setCatOpen] = useState(false);
  /* 描述编辑（0030）：右键「编辑描述…」的目标模组。描述是用户自己的备忘，
     展示时优先于平台元数据；清空保存 = 回退平台/默认描述。 */
  const [descEdit, setDescEdit] = useState<Mod | null>(null);

  const load = useCallback(() => {
    if (!packId) return;
    const sequence = ++loadSequence.current;
    listContentSources(packId).then(v => {
      if (packScope.current === packId && sequence === loadSequence.current) { setMods(v); setError(null); }
    }).catch(e => {
      if (packScope.current === packId && sequence === loadSequence.current) setError(e instanceof Error ? e.message : String(e));
    });
  }, [packId]);
  useEffect(load, [load]);
  useEffect(() => {
    const changed = (event: Event) => { if ((event as CustomEvent<{packId: string}>).detail.packId === packId) { load(); void refresh(); } };
    window.addEventListener(packAssetsChanged, changed);
    return () => window.removeEventListener(packAssetsChanged, changed);
  }, [load, packId, refresh]);
  useContentTaskRefresh(packId, load);
  useEffect(() => {
    window.addEventListener(SERVICE_RECONNECTED, load);
    return () => window.removeEventListener(SERVICE_RECONNECTED, load);
  }, [load]);
  useEffect(() => {
    const changed = (event: Event) => { const detail = (event as CustomEvent<DeletedContent>).detail; if (detail.packId === packId && detail.manifest) load(); };
    window.addEventListener(contentChangedEvent, changed);
    return () => window.removeEventListener(contentChangedEvent, changed);
  }, [load, packId]);
  const parsing = useModParsing(packId, load);

  const [parsingAll, setParsingAll] = useState(false);
  const categories = useMemo(() => {
    const counts = new Map<string, number>();
    for (const mod of mods) if (mod.origin !== 'builtin') {
      const key = mod.category?.trim() || '';
      counts.set(key, (counts.get(key) ?? 0) + 1);
    }
    const byId = new Map(folders.folders.map(f => [f.id, f]));
    const path = (f: WorkbenchFolder) => {
      const labels = [f.name], seen = new Set([f.id]);
      let parent = f.parentId ? byId.get(f.parentId) : undefined;
      while (parent && !seen.has(parent.id) && seen.size < 16) {
        seen.add(parent.id); labels.unshift(parent.name);
        parent = parent.parentId ? byId.get(parent.parentId) : undefined;
      }
      return labels.join(' / ');
    };
    return folders.folders.filter(f => f.area === 'mods').map(folder => ({folder,
      label: path(folder), count: counts.get(folder.categoryKey!) ?? 0}))
      .sort((a, b) => a.label.localeCompare(b.label, 'zh'));
  }, [mods, folders.folders]);

  if (!packId) return null;
  const builtin = mods.filter(m => m.origin === 'builtin');
  const installed = mods.filter(m => m.origin !== 'builtin');

  const toggleMod = async (m: Mod) => {
    await updateMod(packId, m.id, {status: m.status === 'disabled' ? 'installed' : 'disabled'});
    load();
    refresh();
  };

  const remove = async (m: Mod) => {
    await removeMod(packId, m.id);
    load();
    refresh();
  };

  const resolveDeps = async () => {
    await resolvePack(packId);
    load();
    refresh();
  };

  /* B6：全局解析入口。以前只有「展开单个模组 → 解析」，189 个模组要按 189 次。
     这里一次排队解析整个包，后端按 jar sha1 增量跳过已完成（C1），
     所以反复点也不会重复劳动。 */
  const parseAll = async () => {
    if (!packId) return;
    setParsingAll(true);
    setError(null);
    try {
      await indexArchiveContent(packId);
      refresh();
    } catch (e) {
      setError(e instanceof Error ? e.message : String(e));
    } finally {
      setParsingAll(false);
    }
  };

  // Membership changes use stable directory keys; renaming never rewrites mods.
  const transfer = async (targets: Mod[], category: string) => {
    try {
      for (const m of targets) {
        if ((m.category ?? '').trim() === category) continue;
        await updateMod(packId, m.id, {category});
      }
    } finally {
      if (packScope.current === packId) { load(); void refresh(); folders.refresh(); }
    }
  };
  const moveToCategory = async (targets: Mod[], category: string) => {
    setError(null);
    try { await transfer(targets, category); }
    catch (e) { if (packScope.current === packId) setError(e instanceof Error ? e.message : String(e)); }
  };
  const modsInCategory = (key: string) => mods.filter(m => m.origin !== 'builtin' && (m.category ?? '').trim() === key);
  const askNewCategory = (targets: Mod[]) => folders.create('mods', null, folder => transfer(targets, folder.categoryKey!));
  const newCategoryFromMenu = () => { setCatOpen(false); folders.create('mods'); };

  /* 这三个按钮**不在本面板里渲染**：它们属于「包名」那一行，由包根目录树的根行
     提供插槽（.nav-acts），这里用 portal 送上去。删掉面板自己的标题行之后，
     按钮留在原地就成了无主的孤儿 —— 动作归谁，就该摆在那一行上。
     状态仍留在本面板（catOpen / mode），树不需要知道这些。 */
  const actions = (
    <>
      {/* 目录清单与管理入口。 */}
      <button type="button" className={`tp-icon-btn${catOpen ? ' on' : ''}`}
        aria-label="目录" title={`目录管理（${categories.length} 个）`}
        onClick={() => setCatOpen(v => !v)}><Icon name="folderPlus" size={14}/></button>
      <div className={`head-field${mode !== null ? ' open' : ''}`}>
        {mode !== null && (
          <>
            <input className="head-input" autoFocus
              value={q}
              placeholder="搜模组或物品…"
              onChange={e => {if(e.target.value.trim())noteIndexSearchActivity(); patch({q: e.target.value || null});}}
              onKeyDown={e => {
                if (e.key === 'Escape') {
                  e.preventDefault(); e.stopPropagation(); setMode(null);
                }
              }}/>
            {q && (
              <button type="button" className="head-clear" aria-label="清空输入"
                onClick={() => patch({q: null})}>✕</button>
            )}
          </>
        )}
        <button type="button" className="tp-icon-btn" aria-label="解析依赖"
          title="解析全部模组依赖，锁定版本并检测冲突"
          onClick={() => void resolveDeps().catch(e => setError(String(e)))}><Icon name="refresh" size={14}/></button>
        {/* B6：全局解析。与「解析依赖」是两件事 —— 依赖是版本与冲突，
            这个是抽取模组 jar 里的物品/配方内容进目录。 */}
        <button type="button" className={`tp-icon-btn${parsingAll ? ' on' : ''}`} aria-label="建立原文件索引"
          title="为原包文件建立搜索索引，浏览文件无需等待索引完成"
          disabled={parsingAll}
          onClick={() => void parseAll()}>
          <Icon name="layers" size={14}/>
        </button>
        <button type="button" className={`tp-icon-btn${mode === 'search' ? ' on' : ''}`} aria-label="搜索模组或物品"
          title="搜索包内模组或物品"
          onClick={() => setMode(m => (m === 'search' ? null : 'search'))}><Icon name="search" size={14}/></button>
        {/* 「添加模组」的加号按钮已移除：商店面板（tool=store）有完整的
            模组搜索 + 兼容版本选择 + 降级说明，这里的入口只会重复。 */}
      </div>
    </>
  );

  const overlays = (
      <div className="tp-top">
        {catOpen && (
              <>
                <div style={{position: 'fixed', inset: 0, zIndex: 40}} onClick={() => setCatOpen(false)}/>
                <div className="cat-menu">
                  <div className="p-title" style={{padding: '4px 8px 2px'}}>目录 <span className="count">{categories.length}</span></div>
                  {categories.length === 0 && (
                    <div className="p-empty" style={{padding: '4px 8px'}}>还没有目录。</div>
                  )}
                  {categories.map(({folder, label, count}) => (
                    <div key={folder.id} className="cat-row">
                      <Icon name="folder" size={12}/>
                      <span className="grow" title={label} style={{overflow: 'hidden', textOverflow: 'ellipsis'}}>{label}</span>
                      <span className="sub">{count}</span>
                      <button type="button" className="p-btn" disabled={!folders.ready} title="重命名目录"
                        onClick={() => {setCatOpen(false); folders.rename(folder);}}>改名</button>
                      <button type="button" className="p-btn" title="删除空目录"
                        disabled={!folders.ready || count > 0 || folders.folders.some(f => f.parentId === folder.id)}
                        onClick={() => {setCatOpen(false); folders.remove(folder);}}>删除</button>
                    </div>
                  ))}
                  <div className="cat-hint">
                    <button type="button" className="p-btn" disabled={!folders.ready} onClick={newCategoryFromMenu}>
                      <Icon name="plus" size={12}/> 新建目录…
                    </button>
                    右键模组可移动到目录。
                  </div>
                </div>
              </>
            )}
        {mode !== null && <div className="head-dd"><CatalogSearchResults q={q} offerModSearch/></div>}
      </div>
  );

  return (
    <>
      {slot?.actions && createPortal(actions, slot.actions)}
      {slot?.overlays ? createPortal(overlays, slot.overlays) : overlays}
      {/* 空白区右键：只给「新建…」这类跟光标下对象无关的动作。
          与目录上右键同一模型 —— 先「新建…」，再选建什么，不把动作平铺在顶层。 */}
      <ModParsingContext.Provider value={parsing}>
      <div className="tp-body" onContextMenu={e => blankMenu.open(e, [
        {label: '新建…', icon: 'plus', submenu: newItems()},
      ])}>
        {(error || clipboard.error) && <div className="p-empty" role="alert">
          {error || clipboard.error}
          {error && <button type="button" className="p-btn" onClick={load}>重试</button>}
        </div>}
        {/* 本体也走 ModRow：它也解析出了配方 / 结构 / 物品，展开后和模组一样
            能按内容类型下钻。差别只有两处 —— 圆点是蓝色（不是装/停的状态灯），
            右键菜单里没有「停用 / 移除 / 归类」（本体不能也不需要）。 */}
        {builtin.map(m => (
          <ModRow key={m.id} mod={m} expanded={expanded.has(m.id)}
            onToggleExpand={() => toggleExpanded(m.id)}
            onContextMenu={e => builtinMenu.open(e, builtinItems(m))}
            badge={<span className="sub">原版</span>}/>
        ))}
        <ModGroups installed={installed} expanded={expanded} toggleExpanded={toggleExpanded}
          onContextMenu={(e, m) => modMenu.open(e, modItems(m))}
          onGroupContextMenu={(e, folder) => groupMenu.open(e, groupItems(folder))}/>
        {installed.length === 0 && !error && <div className="p-empty">还没有模组。点顶栏右上「+」搜一个。</div>}
        {ns && expanded.size === 0 && (
          <div className="p-row">
            <span className="sub grow">只看 {ns} 贡献的物品</span>
            <button type="button" className="p-btn" onClick={() => patch({ns: null, type: null})}>清除</button>
          </div>
        )}

      {modMenu.menu}
      {groupMenu.menu}
      {blankMenu.menu}
      {builtinMenu.menu}

      {descEdit && (
        <DescEditor mod={descEdit} onClose={() => setDescEdit(null)} onSaved={load}/>
      )}
    </div>
    </ModParsingContext.Provider>
    </>
  );
}

/* 单个模组行：名称行（点击=筛选它贡献的物品）+ 展开（解析状态 + 内容类型下钻）。

   行上刻意**不挂**「停用 / 移除」按钮：那是低频且不可逆的动作，
   挤在每个模组右侧等于给误点造靶子，现在一律走右键菜单。
   本体（builtin）也用这一行，只是 badge 不同（「原版」而非状态相关的东西）。 */
function ModRow({mod, expanded, onToggleExpand, onContextMenu, badge}: {
  mod: Mod;
  expanded: boolean;
  onToggleExpand: () => void;
  onContextMenu: (e: React.MouseEvent) => void;
  badge?: ReactNode;
}) {
  const {packId}=useUrlState();
  const [semanticOpen,setSemanticOpen]=useState(false);
  const nameEl = mod.nameZh
    ? <span className="grow" style={{overflow: 'hidden', textOverflow: 'ellipsis'}}>{mod.nameZh} <span className="sub">{mod.displayName}</span></span>
    : <span className="grow" style={{overflow: 'hidden', textOverflow: 'ellipsis'}}>{mod.displayName}</span>;
  return (
    <>
      {/* 单击不做事、双击展开/收起（VSCode 文件树的手感）；「看它贡献的物品」
          在右键菜单里，不再挂在单击上（2026-10-05 用户反馈）。
          行是按钮不是文本：user-select:none 由 .p-row 统一负责。 */}
      <div className="p-row click" onDoubleClick={onToggleExpand} onContextMenu={onContextMenu}
        title={`${mod.nameZh ?? mod.displayName} · 双击展开 / 收起 · 右键更多操作`}>
        <button type="button" className="src-chevron" aria-label={expanded ? '收起' : '展开详情'}
          aria-expanded={expanded}
          onClick={e => { e.stopPropagation(); onToggleExpand(); }}>
          <Icon name={expanded ? 'caretDown' : 'caretRight'} size={13}/>
        </button>
        {/* 本体的圆点是蓝色：它不是「装了 / 停了」的状态，是「这就是游戏本身」。 */}
        <span className="dot" style={{background: mod.origin === 'builtin' ? 'var(--mc-blue)' : DOT[mod.status] ?? 'var(--mc-muted)'}}/>
        {nameEl}
        {badge}
      </div>
      {expanded && (
        <>
          {/* 展开第一行 = 模组的一句话描述（用户自定义优先，右键「编辑描述」可改；
              原版行由后端给定）。就算一个内容条目都没有的模组也有展开区 ——
              「它是干嘛的」这句话就住在这里（2026-10-05 用户反馈）。 */}
          <ModDescriptionRow mod={mod}/>
          {packId===mod.packId&&<ArchiveBrowser pack={packId} source={mod.id} label={mod.nameZh??mod.displayName}/>}
          <button type="button" className="p-row click archive-open" onClick={()=>setSemanticOpen(v=>!v)} aria-expanded={semanticOpen}>
            <Icon name={semanticOpen?'caretDown':'caretRight'} size={12}/>配方与物品分析
          </button>
          {semanticOpen&&<ModContent mod={mod} ns={mod.canonicalModId}/>}
        </>
      )}
    </>
  );
}

// Persisted empty folders and nested members share the same tree. Unrecognized
// legacy categories remain visible while metadata is loading or unavailable.
function ModGroups({installed, expanded, toggleExpanded, onContextMenu, onGroupContextMenu}: {
  installed: Mod[]; expanded: Set<string>; toggleExpanded: (id: string) => void;
  onContextMenu: (e: React.MouseEvent, m: Mod) => void;
  onGroupContextMenu: (e: React.MouseEvent, folder: WorkbenchFolder) => void;
}) {
  const {folders} = useWorkbenchFolders();
  const keys = new Set(folders.filter(f => f.area === 'mods').map(f => f.categoryKey));
  const groups = new Map<string, Mod[]>();
  for (const mod of installed) {
    const key = mod.category?.trim() || '';
    const group = groups.get(key) ?? []; group.push(mod); groups.set(key, group);
  }
  const row = (mod: Mod) => <ModRow key={mod.id} mod={mod} expanded={expanded.has(mod.id)}
    onToggleExpand={() => toggleExpanded(mod.id)} onContextMenu={e => onContextMenu(e, mod)}/>;
  return <>
    {(groups.get('') ?? []).map(row)}
    <WorkbenchFolderTree area="mods" onContextMenu={onGroupContextMenu}
      members={folder => <>{(groups.get(folder.categoryKey!) ?? []).map(row)}
        {!(groups.get(folder.categoryKey!)?.length) && !folders.some(f => f.parentId === folder.id)
          && <div className="p-empty">空目录</div>}</>}/>
    {[...groups.entries()].filter(([key]) => key && !keys.has(key)).map(([key, mods]) =>
      <div key={key}><div className="p-title">{key.startsWith('wdir-') ? '目录暂不可用' : key}</div>{mods.map(row)}</div>)}
  </>;
}

/* 展开区：解析运行状态 + 内容分组（玩法内容在前，资源折叠在后）。
   种类计数直接用清单接口带的精确聚合（mod.contentKinds，后端 GROUP BY 出的），
   **不再拉 1000 条完整 payload 自己数** —— 那个响应好几 MB，8s 超时在外面走
   mesh 时打不住，请求被静默吞掉后就只剩「解析数在、内容为空」的假象
   （2026-10-04 用户在外实测踩中）。 */
function ModContent({mod, ns}: {mod: Mod; ns: string}) {
  const {packId} = useUrlState();
  const patch = useUrlPatch();
  const itemCounts = useCatalogRead(['namespaceCount', ns], (client, signal) => client.namespaceCount(ns, signal));
  const itemCount = itemCounts.value ?? null;
  const modId = mod.id;
  const [run, setRun] = useState<ModContentRun | null>(null);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState<string | null>(null);
  const [resOpen, setResOpen] = useState(false);
  const parsing = useModParsingContext();
  const job = parsing.entries[modId];
  const submitting = job?.status === 'submitting';
  const active = parsing.active(modId);
  const completion = job?.taskId && !active ? job.taskId : null;

  const kinds = useMemo(() => Object.entries(mod.contentKinds ?? {})
    .map(([kind, count]) => ({kind, count}))
    .sort((a, b) => b.count - a.count), [mod.contentKinds]);

  useEffect(() => {
    if (!packId || !modId) return;
    let alive = true;
    setLoading(true);
    setError(null);
    getModContentRun(packId, modId).then(r => {
      if (!alive) return;
      setRun(r);
    }).catch(e => {
      if (!alive) return;
      setRun(null);
      if (!(e instanceof ApiError && e.status === 404)) setError(e instanceof Error ? e.message : String(e));
    }).finally(() => { if (alive) setLoading(false); });
    return () => { alive = false; };
  }, [packId, modId, completion]);

  const parse = async () => {
    if (!packId || active) return;
    setError(null);
    if (await parsing.submit(modId, run?.status === 'failed' || job?.status === 'failed' || job?.status === 'cancelled')) {
      patch({dock: '1', dtab: 'log'});
    }
  };

  if (loading) return <div className="p-empty" style={{paddingLeft: 26}}>载入解析内容…</div>;

  /* metadata（模组自述）与 lang（语言文件，只用来生成译名）都是系统内部口径，
     只送后端消费，不作为内容种类展示（2026-10-04/05 用户反馈）。 */
  const gameplay = kinds.filter(k => !RESOURCE_KINDS.has(k.kind) && !HIDDEN_KINDS.has(k.kind));
  const resources = kinds.filter(k => RESOURCE_KINDS.has(k.kind) && !HIDDEN_KINDS.has(k.kind));

  const kindRow = (k: {kind: string; count: number}) => (
    <div key={k.kind} className="p-row click"
      onClick={() => patch(k.kind === 'item_model' || k.kind === 'item_icon'
        ? {ns, src: null, mode: 'index', type: null, q: null, item: null}
        : {ns, src: modId, mode: 'index', type: k.kind, item: null, aid: null})}
      title={`在索引中浏览这个模组的${kindLabel(k.kind)}`}>
      <span className="grow">{kindLabel(k.kind)}</span>
      <span className="sub">{k.kind === 'item_model' || k.kind === 'item_icon' ? itemCount ?? '—' : k.count}</span>
    </div>
  );

  return (
    <div className="mod-kinds">
      {/* 「已解析 N / 文件 N」是工程口径，对选模组没有信息量（2026-10-05 用户反馈），
          不再展示；种类计数本身就是更直接的答案。未解析时保留「解析」入口。 */}
      {(!run || run.status === 'failed' || active || job?.status === 'failed' || job?.status === 'cancelled') && (
        <div className="p-row" style={{paddingLeft: 26}}>
          <span className="sub grow">{submitting ? '正在提交解析…' : job?.status === 'paused' ? '解析已暂停。' : active ? '正在解析…' : job?.status === 'cancelled' ? '解析已取消。' : job?.status === 'failed' || run?.status === 'failed' ? '上次解析失败。' : '还没有解析过这个模组。'}</span>
          <button type="button" className="p-btn" disabled={active} onClick={() => void parse()}>
            {submitting ? '提交中…' : job?.status === 'paused' ? '已暂停' : active ? '解析中…' : job?.status === 'failed' || run?.status === 'failed' ? '重新解析' : '解析'}
          </button>
        </div>
      )}
      {(error || job?.error) && <div role="alert" className="p-empty" style={{paddingLeft: 26}}>{error || job?.error}</div>}
      {!error && !job?.error && !active && run?.status === 'failed' && run.errorMessage && <div className="p-empty" style={{paddingLeft: 26}}>{run.errorMessage}</div>}
      {gameplay.map(kindRow)}
      {resources.length > 0 && (
        <>
          <div className="p-row click" style={{paddingLeft: 26}} onClick={() => setResOpen(v => !v)}
            title="模组自带的贴图/翻译/清单，系统用它们生成目录图标与中文名；一般不用编辑">
            <span className="grow sub">资源（图标/翻译等，{resources.length} 类）</span>
            <span className="sub" style={{display: 'inline-flex', alignItems: 'center', gap: 3}}>
              {resources.reduce((s, k) => s + k.count, 0)} <Icon name={resOpen ? 'caretDown' : 'caretRight'} size={12}/>
            </span>
          </div>
          {resOpen && resources.map(kindRow)}
        </>
      )}
      {!active && job?.status !== 'failed' && job?.status !== 'cancelled' && run?.status === 'succeeded' && gameplay.length === 0 && resources.length === 0 && (
        <div className="p-empty" style={{paddingLeft: 26}}>这个模组没有解析出内容条目（功能全靠运行时代码的模组就是这样）。</div>
      )}
    </div>
  );
}

/* 描述编辑弹窗：textarea 而不是 Prompt 的单行输入 —— 描述是给人看的备忘，
   常常超过一行。允许保存空值 = 清掉自定义描述、回退平台/默认描述；
   保存走 PATCH updateMod（0030），与停启用/归类同一条链路。 */
function DescEditor({mod, onClose, onSaved}: {mod: Mod; onClose: () => void; onSaved: () => void}) {
  const {packId} = useUrlState();
  const [value, setValue] = useState(mod.description ?? '');
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const save = async () => {
    if (!packId || busy) return;
    setBusy(true);
    setError(null);
    try {
      await updateMod(packId, mod.id, {description: value});
      onSaved();
      onClose();
    } catch (e) {
      setError(e instanceof Error ? e.message : String(e));
      setBusy(false);
    }
  };
  return (
    <Modal onClose={onClose}>
      <div className="p-title">编辑描述 · {mod.nameZh ?? mod.displayName}</div>
      <textarea className="p-input" rows={3} autoFocus value={value}
        placeholder="它是干嘛的？为什么加进来？"
        onChange={e => setValue(e.target.value)}
        style={{width: '100%', resize: 'vertical', lineHeight: 1.5}}/>
      <div className="p-empty">只属于当前包里的这个模组；清空保存 = 恢复平台 / 默认描述。</div>
      {error && <div className="p-empty" style={{color: 'var(--mc-fail)'}}>{error}</div>}
      <div className="mm-actions">
        <button type="button" className="p-btn" onClick={onClose}>取消</button>
        <button type="button" className="p-btn primary" disabled={busy} onClick={() => void save()}>{busy ? '保存中…' : '保存'}</button>
      </div>
    </Modal>
  );
}

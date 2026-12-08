import {useEffect, useState} from 'react';
import {getContent, listContent, saveContentDraft, validateContent, type ContentDocument, type ContentRevision} from '../api/content';
import {useUrlPatch, useUrlState} from '../app/url';
import {ResizeHandle} from '../ui/ResizeHandle';
import {usePaneBounds, usePaneSize} from '../ui/paneSize';
import {useContentContextMenu} from '../app/contentContextMenu';
import {contentChangedEvent, type DeletedContent} from '../app/contentEvents';
import {ItemRecipeEditor} from './ItemRecipeEditor';

/* 魔改态 v0：文档列表 + Design|Code Split 布局（V3 §6 用户决策 6）。
   探针边界：payload 只读展示，可写编辑器/校验/应用/历史由 3C 按原规格落地；
   分隔线可拖，用来定这个布局本身。 */
/* JSON 语法高亮（2026-10-05 用户反馈：键/字符串/数字/字面量分色，编辑起来直观）。
   转义后按 token 上色；pre 打底上色、textarea 透明文字叠加（同字体同行高），
   光标与选区属于 textarea，滚动由 textarea 同步给 pre。 */
function highlightJSON(src: string): string {
  const esc = src.replace(/&/g, '&amp;').replace(/</g, '&lt;').replace(/>/g, '&gt;');
  return esc.replace(
    /("(?:\\.|[^"\\])*")(\s*:)?|\b(true|false|null)\b|(-?\d+(?:\.\d+)?(?:[eE][+-]?\d+)?)/g,
    (m: string, str: string, colon: string, kw: string, num: string) => {
      if (str) return `<span class="${colon ? 'j-key' : 'j-str'}">${str}</span>${colon ?? ''}`;
      if (kw) return `<span class="j-kw">${kw}</span>`;
      if (num) return `<span class="j-num">${num}</span>`;
      return m;
    },
  );
}

export function ModeEdit() {
  const {packId,item,doc}=useUrlState();
  if(packId&&item&&!doc)return <ItemRecipeEditor key={JSON.stringify([packId,item])} packId={packId} itemId={item}/>;
  return <DocumentEditor/>;
}

function DocumentEditor() {
  const {packId, doc} = useUrlState();
  const patch = useUrlPatch();
  const [docs, setDocs] = useState<ContentDocument[]>([]);
  const [rev, setRev] = useState<ContentRevision | null>(null);
  const [error, setError] = useState<string | null>(null);
  const layout = usePaneBounds();
  const split = usePaneBounds();
  const docsSize = usePaneSize('web3.editDocsW', 200, layout.width - 270);
  const codeSize = usePaneSize('web3.editCodeW', 120, split.width - 143, (split.width - 23) * 0.55);
  const menu = useContentContextMenu(id => patch({doc: id}), packId);
  /* 可写编辑器（2026-10-05 用户反馈：光建草稿不能改等于没魔改）：
     Code 面板从只读探针升级为 textarea + 保存草稿 + 校验。 */
  const [text, setText] = useState('');
  const [dirty, setDirty] = useState(false);
  const [busy, setBusy] = useState(false);
  const [notice, setNotice] = useState<string | null>(null);
  const [editError, setEditError] = useState<string | null>(null);
  const [refreshVersion, setRefreshVersion] = useState(0);

  useEffect(() => {
    if (!packId) return;
    let active = true;
    const load = () => listContent(packId).then(v => { if (active) { setDocs(v); setError(null); } }).catch(e => { if (active) setError(e instanceof Error ? e.message : String(e)); });
    void load();
    const changed = (e: Event) => {
      const detail = (e as CustomEvent<DeletedContent>).detail;
      if (detail.packId !== packId || detail.quest) return;
      if (detail.id === doc) {
        if (detail.action === 'restored') {
          if (dirty) setNotice('内容已恢复为草稿。当前有未保存编辑，已保留，请先核对新的草稿。');
          else setRefreshVersion(v => v + 1);
        } else { setRev(null); setText(''); setDirty(false); patch({doc: null}); }
      }
      void load();
    };
    window.addEventListener(contentChangedEvent, changed);
    return () => { active = false; window.removeEventListener(contentChangedEvent, changed); };
  }, [packId, doc, patch, dirty]);

  useEffect(() => {
    if (!packId || !doc) { setRev(null); return; }
    let active = true;
    setRev(null);
    getContent(packId, doc).then(r => {
      if (!active) return;
      setRev(r.revision);
      setText(r.revision ? JSON.stringify(r.revision.payload, null, 2) : '');
      setDirty(false);
      setNotice(null);
      setEditError(null);
    }).catch(e => { if (active) setError(e instanceof Error ? e.message : String(e)); });
    return () => { active = false; };
  }, [packId, doc, refreshVersion]);

  if (!packId) return null;

  const saveDraft = async () => {
    if (!packId || !doc || !rev || busy) return;
    setBusy(true); setEditError(null); setNotice(null);
    try {
      const payload = JSON.parse(text); // 语法错在这里就地暴露
      const next = await saveContentDraft(packId, doc, rev.revision, payload);
      setRev(next); setText(JSON.stringify(next.payload, null, 2)); setDirty(false);
      setNotice(`已保存草稿 r${next.revision}`);
    } catch (e) {
      setEditError(e instanceof Error ? e.message : String(e));
    } finally { setBusy(false); }
  };

  const runValidate = async () => {
    if (!packId || !doc || busy) return;
    setBusy(true); setEditError(null); setNotice(null);
    try {
      if (dirty) { setEditError('先保存草稿再校验（校验走的是服务端已保存的版本）'); return; }
      const v = await validateContent(packId, doc);
      const bad = v.issues.filter(i => i.severity === 'error');
      setNotice(`校验：${v.status}${v.issues.length ? ` · ${v.issues.length} 条问题` : ' · 无问题'}`
        + (bad.length ? ` — ${bad.slice(0, 2).map(i => i.message).join('；')}` : ''));
    } catch (e) {
      setEditError(e instanceof Error ? e.message : String(e));
    } finally { setBusy(false); }
  };

  return (
    <div style={{flex: 1, minHeight: 0, display: 'flex', flexDirection: 'column'}}>
      <div className="ed-toolbar">
        <span className="title">魔改</span>
        <span className="sub">{docs.length} 份文档</span>
        <span className="grow"/>
        {notice && <span className="ed-count" style={{color: 'var(--mc-success)'}}>{notice}</span>}
        {editError && <span className="ed-count" style={{color: 'var(--mc-fail)'}}>{editError}</span>}
        {rev && <span className="ed-count">revision r{rev.revision} · {rev.state}{dirty ? ' · 未保存' : ''}</span>}
      </div>
      <div className="edit-workspace" ref={layout.ref}>
      <div className="edit-layout">
        <div className="split-docs" style={{width: docsSize.value}}>
          {(error || menu.error) && <div className="p-empty" role="alert">{error || menu.error}</div>}
          {docs.map(d => (
            <div key={d.id} className={`p-row click${doc === d.id ? ' on' : ''}`} onClick={() => patch({doc: d.id})}
              onContextMenu={e => menu.open(e, d)}
              title={d.title}>
              <span className="grow">{d.title || d.slug}</span>
              <span className="sub">{d.kind}</span>
            </div>
          ))}
          {docs.length === 0 && !error && (
            <div className="p-empty">这个包还没有魔改文档。索引态选一个配方后，「去魔改」会建第一份（3C 落地入口）。</div>
          )}
        </div>
        <ResizeHandle className="split-divider" orientation="vertical" label="调整文档列表宽度"
          value={docsSize.value} min={docsSize.min} max={docsSize.max} onChange={docsSize.resize}/>
        <div className="split" ref={split.ref}>
          <div className="split-pane" style={{flex: `0 0 ${codeSize.value}px`}}>
            <div className="sp-head">Code · payload JSON
              {rev && (
                <span className="sp-acts">
                  <button type="button" className="p-btn" disabled={busy} onClick={() => void runValidate()}>校验</button>
                  <button type="button" className="p-btn primary" disabled={busy || !dirty} onClick={() => void saveDraft()}>
                    {busy ? '保存中…' : dirty ? '保存草稿' : '已保存'}
                  </button>
                </span>
              )}
            </div>
            <div className="sp-body">
              {rev ? (
                <div className="code-shell">
                  <pre className="code-hl" aria-hidden
                    dangerouslySetInnerHTML={{__html: highlightJSON(text) + '\n'}}/>
                  <textarea className="code-input" value={text} spellCheck={false} wrap="off"
                    onChange={e => { setText(e.target.value); setDirty(true); }}
                    onScroll={e => {
                      const pre = e.currentTarget.previousElementSibling as HTMLElement | null;
                      if (pre) { pre.scrollTop = e.currentTarget.scrollTop; pre.scrollLeft = e.currentTarget.scrollLeft; }
                    }}/>
                </div>
              ) : <div className="ed-placeholder">{doc ? '这份文档还没有修订内容。' : '左侧选一份文档。'}</div>}
            </div>
          </div>
          <ResizeHandle className="split-divider" orientation="vertical" label="调整代码区域宽度"
            value={codeSize.value} min={codeSize.min} max={codeSize.max} onChange={codeSize.resize}/>
          <div className="split-pane">
            <div className="sp-head">Design · 图形预览</div>
            <div className="sp-body">
              <div className="ed-placeholder">
                JEI 网格实时预览由 <b>3B RecipeView</b> 落地：改 JSON 即重画，
                支持 shaped / shapeless / 机器配方 / ae2 transform / matter_cannon / 特殊配方中文说明。
              </div>
            </div>
          </div>
        </div>
      </div>
      </div>
      {menu.menu}
      {menu.dialog}
    </div>
  );
}

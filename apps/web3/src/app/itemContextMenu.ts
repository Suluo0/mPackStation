import {useEffect, useRef, useState, type MouseEvent} from 'react';
import {getQuest, saveQuestDraft} from '../api/content';
import {ApiError} from '../api/http';
import {makeChapter, rid} from '../editor/questDraft';
import {useCatalog} from './CatalogState';
import {useFocus, useUrlPatch, useUrlState} from './url';
import {useContextMenu} from '../ui/useContextMenu';
import {useCopyText} from '../ui/useCopyText';
import type {MenuItem} from '../ui/ContextMenu';

/** 索引网格、表格和项目树中的同一个物品共用动作与失败反馈。 */
export function useItemContextMenu() {
  const {packId, chap} = useUrlState();
  const patch = useUrlPatch();
  const {resourceClient} = useCatalog();
  const [focus, setFocus] = useFocus();
  const menu = useContextMenu();
  const clipboard = useCopyText();
  const [error, setError] = useState<string | null>(null);
  const [quick, setQuick] = useState<{id: string; x: number; y: number} | null>(null);
  const pending = useRef(false);
  const scope = useRef(packId);
  scope.current = packId;
  useEffect(() => {
    setQuick(q => (q && focus?.kind === 'item' && focus.id !== q.id ? {...q, id: focus.id} : q));
  }, [focus]);
  useEffect(() => { setQuick(null); setError(null); clipboard.clearError(); }, [packId, clipboard.clearError]);

  const perform = async (action: () => Promise<void>) => {
    if (pending.current) return;
    const packScope = packId;
    pending.current = true;
    setError(null);
    clipboard.clearError();
    try { await action(); }
    catch (e) { if (scope.current === packScope) setError(e instanceof Error ? e.message : String(e)); }
    finally { pending.current = false; }
  };
  const gotoLens = (id: string, opts: {mode: 'graph' | 'chain'; rd?: 'in' | null; recipeKey?: string}) => {
    setQuick(null);
    setFocus({kind: 'item', id}, {
      patch: {mode: opts.mode, item: id, ...(opts.mode === 'graph' ? {rd: opts.rd ?? null, r: null, rkey: opts.recipeKey ?? null, rpath: null} : {})},
    });
  };
  const openRecipeEditor = (id: string) => {
    setQuick(null);
    setFocus({kind:'item',id},{patch:{mode:'edit',doc:null}});
  };
  const intoQuestBook = async (id: string, name: string) => {
    if (!packId) return;
    const makeNode = (chapterId: string, peers: {x: number; y: number}[]) => ({
      id: rid('node'), chapterId, title: name, description: `引入自目录：${id}`, icon: '',
      x: peers.length ? Math.max(...peers.map(n => n.x)) + 3 : 0,
      y: peers.length ? Math.min(...peers.map(n => n.y)) : 0,
      prerequisites: [], rewards: [], modRefs: [], position: peers.length,
    });
    const b = await getQuest(packId).catch((e: unknown) => (
      e instanceof ApiError && e.status === 404 ? null : Promise.reject(e)));
    if (!b) {
      const ch = makeChapter(0, '第一章');
      const node = makeNode(ch.id, []);
      await saveQuestDraft(packId, 0, {book: {title: '任务书'}, chapters: [ch], nodes: [node], edges: []});
      if (scope.current === packId) patch({mode: 'quest', chap: ch.id, node: node.id, qscope: null});
      return;
    }
    const d = {...b.revision.draft, chapters: [...b.revision.draft.chapters]};
    const chapters = [...d.chapters].sort((a, b2) => a.position - b2.position);
    let ch = chapters.find(c => c.id === chap) ?? chapters[0];
    if (!ch) { ch = makeChapter(0, '第一章'); d.chapters.push(ch); }
    const node = makeNode(ch.id, d.nodes.filter(n => n.chapterId === ch.id));
    await saveQuestDraft(packId, b.revision.revision, {...d, nodes: [...d.nodes, node], book: d.book});
    if (scope.current === packId) patch({mode: 'quest', chap: ch.id, node: node.id, qscope: null});
  };
  const open = (e: MouseEvent, id: string, displayName?: string) => {
    const resolveName = async () => {
      if (displayName) return displayName;
      if (!resourceClient) return id;
      const stats = await resourceClient.getTotals();
      const names = await resourceClient.names(stats.generation,[id]);
      return names.resolved[0]?.displayName ?? id;
    };
    const items: MenuItem[] = [
      {label: '看合成（R）', action: () => gotoLens(id, {mode: 'graph', rd: null})},
      {label: '看用途（U）', action: () => gotoLens(id, {mode: 'graph', rd: 'in'})},
      {label: '看逆向链路（C）', action: () => gotoLens(id, {mode: 'chain'})},
      {separator: true},
      {label: '魔改它的配方', icon: 'wrench', disabled: !packId || pending.current, action: () => openRecipeEditor(id)},
      {label: '引入任务书', icon: 'quest', disabled: !packId || pending.current, action: () => { void perform(async () => intoQuestBook(id, await resolveName())); }},
      {separator: true},
      {label: '设为焦点', icon: 'focus', action: () => setFocus({kind: 'item', id})},
      {label: '看速览配方', action: () => setQuick({id, x: e.clientX, y: e.clientY})},
      {separator: true},
      {label: '复制物品 ID', icon: 'copy', action: () => { setError(null); void clipboard.copy(id); }},
      {label: '复制名称', icon: 'copy', action: () => { void perform(async () => clipboard.copy(await resolveName())); }},
    ];
    menu.open(e, items);
  };
  return {open, menu: menu.menu, error: error ?? clipboard.error, focus, setFocus, quick, setQuick, gotoLens};
}

import {useEffect, useState} from 'react';
import {searchArchiveRecipeRelations, type ArchiveRecipeRole, type ArchiveRecipeRelationsPage} from '../api/archive';
import {ArchiveFileDialog} from './ArchiveBrowser';
import {listModSearchSources} from '../api/mods';
import {useCatalogRead} from '../app/useCatalogRead';
import {ApiError} from '../api/http';

type PagePosition = {cursor?: string; revision?: number; start: number};
const firstPage: PagePosition = {start: 0};

export function ArchiveRecipeDisclosure({pack, item, role, autoOpen = false}: {
  pack: string; item: string; role: ArchiveRecipeRole; autoOpen?: boolean;
}) {
  const [override, setOverride] = useState<boolean>();
  const open = override ?? autoOpen;
  return <>
    <div className="p-empty"><button type="button" className="p-btn" aria-expanded={open}
      onClick={() => setOverride(!open)}>{open ? '收起原包配方' : '查看原包配方'}</button></div>
    {open && <ArchiveRecipeRelations pack={pack} item={item} role={role}/>}
  </>;
}

function ArchiveRecipeRelations({pack, item, role}: {pack: string; item: string; role: ArchiveRecipeRole}) {
  const [result, setResult] = useState<ArchiveRecipeRelationsPage>();
  const [error, setError] = useState('');
  const [retry, setRetry] = useState(0);
  const [restarted, setRestarted] = useState(false);
  const [history, setHistory] = useState<PagePosition[]>([firstPage]);
  const page = history[history.length - 1];
  const [selected, setSelected] = useState<ArchiveRecipeRelationsPage['items'][number]>();
  const sources = useCatalogRead(['archive-relation-source-labels', pack],
    (client, signal) => listModSearchSources(client.pack, signal), true, 0);
  const sourceNames = new Map(sources.value?.map(source => [source.id, source.nameZh || source.displayName]));

  useEffect(() => {
    const controller = new AbortController();
    let timer: number | undefined;
    async function load(poll: boolean) {
      try {
        const snapshot = await searchArchiveRecipeRelations(pack, item, role, controller.signal, poll, page.cursor);
        if (controller.signal.aborted) return;
        if (page.revision !== undefined && (snapshot.revision !== page.revision || snapshot.pending.length > 0)) {
          restart();
          return;
        }
        setResult(snapshot);
        if (snapshot.pending.length > 0) {
          timer = window.setTimeout(() => void load(true), 1250);
        }
      } catch (reason) {
        if (controller.signal.aborted) return;
        if (page.cursor && reason instanceof ApiError && reason.code === 'archive_changed') {
          restart();
          return;
        }
        setError(reason instanceof Error ? reason.message : String(reason));
      }
    }
    function restart() {
      setRestarted(true);
      setResult(undefined);
      setSelected(undefined);
      setHistory([firstPage]);
    }
    void load(false);
    return () => {
      window.clearTimeout(timer);
      controller.abort();
    };
  }, [pack, item, role, retry, page]);

  function move(next: PagePosition[]) {
    setRestarted(false);
    setResult(undefined);
    setError('');
    setSelected(undefined);
    setHistory(next);
  }

  const failures = Object.keys(result?.failed ?? {}).length;
  const direction = role === 'input' ? '作为原料' : '作为产物';
  return <section className="rg-block" aria-label={`原包配方 · ${direction}`}>
    <div className="p-title">原包配方 · {direction}</div>
    <p className="p-empty">显示原包中明确声明的材料、产物及可确定的标签用法。加载条件、覆盖和运行时配方仍需确认。</p>
    {restarted && <p className="p-empty" role="status">配方来源已变化，已返回第一页。</p>}
    {!result && !error && <p className="p-empty" role="status">正在查找原包配方…</p>}
    {result && (!result.complete || failures > 0) && <p className="p-empty" role="status">
      {result.pending.length > 0 ? `还有 ${result.pending.length} 个来源在准备，先显示已找到的配方。` : '当前显示已读取来源的结果。'}
      {failures > 0 && ` ${failures} 个来源读取失败。`}
    </p>}
    {error && <p className="p-empty" role="alert">{error}{' '}
      <button type="button" className="p-btn" onClick={() => {setError(''); setRetry(n => n + 1);}}>重试查找原包配方</button>
    </p>}
    {result?.items.map(hit => <button key={JSON.stringify([hit.source, hit.revision, hit.path])}
      type="button" className="p-row click archive-file" title={hit.path} onClick={() => setSelected(hit)}>
      <span className="grow">{hit.id || hit.path}</span>
      <span className="sub">{sourceNames.get(hit.source) && `${sourceNames.get(hit.source)} · `}{hit.path}</span>
    </button>)}
    {result?.complete && failures === 0 && result.items.length === 0 && <p className="p-empty">原包中没有匹配的静态配方。</p>}
    {(page.cursor || (result && (result.next_cursor || result.total > result.items.length))) && <nav className="p-empty" aria-label="原包配方分页">
      {!!result?.items.length && <span>第 {page.start + 1}—{page.start + result.items.length} 条 / 共 {result.total} 条 </span>}
      <button type="button" className="p-btn" disabled={!page.cursor} onClick={() => move(history.slice(0, -1))}>上一页</button>{' '}
      <button type="button" className="p-btn" disabled={!result?.next_cursor || result.pending.length > 0}
        onClick={() => {
          if (result?.next_cursor) move([...history, {cursor: result.next_cursor, revision: result.revision, start: page.start + result.items.length}]);
        }}>下一页</button>
    </nav>}
    {selected && <ArchiveFileDialog pack={pack} source={selected.source} path={selected.path} revision={selected.revision}
      recipe onClose={() => setSelected(undefined)}/>}
  </section>;
}

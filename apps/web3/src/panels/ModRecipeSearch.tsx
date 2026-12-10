import {useEffect, useState} from 'react';
import {listModSearchSources, type ModSearchSource} from '../api/mods';
import {useUrlState} from '../app/url';
import {ArchiveSearchFallback} from './ArchiveSearchFallback';
import {ArchiveContents} from './ArchiveBrowser';

export type ModRecipeMatch = {mod: ModSearchSource; query: string};

function findMods(mods: ModSearchSource[], query: string) {
  const text = query.trim();
  if (!text || text.startsWith('#') || text.startsWith('/')) return [];
  const qualified = /^@?([\w.-]+):(.*)$/.exec(text) ?? /^@([\w.-]+)\s+(.+)$/.exec(text);
  const normalize = (value: string) => value.toLowerCase().replace(/[\s_.-]+/g, '');
  const needle = normalize(qualified?.[1] ?? text.replace(/^@/, ''));
  if (!needle) return [];
  const hits = mods.filter(mod => mod.status === 'installed' || (mod.origin === 'builtin' && mod.status === 'pending')).flatMap(mod => {
    if (qualified) return mod.namespaceIds.some(id => id.toLowerCase() === qualified[1].toLowerCase()) ? [{mod, query: qualified[2].trim(), rank: 0}] : [];
    const names = [mod.displayName, mod.nameZh, ...mod.namespaceIds, mod.fileName].map(normalize);
    const rank = names.includes(needle) ? 0 : names.some(name => name.includes(needle)) ? 1 : 2;
    return rank < 2 ? [{mod, query: '', rank}] : [];
  });
  return hits.sort((a, b) => a.rank - b.rank).slice(0, 8);
}

export function ModRecipeDialog({match, onClose}: {match: ModRecipeMatch; onClose: () => void}) {
  const {packId} = useUrlState();
  const {mod, query} = match;
  return packId && mod.packId === packId
    ? <ArchiveContents key={JSON.stringify([packId, mod.id, query])} pack={packId} source={mod.id}
      label={mod.nameZh || mod.displayName} recipes initialQuery={query} onClose={onClose}/>
    : null;
}

export function ModRecipeSearch({query, onPick, archiveFallback, semanticSearch, generation, requireBroadIntent}: {query: string; archiveFallback?: boolean; semanticSearch?: boolean; generation?: string; requireBroadIntent?: boolean; onPick?: (match: ModRecipeMatch) => void}) {
  const {packId} = useUrlState();
  return packId && <ModRecipeHits key={packId} pack={packId} query={query} onPick={onPick} archiveFallback={archiveFallback} semanticSearch={semanticSearch} generation={generation} requireBroadIntent={requireBroadIntent}/>;
}

function ModRecipeHits({pack, query, onPick, archiveFallback, semanticSearch, generation, requireBroadIntent}: {pack: string; query: string; archiveFallback?: boolean; semanticSearch?: boolean; generation?: string; requireBroadIntent?: boolean; onPick?: (match: ModRecipeMatch) => void}) {
  const [mods, setMods] = useState<ModSearchSource[]>();
  const [error, setError] = useState('');
  const [retry, setRetry] = useState(0);
  const [selected, setSelected] = useState<ModRecipeMatch | null>(null);
  const [broadQuery, setBroadQuery] = useState('');
  const active = !!query.trim() && !/^[#/]/.test(query.trim());
  const hasSources = mods !== undefined;
  useEffect(() => {
    if (!active) return;
    const controller = new AbortController();
    setError('');
    listModSearchSources(pack, controller.signal).then(value => {
      if (!controller.signal.aborted) setMods(value);
    }, reason => {
      if (!controller.signal.aborted) setError(reason instanceof Error ? reason.message : String(reason));
    });
    return () => controller.abort();
  }, [active, pack, retry]);
  const members = (mods ?? []).filter(mod => mod.packId === pack);
  const hits = active ? findMods(members, query) : [];
  const text = query.trim();
  const explicitBroad = broadQuery === text;
  useEffect(() => setBroadQuery(''), [text]);
  const canSearchBroad = (archiveFallback !== undefined || semanticSearch !== undefined) && !text.startsWith('@');
  const fuzzyOnly = hits.length > 0 && hits.every(match => match.rank !== 0);
  const showBroadOption = requireBroadIntent || fuzzyOnly;
  const showBroadResults = showBroadOption ? explicitBroad : !hits.length;
  return <>
    {active && !hasSources && (error
      ? <div className="p-empty" role="alert">{error} <button type="button" className="p-btn" onClick={() => setRetry(n => n + 1)}>重试查找模组</button></div>
      : <div className="p-empty" role="status">正在查找模组…</div>)}
    {hits.length > 0 && <section aria-label="模组配方搜索结果">
      {hits.map(match => <button key={match.mod.id} type="button" className="p-btn"
        onClick={() => onPick ? onPick(match) : setSelected(match)}
        title={match.query ? `在 ${match.mod.displayName} 中搜索 ${match.query}` : match.mod.namespaceIds.join(', ')}>
        {match.mod.nameZh && match.mod.nameZh !== match.mod.displayName ? `${match.mod.nameZh} · ` : ''}
        {match.mod.displayName} · 查看配方
      </button>)}
    </section>}
    {canSearchBroad && (archiveFallback || semanticSearch) && showBroadOption && !explicitBroad && <button type="button" className="p-btn"
      onClick={() => setBroadQuery(text)}>在整包中搜索</button>}
    {active && hasSources && canSearchBroad && showBroadResults && <ArchiveSearchFallback
      key={text} pack={pack} query={text} sources={members} cold={!!archiveFallback} semanticSearch={!!semanticSearch} generation={generation}/>}
    {selected && <ModRecipeDialog match={selected} onClose={() => setSelected(null)}/>}
  </>;
}

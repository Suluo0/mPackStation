import {useCatalogSearch} from './useCatalogSearch';
import {useUrlState} from './url';
import {PublishedItemIcon} from './PublishedItemIcon';
import {hoverProps} from './hoverTarget';

/* 快捷搜索只请求八条命中及同一版本的名称、图标，不扫描整份目录。 */
export function StubItemSearch({query, onPick}: {query: string; onPick: (id: string) => void}) {
  const {result, loading, error} = useCatalogSearch(query, 8);
  const {packId} = useUrlState();
  if (loading) return <div className="palette-empty">正在查找物品…</div>;
  if (error) return <div className="palette-empty">{error}</div>;

  const hits = result?.hits ?? [];

  if (hits.length === 0) return <div className="palette-empty">没有匹配的物品。</div>;
  return (
    <div {...hoverProps()}>
      {hits.map(item => (
        <div key={item.id} className="palette-item" data-hover-item={item.id} onClick={() => onPick(item.id)}>
          {packId && result && <PublishedItemIcon pack={packId} generation={result.generation} item={item}/>}
          <span>{item.displayName}</span>
          <span className="pi-sub">{item.id}</span>
        </div>
      ))}
    </div>
  );
}

import {useCallback, useEffect, useRef, useState} from 'react';
import {listPackAssets, packAssetsChanged, type PackAsset} from '../api/packAssets';
import {useUrlState} from '../app/url';
import {SERVICE_RECONNECTED} from '../app/serviceConnection';
import {contentChangedEvent, type DeletedContent} from '../app/contentEvents';
import {Icon} from '../ui/Icon';
import {useContextMenu} from '../ui/useContextMenu';
import {useCopyText} from '../ui/useCopyText';
import {ProjectFilesPanel} from './ProjectFilesPanel';

const labels = {resourcepack: '资源包', datapack: '数据包', runtime: '项目文件'};
export function PackAssetsPanel() {
  const {packId}=useUrlState();
  const [tab,setTab]=useState<'files'|'assets'>('files');
  return <div className="p-body">
    <div className="pf-actions"><button className="p-btn" aria-pressed={tab==='files'} onClick={()=>setTab('files')}>项目目录</button>
      <button className="p-btn" aria-pressed={tab==='assets'} onClick={()=>setTab('assets')}>导入资源</button></div>
    {tab==='files'&&packId&&<ProjectFilesPanel packId={packId}/>}
    {tab==='assets'&&<ImportedAssetsPanel/>}
  </div>;
}
function ImportedAssetsPanel() {
  const {packId} = useUrlState();
  const [items, setItems] = useState<PackAsset[]>([]);
  const [error, setError] = useState<string | null>(null);
  const request = useRef(0);
  const clipboard = useCopyText();
  const menu = useContextMenu();
  const load = useCallback(() => {
    const seq = ++request.current;
    setItems([]);
    if (!packId) return;
    listPackAssets(packId).then(v => { if (seq === request.current) { setItems(v); setError(null); } })
      .catch(e => { if (seq === request.current) setError(e instanceof Error ? e.message : String(e)); });
  }, [packId]);
  useEffect(() => {
    load();
    const changed = (event: Event) => { if ((event as CustomEvent<{packId: string}>).detail.packId === packId) load(); };
    const restored = (event: Event) => { const detail = (event as CustomEvent<DeletedContent>).detail; if (detail.packId === packId && detail.manifest) load(); };
    window.addEventListener(SERVICE_RECONNECTED, load);
    window.addEventListener(packAssetsChanged, changed);
    window.addEventListener(contentChangedEvent, restored);
    return () => { ++request.current; window.removeEventListener(SERVICE_RECONNECTED, load); window.removeEventListener(packAssetsChanged, changed); window.removeEventListener(contentChangedEvent, restored); };
  }, [load, packId]);
  return <div className="p-body">
    {(error || clipboard.error) && <div className="p-empty" role="alert">{error || clipboard.error}<button className="p-btn" onClick={load}>重试</button></div>}
    {items.map(item => <div className="p-row" key={item.id} title={item.path} onContextMenu={event => menu.open(event, [
      {label: '复制名称', icon: 'copy', action: () => { void clipboard.copy(item.name); }},
      {label: '复制相对路径', icon: 'copy', action: () => { void clipboard.copy(item.path); }},
    ])}>
      <Icon name="folder" size={13}/><span className="grow" style={{overflow: 'hidden', textOverflow: 'ellipsis', whiteSpace: 'nowrap'}}>{item.name}</span><span className="sub">{labels[item.kind]}</span>
    </div>)}
    {!error && items.length === 0 && <div className="p-empty">暂无已登记的资源包或项目文件。</div>}
    {menu.menu}
  </div>;
}

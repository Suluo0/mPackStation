import {useState} from 'react';
import type {CatalogNameResolution} from '../api/catalogDetail';
import {publishedIconUrl} from './catalogResourceClient';
import {iconReasonText} from '../editor/iconReason';

/** Icons always address the same generation as the search names. */
export function PublishedItemIcon({pack, generation, item, className = 'row-icon'}: {pack: string; generation: string; item: CatalogNameResolution; className?: string}) {
  const url = publishedIconUrl(pack, generation, item.keyId);
  const [failed, setFailed] = useState('');
  if (item.icon.status === 'ready' && failed !== url) {
    return <img className={className} src={url} alt="" loading="lazy" width={20} height={20} onError={() => setFailed(url)}/>;
  }
  const reason = failed === url ? '此版本的物品图标暂时无法读取。'
    : item.icon.status === 'missing' ? iconReasonText(item.icon.reason) : '此版本尚未生成物品图标。';
  return <span className={className} title={reason} style={{display: 'inline-flex', alignItems: 'center', justifyContent: 'center', flex: 'none'}}>{item.displayName.slice(0, 1)}</span>;
}

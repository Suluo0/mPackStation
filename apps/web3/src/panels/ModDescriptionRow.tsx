import {useEffect, useState} from 'react';
import {getModDescription, type Mod} from '../api/mods';
import {SERVICE_RECONNECTED} from '../app/serviceConnection';

// Mounted only for an expanded member. Identity changes and reconnects replace
// the read; results belonging to a closed or switched member are discarded.
export function ModDescriptionRow({mod}: {mod: Mod}) {
  const [description, setDescription] = useState<string | null>(null);
  const [error, setError] = useState(false);
  const [loading, setLoading] = useState(false);
  const [retry, setRetry] = useState(0);
  useEffect(() => {
    const reconnect = () => setRetry(value => value + 1);
    window.addEventListener(SERVICE_RECONNECTED, reconnect);
    return () => window.removeEventListener(SERVICE_RECONNECTED, reconnect);
  }, []);
  useEffect(() => {
    let active = true;
    setDescription(null); setError(false); setLoading(false);
    if (mod.description || !mod.sha1) return;
    setLoading(true);
    getModDescription(mod.packId, mod.id).then(value => {
      if (active) {
        if (value.packId === mod.packId && value.modId === mod.id && value.sha1 === mod.sha1) setDescription(value.description);
        else setError(true);
      }
    }).catch(() => {if (active) setError(true);})
      .finally(() => {if (active) setLoading(false);});
    return () => {active = false;};
  }, [mod.packId, mod.id, mod.sha1, mod.description, retry]);
  const text = mod.description ?? description;
  if (!text && !loading && !error) return null;
  return <div className="p-row mod-description-row" title="模组的一句话描述">
    <span className="sub">{text ?? (error ? '简介暂时无法读取' : '正在读取简介…')}</span>
    {error && !text && <button type="button" className="p-btn" onClick={() => setRetry(value => value + 1)}>重试简介</button>}
  </div>;
}

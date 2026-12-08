import {useCallback, useEffect, useRef, useState} from 'react';
import {browseDirectories, type FsBrowse} from '../api/fs';
import {Modal} from './Modal';

export function DirectoryPicker({title, onClose, onPick}: {
  title: string;
  onClose: () => void;
  onPick: (path: string) => void | Promise<void>;
}) {
  const [browse, setBrowse] = useState<FsBrowse | null>(null);
  const [error, setError] = useState<string | null>(null);
  const [busy, setBusy] = useState(false);
  const [loading, setLoading] = useState(true);
  const request = useRef(0);
  const picking = useRef(false);

  const go = useCallback((path?: string) => {
    const token = ++request.current;
    setLoading(true); setError(null);
    void browseDirectories(path).then(result => {
      if (request.current === token) setBrowse(result);
    }).catch(e => {
      if (request.current === token) setError(e instanceof Error ? e.message : String(e));
    }).finally(() => { if (request.current === token) setLoading(false); });
  }, []);
  useEffect(() => {
    go();
    return () => { ++request.current; };
  }, [go]);

  const take = async (path: string) => {
    if (picking.current || loading) return;
    picking.current = true;
    setBusy(true); setError(null);
    try {
      await onPick(path);
    } catch (e) {
      setError(e instanceof Error ? e.message : String(e));
    } finally {
      picking.current = false;
      setBusy(false);
    }
  };

  return (
    <Modal onClose={onClose} className="dir-modal">
      <section role="dialog" aria-modal="true" aria-label={title}>
        <div className="p-title">{title}</div>
        <div className="dm-path" style={{flexWrap: 'wrap'}}>
          <span className="mono grow" style={{minWidth: 0, overflowWrap: 'anywhere'}}>{browse?.path ?? '读取中…'}</span>
          <button type="button" className="p-btn" disabled={!browse?.parent || busy || loading}
            onClick={() => browse && go(browse.parent)}>上一级</button>
          <button type="button" className="p-btn primary" disabled={!browse || busy || loading}
            onClick={() => browse && void take(browse.path)}>用这个目录</button>
        </div>
        {error && <div className="p-empty" role="alert">
          {error} <button type="button" className="p-btn" onClick={() => go(browse?.path)}>重新读取</button>
        </div>}
        <div className="dm-list">
          {(browse?.directories ?? []).map(d => (
            <div key={d.path} className="p-row" title={d.path}>
              <span className="grow" style={{overflowWrap: 'anywhere'}}>{d.name}</span>
              <button type="button" className="p-btn" disabled={busy || loading} onClick={() => go(d.path)}>进入</button>
              <button type="button" className="p-btn" disabled={busy || loading} onClick={() => void take(d.path)}>选择</button>
            </div>
          ))}
          {browse && browse.directories.length === 0 && <div className="p-empty">这个目录下没有子目录。</div>}
        </div>
        {!!browse?.suggested.length && (
          <>
            <div className="p-title" style={{marginTop: 6}}>常用位置</div>
            {browse.suggested.map(d => (
              <button key={d.path} type="button" className="p-btn" disabled={busy || loading}
                onClick={() => go(d.path)} title={d.path}>{d.name}</button>
            ))}
          </>
        )}
        <div style={{display: 'flex', justifyContent: 'flex-end', marginTop: 8}}>
          <button type="button" className="p-btn" onClick={onClose}>取消</button>
        </div>
      </section>
    </Modal>
  );
}

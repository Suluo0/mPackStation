import {useCallback, useLayoutEffect, useMemo, useRef, type ReactNode} from 'react';
import {useLocation, useNavigate, useNavigationType} from 'react-router-dom';
import {UrlPatchContext, UrlPendingContext, type PatchUrl, type UrlPending} from './urlPatchContext';
import {UrlPatchQueue} from './urlPatchQueue';

/** Share the optimistic search between all consumers until the router commits.
 * React Router's search-param callback clones a render snapshot; it does not
 * queue functional updates like React setState. */
export function UrlPatchProvider({children}:{children:ReactNode}) {
  const location=useLocation(),navigate=useNavigate(),action=useNavigationType();
  const queue=useRef<UrlPatchQueue|null>(null);
  if(!queue.current)queue.current=new UrlPatchQueue(location);
  const committed=useRef({location,navigate});
  const listeners=useRef(new Set<()=>void>());
  const notifySettled=useCallback(()=>{
    if(queue.current!.isPending())return;
    const ready=[...listeners.current];listeners.current.clear();
    for(const listener of ready)listener();
  },[]);
  const pending=useMemo<UrlPending>(()=>({
    isPending:()=>queue.current!.isPending(),
    whenSettled:listener=>{
      if(!queue.current!.isPending()){listener();return ()=>{};}
      listeners.current.add(listener);
      return ()=>{listeners.current.delete(listener);};
    },
  }),[]);
  useLayoutEffect(()=>{
    queue.current!.observe(location,action);
    committed.current={location,navigate};
    notifySettled();
  },[location,navigate,action,notifySettled]);
  const patch=useCallback<PatchUrl>((changes,options)=>{
    const current=committed.current;
    const search=queue.current!.patch(changes);
    try {
      // Explicit path/hash avoids resolving a callback against an older route.
      void current.navigate({pathname:current.location.pathname,search,hash:current.location.hash},
        {replace:!options?.push,state:current.location.state});
    } catch(error) {
      queue.current!.reset(current.location);
      notifySettled();
      throw error;
    }
  },[notifySettled]);
  return <UrlPatchContext.Provider value={patch}><UrlPendingContext.Provider value={pending}>
    {children}
  </UrlPendingContext.Provider></UrlPatchContext.Provider>;
}

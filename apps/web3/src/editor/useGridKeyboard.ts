import {useCallback, useContext, useLayoutEffect, useRef, type KeyboardEvent, type RefObject} from 'react';
import {UrlPendingContext} from '../app/urlPatchContext';
import {GRID_KEYS,gridKeySelection} from './gridKeyboard';

type GridKeyboardState = {
  scope:string;
  items:readonly {id:string}[];
  selectedId:string|null;
  columns:number;
  stride:number;
  onSelect:(id:string)=>void;
  onOpen:(id:string)=>void;
};

export function useGridKeyboard(gridRef:RefObject<HTMLDivElement|null>,state:GridKeyboardState) {
  const navigation=useContext(UrlPendingContext);
  const latest=useRef({state,navigation});
  const keys=useRef<string[]>([]),frame=useRef(0),revealFrame=useRef(0);
  const unsubscribe=useRef<(()=>void)|null>(null);
  useLayoutEffect(()=>{latest.current={state,navigation};});
  useLayoutEffect(()=>()=>{
    keys.current=[];
    cancelAnimationFrame(frame.current);frame.current=0;
    cancelAnimationFrame(revealFrame.current);revealFrame.current=0;
    unsubscribe.current?.();unsubscribe.current=null;
  },[state.scope]);

  return useCallback((event:KeyboardEvent)=>{
    if(!GRID_KEYS.has(event.key))return;
    if(event.key==='Enter' && !latest.current.state.selectedId && keys.current.length===0)return;
    event.preventDefault();keys.current.push(event.key);
    const flush=()=>{
      frame.current=0;
      const grid=gridRef.current;
      if(!grid || !(grid===document.activeElement || grid.contains(document.activeElement))) {
        keys.current=[];return;
      }
      const {state:current,navigation:pending}=latest.current;
      if(pending.isPending()) {
        // Wait for the commit signal, without polling animation frames forever.
        unsubscribe.current=pending.whenSettled(()=>{
          unsubscribe.current=null;frame.current=requestAnimationFrame(flush);
        });
        return;
      }
      const result=gridKeySelection(current.items.length,current.columns,
        current.items.findIndex(item=>item.id===current.selectedId),keys.current);
      keys.current=[];
      const selected=current.items[result.index];
      if(!selected)return;
      if(result.changed) {
        // A focused tile can be unmounted by virtualization during the reveal.
        grid.focus({preventScroll:true});
        current.onSelect(selected.id);
        cancelAnimationFrame(revealFrame.current);
        revealFrame.current=requestAnimationFrame(()=>{
          revealFrame.current=0;
          const nextGrid=gridRef.current,scroller=nextGrid?.closest<HTMLElement>('.ed-scroll');
          const next=latest.current.state;
          const index=next.items.findIndex(item=>item.id===selected.id);
          if(!nextGrid || !scroller || index<0)return;
          const origin=nextGrid.getBoundingClientRect().top-scroller.getBoundingClientRect().top
            -scroller.clientTop+scroller.scrollTop;
          const top=origin+Math.floor(index/next.columns)*next.stride;
          if(top<scroller.scrollTop)scroller.scrollTop=top;
          else if(top+next.stride>scroller.scrollTop+scroller.clientHeight)
            scroller.scrollTop=top+next.stride-scroller.clientHeight;
        });
      }
      if(result.open)current.onOpen(selected.id);
    };
    if(!frame.current && !unsubscribe.current)frame.current=requestAnimationFrame(flush);
  },[gridRef]);
}

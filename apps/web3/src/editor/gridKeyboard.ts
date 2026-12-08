export const GRID_KEYS = new Set(['ArrowRight','ArrowLeft','ArrowDown','ArrowUp','Home','End','Enter']);

/** Resolve a burst against the current list, carrying selection between keys. */
export function gridKeySelection(count:number, columns:number, selectedIndex:number, keys:readonly string[]) {
  let index=selectedIndex>=0 && selectedIndex<count?selectedIndex:-1;
  let changed=false;
  if(count===0)return {index:-1,changed,open:false};
  const clamp=(next:number)=>Math.min(count-1,Math.max(0,next));
  for(const key of keys) {
    const current=Math.max(0,index);
    switch(key) {
      case 'ArrowRight':index=clamp(current+1);break;
      case 'ArrowLeft':index=clamp(current-1);break;
      case 'ArrowDown':index=clamp(current+Math.max(1,columns));break;
      case 'ArrowUp':index=clamp(current-Math.max(1,columns));break;
      case 'Home':index=0;break;
      case 'End':index=count-1;break;
      case 'Enter':return {index,changed,open:index>=0};
      default:continue;
    }
    changed=true;
  }
  return {index,changed,open:false};
}

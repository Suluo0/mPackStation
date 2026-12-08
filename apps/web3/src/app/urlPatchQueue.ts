export type UrlPatch = Record<string, string | null>;
export type UrlPosition = {key:string; pathname:string; search:string; hash:string};

/** Pending searches belong to one router. Discard them on history/external
 * navigation; an intermediate acknowledgment must not erase a newer patch. */
export class UrlPatchQueue {
  private observed:UrlPosition;
  private search:string;
  private pending:string[]=[];

  constructor(location:UrlPosition) {
    this.observed=location;
    this.search=location.search;
  }

  observe(location:UrlPosition, action:string) {
    const previous=this.observed;
    if(location.key===previous.key && location.pathname===previous.pathname
      && location.search===previous.search && location.hash===previous.hash)return;
    const samePage=location.pathname===previous.pathname && location.hash===previous.hash;
    const acknowledged=action==='POP' || !samePage ? -1 : this.pending.lastIndexOf(location.search);
    if(acknowledged>=0)this.pending.splice(0,acknowledged+1);
    else {this.pending=[];this.search=location.search;}
    this.observed=location;
  }

  patch(patch:UrlPatch):string {
    const params=new URLSearchParams(this.search);
    for(const [key,value] of Object.entries(patch)) {
      if(value===null || value==='')params.delete(key);else params.set(key,value);
    }
    const encoded=params.toString();
    this.search=encoded ? `?${encoded}` : '';
    // Identical targets need no additional retained search string.
    if(this.pending.at(-1)!==this.search)this.pending.push(this.search);
    return this.search;
  }

  reset(location:UrlPosition) {
    this.observed=location;this.search=location.search;this.pending=[];
  }

  isPending() {return this.pending.length>0;}
}

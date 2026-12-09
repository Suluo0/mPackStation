import {postNoContent} from './http';

let lastSent = -Infinity;
let trailing: number | undefined;

/** Report user input independently of debounced or cancelled searches. */
export function noteIndexSearchActivity() {
  const remaining = 200 - (performance.now() - lastSent);
  const send = () => {
    lastSent = performance.now();
    trailing = undefined;
    void postNoContent('/api/index-activity', {signal: AbortSignal.timeout(2000)}).catch(() => {});
  };
  if (remaining <= 0) {
    window.clearTimeout(trailing);
    send();
  } else if (trailing === undefined) {
    trailing = window.setTimeout(send, remaining);
  }
}

/** Refresh content lists, editors and pack summary after a durable deletion. */
export const contentChangedEvent = 'mpack:content-changed';
export type DeletedContent = {packId: string; id: string; quest: boolean; manifest?: boolean; action?: 'deleted' | 'restored'};

/** Notify saved-content consumers while allowing editors to keep unsaved work. */
export function publishContentRestored(packId: string, paths: string[]) {
  for (const path of paths) {
    const quest = path === 'quests/book.json';
    if (path === 'pack-log.json') { window.dispatchEvent(new CustomEvent<DeletedContent>(contentChangedEvent, {detail: {packId, id: '', quest: false, manifest: true, action: 'restored'}})); continue; }
    if (!quest && !(path.startsWith('content/') && path.endsWith('.json'))) continue;
    const id = quest ? '' : path.slice('content/'.length, -'.json'.length);
    window.dispatchEvent(new CustomEvent<DeletedContent>(contentChangedEvent, {detail: {packId, id, quest, action: 'restored'}}));
  }
}

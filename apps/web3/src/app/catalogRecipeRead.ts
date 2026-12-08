import type {CatalogItem, CatalogRecipe, CatalogTag} from '../api/catalog';
import type {CatalogResourcePage, CatalogResourceSummary} from '../api/catalogQuery';
import type {CatalogNameResolution, CatalogResourceDetail} from '../api/catalogDetail';
import type {CatalogTagMemberPage} from '../api/catalogTagMembers';
import type {CatalogResourceClient} from './catalogResourceClient';

export type RecipeRenderData = {
  generation: string; recipes: CatalogRecipe[]; details: CatalogResourceDetail[];
  itemById: Map<string, CatalogItem>; tagById: Map<string, CatalogTag>;
  names: Map<string, CatalogNameResolution>; tags: Map<string, CatalogTagMemberPage>;
  missingItems: string[]; missingTags: string[];
};
export const recipePageSize = 20;

/** Bounded parallel detail reads; no hidden cursor drain or whole-directory fallback. */
async function mapReads<T, R>(values: T[], read: (value: T) => Promise<R>, signal: AbortSignal): Promise<R[]> {
  const results = new Array<R>(values.length);
  let index = 0;
  await Promise.all(Array.from({length: Math.min(4, values.length)}, async () => {
    while (index < values.length) {
      signal.throwIfAborted();
      const at = index++;
      results[at] = await read(values[at]);
    }
  }));
  return results;
}

export async function readRecipePage(client: CatalogResourceClient, generation: string, id: string,
  role: 'input' | 'output' | 'mention', cursor: string, signal: AbortSignal): Promise<CatalogResourcePage> {
  const page = await client.page({generation, kind: 'recipe', registry: 'recipe', relatedTo: id,
    relatedRegistry: 'item', role, cursor, total: 1, limit: recipePageSize}, signal);
  if (page.resources.length > recipePageSize || page.total === undefined) throw new Error('配方列表无法完整读取，请刷新后重试。');
  return page;
}

function displayItem(name: CatalogNameResolution): CatalogItem {
  return {id: name.id, displayName: name.displayName, resolvedLocale: name.resolvedLocale,
    evidence: 'published_name', modelPath: '', iconStatus: name.icon.status, iconReason: name.icon.reason, names: [], tags: []};
}

/** Fetch small immutable card facts only for cards that will actually be shown. */
export async function readRecipeCards(client: CatalogResourceClient, generation: string,
  rows: CatalogResourceSummary[], signal: AbortSignal): Promise<RecipeRenderData> {
  if (rows.length > recipePageSize) throw new RangeError('At most one recipe page may be rendered');
  const controller = new AbortController();
  const lifetime = AbortSignal.any([signal, controller.signal]);
  try {
    const details = await mapReads(rows, async summary => {
      const row = await client.detail(generation, summary.keyId, lifetime);
      if (row.keyId !== summary.keyId || row.id !== summary.id || row.kind !== 'recipe') throw new Error('配方信息与列表不一致，请刷新后重试。');
      if (!row.recipe) throw new Error('此目录尚未准备配方预览，请在构建面板重建工作台内容。');
      return row;
    }, lifetime);
    const recipes = details.map((row): CatalogRecipe => {
      const p = row.recipe!;
      return {id: row.id, type: row.type, status: p.parseStatus, diagnostics: p.diagnostics,
        payload: {pattern: p.pattern, cookingtime: p.cookingTime ?? undefined, experience: p.experience ?? undefined},
        // Mention-only evidence must not be relabelled as an ingredient. Partial
        // recipe status is retained even when some conditional edges are present.
        refs: row.relations.flatMap(ref => (ref.role === 'input' || ref.role === 'output') &&
          (ref.kind === 'item' || ref.kind === 'item_tag') && ref.certainty !== 'mentioned'
          ? [{...ref, role: ref.role, kind: ref.kind}] : [])};
    });
    const tagIds = [...new Set(recipes.flatMap(rec => rec.refs.filter(ref => ref.kind === 'item_tag').map(ref => ref.id)))];
    const itemIds = [...new Set(recipes.flatMap(rec => rec.refs.filter(ref => ref.kind === 'item').map(ref => ref.id)))];
    if (tagIds.length > 16 || itemIds.length > 800) throw new Error('这页配方的材料较多，请逐条查看配方。');
    const tags = new Map<string, CatalogTagMemberPage>(), tagById = new Map<string, CatalogTag>();
    let missingTags: string[] = [];
    if (tagIds.length) {
      const resolved = await client.names(generation, tagIds, 'tag', lifetime);
      missingTags = resolved.missing;
      const pages = await mapReads(resolved.resolved, async name => ({name, page: await client.tagMembers({generation, tagKeyId: name.keyId, limit: 32, total: 1}, lifetime)}), lifetime);
      for (const {name, page} of pages) {
        if (page.total == null) throw new Error('无法读取完整的材料候选数量。');
        tags.set(name.id, page);
        tagById.set(name.id, {id: name.id, registry: 'item', displayName: name.displayName, resolvedLocale: name.resolvedLocale,
          status: 'loaded_page', labelSource: 'published', diagnostics: [], members: page.members.filter(m => m.certainty === 'confirmed').map(m => m.id)});
      }
    }
    const names = new Map<string, CatalogNameResolution>();
    for (const page of tags.values()) for (const member of page.members) if (member.certainty === 'confirmed') {
      names.set(member.id, {id: member.id, keyId: member.keyId, displayName: member.displayName, resolvedLocale: member.resolvedLocale, icon: member.icon});
    }
    const needed = itemIds.filter(id => !names.has(id));
    const batches = Array.from({length: Math.ceil(needed.length / 200)}, (_, i) => needed.slice(i * 200, (i + 1) * 200));
    const resolved = await mapReads(batches, batch => client.names(generation, batch, 'item_model', lifetime), lifetime);
    for (const batch of resolved) for (const name of batch.resolved) names.set(name.id, name);
    const itemById = new Map([...names].map(([id, name]) => [id, displayItem(name)]));
    return {generation, recipes, details, names, tags, itemById, tagById, missingItems: resolved.flatMap(batch => batch.missing), missingTags};
  } catch (error) { controller.abort(); throw error; }
}

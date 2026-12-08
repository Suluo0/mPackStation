import {useCatalogResourceWindow} from './useCatalogWindow';

export function useRecipeWindow(id: string | null, role: 'input' | 'output' | 'mention', generation: string, unparsed = false, enabled = true) {
  return useCatalogResourceWindow(unparsed
    ? {generation, kind: 'recipe', registry: 'recipe', parseState: 'unparsed'}
    : {generation, relatedTo: id ?? undefined, relatedRegistry: 'item', kind: 'recipe', registry: 'recipe', role},
    !!id && !!generation && enabled, true);
}

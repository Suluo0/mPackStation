import type {ItemCatalog} from '../api/catalog';

export function compactFixture(c:ItemCatalog) {
  const strings:string[] = [], ids = new Map<string,number>();
  const s = (value:string) => { const old = ids.get(value); if (old !== undefined) return old; const id = strings.length; strings.push(value); ids.set(value,id); return id; };
  return {version:1,revision:c.revision,builtAt:c.builtAt,locale:c.locale,...(c.generation ? {generation:c.generation} : {}),
    ...(c.items.every(i => typeof i.keyId === 'string' && i.keyId.length > 0) ? {itemKeyIds:c.items.map(i => i.keyId!)} : {}),
    availableLocales:c.availableLocales,warnings:c.warnings,strings,
    items:c.items.map(i => [s(i.id),s(i.displayName),s(i.resolvedLocale),s(i.evidence),s(i.modelPath),s(i.iconStatus),s(i.iconReason),i.names.map(n => [s(n.locale),s(n.name),s(n.key),s(n.source)]),i.tags.map(s)]),
    tags:c.tags.map(t => [s(t.id),s(t.displayName),s(t.resolvedLocale),s(t.status),s(t.labelSource),t.diagnostics,t.members.map(s)]),
    recipes:c.recipes.map(r => [s(r.id),s(r.type),s(r.status),r.payload,r.diagnostics,r.refs.map(n => [n.role === 'input' ? 0 : 1,n.kind === 'item' ? 0 : 1,s(n.id),n.slot,n.alternative,n.count])])};
}

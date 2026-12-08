import {z} from 'zod';
import {ApiError, get, post} from './http';

export const packAssetSchema = z.object({
  id: z.string(), kind: z.enum(['resourcepack', 'datapack', 'runtime']), name: z.string(),
  path: z.string(), sha1: z.string().regex(/^[a-f0-9]{40}$/), sizeBytes: z.number().int().nonnegative(),
});
export type PackAsset = z.infer<typeof packAssetSchema>;
const pageSchema = z.object({items: z.array(packAssetSchema), next_cursor: z.null(), total: z.number().int()});
export const packAssetsChanged = 'mpack:pack-assets-changed';
export async function listPackAssets(packId: string) {
  return (await get(`/api/packs/${encodeURIComponent(packId)}/assets`, pageSchema)).items;
}
export async function reclassifyResourcepack(packId: string, modId: string) {
  const changed = () => window.dispatchEvent(new CustomEvent(packAssetsChanged, {detail: {packId}}));
  try {
    const asset = await post(`/api/packs/${encodeURIComponent(packId)}/mods/${encodeURIComponent(modId)}/reclassify-resourcepack`, {}, packAssetSchema);
    changed();
    return asset;
  } catch (error) {
    // This error explicitly reports a saved classification with a queue failure.
    if (error instanceof ApiError && error.code === 'catalog_enqueue_failed') changed();
    throw error;
  }
}

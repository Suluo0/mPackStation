import {z} from 'zod';
import {del, get, patch, post} from './http';

export const folderAreaSchema = z.enum(['project', 'game', 'mods', 'items', 'recipes', 'assets', 'quest', 'content']);
export type FolderArea = z.infer<typeof folderAreaSchema>;
export const workbenchFolderSchema = z.object({
  id: z.string().min(1), area: folderAreaSchema, parentId: z.string().min(1).nullable(),
  name: z.string().min(1), categoryKey: z.string().optional(),
}).superRefine((f, ctx) => {
  if (f.area === 'mods' ? !f.categoryKey : !!f.categoryKey) {
    ctx.addIssue({code: 'custom', path: ['categoryKey'], message: '目录归属无效'});
  }
});
export type WorkbenchFolder = z.infer<typeof workbenchFolderSchema>;
const page = z.object({items: z.array(workbenchFolderSchema), total: z.number().int().nonnegative(), next_cursor: z.null()});
const base = (packId: string) => `/api/packs/${encodeURIComponent(packId)}/folders`;
export async function listWorkbenchFolders(packId: string, signal?: AbortSignal) {
  return (await get(base(packId), page, {signal})).items;
}
export const createWorkbenchFolder = (packId: string, area: FolderArea, parentId: string | null, name: string) =>
  post(base(packId), {area, parentId, name}, workbenchFolderSchema);
export const renameWorkbenchFolder = (packId: string, id: string, name: string) =>
  patch(`${base(packId)}/${encodeURIComponent(id)}`, {name}, workbenchFolderSchema);
export const deleteEmptyWorkbenchFolder = (packId: string, id: string) =>
  del(`${base(packId)}/${encodeURIComponent(id)}`);

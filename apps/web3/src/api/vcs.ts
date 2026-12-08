import {z} from 'zod';
import {get, post} from './http';

export const vcsStatusSchema = z.object({
  available: z.boolean(), initialized: z.boolean(), dir: z.string(), branch: z.string(),
  changes: z.array(z.object({path: z.string(), status: z.string(), oldPath: z.string().optional()})),
  materialized: z.boolean(), error: z.string().optional(),
});
export type VcsStatus = z.infer<typeof vcsStatusSchema>;
export const vcsCommitSchema = z.object({
  hash: z.string(), author: z.string(), date: z.string(), message: z.string(), changedFiles: z.number(),
});
const endpoint = (packId: string) => `/api/packs/${encodeURIComponent(packId)}/vcs`;
export const getVcsStatus = (packId: string) => get(`${endpoint(packId)}/status`, vcsStatusSchema);
export const getVcsHistory = (packId: string) => get(`${endpoint(packId)}/history?limit=30`, z.object({commits: z.array(vcsCommitSchema)}));
export const initVcs = (packId: string) => post(`${endpoint(packId)}/init`, {}, vcsStatusSchema);
export const commitVcs = (packId: string, message: string, paths: string[]) => post(`${endpoint(packId)}/commit`, {message, paths}, vcsStatusSchema);

export const vcsRestorePreviewSchema = z.object({commit: z.string(), files: z.array(z.object({
  path: z.string(), label: z.string(), kind: z.string(), supported: z.boolean(), changed: z.boolean(),
  currentRevision: z.number().int(), reason: z.string(), before: z.unknown(), after: z.unknown(),
  currentHash: z.string().optional(),
  recreate: z.boolean().optional().default(false),
}))});
export type VcsRestorePreview = z.infer<typeof vcsRestorePreviewSchema>;
export const vcsBackupSchema = z.object({id: z.string(), path: z.string(), label: z.string(), side: z.string(), origin: z.string(), createdAt: z.iso.datetime()});
export type VcsBackup = z.infer<typeof vcsBackupSchema>;
export const vcsBackupPageSchema = z.object({items: z.array(vcsBackupSchema), next_cursor: z.string().nullable()});
export const vcsBackupPreviewSchema = z.object({backup: vcsBackupSchema, file: vcsRestorePreviewSchema.shape.files.element,
  revision: z.enum(['latest', 'applied']), activeAvailable: z.boolean(), currentHash: z.string(), raw: z.string()});
export type VcsBackupPreview = z.infer<typeof vcsBackupPreviewSchema>;
export const getVcsBackups = (packId: string, query = '', cursor = '') =>
  get(`${endpoint(packId)}/backups?${new URLSearchParams({q: query, cursor, limit: '30'})}`, vcsBackupPageSchema);
export const previewVcsBackup = (packId: string, id: string, revision: 'latest' | 'applied') =>
  get(`${endpoint(packId)}/backups/${encodeURIComponent(id)}?revision=${revision}`, vcsBackupPreviewSchema);
export const vcsBackupDownloadUrl = (packId: string, id: string) => `${endpoint(packId)}/backups/${encodeURIComponent(id)}/download`;
export const restoreVcsBackup = (packId: string, id: string, revision: 'latest' | 'applied', currentHash: string) =>
  post(`${endpoint(packId)}/backups/${encodeURIComponent(id)}/restore`, {revision, currentHash}, z.object({restoredPath: z.string(), exportPending: z.boolean()}));
export const previewVcsRestore = (packId: string, commit: string) =>
  post(`${endpoint(packId)}/restore/preview`, {commit}, vcsRestorePreviewSchema);
export const restoreVcs = (packId: string, commit: string, paths: string[], expectedRevisions: Record<string, number>, currentHashes: Record<string, string> = {}) =>
  post(`${endpoint(packId)}/restore`, {commit, paths, expectedRevisions, currentHashes}, z.object({
    commit: z.string(), restoredPaths: z.array(z.string()), exportPending: z.boolean(),
  }));

export const vcsConflictPreviewSchema = z.object({files: z.array(z.object({
  path: z.string(), label: z.string(), kind: z.string(), diskHash: z.string(), workspaceHash: z.string(),
  diskExists: z.boolean(), canImport: z.boolean(), reason: z.string(), workspace: z.string(), external: z.string(),
}))});
export type VcsConflictPreview = z.infer<typeof vcsConflictPreviewSchema>;
export type VcsConflictDecision = {path: string; choice: 'workspace' | 'external'; diskHash: string; workspaceHash: string};
export const getVcsConflicts = (packId: string) => get(`${endpoint(packId)}/conflicts`, vcsConflictPreviewSchema);
export const resolveVcsConflicts = (packId: string, decisions: VcsConflictDecision[]) =>
  post(`${endpoint(packId)}/conflicts/resolve`, {decisions}, z.object({
    resolvedPaths: z.array(z.string()), importedPaths: z.array(z.string()), exportPending: z.boolean(), warning: z.string(),
  }));

const vcsDiffSchema=z.object({path:z.string().min(1),patch:z.string()});
export async function getVcsDiff(packId:string,path:string,signal?:AbortSignal) {
  const result=await get(endpoint(packId)+'/diff?'+new URLSearchParams({path}),vcsDiffSchema,{signal,cache:'no-store'});
  if(result.path!==path)throw new Error('返回的差异与所选文件不一致。');
  return result;
}

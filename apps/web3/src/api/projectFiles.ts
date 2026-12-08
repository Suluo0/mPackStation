import {z} from 'zod';
import {deleteNoContent, getDecoded, post, put, type RequestOptions} from './http';
import {readResponseBytes} from './responseBytes';

const identity = z.string().min(1).max(128);
export const projectFileRevisionSchema = z.string().regex(/^[a-f0-9]{64}$/);
const integer = z.number().int().nonnegative().safe();
const common = {path: z.string().min(1), name: z.string().min(1), size: integer,
  modifiedAt: z.string().min(1), writable:z.boolean().optional(), sourceId: z.string().optional(), operationId: z.string().optional()};
export const projectFileEntrySchema = z.discriminatedUnion('kind', [
  z.object({...common, kind: z.literal('file'), entryId: identity.nullable(), directoryId: z.null(),
    mode: integer.max(511).nullable(), revision: projectFileRevisionSchema.nullable(), indexed: z.boolean().nullable()}),
  z.object({...common, kind: z.literal('directory'), entryId: z.null(), directoryId: identity.nullable(),
    size: z.literal(0), mode: z.null(), revision: z.null(), indexed: z.null()}),
]);
export const projectFilePageSchema = z.object({items: z.array(projectFileEntrySchema).max(100),
  cursor: z.string().min(1).optional(), next_cursor: z.string().min(1).nullable(), total: integer});
const registeredEntrySchema = projectFileEntrySchema.refine(row => row.kind === 'directory'
  ? row.directoryId !== null : row.entryId !== null && row.revision !== null && row.mode !== null && row.indexed !== null);
export const projectFileWriteSchema = registeredEntrySchema.and(z.object({reused: z.boolean()}));
export const projectFileChangeSchema = z.object({sequence: integer.positive(), path: z.string().min(1),
  operationId: identity, beforeSha256: z.union([z.literal(''), projectFileRevisionSchema]),
  revision: projectFileRevisionSchema, status: z.enum(['pending', 'indexed', 'superseded']), createdAt: z.string().min(1)});
export const projectFileChangePageSchema = z.object({items: z.array(projectFileChangeSchema).max(100),
  next_cursor: z.string().regex(/^\d+$/).nullable(), total: integer});
export type ProjectFileEntry = z.infer<typeof projectFileEntrySchema>;
export type ProjectFilePage = z.infer<typeof projectFilePageSchema>;
export type ProjectFileChangePage = z.infer<typeof projectFileChangePageSchema>;
export type ProjectFileWrite = z.infer<typeof projectFileWriteSchema>;
export const projectFileRegistrationSchema = z.object({items:z.array(registeredEntrySchema).min(1).max(20),reused:z.boolean()});
export type ProjectFileContent = {revision: string; notModified: true} | {revision: string; notModified: false; bytes: Uint8Array};
type ReadOptions = {signal?: AbortSignal};
export type ProjectFileMutationOptions = ReadOptions & {idempotencyKey: string};
export type ProjectFileCreate = {kind: 'directory'; name: string; parentDirectoryId?: string | null}
  | {kind: 'file'; name: string; parentDirectoryId?: string | null; content: Uint8Array};
const base = (pack: string) => `/api/packs/${encodeURIComponent(identity.parse(pack))}/project-files`;
const entryURL = (pack: string, entry: string) => `${base(pack)}/${encodeURIComponent(identity.parse(entry))}`;
const READ_BYTES = 8 * 1024 * 1024;
const JSON_BYTES = 512 * 1024;
// Reserve JSON/name overhead below the server's 8 MiB encoded request limit.
const WRITE_BYTES = 6 * 1024 * 1024 - 4096;
const nameSchema = z.string().min(1).max(255).refine(v => v!=='.' && v!=='..' && !/[\\/\x00-\x1f]/.test(v));
export const projectFileNameSchema=nameSchema;
function parent(value: string | null | undefined) { return value == null ? null : identity.parse(value); }
function query(values: Record<string, string | number | undefined>) {
  const params = new URLSearchParams();
  for (const [key, value] of Object.entries(values)) if (value !== undefined && value !== '') params.set(key, String(value));
  return params.size ? `?${params}` : '';
}
function limit(value: number | undefined) { return value === undefined ? undefined : integer.min(1).max(100).parse(value); }
async function readJSON<T>(url: string, schema: z.ZodType<T>, options: ReadOptions): Promise<T> {
  return getDecoded(url, async (response, signal) => {
    const bytes = await readResponseBytes(response, JSON_BYTES, signal);
    return schema.parse(JSON.parse(new TextDecoder('utf-8', {fatal: true}).decode(bytes)));
  }, {...options, cache: 'no-store'});
}
/** Read exactly one directory page; unregistered entries retain null identities. */
export async function listProjectFiles(pack: string, options: ReadOptions & {directoryId?: string; cursor?: string; limit?: number} = {}) {
  const count = limit(options.limit) ?? 20;
  const page = await readJSON(base(pack)+query({directoryId: options.directoryId === undefined ? undefined : identity.parse(options.directoryId),
    cursor: options.cursor, limit: count}), projectFilePageSchema, options);
  if (page.items.length > count || page.total < page.items.length) throw new Error('目录页面不符合读取限制。');
  return page;
}
export function getProjectFile(pack: string, entry: string, options: ReadOptions = {}) {
  return readJSON(entryURL(pack, entry), registeredEntrySchema, options);
}
/** 304 is a cache validation result, never an empty file. No automatic body cache. */
export function readProjectFile(pack: string, entry: string, options: ReadOptions & {
  expectedRevision?: string; ifNoneMatch?: string; maxBytes?: number;
} = {}): Promise<ProjectFileContent> {
  const expected = options.expectedRevision === undefined ? undefined : projectFileRevisionSchema.parse(options.expectedRevision);
  const known = options.ifNoneMatch === undefined ? undefined : projectFileRevisionSchema.parse(options.ifNoneMatch);
  const maxBytes = options.maxBytes ?? READ_BYTES;
  if (!Number.isSafeInteger(maxBytes) || maxBytes < 1 || maxBytes > READ_BYTES) throw new Error('读取大小限制无效。');
  const headers: Record<string, string> = {};
  if (expected) headers['If-Match'] = `"${expected}"`;
  if (known) headers['If-None-Match'] = `"${known}"`;
  return getDecoded(entryURL(pack, entry)+'/content', async (response, signal) => {
    const etag = response.headers.get('ETag');
    if (!etag || !/^"[a-f0-9]{64}"$/.test(etag)) { await response.body?.cancel(); throw new Error('文件版本信息无效。'); }
    const revision = etag.slice(1, -1);
    if ((expected && revision !== expected) || (response.status === 304 && revision !== known)) {
      await response.body?.cancel(); throw new Error('文件版本与本次读取不一致。');
    }
    if (response.status === 304) return {revision, notModified: true};
    const bytes = await readResponseBytes(response, maxBytes, signal);
    return {revision, notModified: false, bytes};
  }, {signal: options.signal, cache: 'no-store', headers, acceptNotModified: known !== undefined});
}
function encodeContent(bytes: Uint8Array) {
  if (!(bytes instanceof Uint8Array) || bytes.byteLength > WRITE_BYTES) throw new Error('文件超过本次保存的大小限制。');
  const parts: string[] = [];
  for (let i = 0; i < bytes.length; i += 0x8000) parts.push(String.fromCharCode(...bytes.subarray(i, i+0x8000)));
  return btoa(parts.join(''));
}
/** The caller retains the same operation key when retrying an uncertain write. */
async function mutate<T>(options: ProjectFileMutationOptions, revision: string | undefined,
  run: (request: RequestOptions) => Promise<T>): Promise<T> {
  const key = identity.parse(options.idempotencyKey);
  if (/[^\x20-\x7e]/.test(key)) throw new Error('操作凭证无效。');
  const headers: Record<string, string> = {'Idempotency-Key': key};
  if (revision !== undefined) headers['If-Match'] = `"${projectFileRevisionSchema.parse(revision)}"`;
  const controller = new AbortController();
  const abort = () => controller.abort(options.signal?.reason);
  if (options.signal?.aborted) abort(); else options.signal?.addEventListener('abort', abort, {once: true});
  const timer = window.setTimeout(() => controller.abort(new DOMException('操作超时，请使用原操作凭证重试。', 'TimeoutError')), 8000);
  try {
    controller.signal.throwIfAborted();
    const result = await run({headers, signal: controller.signal});
    controller.signal.throwIfAborted();
    return result;
  }
  catch (error) { if (controller.signal.aborted) throw controller.signal.reason; throw error; }
  finally { window.clearTimeout(timer); options.signal?.removeEventListener('abort', abort); }
}
export function createProjectFile(pack: string, input: ProjectFileCreate, options: ProjectFileMutationOptions) {
  const body = {kind: input.kind, name: nameSchema.parse(input.name), parentDirectoryId: parent(input.parentDirectoryId),
    ...(input.kind === 'file' ? {contentBase64: encodeContent(input.content)} : {})};
  return mutate(options, undefined, request => post(base(pack), body, projectFileWriteSchema, request));
}
export function saveProjectFile(pack: string, entry: string, revision: string, content: Uint8Array, options: ProjectFileMutationOptions) {
  const body = {contentBase64: encodeContent(content)};
  return mutate(options, revision, request => put(entryURL(pack, entry), body, projectFileWriteSchema, request));
}
export function moveProjectFile(pack: string, entry: string, revision: string,
  target: {name: string; parentDirectoryId?: string | null}, options: ProjectFileMutationOptions) {
  const body = {name: nameSchema.parse(target.name), parentDirectoryId: parent(target.parentDirectoryId)};
  return mutate(options, revision, request => post(entryURL(pack, entry)+'/move', body, projectFileWriteSchema, request));
}
export function deleteProjectFile(pack: string, entry: string, revision: string, options: ProjectFileMutationOptions) {
  return mutate(options, revision, request => deleteNoContent(entryURL(pack, entry), request));
}
/** Admit selected existing entries; retain the operation key until acknowledged. */
export function registerProjectFiles(pack:string,names:string[],options:ProjectFileMutationOptions & {directoryId?:string|null}) {
  const selected=z.array(nameSchema).min(1).max(20).parse(names);
  if(new Set(selected.map(name=>name.toLowerCase())).size!==selected.length)throw new Error('条目名称重复。');
  const body={names:selected,directoryId:parent(options.directoryId)};
  return mutate(options,undefined,request=>post(base(pack)+'/register',body,projectFileRegistrationSchema,request));
}
/** total is pending-event count, not the number of returned history rows. */
export async function listProjectFileChanges(pack: string, options: ReadOptions & {cursor?: string; limit?: number} = {}) {
  const count = limit(options.limit) ?? 20;
  const cursor = options.cursor === undefined ? undefined : z.string().regex(/^\d+$/).parse(options.cursor);
  const page = await readJSON(base(pack)+'/changes'+query({cursor, limit: count}), projectFileChangePageSchema, options);
  let previous = BigInt(cursor ?? '0');
  for (const item of page.items) {
    if (BigInt(item.sequence) <= previous) throw new Error('文件变更序列无效。');
    previous = BigInt(item.sequence);
  }
  if (page.items.length > count || (page.next_cursor !== null && (!page.items.length || BigInt(page.next_cursor) !== previous))) {
    throw new Error('文件变更页面不符合读取限制。');
  }
  return page;
}

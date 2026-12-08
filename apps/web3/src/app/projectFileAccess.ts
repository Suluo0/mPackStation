import {registerProjectFiles,type ProjectFileEntry} from '../api/projectFiles';

/** File/directory admission is lazy and scoped to an explicit user selection. */
export async function ensureProjectFileIdentity(pack:string,directoryId:string|null,row:ProjectFileEntry,
  operationKey:string,signal:AbortSignal):Promise<ProjectFileEntry> {
  signal.throwIfAborted();
  if(row.kind==='directory'?row.directoryId!==null:row.entryId!==null)return row;
  const result=await registerProjectFiles(pack,[row.name],{directoryId,idempotencyKey:operationKey,signal});
  signal.throwIfAborted();
  const actual=result.items[0];
  if(result.items.length!==1 || actual.kind!==row.kind || actual.path!==row.path)throw new Error('条目在读取期间发生变化，请刷新目录。');
  return actual;
}

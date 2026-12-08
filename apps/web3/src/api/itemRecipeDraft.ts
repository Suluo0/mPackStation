import {createContent,getContent,listContent,saveContentDraft} from './content';
import {ApiError} from './http';

/** Keep one slug per editing session. A lost create response must not duplicate it. */
export async function saveItemRecipeDraft(pack:string,slug:string,title:string,payload:unknown,expectedRevision:number|null=null) {
  const find=async()=> (await listContent(pack,'recipe')).find(doc=>doc.slug===slug);
  const update=async(id:string)=>{
    const current=await getContent(pack,id);
    if(!current.revision)throw new Error('这份草稿没有可编辑内容，请重新查看。');
    if(expectedRevision!==null&&current.revision.revision!==expectedRevision)throw new Error('草稿已被其他操作修改，当前编辑已保留，请先核对已保存的文档。');
    const revision=await saveContentDraft(pack,id,current.revision.revision,payload);
    return {document:current.document,revision};
  };
  const existing=await find();if(existing)return update(existing.id);
  let document;
  try {document=await createContent(pack,{kind:'recipe',slug,title,payload});}
  catch(error) {
    if(!(error instanceof ApiError)||error.code!=='content_duplicate_slug')throw error;
    const duplicate=await find();if(!duplicate)throw error;
    return update(duplicate.id);
  }
  const saved=await getContent(pack,document.id);
  if(!saved.revision)throw new Error('草稿已创建，但暂时无法读取，请重新保存以继续读取。');
  return {document:saved.document,revision:saved.revision};
}

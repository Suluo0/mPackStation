import type {MouseEvent} from 'react';
import {createElement, useEffect, useState} from 'react';
import {ContentDeleteDialog} from '../panels/ContentDeleteDialog';
import type {ContentDocument} from '../api/content';
import {useContextMenu} from '../ui/useContextMenu';
import {useCopyText} from '../ui/useCopyText';

/** 项目树与魔改列表共用内容文档操作。 */
export function useContentContextMenu(openDocument: (id: string) => void, packId?: string | null) {
  const context = useContextMenu();
  const clipboard = useCopyText();
  const [deleting, setDeleting] = useState<string | null>(null);
  useEffect(() => setDeleting(null), [packId]);
  const open = (e: MouseEvent, document: ContentDocument) => context.open(e, [
    {label: '打开文档', icon: 'wrench', action: () => openDocument(document.id)},
    {separator: true},
    {label: '复制文档名称', icon: 'copy', action: () => { void clipboard.copy(document.title || document.slug); }},
    {label: '复制文档 ID', icon: 'copy', action: () => { void clipboard.copy(document.id); }},
    {label: '复制文档标识', icon: 'copy', action: () => { void clipboard.copy(document.slug); }},
    ...(packId ? [{separator: true as const}, {label: '删除文档…', icon: 'trash', danger: true, action: () => setDeleting(document.id)}] : []),
  ]);
  return {open, menu: context.menu, error: clipboard.error,
    dialog: deleting && packId ? createElement(ContentDeleteDialog, {key: `${packId}:${deleting}`, packId, id: deleting, onClose: () => setDeleting(null)}) : null};
}

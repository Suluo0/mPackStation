import {createContext, useContext} from 'react';
import type {getCatalogStatus, ItemCatalog, CatalogItem, CatalogRecipe, CatalogTag} from '../api/catalog';
import type {CatalogResourceClient} from './catalogResourceClient';
import type {CatalogStats} from '../api/catalogMetadata';

export type CatalogState = {
  packId: string | null;
  resourceClient: CatalogResourceClient | null;
  summary?: CatalogStats | null;
  catalog: ItemCatalog | null;
  status: Awaited<ReturnType<typeof getCatalogStatus>> | null;
  locale: string;
  setLocale: (v: string) => void;
  /* 派生索引：一律在这里算一次，组件不许各自 reduce 全量数组（几千个物品 × 每次渲染 = 卡） */
  itemById: Map<string, CatalogItem>;
  tagById: Map<string, CatalogTag>;
  recipesByOutput: Map<string, CatalogRecipe[]>;   // 物品 id → 它作为产物的配方
  recipesByInput: Map<string, CatalogRecipe[]>;    // 物品 id → 它作为原料的配方
  /* 物品 id → 提到它但解析器没结构化（status!='parsed'）的配方：这些配方零边，
     链在这里断开，界面必须能区分「真没有配方」和「有配方但读不出边」。 */
  unstructuredByMention: Map<string, CatalogRecipe[]>;
  namespaces: {ns: string; count: number}[];       // 来源栏/索引态的命名空间计数
  followPublication?: (generation: string) => void;
  reload: () => Promise<void>;                     // 仅重读，不能触发重建任务
  rebuild: () => Promise<void>;                    // 触发重建；轮询由本 context 负责
  refreshing: boolean;
  error: string | null;
};

export const Ctx = createContext<CatalogState | null>(null);

export function useCatalog(): CatalogState {
  const v = useContext(Ctx);
  if (!v) throw new Error('useCatalog 必须在 CatalogProvider 内使用');
  return v;
}


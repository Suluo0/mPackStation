import {useEffect} from 'react';
import {PackSummaryProvider} from './PackSummaryContext';
import {CatalogProvider} from './CatalogContext';
import {OnboardingProvider} from './OnboardingContext';
import {TopBar} from './TopBar';
import {IconRail} from './IconRail';
import {ToolPanel} from '../panels/ToolPanel';
import {EditorArea} from '../editor/EditorArea';
import {BottomDock} from '../dock/BottomDock';
import {StatusBar} from './StatusBar';
import {SettingsModal} from './SettingsModal';
import {OnboardingChecklist} from './OnboardingChecklist';
import {CommandPalette} from './CommandPalette';
import {GlobalContextMenu} from './GlobalContextMenu';
import {useHotkeys} from './useHotkeys';
import {useUrlState} from './url';
import {usePaneSize, useWorkspaceBounds} from './paneSize';

/* 单页三区（V3 §1）：顶栏 / 图标轨+工具面板 / 编辑区，外加可停靠底部与状态条。
   全局 Provider 挂这里；?settings=1 是设置弹窗的深链（关闭时清参数）。 */

/* 全页拖放接管（2026-10-05）：浏览器对文件 drop 的默认行为是打开文件——
   在本应用里一律屏蔽，drop 的处理权归页面自己的拖放区。 */
function useGlobalDragGuard() {
  useEffect(() => {
    const prevent = (e: DragEvent) => e.preventDefault();
    document.addEventListener('dragover', prevent);
    document.addEventListener('drop', prevent);
    return () => {
      document.removeEventListener('dragover', prevent);
      document.removeEventListener('drop', prevent);
    };
  }, []);
}

export function AppFrame() {
  useGlobalDragGuard();
  const [paletteOpen, openPalette] = useHotkeys();
  const {settings} = useUrlState();
  const bounds = useWorkspaceBounds();
  const panel = usePaneSize('web3.panelW', 320, bounds.width - 44 - 320);
  const bottom = usePaneSize('web3.dockH', 220, bounds.height - 40 - 24 - 160);

  return (
    <OnboardingProvider>
      <PackSummaryProvider>
        <CatalogProvider>
          <div className="frame">
            <TopBar onOpenPalette={() => openPalette(true)}/>
            <div className="frame-body">
              <IconRail/>
              <ToolPanel width={panel.value} minWidth={panel.min} maxWidth={panel.max} onResize={panel.resize}/>
              <EditorArea/>
            </div>
            <BottomDock height={bottom.value} minHeight={bottom.min} maxHeight={bottom.max} onResize={bottom.resize}/>
            <StatusBar/>
            <OnboardingChecklist/>
            <CommandPalette open={paletteOpen} onOpenChange={openPalette}/>
            <SettingsModal open={settings}/>
            {/* 全局右键：关掉浏览器原生菜单，换成应用自己的（见组件注释里的两条例外） */}
            <GlobalContextMenu onOpenPalette={() => openPalette(true)}/>
          </div>
        </CatalogProvider>
      </PackSummaryProvider>
    </OnboardingProvider>
  );
}

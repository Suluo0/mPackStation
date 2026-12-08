import {createContext, useContext} from 'react';
import type {Onboarding} from '../api/onboarding';

type OnboardingState = {
  steps: Onboarding['steps'] | null;
  loading: boolean;
  error: string | null;
  ack: (key: keyof Onboarding['steps']) => Promise<void>;
  reload: () => Promise<void>;
};

export const Ctx = createContext<OnboardingState | null>(null);

export function useOnboardingOptional(): OnboardingState | null {
  return useContext(Ctx);
}

export function useOnboarding(): OnboardingState {
  const v = useOnboardingOptional();
  if (!v) throw new Error('useOnboarding 必须在 OnboardingProvider 之内');
  return v;
}

/* UI 四步 ↔ 后端 steps 键。契约里还有一个恒为 true 的废弃键（见 api/onboarding.ts 注释），
   它不进清单。 */
export const CHECKLIST = [
  {key: 'firstPack', label: '新建 / 导入整合包'},
  {key: 'firstMod', label: '添加第一个模组'},
  {key: 'curseforgeKey', label: '配置 CurseForge Key'},
  {key: 'launcherReady', label: '确认启动配置'},
] as const satisfies readonly {key: keyof Onboarding['steps']; label: string}[];

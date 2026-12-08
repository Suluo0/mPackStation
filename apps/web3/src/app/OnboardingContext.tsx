import {useCallback, useEffect, useState, type ReactNode} from 'react';
import {Ctx} from './OnboardingState';
import {acknowledgeOnboarding, fetchOnboarding, type Onboarding} from '../api/onboarding';

export function OnboardingProvider({children}: {children: ReactNode}) {
  const [steps, setSteps] = useState<Onboarding['steps'] | null>(null);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState<string | null>(null);

  const reload = useCallback(async () => {
    setLoading(true);
    try {
      const v = await fetchOnboarding();
      setSteps(v.steps);
      setError(null);
    } catch (e) {
      setError(e instanceof Error ? e.message : String(e));
    } finally {
      setLoading(false);
    }
  }, []);

  useEffect(() => { void reload(); }, [reload]);

  /* 用后端回填的全量 steps 覆盖本地，不做乐观更新：
     后端可能同时推进别的键（例如建包时自动勾 firstPack），乐观写会把它盖掉。 */
  const ack = useCallback(async (key: keyof Onboarding['steps']) => {
    try {
      const v = await acknowledgeOnboarding({[key]: true});
      setSteps(v.steps);
    } catch (e) {
      setError(e instanceof Error ? e.message : String(e));
    }
  }, []);

  return <Ctx.Provider value={{steps, loading, error, ack, reload}}>{children}</Ctx.Provider>;
}

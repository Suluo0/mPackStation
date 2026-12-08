import {CHECKLIST, useOnboarding} from './OnboardingState';
import {usePackSummaryOptional} from './PackSummaryState';
import {useUrlPatch, useUrlState} from './url';

export function OnboardingChecklist({home = false}: {home?: boolean}) {
  const {steps, loading} = useOnboarding();
  const anchorPackId = usePackSummaryOptional()?.anchorPackId;
  const patch = useUrlPatch();
  const {dock, packId} = useUrlState();
  if (loading || !steps || (home ? Boolean(packId) : !packId || dock)) return null;
  const remaining = CHECKLIST.filter(step => !steps[step.key]);
  if (!remaining.length) return null;

  const firstPack = () => {
    if (home) document.getElementById('welcome-pack-name')?.focus();
    else patch({pack: null});
  };
  const target = (key: typeof CHECKLIST[number]['key']) => {
    switch (key) {
      case 'firstPack': return firstPack;
      case 'curseforgeKey': return () => patch({settings: '1'});
      case 'firstMod': return anchorPackId ? () => patch({pack: anchorPackId, tool: 'store', panel: '1'}) : firstPack;
      case 'launcherReady': return anchorPackId ? () => patch({pack: anchorPackId, tool: 'run', panel: '1'}) : firstPack;
    }
  };

  return (
    <div className={home ? 'wl-steps' : 'checklist'} aria-label="上手步骤">
      <span className="ck-progress">上手 {CHECKLIST.length - remaining.length}/{CHECKLIST.length}</span>
      {remaining.map(step => (
        <button key={step.key} type="button" className={home ? 'wl-step next p-btn' : 'ck-item next'}
          onClick={target(step.key)}>
          {step.label}{!anchorPackId && (step.key === 'firstMod' || step.key === 'launcherReady') ? '（先选一个包）' : ''}
        </button>
      ))}
    </div>
  );
}

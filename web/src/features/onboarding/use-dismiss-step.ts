import { useCallback, useState } from 'react';
import { useQueryClient } from '@tanstack/react-query';
import type { SetupStepKey } from '../../api/schemas';
import { setupPlanApi } from '../../api/setup-plan';
import { planMessages as p } from './setup-plan-messages';

// useDismissStep sets a step aside for the workspace (Dismiss) or brings it back. The server answers the whole
// progress, which replaces the one on screen at once; said is what the page's status region reads out, failed the
// step whose change was refused, with the words to show under it.
export function useDismissStep() {
  const client = useQueryClient();
  const [busy, setBusy] = useState<SetupStepKey>();
  const [failed, setFailed] = useState<{ key: SetupStepKey; text: string }>();
  const [said, setSaid] = useState('');
  const change = useCallback((key: SetupStepKey, title: string, bringBack: boolean) => {
    setBusy(key);
    setFailed(undefined);
    (bringBack ? setupPlanApi.restore(key) : setupPlanApi.dismiss(key)).then((progress) => {
      client.setQueryData(['setup'], progress);
      setSaid(bringBack ? p.broughtBack(title) : p.dismissedNow(title));
    }, () => setFailed({ key, text: bringBack ? p.bringBackFailed : p.dismissFailed })).finally(() => setBusy(undefined));
  }, [client]);
  return { busy, failed, said, change };
}

import { useMutation, useQueryClient } from '@tanstack/react-query';
import type { Me } from '../../api/schemas';
import { setupPlanApi } from '../../api/setup-plan';
import { useInstantSave } from './settings-edits';

export const trialEmailsMessages = { label: 'Emails from Chinh about your trial', failed: 'Could not save. Try again.' };

// TrialEmailsSetting is the person's choice of the emails from Chinh about the trial (#242). id="trial-emails" is the
// anchor their List-Unsubscribe link opens (/settings/account#trial-emails). instant false saves without the
// Settings save line, for the locked screen, which has none.
export function TrialEmailsSetting({ on, instant: withUndo = true }: { on: boolean; instant?: boolean }) {
  const client = useQueryClient();
  const save = useMutation({ mutationFn: setupPlanApi.setTrialEmails,
    onSuccess: (answer) => client.setQueryData<Me>(['me'], (me) => me && { ...me, trial_emails: answer.subscribed }) });
  const shown = save.isPending ? save.variables : on;
  const instant = useInstantSave();
  return <div className="field" id="trial-emails">
    <label className="field-inline"><input type="checkbox" checked={shown} disabled={save.isPending}
      onChange={(event) => void (withUndo ? instant(save.mutateAsync, event.target.checked, on) : save.mutateAsync(event.target.checked).catch(() => undefined))} />
      <span>{trialEmailsMessages.label}</span></label>
    {save.isError && <small role="alert" className="error-copy">{trialEmailsMessages.failed}</small>}
  </div>;
}

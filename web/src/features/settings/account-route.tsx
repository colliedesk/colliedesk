import { useRef } from 'react';
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { api, json, request } from '../../api/client';
import { agentSchema } from '../../api/schemas';
import { can } from '../../lib/can';
import { useScrollToHashWhenReady } from '../../lib/scroll-to-hash';
import { rememberSignOut } from '../../lib/sign-out-intent';
import { messages } from '../../messages';
import { useBillingShown } from '../billing/billing-shown';
import { saveState } from './save-feedback';
import { SettingsPage } from './settings-page';
import { MentionEmailSetting } from './mention-email-setting';
import { TrialEmailsSetting } from './trial-emails-setting';
import { readSkipped, storeSkipped } from '../onboarding/setup-steps';
import { confirmDiscardUnsavedSettings } from './unsaved-probe';
import { useMCPAddress } from './use-mcp-address';

// Settings → Account: the profile, this browser's preferences, the devices signed in and the AI apps
// connected with OAuth. It asks for who is signed in and the sessions only.
export function AccountRoute() {
  const client = useQueryClient();
  const me = useQuery({ queryKey: ['me'], queryFn: api.me });
  const mcpAddress = useMCPAddress()?.address;
  const sessions = useQuery({ queryKey: ['sessions'], queryFn: api.sessions });
  const refresh = (key: string) => client.invalidateQueries({ queryKey: [key] });
  // Revoking this device's own session is the person's Sign out: reloading me leads to the sign-in page, which
  // ends the identity provider's session too.
  const revokeSession = useMutation({ mutationFn: api.revokeSession, onSuccess: (_, id) => {
    if (sessions.data?.items.some((session) => session.current && session.id === id)) rememberSignOut();
    void refresh('sessions'); void refresh('me'); void refresh('roles');
  } });
  const agentTimezone = useMutation({ mutationFn: api.updateAgentTimezone, onSuccess: () => refresh('me') });
  // Your name also shows in the team list and the assignee lists.
  const agentDisplayName = useMutation({ mutationFn: api.updateAgentDisplayName, onSuccess: () => Promise.all([refresh('me'), refresh('agents')]) });
  // The public name shows on help center articles (show_author): saving it changes the pages, not the team list. It is
  // sent here, not from the shared client, so the first bundle does not carry it.
  const agentPublicName = useMutation({
    mutationFn: (public_name: string | null) => request('/api/v1/agents/me/display-name', agentSchema, { method: 'PATCH', body: json<'updateAgentDisplayName'>({ public_name }) }),
    onSuccess: () => Promise.all([refresh('me'), refresh('agents')]),
  });
  // Showing the setup guide again shows all of Quick start, Try more too if this browser skipped it. An Undo gives the
  // browser's skip back as it was before the choice, not the choice's own side effect.
  const skippedBefore = useRef<boolean>(undefined);
  const setupGuide = useMutation({ mutationFn: ({ hidden }: { hidden: boolean; undo?: boolean }) => api.setSetupGuideHidden(hidden), onSuccess: (answer, { undo }) => {
    if (me.data) {
      if (undo && skippedBefore.current !== undefined) storeSkipped(me.data.agent.id, skippedBefore.current);
      else if (!answer.hidden) storeSkipped(me.data.agent.id, false);
    }
    return Promise.all([refresh('me'), refresh('setup')]);
  } });
  const chooseSetupGuide = (hidden: boolean, undo = false) => {
    if (!undo && me.data) skippedBefore.current = readSkipped(me.data.agent.id);
    return setupGuide.mutateAsync({ hidden, undo });
  };
  // The trial emails choice shows only where the server sends them (the operator's Trial emails switch).
  const trialEmails = useQuery({ queryKey: ['public-config'], queryFn: api.config }).data?.features?.trial_emails?.enabled === true;
  const billingShown = useBillingShown(can(me.data, 'billing:read'));
  const loading = me.isPending || sessions.isPending;
  // A link to a section (a pasted address, an old anchor) arrives before the sections do.
  useScrollToHashWhenReady(!loading);
  return <SettingsPage page="account" loading={loading} mentionEmail={can(me.data, 'messages:read') ? <MentionEmailSetting /> : undefined}
    trialEmails={me.data && trialEmails ? <TrialEmailsSetting on={me.data.trial_emails} /> : undefined} sessions={sessions.data?.items ?? []} timezone={me.data?.timezone ?? 'UTC'} showBilling={billingShown}
    personalTimezoneSave={saveState(agentTimezone)} email={me.data?.agent.email} displayName={me.data?.agent.display_name} displayNameSave={saveState(agentDisplayName)}
    onSetDisplayName={(name) => agentDisplayName.mutateAsync(name)}
    publicName={me.data?.agent.public_name} publicNameSave={saveState(agentPublicName)} onSetPublicName={(name) => agentPublicName.mutateAsync(name)}
    setupGuideHidden={me.data?.setup_guide_hidden} onSetSetupGuideHidden={chooseSetupGuide}
    workspaceTimezone={me.data?.workspace.timezone} timezoneOverride={me.data?.agent.timezone_override}
    error={revokeSession.isError ? messages.settingsActionFailed : undefined} mcpAddress={mcpAddress} sandbox={me.data?.workspace.sandbox}
    onRevokeSession={(id) => { if (sessions.data?.items.some((session) => session.current && session.id === id) && !confirmDiscardUnsavedSettings()) return; revokeSession.mutate(id); }} onSetAgentTimezone={(value) => agentTimezone.mutateAsync(value)} />;
}

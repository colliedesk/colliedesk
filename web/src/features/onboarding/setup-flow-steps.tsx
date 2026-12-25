import { useState } from 'react';
import { useQuery, useQueryClient } from '@tanstack/react-query';
import { api } from '../../api/client';
import { channelsApi } from '../../api/channels';
import type { ChannelCreate, ChannelType } from '../../api/channels';
import type { Me, MigrationTool, SetupProgress, SetupStepKey } from '../../api/schemas';
import { can } from '../../lib/can';
import { useCreateAction } from '../../api/use-create';
import { emailChannel } from '../../channels/email';
import type { SetupProps } from '../../channels/registry';
import { messages } from '../../messages';
import { lazyPart, Part, PartUnavailable } from '../../ui/lazy-part';
import { InvitesSection } from '../settings/invites-section';
import { useInvites } from '../settings/use-invites';
import { useBillingShown } from '../billing/billing-shown';
import { agentStepMessages, flowMessages as m } from './setup-flow-messages';
import { AgentStep } from './setup-agent-step';
import { useSetupFollows } from './use-setup-follows';
import { MoveMyData } from './move-my-data';
import { moveMessages } from './setup-plan-messages';
import { SavedRepliesStep } from './setup-saved-replies-step';
import { TagsStep } from './setup-tags-step';

// The import page is a chunk of its own, shared with Settings → Import.
const importPart = lazyPart(() => import('../settings/import-route'));

interface StepProps {
  me: Me;
  // ready: the person's own part of the step is done, as the server reports it.
  ready: boolean;
  admin: boolean;
  // canInvite: the person may list and create invites (team:read and team:invite), not managing channels.
  canInvite: boolean;
  // canRevoke: the person may revoke a pending invite (team:revoke).
  canRevoke: boolean;
  timezone: string;
  navigate: (href: string, replace?: boolean) => void;
  // onEmailSetAside: the person went on without forwarding their mail yet.
  onEmailSetAside: (aside: boolean) => void;
}

// StepBody is the step done in place, with the same parts Settings uses: no second copy of any form. moved is the
// help desk of an import Colliedesk moves for the team (Help Scout, Zendesk, another): its screen is the request.
export function StepBody({ step, moved, progress, ...props }: StepProps & { step: SetupStepKey; moved?: MigrationTool; progress: SetupProgress }) {
  switch (step) {
    case 'email': return <EmailStep {...props} />;
    case 'import': return moved ? <MovedImport progress={progress} me={props.me} tool={moved} />
      : <Part part={importPart} failed={<PartUnavailable />} render={({ ImportRoute }) => <ImportRoute />} />;
    case 'saved_replies': return <SavedRepliesStep />;
    case 'tags': return <TagsStep />;
    case 'invite': return <InviteStep {...props} />;
    case 'agent': return <AgentStep me={props.me} connected={props.ready} />;
    default: return <FirstReplyStep {...props} />;
  }
}

// MovedImport is the import of a help desk other than Freshdesk: on Colliedesk Cloud the request to move it, open;
// on a server without billing (self-hosted) the CLI importer of Help Scout instead.
function MovedImport({ progress, me, tool }: { progress: SetupProgress; me: Me; tool: MigrationTool }) {
  const config = useQuery({ queryKey: ['public-config'], queryFn: api.config });
  if (!config.data) return loading;
  if (config.data.billing.enabled) return <MoveMyData progress={progress} canRequest={can(me, 'billing:manage')} timezone={me.timezone} open />;
  return tool === 'helpscout' ? <p><a href={moveMessages.cliHref} target="_blank" rel="noreferrer">{moveMessages.cli}<span className="sr-only"> {agentStepMessages.newTab}</span></a></p> : null;
}

function LoadFailed({ onRetry }: { onRetry: () => void }) {
  return <p role="alert" className="error-copy">{m.loadFailed}{' '}
    <button type="button" className="link-action" onClick={onRetry}>{messages.tryAgain}</button></p>;
}

const loading = <div className="ch-loading" aria-busy="true"><span className="sr-only">{messages.loadingList}</span></div>;

// EmailStep is the email setup of Settings → Email for the workspace's default mailbox, or a new one. A new
// mailbox's setup goes on here, where Settings would open the channel's own page.
function EmailStep({ admin, timezone, navigate, onEmailSetAside }: StepProps) {
  const client = useQueryClient();
  const channels = useQuery({ queryKey: ['channels'], queryFn: channelsApi.list });
  useSetupFollows(channels.dataUpdatedAt);
  const createChannel = useCreateAction((input: ChannelCreate, key: string) => channelsApi.create(input, key));
  const create: SetupProps['create'] = async (input) => {
    const created = await createChannel.run({ type: 'email' as ChannelType, ...input });
    await client.invalidateQueries({ queryKey: ['channels'] });
    return created;
  };
  if (channels.isError) return <LoadFailed onRetry={() => void channels.refetch()} />;
  if (!channels.data) return loading;
  const list = channels.data;
  const email = list.items.filter((item) => item.type === 'email');
  const defaultID = list.types.find((info) => info.type === 'email')?.default_channel_id;
  const channel = email.find((item) => item.id === defaultID) ?? email[0];
  // key: the mailbox just created starts its setup afresh, at the step after the address.
  return <div className="setup-flow-email"><Part part={emailChannel.panels} failed={<PartUnavailable />} render={({ Setup }) => Setup
    && <Setup key={channel?.id ?? 'new'} channel={channel} list={list} canManage={admin} timezone={timezone} navigate={navigate} create={create} returnTo="/setup/email" onSetAside={onEmailSetAside} />} /></div>;
}

function InviteStep({ canInvite, canRevoke, me, timezone }: StepProps) {
  // Without the permission nothing is asked for, as in Settings.
  const { section, revokeError } = useInvites(canInvite);
  const billingLink = useBillingShown(can(me, 'billing:read'));
  return <div className="setup-flow-invites">
    {revokeError && <p role="alert" className="error-copy">{revokeError}</p>}
    <InvitesSection {...section} timezone={timezone} canCreateInvites={canInvite} canRevokeInvites={canRevoke} canManageRoles={can(me, 'team:manage_roles')} billingLink={billingLink} myPermissions={me.permissions} />
  </div>;
}

// FirstReplyStep gives a workspace with a mailbox a first conversation to answer: a test message from the
// person's own address, opened at once, as the empty inbox does.
function FirstReplyStep({ admin, navigate }: StepProps) {
  const client = useQueryClient();
  const counts = useQuery({ queryKey: ['channels', 'counts'], queryFn: api.channelCounts });
  const test = useCreateAction((_nothing: void, key: string) => api.sendTestMessage(undefined, key));
  const [failed, setFailed] = useState<string>();
  if (counts.isError) return <LoadFailed onRetry={() => void counts.refetch()} />;
  if (!counts.data) return loading;
  const mailboxes = counts.data.types.find((info) => info.type === 'email')?.count ?? 0;
  // Imported conversations can be answered without a mailbox: the inbox is always a way on.
  const inbox = <a className="button" href="/">{m.openInbox}</a>;
  if (mailboxes === 0) return <div className="setup-flow-test">
    <p className="button-row">{admin && <a className="button primary-action" href="/setup/email">{m.setUpEmail}</a>}{inbox}</p>
    <p className="muted-copy">{admin ? m.noMailboxAdmin : m.noMailbox}</p>
  </div>;
  const send = () => {
    setFailed(undefined);
    test.run().then((sent) => {
      void client.invalidateQueries({ queryKey: ['conversations'] });
      navigate(`/conversations/${encodeURIComponent(sent.conversation_id)}`);
    }, (error: unknown) => setFailed(error instanceof Error && !error.message.startsWith('API ') ? error.message : messages.testMessageFailed));
  };
  return <div className="setup-flow-test">
    <p className="button-row"><button type="button" disabled={test.pending} onClick={send}>{messages.sendTestMessage}</button>{inbox}</p>
    <p className="muted-copy">{messages.sendTestMessageHint}</p>
    {failed && <p role="alert" className="error-copy">{failed}</p>}
  </div>;
}

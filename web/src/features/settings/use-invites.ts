import { useCallback, useState } from 'react';
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { api, InvalidRequestError, PlanLimitError, ConflictError } from '../../api/client';
import { messages } from '../../messages';
import { invitesApi } from '../../api/invites';
import type { InviteBatchItem, InviteDelivery } from '../../api/invites';
import type { Invite, Role } from '../../api/schemas';
import type { RequestBody } from '../../api/client';
import { useCreateMutation } from '../../api/use-create';
import { invitesMessages as m } from './invites-messages';

// While an email is on its way the list is read again, and only while the page shows (refetchInterval pauses on a hidden one).
const pollMs = 5000;

// What one address of the last press shows besides what the server answered for it.
export interface RowState {
  busy?: boolean; url?: string;
  // inviteId is the invite of url, where the item does not name it: a revoked one takes its link with it.
  inviteId?: string; note?: string; fresh?: boolean; error?: string;
  // emailed is a resend by email, from the answer: the line it leaves follows the list (emailedLine).
  emailed?: { id: string; again: boolean; until: string };
  // The import's rows: a link of the press on everyone (it shows as listed), why a person was not invited, and where the focus goes next.
  listed?: boolean; item?: InviteBatchItem; focusState?: boolean; backToInvite?: boolean;
}

// LastPress is what the last Send or Make links did. It lives with the hook, above the Members tabs, so changing the tab keeps it.
export interface LastPress {
  delivery: InviteDelivery;
  // roleIds are the roles of that press: a link made for one of its rows gives these, not the ones picked now.
  roleIds: string[];
  items: InviteBatchItem[];
  rows: Record<string, RowState>;
  // focus is where the focus goes once the press is drawn: the headline, or the first link's Copy.
  focus?: 'head' | 'links';
}

// mayGive: the server refuses an invite whose roles hold a permission the person lacks (role_exceeds_yours), so no new link is
// offered for one. A role the list does not hold, or no list of what the person holds, is left to the server.
export function mayGive(invite: Invite, roles: readonly Role[], held?: readonly string[]): boolean {
  return !held || invite.roles.every((given) => {
    const role = roles.find((candidate) => candidate.id === given.id);
    return !role || role.permissions.every((name) => held.includes(name));
  });
}

// inviteRefusal is what a refused press says: the server's words, how long to wait after a too soon resend, or else fallback.
export function inviteRefusal(error: unknown, fallback: string): string {
  if (error instanceof ConflictError && error.detail?.code === 'resend_too_soon') return m.tooSoon(Number(error.detail.retry_after) || 60);
  return error instanceof InvalidRequestError || error instanceof PlanLimitError ? error.message : fallback;
}

// revokedInvite is whether the list says this invite was revoked, which ends every link of it.
export const revokedInvite = (invites: readonly Invite[], id?: string) => invites.some((invite) => invite.id === id && invite.state === 'revoked');

// emailedLine is what a row says after its email was asked for, by what the list says now: the words never claim an
// email is on its way once it went or failed. until is the link's expiry, formatted.
export function emailedLine(invites: readonly Invite[], sent: NonNullable<RowState['emailed']>, until: string): string {
  const now = invites.find((invite) => invite.id === sent.id);
  if (now?.state === 'not_sent') return m.couldNotSend;
  if (now?.state === 'revoked') return m.revoked(now.email);
  const onItsWay = !now || now.state === 'sending';
  const words = onItsWay ? (sent.again ? m.onItsWayAgain : m.onItsWay) : sent.again ? m.sentAgain : m.sentNow;
  return `${words} ${until}.`;
}

// useInviteActions is every request an invite makes, each with its Idempotency-Key (api/use-create.ts). Every one reads the
// invites and the setup progress again, also after a refusal: a 409 says the invite changed.
export function useInviteActions() {
  const client = useQueryClient();
  const refresh = useCallback(() => Promise.all(['invites', 'setup'].map((key) => client.invalidateQueries({ queryKey: [key] }))), [client]);
  const bulk = useCreateMutation({ create: (body: RequestBody<'createInvites'>, key: string) => invitesApi.bulk(body, key), onSettled: () => refresh() });
  const resend = useCreateMutation({ create: ({ id, delivery }: { id: string; delivery: InviteDelivery }, key: string) => invitesApi.resend(id, delivery, key), onSettled: () => refresh() });
  const signIn = useCreateMutation({ create: ({ email, roleIds }: { email: string; roleIds: string[] }, key: string) => invitesApi.create(email, roleIds, key), onSettled: () => refresh() });
  // one is a link or an email for a single address (a row's Make link, the import's Invite), apart from the form's press.
  const one = useCreateMutation({ create: (body: RequestBody<'createInvites'>, key: string) => invitesApi.bulk(body, key), onSettled: () => refresh() });
  const revoke = useMutation({ mutationFn: (id: string) => invitesApi.revoke(id), onSettled: () => refresh() });
  return { bulk, one, resend, signIn, revoke };
}

// useInvites is the invite list with what may be done with it, for Settings and the setup flow alike. A change reloads the list
// and the setup progress, whose invite step it moves. enabled is false for a person whose roles may not read the team: nothing is
// asked for.
export function useInvites(enabled = true) {
  const invites = useQuery({ queryKey: ['invites'], queryFn: invitesApi.list, enabled,
    refetchInterval: (query) => (query.state.data?.items.some((invite) => invite.state === 'sending') ? pollMs : false) });
  // The roles an invite may give, as Settings lists them.
  const roles = useQuery({ queryKey: ['roles'], queryFn: () => api.roles(), enabled });
  const actions = useInviteActions();
  const [last, setLast] = useState<LastPress>();
  return {
    invites,
    roles,
    // A 409 says why: the person joined meanwhile (invite_joined).
    revokeError: actions.revoke.error ? inviteRefusal(actions.revoke.error, messages.settingsActionFailed) : undefined,
    // What InvitesSection takes, besides who may do what.
    section: {
      invites: invites.data?.items ?? [],
      canEmail: invites.data?.can_email ?? true,
      seatsLeft: invites.data?.seats_left ?? null,
      loaded: invites.data !== undefined,
      loadFailed: invites.isError,
      onReload: () => void invites.refetch(),
      roles: roles.data?.items,
      actions,
      last,
      setLast,
    },
  };
}
export type InvitesSectionData = ReturnType<typeof useInvites>['section'];

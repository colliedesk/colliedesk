import { useEffect, useState } from 'react';
import { useQuery, useQueryClient } from '@tanstack/react-query';
import { InvalidRequestError } from '../../api/client';
import { channelsApi } from '../../api/channels';
import type { Channel } from '../../api/channels';
import type { EmailChannelSettings } from '../../api/schemas';
import { useCreateMutation } from '../../api/use-create';
import { clockTime } from './setup-state';
import { setupMessages as m } from './setup-messages';

// A mailbox forwards within seconds; after this long the step says what to look at instead of only waiting.
const patienceMilliseconds = 2 * 60_000;
// How often the open step asks whether the check came back, and for how long after it left.
const pollMilliseconds = 3_000;
const pollForMilliseconds = 15 * 60_000;

type CheckState = 'waiting' | 'not-back' | 'arrived';

interface CheckInput { channel: Channel; settings: EmailChannelSettings; canManage: boolean; timezone: string; proven: boolean }

// useForwardingCheck sends an email to the support address and says whether it came back through the mailbox.
// state is undefined while there is no check to speak of: none was sent, or customer mail came after a check
// that got lost.
export function useForwardingCheck({ channel, settings, canManage, timezone, proven }: CheckInput) {
  const client = useQueryClient();
  const { available, sent_at: sentAt, arrived_at: arrivedAt } = settings.forwarding_check;
  const address = settings.channel?.support_address ?? '';
  // A check sent here is timed by this browser's clock, so a clock that is wrong does not end the wait early.
  const [sentHere, setSentHere] = useState<{ at: string; clock: number }>();
  const since = sentAt ? (sentHere?.at === sentAt ? sentHere.clock : Date.parse(sentAt)) : undefined;
  const [late, setLate] = useState(false);
  const pending = since !== undefined && !arrivedAt;
  useEffect(() => {
    if (!pending) { setLate(false); return undefined; }
    const left = since + patienceMilliseconds - Date.now();
    setLate(left <= 0);
    if (left <= 0) return undefined;
    const timer = setTimeout(() => setLate(true), left);
    return () => clearTimeout(timer);
  }, [pending, since]);
  // The same query as the setup's: this observer only asks it again while a check is out.
  useQuery({ queryKey: ['email-channel', channel.id], queryFn: () => channelsApi.email(channel.id), enabled: pending,
    refetchInterval: () => (since !== undefined && Date.now() - since < pollForMilliseconds ? pollMilliseconds : false) });
  // The proof changes the channel's state and the setup plan, which are read on their own.
  useEffect(() => {
    if (!arrivedAt) return;
    for (const key of [['channel', channel.id], ['channels'], ['setup']]) void client.invalidateQueries({ queryKey: key });
  }, [client, channel.id, arrivedAt]);
  const send = useCreateMutation({ create: (_nothing: void, key: string) => channelsApi.emailForwardingCheck(channel.id, key),
    onSuccess: (sent) => {
      setSentHere({ at: sent.sent_at, clock: Date.now() });
      return client.invalidateQueries({ queryKey: ['email-channel', channel.id] });
    } });
  const customerMailSince = proven && Boolean(sentAt && channel.last_inbound_at && channel.last_inbound_at > sentAt);
  const state: CheckState | undefined = !sentAt || (!arrivedAt && customerMailSince) ? undefined : arrivedAt ? 'arrived' : late ? 'not-back' : 'waiting';
  const text = state && { arrived: () => m.checkArrived(clockTime(arrivedAt!, timezone)), 'not-back': () => m.checkNotBack(clockTime(sentAt!, timezone)),
    waiting: () => m.checkSent(address, clockTime(sentAt!, timezone)) }[state]();
  return {
    offered: available && canManage, state, text, sending: send.isPending, send: () => send.mutate(),
    error: send.isError ? (send.error instanceof InvalidRequestError ? send.error.message : m.checkFailed) : undefined,
  };
}

// CheckNotBack says where to look and what each answer means: the mail is in the mailbox, or it never got there.
export function CheckNotBack({ address }: { address: string }) {
  return <div className="setup-check-help" data-quiet="state">
    <p>{m.checkLook(address)}</p>
    <p><strong>{m.checkThere}</strong> {m.checkThereFix}</p>
    <p><strong>{m.checkNotThere}</strong> {m.checkNotThereFix}</p>
  </div>;
}

import { useRef, useState } from 'react';
import { useQueryClient } from '@tanstack/react-query';
import { api } from '../../api/client';
import { useCreateAction } from '../../api/use-create';
import { messages } from '../../messages';
import { canAnswerTest } from './setup-steps';

// useTestMessage sends the signed-in person a test message on the default mailbox, or on one that works while the
// default is off or cannot send, and opens the conversation it
// started; failed says why it could not. The setup plan and the first reply step share it.
export function useTestMessage(navigate: (href: string) => void) {
  const client = useQueryClient();
  const test = useCreateAction((channelID: string | undefined, key: string) => api.sendTestMessage(channelID, key));
  const [failed, setFailed] = useState<string>();
  const choosing = useRef(false);
  // Someone who may not read the channels leaves the choice to the server: its default mailbox.
  const mailbox = () => client.fetchQuery({ queryKey: ['channels', 'counts'], queryFn: api.channelCounts }).then(({ types, items }) => {
    const usable = items.filter((item) => item.type === 'email' && canAnswerTest(item.status.state, item.status.reason_code));
    const first = types.find((info) => info.type === 'email')?.default_channel_id;
    return (usable.find((item) => item.id === first) ?? usable[0])?.id;
  }, () => undefined);
  const send = () => {
    if (choosing.current || test.pending) return;
    choosing.current = true;
    setFailed(undefined);
    mailbox().then((id) => test.run(id)).finally(() => { choosing.current = false; }).then((sent) => {
      void client.invalidateQueries({ queryKey: ['conversations'] });
      navigate(`/conversations/${encodeURIComponent(sent.conversation_id)}`);
    }, (error: unknown) => setFailed(error instanceof Error && !error.message.startsWith('API ') ? error.message : messages.testMessageFailed));
  };
  return { send, pending: test.pending, failed };
}

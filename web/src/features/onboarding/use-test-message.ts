import { useState } from 'react';
import { useQueryClient } from '@tanstack/react-query';
import { api } from '../../api/client';
import { useCreateAction } from '../../api/use-create';
import { messages } from '../../messages';

// useTestMessage sends the signed-in person a test message on the default mailbox and opens the conversation it
// started; failed says why it could not. The setup plan and the first reply step share it.
export function useTestMessage(navigate: (href: string) => void) {
  const client = useQueryClient();
  const test = useCreateAction((_nothing: void, key: string) => api.sendTestMessage(undefined, key));
  const [failed, setFailed] = useState<string>();
  const send = () => {
    if (test.pending) return;
    setFailed(undefined);
    test.run().then((sent) => {
      void client.invalidateQueries({ queryKey: ['conversations'] });
      navigate(`/conversations/${encodeURIComponent(sent.conversation_id)}`);
    }, (error: unknown) => setFailed(error instanceof Error && !error.message.startsWith('API ') ? error.message : messages.testMessageFailed));
  };
  return { send, pending: test.pending, failed };
}

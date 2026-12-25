import { useCallback, useRef } from 'react';
import { useQuery, useQueryClient } from '@tanstack/react-query';
import { channelsApi } from '../../api/channels';
import type { HelpChatConfig } from '../../api/channels';
import { helpChatApi } from '../../api/help-chat';
import type { HelpChatSetup } from '../../api/help-chat';
import { useCreateAction } from '../../api/use-create';

// helpChatKey names the setup of one help chat (channel: the address's ?channel=; none, the default one).
export const helpChatKey = (channel?: string) => ['help-chat', channel ?? ''] as const;

export function useHelpChat(channel?: string) {
  return useQuery({ queryKey: helpChatKey(channel), queryFn: () => helpChatApi.get(channel),
    retry: (count, error) => !(error instanceof Error && error.message === 'API 404') && count < 2 });
}

// What the rest of the app reads of a help chat: the channel lists (and the Settings menu's dot), the channel's own
// reads, AI & agents and the help center's settings.
const readers = ['help-chat', 'channels', 'channel', 'channel-events', 'ai-settings', 'help-center', 'help-centers'];
export function useReloadHelpChat() {
  const client = useQueryClient();
  return useCallback(() => client.invalidateQueries({ predicate: (query) => readers.includes(String(query.queryKey[0])) }), [client]);
}

// useSaveConfig saves a part of the help chat's configuration. Before the workspace has a help chat, the first save
// adds it, off, with the page's defaults (design spec D11): one channel however many parts one Save runs, and the
// switch then turns that one on (PUT /api/v1/help-chat/live with no channel_id picks the default).
export function useSaveConfig(setup: HelpChatSetup) {
  const reload = useReloadHelpChat();
  const create = useCreateAction((input: Parameters<typeof channelsApi.create>[0], key: string) => channelsApi.create(input, key));
  const adding = useRef<Promise<string>>(undefined);
  const channelID = setup.channel?.id;
  const { greeting, suggestions } = setup.defaults;
  const ensure = useCallback((): Promise<string> => {
    if (channelID) return Promise.resolve(channelID);
    adding.current ??= create.run({ type: 'help_chat', enabled: false, config: { greeting, suggestions } })
      .then((made) => made.id, (error: unknown) => { adding.current = undefined; throw error; });
    return adding.current;
  }, [channelID, create, greeting, suggestions]);
  return useCallback(async (config: Partial<Omit<HelpChatConfig, 'channel_id' | 'enabled'>>) => {
    const id = await ensure();
    try { return await channelsApi.update(id, { config }); } finally { await reload(); }
  }, [ensure, reload]);
}

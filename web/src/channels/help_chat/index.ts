import { ChatIcon } from '../../ui/icons';
import { lazyPart } from '../../ui/lazy-part';
import type { ChannelUI } from '../registry';

const capabilities: Record<string, string> = {
  help_center_chat: 'Chat on the help center',
  site_chat: 'Chat on your site',
  handoff: 'Talk to a person',
  live_chat: 'Answers live',
};

export const helpChatChannel: ChannelUI = {
  type: 'help_chat',
  label: 'Help chat',
  description: 'An AI answers from your help articles; Talk to a person chats live or opens a conversation here.',
  connectLabel: 'Add help chat',
  Icon: ChatIcon,
  capabilityLabel: (code) => capabilities[code],
  // Settings → Help chat holds everything a help chat is (#405): its channel pages open it, on that channel.
  tabs: [],
  page: (channelID) => (channelID ? `/settings/help-chat?channel=${channelID}` : '/settings/help-chat'),
  panels: lazyPart(() => import('./panels')),
  fieldLabel: (field) => ({ greeting: 'greeting', suggestions: 'suggested questions', instructions: 'extra instructions', widget_origins: 'sites' })[field],
  defaultHelp: 'A help chat answers customers with AI on your help center or your site and sends nothing out; Talk to a person opens a conversation here. The default one is the chat of the help center\'s own pages.',
  defaultBadge: 'Default: the help center\'s chat',
};

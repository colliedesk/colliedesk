import { z } from 'zod';
import { request } from './client';
import type { RequestBody } from './client';
import { channelDetailSchema } from './channels';
import type { Generated, JsonResponse } from './schemas';

// Settings → Help chat (#405): everything the page shows of one help chat, and the one switch that turns it on for
// customers or pauses it. They load with the page, a lazy part, never in the first bundle.

const helpChatSetupSchema = z.object({
  live: z.boolean(),
  channel: channelDetailSchema.nullable(),
  channels: z.array(z.object({ id: z.string().uuid(), name: z.string(), enabled: z.boolean(), is_default: z.boolean(), help_center_name: z.string() })),
  help_center: z.object({ id: z.string().uuid(), name: z.string(), enabled: z.boolean(), url: z.string(), locale: z.string(), languages: z.array(z.string()) }),
  articles: z.number().int(),
  ai: z.object({
    active: z.boolean(), source: z.enum(['server', 'provider', 'none']), label: z.string().nullable(), model: z.string().nullable(),
    off_reason: z.string().nullable(), settings_url: z.string(),
  }),
  defaults: z.object({ greeting: z.string(), suggestions: z.array(z.string()) }),
  blockers: z.array(z.object({
    code: z.enum(['no_articles', 'no_ai_model']), message: z.string(), fix: z.enum(['write_article', 'provider', 'operator', 'server_off']).nullable(),
  })),
}) satisfies z.ZodType<Generated<'HelpChatSetup'>>;
const changedSchema = z.object({
  channel_id: z.string().uuid().nullable(), channel_created: z.boolean(), channel_turned_on: z.boolean(), channel_turned_off: z.boolean(), ai_chat_turned_on: z.boolean(),
  ai_chat_turned_off: z.boolean(), help_center_turned_on: z.boolean(), help_center_turned_off: z.boolean(),
});
const helpChatLiveResultSchema = z.object({ setup: helpChatSetupSchema, changed: changedSchema }) satisfies z.ZodType<JsonResponse<'setHelpChatLive', 200>>;

export type HelpChatSetup = z.infer<typeof helpChatSetupSchema>;
export type HelpChatChanged = z.infer<typeof changedSchema>;
export type HelpChatLiveInput = RequestBody<'setHelpChatLive'>;

export const helpChatApi = {
  // channel: the help chat to show; left out, the workspace's default one (or none yet).
  get: (channel?: string) => request(`/api/v1/help-chat${channel ? `?channel_id=${encodeURIComponent(channel)}` : ''}`, helpChatSetupSchema),
  // A PUT: sent again it finds everything as asked and changes nothing, so it needs no Idempotency-Key.
  setLive: (input: HelpChatLiveInput) => request('/api/v1/help-chat/live', helpChatLiveResultSchema, { method: 'PUT', body: JSON.stringify(input) }),
};

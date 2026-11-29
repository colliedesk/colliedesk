import { useId } from 'react';
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { z } from 'zod';
import { request } from '../../api/client';
import { channelsApi } from '../../api/channels';
import type { Me } from '../../api/schemas';
import { Link } from '@tanstack/react-router';
import { HelpTip } from '../../ui/help-tip';
import { saveState } from './save-feedback';
import { settingsMessages } from './settings-messages';
import './satisfaction-section.css';

// Settings → General · Customer satisfaction (docs/user/satisfaction.md): whether a resolve asks the customer for a rating
// by email an hour later, and why none goes while it cannot. In the Settings chunk, with its call and words.

type Settings = NonNullable<Me['satisfaction']>;
const settingsSchema = z.object({
  enabled: z.boolean(), sends: z.boolean(), blocked_reason: z.enum(['no_public_address', 'no_email_channel']).nullable(),
  delay_minutes: z.number().int(), link_days: z.number().int(), repeat_days: z.number().int(), cancelled: z.number().int().optional(),
});
const setRatings = (enabled: boolean) => request('/api/v1/workspace/satisfaction', settingsSchema, { method: 'PATCH', body: JSON.stringify({ enabled }) });

export const satisfactionText = {
  heading: 'Customer satisfaction',
  lead: 'Ask customers for a rating once you resolve.',
  send: 'Send a rating request',
  about: 'rating requests',
  tip: 'An hour after you resolve or close a conversation, the customer gets an email with a Good and a Bad link. Not sent for imported, spam or team-started conversations, or when one went in the last 7 days.',
  learnMore: 'Learn more',
  docs: 'https://colliedesk.com/docs/satisfaction',
  sentBy: (channel: string) => `Sent by ${channel}, an hour after resolving.`,
  sentByEmail: 'Sent by email, an hour after resolving.',
  blocked: {
    no_email_channel: { text: 'Nothing is sent: connect an email channel first.', link: 'Set up email', href: '/settings/channels' },
    no_public_address: { text: 'Nothing is sent: this server has no public address for the links.', link: 'How to set it',
      href: 'https://github.com/colliedesk/colliedesk/blob/main/docs/self-host/environment-variables.md' },
  },
  saved: 'Saved',
  savedCancelled: 'Saved. Waiting requests are cancelled.',
};
const t = satisfactionText;

export function SatisfactionSection({ settings }: { settings?: Settings }) {
  const client = useQueryClient();
  const id = useId();
  const save = useMutation({
    mutationFn: setRatings,
    onSuccess: (answer) => {
      const { cancelled: _cancelled, ...next } = answer;
      client.setQueryData<Me>(['me'], (me) => (me ? { ...me, satisfaction: next } : me));
    },
  });
  // The email channel a request goes from, named when there is one; with several, each conversation's own.
  const channels = useQuery({ queryKey: ['channels', 'all'], queryFn: channelsApi.listAll, enabled: Boolean(settings?.sends) });
  if (!settings) return null;
  const shown = save.isPending && save.variables !== undefined ? save.variables : settings.enabled;
  const state = saveState(save);
  const emails = channels.data?.items.filter((channel) => channel.type === 'email' && channel.enabled) ?? [];
  const blocked = settings.enabled && !save.isPending ? settings.blocked_reason : null;
  const why = blocked ? t.blocked[blocked] : undefined;
  return <section className="settings-card satisfaction-section" aria-labelledby="satisfaction-heading">
    <div className="section-heading"><h2 id="satisfaction-heading">{t.heading}</h2><p>{t.lead}</p></div>
    <div className="settings-body">
      <span className="button-row"><label className="field-inline"><span className="switch">
        <input type="checkbox" role="switch" checked={shown} disabled={save.isPending} aria-describedby={why ? `${id}-why` : undefined}
          onChange={(event) => save.mutate(event.target.checked)} /></span><span>{t.send}</span></label>
        <HelpTip label={t.about} text={t.tip} link={{ href: t.docs, label: t.learnMore }} />
        {save.isPending ? <span className="save-status">{settingsMessages.saving}</span>
          : state.error ? <span role="alert" className="error-copy save-status">{state.error}</span>
          : state.saved && <span role="status" className="save-status">{(save.data?.cancelled ?? 0) > 0 ? t.savedCancelled : t.saved}</span>}</span>
      {why ? <p className="warning-note" id={`${id}-why`}><span>{why.text}</span>{why.href.startsWith('/') ? <Link to={why.href}>{why.link}</Link> : <a href={why.href} target="_blank" rel="noopener noreferrer">{why.link}</a>}</p>
        : shown && settings.sends && <p className="satisfaction-state" data-quiet="state">{emails.length === 1 ? t.sentBy(emails[0].name) : t.sentByEmail}</p>}
    </div>
  </section>;
}

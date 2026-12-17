import { useQuery } from '@tanstack/react-query';
import { helpCentersApi, helpCentersKey } from '../../features/kb/help-centers-api';
import { teamLink, teamRel } from '../../features/kb/team-link';
import '../../features/kb/help-center-requests.css';
import { HelpTip } from '../../ui/help-tip';
import type { ChannelPanelProps, ConnectProps } from '../registry';

// A help center's request channel has nothing to set: its page says what customers get, links its two pages,
// and sends to the help center's card, where Customer requests is turned on or off (the same state as the
// channel's switch here: one source of truth).

const text = {
  on: 'Customers can submit requests and see them in My requests.',
  off: 'Customers can’t submit requests on the help center.',
  form: 'Submit a request',
  requests: 'My requests',
  where: 'The switch here and Customer requests on the help center’s card are the same: either turns these pages on or off.',
  open: (name: string) => `Open ${name} settings`,
  openAny: 'Open help center settings',
  connect: 'Turn requests on in a help center’s settings.',
};

const primaryHref = '/knowledge/settings#help-center-requests-heading';

// settingsHref is where a help center's Customer requests switch is: the primary's card, or the page of another by id.
export function useHelpCenterSettingsHref(helpCenterID: string | null | undefined) {
  const list = useQuery({ queryKey: helpCentersKey, queryFn: helpCentersApi.list, enabled: Boolean(helpCenterID) });
  // Until the list says which help center it is, no link: a wrong one would open the primary's card.
  if (helpCenterID && list.isPending) return undefined;
  const center = list.data?.help_centers.find((each) => each.id === helpCenterID);
  return center && !center.primary ? `/knowledge/settings/help-centers/${center.id}#help-center-requests-heading` : primaryHref;
}

function Pages({ channel }: ChannelPanelProps) {
  const config = channel.config as { form_url?: string; requests_url?: string };
  const href = useHelpCenterSettingsHref(channel.help_center_id);
  return <section className="settings-card" aria-label={text.form}>
    <div className="settings-body">
      <p className="muted-copy">{channel.enabled ? text.on : text.off}</p>
      {config.form_url && config.requests_url && <p className="hc-requests-on">
        <a href={teamLink(config.form_url)} target="_blank" rel={teamRel}>{text.form}</a>
        <a href={teamLink(config.requests_url)} target="_blank" rel={teamRel}>{text.requests}</a></p>}
      {href && <p className="heading-with-tip"><a href={href}>{channel.help_center_name ? text.open(channel.help_center_name) : text.openAny}</a>
        <HelpTip label={text.form} text={text.where} /></p>}
    </div>
  </section>;
}

// Connect never adds one: the help center's card does.
function Connect(_props: ConnectProps) {
  return <><p className="muted-copy">{text.connect}</p><p><a href={primaryHref}>{text.openAny}</a></p></>;
}

export const Tabs = { pages: Pages };
export { Connect };

import { useState } from 'react';
import { useQueries, useQuery } from '@tanstack/react-query';
import { channelsApi } from '../../api/channels';
import { resultsApi } from '../../api/results';
import type { Results, WindowKey } from '../../api/results';
import { helpCenterName, helpCentersApi, helpCentersKey } from '../kb/help-centers-api';
import { helpCentersMessages } from '../kb/help-centers-messages';
import { ResultsHelpCenter } from './results-help-center';
import type { HelpCenterLinks } from './results-help-center';
import { helpCenterMessages as m } from './results-help-center-messages';

// ResultsHelpCenterChoice is the help center section, for the whole workspace or, once it has two help
// centers, for the one chosen: its articles and their views, and the requests that came in through it. Its
// requests open the inbox on the same help center (help_center:<handle>, help_center:primary).
export function ResultsHelpCenterChoice({ workspace, window, links, readsHelpCenters, readsChannels = false }: {
  workspace: Results['help_center']; window: WindowKey; links: HelpCenterLinks; readsHelpCenters: boolean; readsChannels?: boolean;
}) {
  const [chosen, setChosen] = useState('');
  const list = useQuery({ queryKey: helpCentersKey, queryFn: helpCentersApi.list, enabled: readsHelpCenters });
  const centers = list.data?.help_centers ?? [];
  const center = centers.find((item) => item.id === chosen);
  // While the next help center loads, the numbers shown stay on screen.
  const one = useQuery({ queryKey: ['results', 'help-center', chosen], queryFn: () => resultsApi.get(chosen), enabled: Boolean(center),
    placeholderData: (previous) => previous });
  const help = (center && one.data ? one.data.help_center : workspace).windows[window];
  const word = center && `help_center:${center.primary ? 'primary' : center.handle ?? ''}`;
  const suggestionsOff = useSuggestionsOff(centers, list.isSuccess && readsChannels);
  const choice = centers.length > 1 && <span className="results-helpcenter-choice">
    <select aria-label={m.heading} value={center ? chosen : ''} aria-busy={one.isFetching} onChange={(event) => setChosen(event.target.value)}>
      <option value="">{m.allHelpCenters}</option>
      {centers.map((item) => <option key={item.id} value={item.id}>{helpCenterName(item, helpCentersMessages.primaryName)}</option>)}
    </select>
    {center && one.isError && <span role="alert" className="error-copy">{m.oneFailed}</span>}
  </span>;
  return <ResultsHelpCenter key={window} help={help} choice={choice || undefined} suggestionsOff={suggestionsOff ? suggestionsSettings : undefined}
    links={{ ...links, requests: (range, children) => links.requests(range, children, word) }} />;
}

const suggestionsSettings = '/knowledge/settings#help-center-requests-heading';
type Center = { enabled: boolean; request_form: boolean; request_suggestions: boolean };

// useSuggestionsOff says whether nothing suggests articles to a customer writing a request: no help center shows its
// Submit a request with suggestions on, and no web form that is on suggests them. Only then are the web forms read
// (one call each); a role that cannot read channels never sees the line, as it cannot know.
function useSuggestionsOff(centers: Center[], known: boolean) {
  const centersOff = known && centers.every((center) => !(center.enabled && center.request_form && center.request_suggestions));
  const channels = useQuery({ queryKey: ['channels'], queryFn: channelsApi.list, enabled: centersOff });
  const forms = (channels.data?.items ?? []).filter((channel) => channel.type === 'web_form' && channel.enabled);
  const details = useQueries({ queries: forms.map((form) => ({ queryKey: ['channel', form.id], queryFn: () => channelsApi.get(form.id) })) });
  return centersOff && channels.isSuccess && details.every((detail) => detail.data !== undefined
    && (detail.data.config as { request_suggestions?: boolean }).request_suggestions === false);
}

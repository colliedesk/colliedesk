import { useQuery } from '@tanstack/react-query';
import { helpCenterName, helpCentersApi, helpCentersKey } from './help-centers-api';

const primaryHref = '/knowledge/settings#help-center-requests-heading';

// useHelpCenterSettingsLink is where a help center's Customer requests switch is, and what the app calls it: the
// primary's card, or the page of another by id. Until the list says which help center it is, nothing: a wrong
// link would open the primary's card. An id the list does not have leads to the primary's card, unnamed.
export function useHelpCenterSettingsLink(helpCenterID: string | null | undefined): { href: string; name?: string } | undefined {
  const list = useQuery({ queryKey: helpCentersKey, queryFn: helpCentersApi.list, enabled: Boolean(helpCenterID) });
  if (helpCenterID && list.isPending) return undefined;
  const center = list.data?.help_centers.find((each) => each.id === helpCenterID);
  if (!center) return { href: primaryHref };
  return { href: center.primary ? primaryHref : `/knowledge/settings/help-centers/${center.id}#help-center-requests-heading`, name: helpCenterName(center, '') || undefined };
}

// useHelpCenterSettingsHref is that link alone.
export function useHelpCenterSettingsHref(helpCenterID: string | null | undefined) {
  return useHelpCenterSettingsLink(helpCenterID)?.href;
}

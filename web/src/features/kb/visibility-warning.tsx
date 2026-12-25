import { useHelpCenterSettingsLink } from './help-center-settings-link';
import { visibilityMessages as v } from './visibility-messages';

// VisibilityWarning says why nobody outside the team can read an article or a collection yet (the server's words)
// and leads to where that changes: the settings of the one help center it names, or every help center's when it
// names none (several of them). The settings say themselves when someone may only look.
export function VisibilityWarning({ warning, helpCenterId }: { warning: string | null; helpCenterId: string | null }) {
  const named = useHelpCenterSettingsLink(helpCenterId);
  if (!warning) return null;
  const link = helpCenterId ? named && { href: named.href, label: named.name ? v.openSettings(named.name) : v.openAnySettings }
    : { href: '/knowledge/settings', label: v.openAnySettings };
  return <p className="warning-note" data-quiet="state"><span>{warning}</span>{link && <> <a href={link.href}>{link.label}</a></>}</p>;
}

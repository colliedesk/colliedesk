import { kbMessages } from './kb-messages';
import './help-center-card.css';
import { teamLink, teamRel } from './team-link';

// HelpCenterAddress is the address on a help center's card. Off, the address answers like one that does not
// exist, so it is text that says how to open it, and a link only while the help center is on.
export function HelpCenterAddress({ url, on }: { url: string; on: boolean }) {
  return <p className="muted-copy hc-address">{kbMessages.helpCenterAddress} {on
    ? <a href={teamLink(url)} target="_blank" rel={teamRel}>{url}</a>
    : <>{url} {kbMessages.turnOnToOpen}.</>}</p>;
}

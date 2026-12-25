import { useId, useState } from 'react';
import type { EmailChannelSettings } from '../../api/schemas';
import { formatDate, stampTitle } from '../../lib/format-date';
import { HelpTip } from '../../ui/help-tip';
import { settingsMessages as m } from './settings-messages';

type Drops = NonNullable<EmailChannelSettings['kb_address_drops']>;

// How many rows show before Show all: the newest first, the page scrolls (no scroll box of its own).
const shownFirst = 5;

// KBAddressDrops lists the mail to the knowledge base address dropped over an hourly cap in the last 7 days
// (kb_address_drops): who sent it, how many, the limit it passed and when, one row per sender, reason and hour.
// Nothing dropped shows nothing. It takes the look of the channel History (.ch-history in a .panel, channels.css).
export function KBAddressDrops({ drops, timezone }: { drops: Drops | null | undefined; timezone: string }) {
  const id = useId();
  const [all, setAll] = useState(false);
  if (!drops?.length) return null;
  const more = drops.length > shownFirst;
  return <section className="kb-drops" aria-labelledby={`${id}-heading`}>
    <div className="heading-with-tip"><h3 id={`${id}-heading`}>{m.kbDropsHeading}</h3>
      <HelpTip label={m.kbDropsHeading} text={m.kbDropsWhy} link={{ href: m.kbDropsGuideURL, label: m.learnMore }} /></div>
    <ul className="ch-history panel" id={`${id}-list`}>{drops.map((drop, index) => <li key={`${drop.reason}-${drop.sender?.id ?? ''}-${drop.last_at}`} hidden={!all && index >= shownFirst}>
      <time dateTime={drop.last_at} title={stampTitle(drop.last_at, timezone)}>{formatDate(drop.last_at, timezone)}</time>
      <span>{drop.sender ? <b>{drop.sender.name}</b> : <b className="kb-drops-former">{m.kbDropFormer}</b>}: {m.kbDrop(drop.count, drop.reason, drop.limit)}</span>
    </li>)}</ul>
    {more && <span className="button-row"><button type="button" aria-expanded={all} aria-controls={`${id}-list`} onClick={() => setAll(!all)}>
      {all ? m.kbDropsShowFewer : m.kbDropsShowAll(drops.length)}</button></span>}
    <p className="muted-copy">{m.kbDropsNext}</p>
  </section>;
}

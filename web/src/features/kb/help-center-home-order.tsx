import { useState } from 'react';
import { useQuery } from '@tanstack/react-query';
import { useHolds } from '../../lib/permissions-context';
import { messages } from '../../messages';
import { HelpTip, LockedReason } from '../../ui/help-tip';
import { useHelpCenterTarget } from './help-center-target';
import { helpCentersMessages as text } from './help-centers-messages';
import { kbApi } from './kb-api';
import type { KBCollection } from './kb-api';
import { kbMessages } from './kb-messages';
import { OrderAnnouncement, OrderButtons, OrderGoneError, useOrderMoves } from './order-buttons';
import type { Step } from './order-buttons';
import { reviewMessages } from './review-messages';
import { VisibilityBadge } from './visibility-badge';

const headingId = 'help-center-home-order-heading';

// homeOrderKey is the home order of one help center: a key of its own, apart from the knowledge base's
// full list of collections (['kb-collections']), so neither overwrites the other.
export const homeOrderKey = (helpCenterId: string) => ['kb', 'help-center-home', helpCenterId] as const;

// HelpCenterHomeOrderSection is the order of the top-level collections on the home page of the help center
// these settings are of (HelpCenterTarget), first to last, each moved one place at a time with the arrows
// of the knowledge base. The server asks for kb_articles:publish to change it, as for Shown on, so a role
// without it reads the order and the lock says why.
export function HelpCenterHomeOrderSection() {
  const helpCenterId = useHelpCenterTarget();
  const holds = useHolds();
  const home = useQuery({ queryKey: homeOrderKey(helpCenterId ?? ''), queryFn: () => kbApi.homeCollections(helpCenterId ?? ''), enabled: Boolean(helpCenterId) });
  const moves = useOrderMoves(() => home.refetch(), () => document.getElementById(headingId)?.focus());
  // The row whose last move failed, and the name of one that left this help center meanwhile, until the next move.
  const [failed, setFailed] = useState<string>();
  const [gone, setGone] = useState<string>();
  if (!helpCenterId) return null;
  const canMove = holds('kb_articles:publish');
  const items = home.data?.items ?? [];
  const ids = items.map((item) => item.id);
  const move = (row: KBCollection) => async (_next: string[], step: Step) => {
    setFailed(undefined);
    setGone(undefined);
    try {
      return await moves.send(null, { collection_ids: ids, article_ids: [] }, 'collection_ids', row.id, step, helpCenterId);
    } catch (error) {
      if (error instanceof OrderGoneError) setGone(row.name);
      else setFailed(row.id);
      throw error;
    }
  };
  return (
    <section className="settings-card" aria-labelledby={headingId}>
      <div className="section-heading">
        <div className="heading-with-tip"><h2 id={headingId} tabIndex={-1}>{text.homeOrder}</h2>
          <HelpTip label={text.homeOrder} text={text.homeOrderTip} />
          {!canMove && <LockedReason label={text.homeOrder} text={reviewMessages.approvalNeedsPublish} />}</div>
        <p>{text.homeOrderDescription}</p>
      </div>
      <div className="settings-body hc-home-body">
        {home.isPending && <p role="status" className="muted-copy">{text.homeOrderLoading}</p>}
        {home.isError && <>
          <p role="alert" className="error-copy">{text.homeOrderLoadFailed}</p>
          <button type="button" className="secondary-action hc-home-retry" onClick={() => void home.refetch()}>{messages.tryAgain}</button>
        </>}
        {home.data && items.length === 0 && <p className="muted-copy" data-quiet="state">
          {text.homeOrderEmptyBefore}<a href="/knowledge">{text.homeOrderEmptyLink}</a>{text.homeOrderEmptyAfter}</p>}
        {gone && <p className="error-copy">{kbMessages.moveGone(gone)}</p>}
        {items.length > 0 && <>
          {/* role="list": without its bullets, Safari no longer tells a screen reader this is a list. */}
          <ol className="hc-home-list" role="list" aria-labelledby={headingId}>
            {items.map((row, index) => (
              <li key={row.id} className="hc-home-row">
                <span className="hc-home-place" aria-hidden="true">{index + 1}</span>
                <span className="hc-home-name">
                  <strong>{row.name}</strong>
                  <span className="hc-home-meta"><span>{kbMessages.articleCount(row.article_count)}</span><VisibilityBadge visibility={row.visibility} /></span>
                </span>
                {canMove && <OrderButtons ids={ids} id={row.id} name={row.name} busy={moves.moving} focus={moves.focus}
                  onMove={move(row)} onAnnounce={moves.announce} />}
                {failed === row.id && <p className="error-copy">{text.homeOrderMoveFailed}</p>}
              </li>
            ))}
          </ol>
          <OrderAnnouncement message={moves.message} />
        </>}
      </div>
    </section>
  );
}

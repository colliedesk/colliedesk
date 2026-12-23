import { useState } from 'react';
import { formatBytes } from '../../../lib/format-bytes';
import { Dialog } from '../../../ui/dialog';
import { CheckIcon, CircleAlertIcon } from '../../../ui/icons';
import { billingMessages } from '../../settings/billing-messages';
import { priceFor } from '../../settings/plan-options';
import type { Interval, PlanCard } from '../../settings/plan-options';
import { useCheckout } from '../../settings/use-checkout';
import { historyMessages as m } from './history-messages';

// KeepWorkspaceDialog is the one step to the checkout: the plan is already chosen, and why it fits.
export function KeepWorkspaceDialog({ card, fit, note, storageBytes, onClose }: {
  card: PlanCard; fit: string;
  // note is the line under a price: what a yearly price saves, or the Founding places left.
  note: (price: PlanCard['prices'][number]) => string; storageBytes?: number; onClose: () => void;
}) {
  const [interval, setInterval] = useState<Interval>('monthly');
  const { start, starting, failed } = useCheckout({ returnTo: 'results' });
  const price = priceFor(card, interval);
  const busy = starting !== undefined;
  const why = [fit, storageBytes === undefined ? '' : m.dialog.files(formatBytes(storageBytes, 'down'), card.name, card.storage), ...card.includes.slice(2)].filter(Boolean);
  return <Dialog className="welcome-dialog keep-dialog" title={m.dialog.title} closeLabel={m.dialog.close} onClose={onClose} onSubmit={() => { if (!busy) start(price.plan); }}
    footer={<>
      <button type="submit" className="primary-action" autoFocus aria-busy={busy || undefined} aria-disabled={busy || undefined}>
        {busy ? <><span className="spinner" aria-hidden="true" />{billingMessages.openingCheckout}</> : failed ? m.tryAgain : m.dialog.pay}</button>
      <a href="/settings/billing" className="link-action">{m.plan.seeAll}</a>
    </>}>
    <div className="keep-plan">
      <h3>{card.name}</h3>
      {card.prices.length > 1 && <fieldset className="segmented" aria-label={billingMessages.billingInterval}>
        {(['monthly', 'yearly'] as const).map((value) => <label key={value}>
          <input type="radio" name="keep-interval" value={value} checked={interval === value} aria-disabled={busy || undefined} onChange={() => { if (!busy) setInterval(value); }} />
          <span>{value === 'monthly' ? billingMessages.monthly : billingMessages.yearlyTwoMonthsFree}</span></label>)}
      </fieldset>}
      <div className="plan-price"><p><strong>{price.amount}</strong><span>{price.per}</span></p><small>{note(price)}</small></div>
    </div>
    <ul className="keep-why">{why.map((line) => <li key={line}><CheckIcon /><span>{line}</span></li>)}</ul>
    <p>{billingMessages.payByCard}</p>
    {failed && <p role="alert" className="form-alert"><CircleAlertIcon /><span>{typeof failed === 'string' ? failed : billingMessages.checkoutFailed}</span></p>}
  </Dialog>;
}

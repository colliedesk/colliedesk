import { Fragment } from 'react';
import type { Billing } from '../../api/schemas';
import { formatDay } from '../../lib/format-date';
import { messages } from '../../messages';
import './purchase.css';
import { billingMessages } from './billing-messages';
import { gibOf } from './usage-format';

interface TrialLineProps {
  billing: Billing;
  timezone: string;
  // locksAtEnd is false while the end of the trial would lock nothing: a payment is being confirmed, or the operator
  // switched billing off.
  locksAtEnd: boolean;
  // canExport is true for someone who may export the workspace: only they are led to it.
  canExport: boolean;
}

// TrialLine opens the plan choice with the trial in one line: when it ends, the seats and the storage in use. Under it,
// for as long as the trial runs, what its end means: the lock, and that the data stays and can be taken out.
export function TrialLine({ billing, timezone, locksAtEnd, canExport }: TrialLineProps) {
  const when = formatDay(billing.trial_ends_at, timezone);
  const parts = [
    billing.plan === 'none' ? billingMessages.trialEndedLine(when) : billingMessages.trialEndsLine(when),
    billingMessages.agentsLine(billing.usage.agents + billing.usage.pending_invites, billing.limits.agents),
    billing.limits.storage_bytes === null ? undefined : billingMessages.storageLine(gibOf(billing.usage.storage_bytes), gibOf(billing.limits.storage_bytes)),
  ].filter(Boolean);
  return (
    <p className="billing-trial-line"><span><strong>{billingMessages.trialLabel}</strong></span>
      {parts.map((part) => <Fragment key={part}><span className="sep">·</span><span>{part}</span></Fragment>)}
      {billing.plan === 'trial' && locksAtEnd && <span className="billing-trial-end">{messages.trialLocks}
        {canExport && <>{' '}<a href="/settings/data#export-heading">{messages.exportHeading}</a>{`: ${messages.exportDescription}`}</>}</span>}</p>
  );
}

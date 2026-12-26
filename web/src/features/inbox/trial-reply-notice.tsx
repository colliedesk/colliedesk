import type { Generated } from '../../api/schemas';
import { formatWait } from '../../lib/format-wait';
import { useHolds } from '../../lib/permissions-context';
import { messages } from '../../messages';

// TrialReplyNotice says above the reply box why the trial would refuse a reply, in the server's words, and the
// ways out this person may take: verifying the sending domain (settingsHref), which does not lift the daily
// limit, and choosing a plan. Someone who may do neither is told whom to ask.
export function TrialReplyNotice({ refusal, settingsHref }: { refusal: Generated<'TrialReplyRefusal'>; settingsHref: string }) {
  const holds = useHolds();
  const limited = refusal.code === 'trial_outbound_limit';
  const ways = [
    !limited && holds('channels:update') && <a key="domain" className="link-action" href={settingsHref}>{messages.verifySendingDomain}</a>,
    holds('billing:manage') && <a key="plan" className="link-action" href="/settings/billing">{messages.choosePlan}</a>,
  ].filter(Boolean);
  return <p role="status" className="composer-notice for-reply"><span className="composer-notice-text">
    {limited && refusal.retry_after_seconds ? messages.trialRetryLimit(formatWait(refusal.retry_after_seconds)) : refusal.why}</span>{' '}
    {ways.length > 0 ? <>{ways[0]}{ways[1] && <>{' · '}{ways[1]}</>}</> : messages.trialAskAdmin}</p>;
}

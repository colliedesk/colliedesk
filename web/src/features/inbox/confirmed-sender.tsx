import type { Message } from '../../api/schemas';
import { formatDate, stampTitle, zoneSuffix } from '../../lib/format-date';

// ConfirmedSender marks a request sent from a help center's Submit a request form and confirmed from the email
// sent to its address (#290): the address is proven, a fact rather than a warning, so the badge is neutral. It says
// when the form was sent (the message is dated when the visitor confirmed it). From the presence chunk, so the first
// bundle carries none of these words.

const text = {
  label: 'Email confirmed (help center)',
  help: 'The sender opened a link sent to this address, so the address is theirs.',
  sent: 'Sent ',
};

export function ConfirmedSender({ email, timezone }: { email: NonNullable<Message['email']>; timezone: string }) {
  const submittedAt = email.submitted_at;
  return <>
    <span className="badge badge-confirmed" title={text.help}>{text.label}<span className="sr-only"> {text.help}</span></span>
    {submittedAt && <span>{text.sent}<time dateTime={submittedAt} title={stampTitle(submittedAt, timezone)}>{formatDate(submittedAt, timezone)}{zoneSuffix(submittedAt, timezone)}</time></span>}
  </>;
}

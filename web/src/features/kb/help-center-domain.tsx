import { useEffect, useRef, useState } from 'react';
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { z } from 'zod';
import { InvalidRequestError, request } from '../../api/client';
import type { RequestBody } from '../../api/client';
import type { Generated } from '../../api/schemas';
import { formatDate } from '../../lib/format-date';
import { messages } from '../../messages';
import { HelpTip } from '../../ui/help-tip';
import { addressCause, domainMessages } from './help-center-domain-messages';
import { keyOf, onHelpCenter, useHelpCenterTarget } from './help-center-target';
import { helpCentersKey } from './help-centers-api';
import { teamLink, teamRel } from './team-link';

const domainPath = '/api/v1/help-center/domain';
const date = z.string().datetime().nullable();
const recordSchema = z.object({
  type: z.enum(['CNAME', 'A', 'AAAA', 'TXT']), name: z.string(), value: z.string(), purpose: z.enum(['route_and_verify', 'route', 'verify']),
}) satisfies z.ZodType<Generated<'HelpCenterDomainRecord'>>;
const domainSchema = z.object({
  hostname: z.string().nullable(), status: z.enum(['none', 'pending', 'active']), records: z.array(recordSchema),
  created_at: date, verified_at: date, checked_at: date, check_error: z.string().nullable(), certificate_requested_at: date,
  failing_since: date, pending_reason: z.enum(['proof_lost', 'taken_over']).nullable(), awaiting_payment: z.boolean(),
  address_url: z.string().nullable(), address_checked_at: date, address_error: z.string().nullable(),
}) satisfies z.ZodType<Generated<'HelpCenterDomain'>>;

export type HelpCenterDomain = z.infer<typeof domainSchema>;
type DomainRecord = z.infer<typeof recordSchema>;

// Each call acts on the primary help center, or on the one helpCenterId names.
export const domainApi = {
  get: (helpCenterId?: string) => request(`${domainPath}${onHelpCenter(helpCenterId)}`, domainSchema),
  set: (hostname: string, helpCenterId?: string) => request(`${domainPath}${onHelpCenter(helpCenterId)}`, domainSchema,
    { method: 'PUT', body: JSON.stringify({ hostname } satisfies RequestBody<'putHelpCenterDomain'>) }),
  check: (helpCenterId?: string) => request(`${domainPath}/check${onHelpCenter(helpCenterId)}`, domainSchema, { method: 'POST' }),
  remove: (helpCenterId?: string) => request(`${domainPath}${onHelpCenter(helpCenterId)}`, domainSchema, { method: 'DELETE' }),
};

const failure = (error: unknown) => error instanceof InvalidRequestError ? error.message : messages.settingsActionFailed;
// An active domain stops serving when no check has proved it for this long (the server's release time).
const releaseAfterMs = 7 * 24 * 60 * 60 * 1000;

// After a press settles, the focus goes back to the pressed button when the browser dropped it while the button
// was disabled (never taken from where the person moved it), and what the press changed is brought into view.
function afterPress(button: HTMLElement | null, changed: HTMLElement | null) {
  if (!document.activeElement || document.activeElement === document.body) button?.focus({ preventScroll: true });
  changed?.scrollIntoView?.({ block: 'nearest' });
}

// HelpCenterDomainSection shows the help center's custom domain in its card: its state and whether its
// address really opens with the help center, the DNS records to set (each copyable), the last check and
// what it found. Admins set, check and remove it; every agent sees it. on is whether the help center is on: off,
// the domain answers a 404 like every address of it, whatever the last check found, so nothing links it.
export function HelpCenterDomainSection({ canManage, on, timezone }: { canManage: boolean; on: boolean; timezone: string }) {
  const client = useQueryClient();
  const target = useHelpCenterTarget();
  const domainKey = keyOf(['help-center-domain'], target);
  const current = useQuery({ queryKey: domainKey, queryFn: () => domainApi.get(target) });
  // The help center's address follows the domain, so its card (or, for another help center, the list
  // that shows its address) reads it again after every change.
  const applied = (saved: HelpCenterDomain) => {
    client.setQueryData(domainKey, saved);
    void (target ? client.invalidateQueries({ queryKey: helpCentersKey }) : client.invalidateQueries({ queryKey: ['help-center'], exact: true }));
  };
  const set = useMutation({ mutationFn: (name: string) => domainApi.set(name, target), onSuccess: applied });
  const check = useMutation({ mutationFn: () => domainApi.check(target), onSuccess: applied, onError: () => void current.refetch() });
  const remove = useMutation({ mutationFn: () => domainApi.remove(target), onSuccess: applied });
  const [hostname, setHostname] = useState('');
  useEffect(() => setHostname(current.data?.hostname ?? ''), [current.data?.hostname]);
  // Removing takes the help center off the domain at once, so it asks first; Cancel is the focused default.
  const [confirming, setConfirming] = useState(false);
  const removeButton = useRef<HTMLButtonElement>(null);
  const returnFocus = useRef(false);
  const cancelRemove = () => { returnFocus.current = true; setConfirming(false); };
  useEffect(() => {
    if (confirming || !returnFocus.current) return;
    returnFocus.current = false;
    removeButton.current?.focus();
  }, [confirming]);
  // What a check found sits in one block under the state; a Check now the person pressed brings it into view
  // once it is drawn, and a press that failed brings its reason, under the pressed row, into view. Nothing
  // moves on load or refetch. The effects follow each press's drawn state (submittedAt tells two presses apart).
  const outcome = useRef<HTMLDivElement>(null);
  const setAlert = useRef<HTMLParagraphElement>(null);
  const rowAlert = useRef<HTMLParagraphElement>(null);
  const saveButton = useRef<HTMLButtonElement>(null);
  const checkButton = useRef<HTMLButtonElement>(null);
  const [setStatus, setAt] = [set.status, set.submittedAt];
  const [checkStatus, checkAt] = [check.status, check.submittedAt];
  const [removeStatus, removeAt] = [remove.status, remove.submittedAt];
  useEffect(() => {
    if (setStatus === 'success' || setStatus === 'error') afterPress(saveButton.current, setStatus === 'error' ? setAlert.current : null);
  }, [setStatus, setAt]);
  useEffect(() => {
    if (checkStatus === 'success' || checkStatus === 'error') afterPress(checkButton.current, checkStatus === 'success' ? outcome.current : rowAlert.current);
  }, [checkStatus, checkAt]);
  useEffect(() => {
    if (removeStatus === 'error') afterPress(null, rowAlert.current);
  }, [removeStatus, removeAt]);

  if (current.isError) return <p role="alert" className="error-copy">{domainMessages.loadFailed}</p>;
  if (!current.data) return null;
  const domain = current.data;
  const rowError = check.error ?? remove.error;
  // The address check opened the domain and it did not show this help center: the state says what visitors
  // see there (the warning under it keeps the whole finding, with what to do).
  const addressFailed = on && domain.status === 'active' && !domain.awaiting_payment && domain.address_checked_at && domain.address_url ? domain.address_error : null;
  return <section className="stacked-form hc-section" aria-labelledby="help-center-domain-heading">
    <h3 id="help-center-domain-heading">{domainMessages.heading}</h3>
    <p className="muted-copy">{domainMessages.description} <HelpTip label={domainMessages.heading} text={domainMessages.descriptionTip} /></p>
    {domain.awaiting_payment && <p className="muted-copy">{domainMessages.trial} <HelpTip label={domainMessages.trialLabel} text={domainMessages.trialTip} /></p>}
    {domain.status !== 'active' && <>
      <p className="muted-copy"><strong>{domainMessages.cutoverHeading}</strong></p>
      <p className="muted-copy">{domainMessages.cutover}{' '}
        <HelpTip label={domainMessages.cutoverLabel} text={domainMessages.cutoverTip} link={{ href: domainMessages.cutoverGuide, label: domainMessages.learnMore }} /></p>
    </>}
    <div className="hc-domain-outcome" ref={outcome}>
      <p role="status" className="saved-state" data-on={on && domain.status === 'active' && !domain.awaiting_payment && !addressFailed ? 'true' : 'false'}>
        {domain.status === 'active' && domain.awaiting_payment && domain.hostname ? domainMessages.verifiedUnpaid(domain.hostname)
          : domain.status === 'active' && !on && domain.hostname ? domainMessages.verifiedOff(domain.hostname)
          : addressFailed ? addressCause(addressFailed) : domainMessages.state(domain.status, domain.hostname)}</p>
      {on && domain.status === 'active' && domain.address_checked_at && domain.address_url && (domain.address_error
        ? <p className="warning-note">{domain.address_error}</p>
        : <p className="muted-copy">{domain.address_url.startsWith('https://') && <>{domainMessages.httpsWorks} </>}
            <a href={teamLink(domain.address_url)} target="_blank" rel={teamRel}>{domain.address_url}</a> {domainMessages.addressOpens}</p>)}
      {domain.status === 'pending' && domain.pending_reason && domain.hostname && <p className="warning-note">{domainMessages.released(domain.pending_reason, domain.hostname)}</p>}
      {domain.status === 'active' && domain.failing_since && domain.hostname && <p className="warning-note">{domainMessages.failing(
        formatDate(domain.failing_since, timezone), formatDate(new Date(Date.parse(domain.failing_since) + releaseAfterMs).toISOString(), timezone), domain.hostname)}</p>}
      {domain.check_error && <p className={domain.status === 'active' ? 'warning-note' : 'muted-copy'}>{domainMessages.lastFinding(domain.check_error)}</p>}
      {domain.checked_at && <p className="muted-copy">{domainMessages.lastChecked(formatDate(domain.checked_at, timezone))}</p>}
      {domain.verified_at && <p className="muted-copy">{domainMessages.verified(formatDate(domain.verified_at, timezone))}</p>}
    </div>
    {domain.records.length > 0 && <div className="email-channel-dns">
      <p className="muted-copy">{domain.status === 'active' ? domainMessages.recordsKeep : domainMessages.recordsHelp}{' '}
        <HelpTip label={domainMessages.recordsLabel} text={domain.status === 'active' ? domainMessages.recordsKeepTip : domainMessages.recordsHelpTip} /></p>
      {domain.records.map((record) => <DnsRecord key={`${record.type} ${record.name}`} record={record} />)}
    </div>}
    {canManage
      ? <>
          <form className="form-row" onSubmit={(event) => { event.preventDefault(); if (!set.isPending) { check.reset(); remove.reset(); set.mutate(hostname.trim()); } }}>
            <label className="field"><span>{domainMessages.hostname}</span>
              <input value={hostname} maxLength={253} placeholder="help.example.com" autoComplete="off" spellCheck={false} required
                onChange={(event) => setHostname(event.target.value)} /></label>
            <button type="submit" className="primary-action" ref={saveButton} disabled={set.isPending}>{set.isPending ? domainMessages.saving : domainMessages.save}</button>
          </form>
          {set.error && <p role="alert" className="error-copy" ref={setAlert}>{failure(set.error)}</p>}
          {domain.status !== 'none' && !confirming && <span className="button-row">
            <button type="button" ref={checkButton} disabled={check.isPending} onClick={() => { set.reset(); remove.reset(); check.mutate(); }}>{check.isPending ? domainMessages.checking : domainMessages.checkNow}</button>
            <button type="button" className="danger-action" ref={removeButton} onClick={() => { set.reset(); check.reset(); remove.reset(); setConfirming(true); }}>{domainMessages.remove}</button>
          </span>}
          {rowError && <p role="alert" className="error-copy" ref={rowAlert}>{failure(rowError)}</p>}
          {confirming && domain.hostname && <div className="confirm-panel" role="group" aria-labelledby="remove-domain-question"
            onKeyDown={(event) => { if (event.key === 'Escape') cancelRemove(); }}>
            <p><strong id="remove-domain-question">{domainMessages.removeQuestion}</strong> {domainMessages.removeConsequence(domain.hostname)}</p>
            <span className="button-row">
              <button type="button" className="danger-action" onClick={() => { setConfirming(false); set.reset(); check.reset(); remove.mutate(); }}>{domainMessages.confirmRemove}</button>
              <button type="button" className="ghost" autoFocus onClick={cancelRemove}>{messages.cancel}</button>
            </span>
          </div>}
        </>
      : <p className="muted-copy">{domainMessages.adminsOnly}</p>}
  </section>;
}

function DnsRecord({ record }: { record: DomainRecord }) {
  const [copied, setCopied] = useState<'name' | 'value'>();
  const copy = (part: 'name' | 'value') => void navigator.clipboard.writeText(record[part]).then(() => setCopied(part));
  return <div className="copy-field" role="group" aria-label={domainMessages.record(record.type, record.purpose)}>
    <strong>{domainMessages.record(record.type, record.purpose)}</strong>
    <label className="invite-link"><span className="field-label">{domainMessages.recordName}</span><input readOnly value={record.name} /></label>
    <label className="invite-link"><span className="field-label">{domainMessages.recordValue}</span><input readOnly value={record.value} /></label>
    <span className="button-row">
      <button type="button" onClick={() => copy('name')} aria-label={domainMessages.copyName(record.type)}>{domainMessages.copyNameShort}</button>
      <button type="button" onClick={() => copy('value')} aria-label={domainMessages.copyValue(record.type)}>{domainMessages.copyValueShort}</button>
      {copied && <span role="status">{domainMessages.copied}</span>}
    </span>
  </div>;
}

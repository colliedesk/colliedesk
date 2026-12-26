import { useEffect, useId, useRef, useState } from 'react';
import type { FormEvent } from 'react';
import { useQueryClient } from '@tanstack/react-query';
import { api, InvalidRequestError } from '../../api/client';
import type { MigrationTool, OnboardingAnswers, SetupProgress } from '../../api/schemas';
import { setupPlanApi } from '../../api/setup-plan';
import { useCreateAction } from '../../api/use-create';
import { formatMonthDay } from '../../lib/format-date';
import { CheckCircleIcon, CircleAlertIcon, HandIcon } from '../../ui/icons';
import { Field } from '../../ui/dialog';
import { HelpTip } from '../../ui/help-tip';
import { billingMessages as b } from '../settings/billing-messages';
import { months, renewalMonth } from './renewal-month';
import { aboutMessages, moveMessages as m, planMessages as p } from './setup-plan-messages';
import '../settings/purchase.css';

type Failure = 'mail_unavailable' | 'rate_limited' | 'other';
const tools: MigrationTool[] = ['freshdesk', 'helpscout', 'zendesk', 'other'];

const fieldMessage = (error: unknown, field: string): string | undefined => {
  const fields = error instanceof InvalidRequestError ? (error.detail?.fields as Record<string, unknown> | undefined) : undefined;
  return typeof fields?.[field] === 'string' ? fields[field] : undefined;
};
// 429 rate_limited comes back as a refusal with its code; 503 (this server cannot send mail) as a bare failure.
const failureOf = (error: unknown): Failure => (error instanceof InvalidRequestError && error.detail?.code === 'rate_limited' ? 'rate_limited'
  : error instanceof Error && error.message === 'API 503' ? 'mail_unavailable' : 'other');

// The tool the form starts on: the help desk the team named, Freshdesk when it named none (or only an inbox).
const toolFrom = (answer: SetupProgress['answers']['current_tool']): MigrationTool =>
  answer === 'helpscout' || answer === 'zendesk' || answer === 'other' ? answer : 'freshdesk';

// The answers about the team that help plan a move; '' is no answer.
type TeamAnswers = Pick<OnboardingAnswers, 'tickets_per_month' | 'renewal_month' | 'pain'>;
const options = (labels: Record<string, string>) => <><option value="">{m.noAnswer}</option>
  {Object.entries(labels).map(([value, label]) => <option key={value} value={value}>{label}</option>)}</>;
const monthOptions = Object.fromEntries(months.map((name, index) => [String(index + 1), name]));

interface MoveMyDataProps {
  progress: Pick<SetupProgress, 'answers' | 'migration_request'>;
  // canRequest: the person holds billing:manage, which the request needs.
  canRequest: boolean;
  // canAnswer: the person holds workspace:update, which saving answers about the team needs.
  canAnswer: boolean;
  timezone: string;
  // open starts with the form open (the import step of a help desk Colliedesk moves for the team).
  open?: boolean;
}

// MoveMyData asks Colliedesk to move the team's data (POST /api/v1/billing/migration-request), from a card on the
// plan or the import step: the help desk (from the answers), its address or name, times that suit, and three
// optional answers about the team, saved first because the request carries them. The request is an email to support, not undone here; once sent the card says when, and the plan's import step does too.
export function MoveMyData({ progress, canRequest, canAnswer, timezone, open: startOpen = false }: MoveMyDataProps) {
  const client = useQueryClient();
  const [open, setOpen] = useState(startOpen);
  const [tool, setTool] = useState<MigrationTool>(() => toolFrom(progress.answers.current_tool));
  const [address, setAddress] = useState('');
  const [name, setName] = useState('');
  const [times, setTimes] = useState('');
  const [team, setTeam] = useState<TeamAnswers>(() => ({ tickets_per_month: progress.answers.tickets_per_month, renewal_month: progress.answers.renewal_month, pain: progress.answers.pain }));
  const [saving, setSaving] = useState(false);
  const [errors, setErrors] = useState<{ address?: string; name?: string; times?: string }>({});
  const [failure, setFailure] = useState<Failure>();
  const [sentTimes, setSentTimes] = useState<string>();
  const send = useCreateAction((input: Parameters<typeof api.requestMigration>[0], key: string) => api.requestMigration(input, key));
  const formID = useId();
  const opener = useRef<HTMLButtonElement>(null);
  const firstField = useRef<HTMLSelectElement>(null);
  const addressField = useRef<HTMLInputElement>(null);
  const nameField = useRef<HTMLInputElement>(null);
  const sentNote = useRef<HTMLDivElement>(null);
  const [focusOn, setFocusOn] = useState<'form' | 'opener' | 'sent'>();
  useEffect(() => {
    if (focusOn === 'form') firstField.current?.focus();
    else if (focusOn === 'opener') opener.current?.focus();
    else if (focusOn === 'sent') sentNote.current?.focus();
    setFocusOn(undefined);
  }, [focusOn]);
  const sending = send.pending || saving;
  const request = progress.migration_request;

  const submit = (event: FormEvent) => {
    event.preventDefault();
    if (sending) return;
    setFailure(undefined);
    if (tool === 'freshdesk' && address.trim() === '') { setErrors({ address: b.freshdeskAddressMissing }); addressField.current?.focus(); return; }
    if (tool === 'other' && name.trim() === '') { setErrors({ name: m.toolNameMissing }); nameField.current?.focus(); return; }
    setErrors({});
    const input = { tool, times: times.trim(), ...(tool === 'freshdesk' ? { freshdesk_address: address.trim() } : {}), ...(tool === 'other' ? { tool_name: name.trim() } : {}) };
    const changed = canAnswer ? Object.fromEntries((Object.keys(team) as (keyof TeamAnswers)[]).filter((key) => team[key] !== progress.answers[key]).map((key) => [key, team[key]])) : {};
    setSaving(true);
    (Object.keys(changed).length > 0 ? setupPlanApi.setAnswers(changed) : Promise.resolve()).finally(() => setSaving(false)).then(() => send.run(input)).then(() => {
      setSentTimes(times.trim());
      setOpen(false);
      setFocusOn('sent');
      return client.invalidateQueries({ queryKey: ['setup'] });
    }, (error: unknown) => {
      const refused = { address: fieldMessage(error, 'freshdesk_address'), name: fieldMessage(error, 'tool_name'), times: fieldMessage(error, 'times') };
      if (refused.address || refused.name || refused.times) setErrors(refused);
      else setFailure(failureOf(error));
    });
  };

  const heading = <div className="heading-with-tip"><h2>{m.title}</h2><HelpTip label={m.tipLabel} text={m.tip} /></div>;
  if (request) {
    const details = [m.tools[request.tool === 'other' && request.tool_name ? 'other' : request.tool], sentTimes].filter(Boolean).join(' · ');
    return <section className="move-data-card" aria-label={m.title}>{heading}
      <div className="sent-note" role="status" tabIndex={-1} ref={sentNote}><CheckCircleIcon /><div>
        <p>{p.requested(formatMonthDay(request.requested_at, timezone))}</p>
        <p className="move-data-lead" data-quiet="value">{request.tool === 'other' && request.tool_name ? [request.tool_name, sentTimes].filter(Boolean).join(' · ') : details}</p>
      </div></div>
    </section>;
  }
  return <section className="move-data-card" aria-label={m.title}>{heading}
    <p className="move-data-lead">{m.lead}</p>
    {!canRequest ? <p className="muted-copy">{m.noPermission}</p> : open ? <form id={formID} aria-label={m.title} onSubmit={submit} noValidate>
      <div className="field"><label className="field-label" htmlFor={`${formID}-tool`}>{m.helpDesk}</label>
        <select id={`${formID}-tool`} ref={firstField} value={tool} disabled={sending} onChange={(event) => { setTool(event.target.value as MigrationTool); setErrors({}); }}>
          {tools.map((item) => <option key={item} value={item}>{m.tools[item]}</option>)}
        </select></div>
      {tool === 'freshdesk' && <Field id={`${formID}-address`} label={b.freshdeskAddress} error={errors.address}>
        {(props) => <input {...props} ref={addressField} value={address} placeholder={b.freshdeskPlaceholder} readOnly={sending} autoComplete="off" onChange={(event) => setAddress(event.target.value)} />}</Field>}
      {tool === 'other' && <Field id={`${formID}-name`} label={m.toolName} error={errors.name}>
        {(props) => <input {...props} ref={nameField} value={name} maxLength={60} readOnly={sending} onChange={(event) => setName(event.target.value)} />}</Field>}
      <Field id={`${formID}-times`} label={b.migrationTimes} error={errors.times}>
        {(props) => <input {...props} value={times} placeholder={b.migrationTimesPlaceholder} readOnly={sending} onChange={(event) => setTimes(event.target.value)} />}</Field>
      {canAnswer && <>
        <div className="field"><label className="field-label" htmlFor={`${formID}-tickets`}>{m.tickets}</label>
          <select id={`${formID}-tickets`} value={team.tickets_per_month ?? ''} disabled={sending}
            onChange={(event) => setTeam({ ...team, tickets_per_month: (event.target.value || null) as TeamAnswers['tickets_per_month'] })}>{options(aboutMessages.tickets)}</select></div>
        <div className="field"><label className="field-label" htmlFor={`${formID}-renewal`}>{m.renewal}</label>
          <select id={`${formID}-renewal`} value={team.renewal_month ? String(Number(team.renewal_month.slice(5, 7))) : ''} disabled={sending}
            onChange={(event) => setTeam({ ...team, renewal_month: event.target.value ? renewalMonth(Number(event.target.value), timezone) : null })}>{options(monthOptions)}</select></div>
        <div className="field"><label className="field-label" htmlFor={`${formID}-pain`}>{m.pain}</label>
          <select id={`${formID}-pain`} value={team.pain ?? ''} disabled={sending}
            onChange={(event) => setTeam({ ...team, pain: (event.target.value || null) as TeamAnswers['pain'] })}>{options(aboutMessages.pains)}</select></div>
      </>}
      <p className="move-data-lead" data-quiet="consequence">{m.consequence}</p>
      {failure && <p role="alert" className="form-alert"><CircleAlertIcon /><span>
        {failure === 'rate_limited' ? m.rateLimited : <>{failure === 'mail_unavailable' ? m.mailUnavailableBefore : `${b.migrationFailed} `}<a href={`mailto:${b.supportEmail}`}>{b.supportEmail}</a>{m.mailUnavailableAfter}</>}
      </span></p>}
      <div className="button-row">
        <button type="submit" className="primary-action" aria-busy={sending || undefined} disabled={sending}>
          {sending ? <><span className="spinner" aria-hidden="true" />{b.migrationSending}</> : failure === 'other' ? b.migrationRetry : b.migrationSend}</button>
        {!startOpen && <button type="button" className="link-button" disabled={sending} onClick={() => { setOpen(false); setFailure(undefined); setFocusOn('opener'); }}>{m.cancel}</button>}
      </div>
    </form> : <div className="button-row"><button type="button" ref={opener} aria-expanded={false} onClick={() => { setOpen(true); setFocusOn('form'); }}><HandIcon />{m.open}</button></div>}
  </section>;
}

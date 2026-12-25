import { useEffect, useRef, useState } from 'react';
import type { FormEvent, ReactNode } from 'react';
import { useQuery, useQueryClient } from '@tanstack/react-query';
import { api } from '../../../api/client';
import type { HistoryUpdate, ResultsHistory } from '../../../api/results-history';
import { useCreateMutation } from '../../../api/use-create';
import { formatMonthDay } from '../../../lib/format-date';
import { zonedDay } from '../../../lib/zoned-day';
import { DoneMark } from '../../../ui/done-mark';
import { HandIcon, MinusIcon } from '../../../ui/icons';
import { billingMessages } from '../../settings/billing-messages';
import { MigrationDialog } from '../../settings/migration-dialog';
import { historyMessages as m } from './history-messages';
import { useHistoryUpdate } from './use-history-update';

type Step = ResultsHistory['switch']['steps'][number];
type Key = Step['key'];

export interface SwitchAccess {
  share: boolean; import: boolean; knowledge: boolean; team: boolean; helpCenter: boolean; channels: boolean; billing: boolean;
}

const dayMs = 24 * 60 * 60 * 1000;
// A renewal date is a calendar date: it never moves with a timezone.
const atUTC = (date: string) => `${date}T00:00:00Z`;
const calendarDay = (date: string, now: Date) => formatMonthDay(atUTC(date), 'UTC', now);
const weekBefore = (date: string) => new Date(Date.parse(atUTC(date)) - 7 * dayMs).toISOString().slice(0, 10);
const monthName = (month: string) => new Intl.DateTimeFormat('en', { month: 'long', timeZone: 'UTC' }).format(new Date(`${month}-01T00:00:00Z`));

// Article drafts come from an import: before it there is nothing to publish.
const shownSteps = (steps: Step[]): Step[] => {
  const imported = steps.some((step) => step.key === 'import' && step.status === 'done');
  return imported ? steps : steps.map((step) => (step.key === 'answers' && step.status === 'todo' ? { ...step, status: 'skipped' } : step));
};
// switchDone is true once every step is done or left out: judged once, when the view opens.
export const switchDone = (steps: Step[]) => shownSteps(steps).every((step) => step.status === 'done' || step.status === 'skipped');

// The Colliedesk team moves a Founding workspace: send the address, or book a call.
function FoundingTeam({ source, canBill, timezone }: { source: string; canBill: boolean; timezone: string }) {
  const client = useQueryClient();
  const billing = useQuery({ queryKey: ['billing'], queryFn: api.billing, enabled: canBill });
  const request = useCreateMutation({ create: api.requestMigration, onSuccess: () => client.invalidateQueries({ queryKey: ['billing'] }) });
  const [asking, setAsking] = useState(false);
  const requested = billing.data?.migration_requested_at;
  return <div className="history-team">
    <p className="plan-line"><HandIcon /><span>{m.team.moves(source)}</span></p>
    <div className="history-acts">
      {canBill && billing.data && (requested ? <span className="results-muted">{m.team.requested(formatMonthDay(requested, timezone))}</span>
        : <button type="button" className="link-button" aria-haspopup="dialog" onClick={() => setAsking(true)}>{m.team.send(source)}</button>)}
      <a href={billingMessages.surveyCallUrl} target="_blank" rel="noopener noreferrer" className="button">{m.team.call}</a>
    </div>
    {asking && <MigrationDialog plan="founding" selfServe={false} onSend={(input) => request.mutateAsync(input)} onDismiss={() => setAsking(false)} />}
  </div>;
}

export function HistorySwitch({ history, access, collapsed, founding, emails, timezone, workspaceTimezone, renewalMonth, focusHeading }: {
  history: ResultsHistory; access: SwitchAccess;
  // collapsed: every step was done when the view opened, so the list is folded away.
  collapsed: boolean;
  founding: boolean;
  // emails: this server can send the renewal reminder.
  emails: boolean; timezone: string; workspaceTimezone: string;
  // renewalMonth is the month the team named in setup ("2027-03"), a hint for the date.
  renewalMonth?: string | null;
  // focusHeading: the payment was just confirmed, and the list is the next thing to do.
  focusHeading: boolean;
}) {
  const update = useHistoryUpdate();
  const [editingDate, setEditingDate] = useState(false);
  const [date, setDate] = useState('');
  const [dateError, setDateError] = useState(false);
  const [failed, setFailed] = useState<Key>();
  const heading = useRef<HTMLHeadingElement>(null);
  useEffect(() => { if (focusHeading) heading.current?.focus(); }, [focusHeading]);
  // Where the focus goes once that control is on screen: the control that took the pressed one's place.
  const focusNext = useRef<string | undefined>(undefined);
  const focusable = (name: string) => (node: HTMLElement | null) => {
    if (!node || focusNext.current !== name) return;
    focusNext.current = undefined;
    node.focus();
  };

  const source = history.source_name;
  const oldDesk = source ?? m.steps.oldDesk;
  const steps = shownSteps(history.switch.steps);
  const skipped = steps.filter((step) => step.status === 'skipped').length;
  const done = steps.filter((step) => step.status === 'done').length;
  const allDone = done + skipped === steps.length;
  const imported = steps.some((step) => step.key === 'import' && step.status === 'done');
  const primary = steps.find((step) => step.status === 'todo' && action(step) !== null)?.key;
  const { renews_on: renews, cancelled_at: cancelledAt } = history.switch;
  const now = new Date();
  const today = zonedDay(now.toISOString(), workspaceTimezone);

  const save = (step: Key, change: HistoryUpdate, focus: string, then?: () => void) => {
    if (update.isPending) return;
    setFailed(undefined);
    focusNext.current = focus;
    update.mutate(change, { onSuccess: then, onError: () => { focusNext.current = undefined; setFailed(step); } });
  };

  // action is the one link a step offers to the page where it is done, or null.
  function action(step: Step): { label: string } | null {
    const { key, status, url } = step;
    if (!url || status === 'skipped') return null;
    if (key === 'import') return access.import ? { label: status === 'done' ? m.steps.openReport : m.steps.openImport } : null;
    if (key === 'answers') return access.knowledge && status === 'todo' ? { label: step.count ? m.steps.reviewDrafts : m.openGaps } : null;
    if (key === 'invite') return access.team && status === 'todo' ? { label: m.steps.invitePeople } : null;
    if (key === 'domain') return access.helpCenter && status !== 'done' ? { label: status === 'running' ? m.steps.openHelpCenter : m.steps.setDomain } : null;
    if (key === 'email' && status !== 'done') {
      // The server sends the person to Data while the import still has replies to bring.
      if (url === '/settings/data') return access.import ? { label: m.steps.openData } : null;
      return access.channels ? { label: m.steps.openChannels } : null;
    }
    return null;
  }

  function sentence(step: Step): string {
    const s = m.steps;
    const { key, status, detail } = step;
    if (status === 'skipped') {
      if (detail === 'skipped_by_team') return s.skippedByTeam;
      if (!imported) return s.afterImport;
      return detail === 'too_few' ? s.tooFew : s.noOffer;
    }
    if (key === 'import') {
      if (status === 'done') return s.imported(history.window ? formatMonthDay(history.window.to, timezone) : null);
      if (!access.import) return s.adminImports;
      return detail === 'import_failed' ? s.importFailed : s.importTodo;
    }
    if (key === 'answers') {
      if (status === 'done') return s.noDrafts;
      if (status === 'running') return s.drafting;
      return step.count ? s.drafts(step.count, access.share) : s.draftsOffered;
    }
    if (key === 'invite') return status === 'done' ? s.joined : access.share && access.team ? s.inviteTodo : s.inviteAdmin;
    if (key === 'domain') {
      if (status === 'done') return s.domainDone;
      if (status === 'running') return s.waitingDNS;
      if (!access.share || !access.helpCenter) return s.domainAdmin;
      return source === 'Freshdesk' ? s.domainFreshdesk : s.domainOther;
    }
    if (status === 'done') return s.emailDone;
    if (status === 'running') return s.emailRunning(oldDesk);
    if (step.url === '/settings/data') return s.emailFinal(oldDesk);
    return access.share && access.channels ? s.emailTodo : s.emailAdmin;
  }

  const submitDate = (event: FormEvent) => {
    event.preventDefault();
    const wrong = date === '' || date < today;
    setDateError(wrong);
    if (!wrong) save('cancel', { old_desk_renews_on: date }, 'cancel:change', () => { setEditingDate(false); setDate(''); });
  };

  // The last step is the only one the workspace cannot show: the team says when the old help desk renews, and
  // that it cancelled it.
  function cancel(step: Step): { text: ReactNode; form?: ReactNode; acts: ReactNode } {
    const c = m.cancel;
    const skip = <button type="button" className="link-button" ref={focusable('cancel:skip')} onClick={() => save('cancel', { switch_step: { key: 'cancel', skipped: true } }, 'cancel:undo')}>{m.steps.skip}</button>;
    const undo = (change: HistoryUpdate, focus: string) => <button type="button" className="link-button" ref={focusable('cancel:undo')} onClick={() => save('cancel', change, focus)}>{m.steps.undo}</button>;
    if (step.status === 'done') {
      return { text: cancelledAt ? c.cancelled(formatMonthDay(cancelledAt, timezone)) : null, acts: access.share && undo({ old_desk_cancelled: false }, 'cancel:done') };
    }
    if (step.status === 'skipped') return { text: m.steps.skippedByTeam, acts: access.share && undo({ switch_step: { key: 'cancel', skipped: false } }, 'cancel:skip') };
    const past = renews !== null && renews < today;
    let text: ReactNode;
    if (renews === null) text = !access.share ? c.adminDate : emails ? c.weEmail : c.noEmail;
    else if (past) text = c.renewed(calendarDay(renews, now));
    else if (!access.share) text = c.renewsPlain(calendarDay(renews, now));
    else if (!emails) text = c.renewsNoEmail(calendarDay(renews, now));
    else if (weekBefore(renews) <= today) text = c.renewsSoon(calendarDay(renews, now));
    else text = c.renews(calendarDay(renews, now), calendarDay(weekBefore(renews), now));
    if (!access.share) return { text, acts: null };
    const asking = renews === null || past || editingDate;
    const closeForm = () => { focusNext.current = 'cancel:change'; setEditingDate(false); setDateError(false); setFailed(undefined); };
    const form = asking && <form className="history-form" noValidate onSubmit={submitDate} onKeyDown={(event) => { if (editingDate && event.key === 'Escape') closeForm(); }}>
      <label htmlFor="history-renews">{c.label(source)}</label>
      <div className="history-form-row">
        <input id="history-renews" type="date" min={today} ref={focusable('cancel:date')} value={date} aria-invalid={dateError || undefined} aria-describedby={dateError ? 'renews-error' : undefined}
          onChange={(event) => { setDate(event.target.value); setDateError(false); }} />
        <button type="submit">{update.isPending ? c.saving : c.save}</button>
        {editingDate && <button type="button" className="link-button" onClick={closeForm}>{c.cancel}</button>}
      </div>
      {dateError && <span className="error-copy" id="renews-error" role="alert">{c.pickLater}</span>}
      {renews === null && renewalMonth && <p className="results-muted">{c.hint(monthName(renewalMonth))}</p>}
    </form>;
    return { text, form, acts: <>
      {renews === null && skip}
      {renews !== null && !asking && <>
        <button type="button" className="link-button" ref={focusable('cancel:change')} onClick={() => { focusNext.current = 'cancel:date'; setDate(renews); setEditingDate(true); }}>{c.change}</button>
        <button type="button" className="link-button" onClick={() => save('cancel', { old_desk_renews_on: null }, 'cancel:date', () => setDate(''))}>{c.clear}</button>
      </>}
      <button type="button" ref={focusable('cancel:done')} onClick={() => save('cancel', { old_desk_cancelled: true }, 'cancel:undo')}>{c.confirm(source)}</button>
    </> };
  }

  function row(step: Step) {
    const { key, status } = step;
    const link = action(step);
    let body: { text: ReactNode; form?: ReactNode; acts: ReactNode };
    if (key === 'cancel') body = cancel(step);
    else {
      const skippable = key === 'answers' || key === 'invite' || key === 'domain';
      const canSkip = access.share && skippable && (status === 'todo' || (key === 'domain' && status === 'running'));
      const canUndo = access.share && skippable && step.detail === 'skipped_by_team';
      body = { text: sentence(step), acts: (canSkip || canUndo || link) && <>
        {canSkip && <button type="button" className="link-button" ref={focusable(`${key}:skip`)} onClick={() => save(key, { switch_step: { key, skipped: true } }, `${key}:undo`)}>{m.steps.skip}</button>}
        {canUndo && <button type="button" className="link-button" ref={focusable(`${key}:undo`)} onClick={() => save(key, { switch_step: { key, skipped: false } }, `${key}:skip`)}>{m.steps.undo}</button>}
        {link && <a href={step.url!} className={status === 'done' ? 'history-link' : key === primary ? 'button primary-action' : 'button'}>{link.label}</a>}
      </> };
    }
    const title = key === 'cancel' ? m.steps.titles.cancel(source) : m.steps.titles[key];
    return <li key={key} data-status={status}>
      <span className="history-mark" aria-hidden="true">{status === 'done' ? <DoneMark /> : status === 'skipped' ? <MinusIcon /> : null}</span>
      <div className="history-step">
        <h3>{(status === 'done' || status === 'skipped') && <span className="sr-only">{status === 'done' ? m.steps.doneWord : m.steps.skippedWord}</span>}{title}</h3>
        {body.text && <p>{body.text}</p>}
        {body.form}
        {failed === key && <p role="alert" className="error-copy">{m.steps.failed}</p>}
      </div>
      {body.acts && <div className="history-acts">{body.acts}</div>}
    </li>;
  }

  const list = <ol className="history-steps">{steps.map(row)}</ol>;
  return <section className="results-card history-card" aria-labelledby="history-switch">
    <div className="history-head">
      <header><h2 id="history-switch" ref={heading} tabIndex={-1}>{allDone ? m.steps.switched(oldDesk) : m.steps.heading(oldDesk)}</h2>
        {!collapsed && <span className="results-muted" role="status">{m.steps.done(done, steps.length - skipped)}</span>}</header>
      {!collapsed && <p className="history-about">{m.steps.stays(source)}</p>}
    </div>
    {founding && !collapsed && <FoundingTeam source={oldDesk} canBill={access.billing} timezone={timezone} />}
    {collapsed ? <details className="history-steps-done"><summary>{m.steps.show(steps.length)}</summary>{list}</details> : list}
  </section>;
}

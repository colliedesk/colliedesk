import { useCallback, useEffect, useState } from 'react';
import { ApiError, api } from './api';
import type { ActivationReport, LifecycleEmail, TrialWorkspace } from './api';
import type { ConsoleData } from './app';
import { when } from './copy';
import { ConsoleDialog } from './dialog';
import { href, navigate } from './router';
import { m } from './messages';
import { pm } from './page-messages';

const ranges = [8, 12, 26] as const;
const shownAtFirst = 50;
const day = 24 * 3600 * 1000;

// The Monday (UTC) weeks ago, as the activation report counts sign-up weeks.
function weeksAgo(weeks: number, now = new Date()): string {
  const start = new Date(Date.UTC(now.getUTCFullYear(), now.getUTCMonth(), now.getUTCDate()) - weeks * 7 * day);
  start.setUTCDate(start.getUTCDate() - ((start.getUTCDay() + 6) % 7));
  return start.toISOString().slice(0, 10);
}
const hours = (value: number) => { const d = Math.floor(value / 24); const h = Math.round(value % 24); return d > 0 ? pm.trialsDaysHours(d, h) : pm.trialsHours(h); };

// Trials is the console's view of cloud sign-ups (#242): activation by sign-up week (internal sign-ups left out), the
// help center check drafts (E3) that wait for an operator and are never sent alone, and the workspaces in a trial
// with the emails each was sent and a pause of 48 hours.
export function Trials({ data }: { data: ConsoleData }) {
  const [range, setRange] = useState<(typeof ranges)[number]>(8);
  const [report, setReport] = useState<ActivationReport | null>(null);
  const [drafts, setDrafts] = useState<LifecycleEmail[] | null>(null);
  const [trials, setTrials] = useState<TrialWorkspace[] | null>(null);
  const [all, setAll] = useState(false);
  const [open, setOpen] = useState<LifecycleEmail | null>(null);
  const [said, setSaid] = useState('');
  const [failed, setFailed] = useState('');
  const [busy, setBusy] = useState<string>();
  const loadLists = useCallback(() => {
    void api.lifecycleEmails('drafted').then((answer) => setDrafts(answer.items), () => setDrafts([]));
    void api.trials().then((answer) => setTrials(answer.items), () => setTrials([]));
  }, []);
  useEffect(loadLists, [loadLists]);
  useEffect(() => { setReport(null); void api.activation(weeksAgo(range)).then(setReport, () => setReport({ from: '', to: '', weeks: [] })); }, [range]);
  const feature = data.config.features?.find((item) => item.switch_key === 'features.trial_emails');
  const sender = data.config.settings.find((item) => item.key === 'lifecycle.from');
  const pause = (trial: TrialWorkspace) => {
    setBusy(trial.workspace_id);
    setFailed('');
    (trial.paused_until ? api.resumeTrial(trial.workspace_id) : api.pauseTrial(trial.workspace_id))
      .then(loadLists, (problem: unknown) => setFailed(problem instanceof ApiError ? problem.message : m.nothingSaved)).finally(() => setBusy(undefined));
  };
  const shown = trials && (all ? trials : trials.slice(0, shownAtFirst));
  return <div className="ops-page-inner">
    <header className="page-head"><div><h1 id="page-title">{pm.trialsTitle}</h1><p>{pm.trialsLead}</p></div></header>
    {feature && !feature.enabled && <div className="warning-note"><p>{pm.trialsOff}{' '}
      <a className="link-action" href={href('/config/features')} onClick={(event) => { event.preventDefault(); navigate('/config/features'); }}>{pm.trialsFeatures}</a>.</p></div>}
    {sender && !(sender.value || sender.default) && <div className="warning-note"><p>{pm.trialsNoSender}</p></div>}
    <p className="sr-only" role="status">{said}</p>
    {failed && <p className="error-copy" role="alert">{failed}</p>}

    <section className="settings-card" aria-labelledby="trials-activation">
      <div className="section-heading"><h2 id="trials-activation">{pm.trialsActivation}</h2><p>{pm.trialsActivationLead}</p></div>
      <div className="settings-body">
        <div className="field"><label className="field-label" htmlFor="trials-range">{pm.trialsRange}</label>
          <select id="trials-range" value={range} onChange={(event) => setRange(Number(event.target.value) as (typeof ranges)[number])}>
            {ranges.map((weeks) => <option key={weeks} value={weeks}>{pm.trialsLastWeeks(weeks)}</option>)}
          </select></div>
        {!report ? <div className="skeleton" aria-busy="true" /> : report.weeks.every((week) => week.signups === 0) ? <p className="empty">{pm.trialsNoSignups}</p>
          : <div className="ops-table-wrap"><table className="ops-table">
            <thead><tr><th scope="col">{pm.trialsWeekOf}</th><th scope="col">{pm.trialsSignups}</th><th scope="col">{pm.trialsActivated}</th><th scope="col">{pm.trialsRate}</th><th scope="col">{pm.trialsMedian}</th></tr></thead>
            <tbody>{report.weeks.map((week) => {
              const running = Date.parse(week.week_start) + 14 * day > Date.now();
              return <tr key={week.week_start}><td data-label={pm.trialsWeekOf}>{week.week_start}</td><td data-label={pm.trialsSignups}>{week.signups}</td>
                <td data-label={pm.trialsActivated}>{week.activated_within_7_days}</td>
                <td data-label={pm.trialsRate}><span>{running ? <>— <span className="help">{pm.trialsInProgress}</span></> : week.share_within_7_days === null ? '—' : `${Math.round(week.share_within_7_days * 100)}%`}</span></td>
                <td data-label={pm.trialsMedian}>{week.median_hours_to_activation === null ? '—' : hours(week.median_hours_to_activation)}</td></tr>;
            })}</tbody></table></div>}
      </div>
    </section>

    <section className="settings-card" aria-labelledby="trials-drafts">
      <div className="section-heading"><h2 id="trials-drafts">{pm.trialsDrafts}</h2><p>{pm.trialsDraftsLead}</p></div>
      <div className="settings-body">{!drafts ? <div className="skeleton" aria-busy="true" /> : drafts.length === 0 ? <p className="empty">{pm.trialsNoDrafts}</p>
        : <div className="ops-table-wrap"><table className="ops-table">
          <thead><tr><th scope="col">{pm.trialsWorkspace}</th><th scope="col">{pm.trialsTo}</th><th scope="col">{pm.trialsDrafted}</th><th scope="col"><span className="sr-only">{pm.review}</span></th></tr></thead>
          <tbody>{drafts.map((draft) => <tr key={`${draft.workspace_id}-${draft.key}`}><td data-label={pm.trialsWorkspace} title={draft.workspace_name}>{draft.workspace_name}</td>
            <td data-label={pm.trialsTo}>{draft.to_name || draft.to_email || '—'}</td>
            <td data-label={pm.trialsDrafted}>{when(draft.created_at)}</td>
            <td><button type="button" onClick={() => setOpen(draft)}>{pm.review}</button></td></tr>)}</tbody></table></div>}
      </div>
    </section>

    <section className="settings-card" aria-labelledby="trials-list">
      <div className="section-heading"><h2 id="trials-list">{pm.trialsInTrial}</h2></div>
      <div className="settings-body">{!shown ? <div className="skeleton" aria-busy="true" /> : shown.length === 0 ? <p className="empty">{pm.trialsNone}</p> : <>
        <div className="ops-table-wrap"><table className="ops-table">
          <thead><tr><th scope="col">{pm.trialsWorkspace}</th><th scope="col">{pm.trialsSignedUp}</th><th scope="col">{pm.trialsEnds}</th><th scope="col">{pm.trialsActivatedShort}</th>
            <th scope="col">{pm.trialsEmails}</th><th scope="col"><span className="sr-only">{pm.trialsPause}</span></th></tr></thead>
          <tbody>{shown.map((trial) => {
            const paused = trial.paused_until && Date.parse(trial.paused_until) > Date.now() ? trial.paused_until : null;
            return <tr key={trial.workspace_id}><td data-label={pm.trialsWorkspace} title={trial.name}>{trial.name}{trial.internal && <> <span className="badge">{pm.trialsInternal}</span></>}</td>
              <td data-label={pm.trialsSignedUp}>{when(trial.signed_up_at)}</td><td data-label={pm.trialsEnds}>{trial.trial_ends_at ? when(trial.trial_ends_at) : '—'}</td>
              <td data-label={pm.trialsActivatedShort}>{trial.activated_at ? <><span className="dot" data-tone="ok" aria-hidden="true" />{pm.trialsYes}</> : pm.trialsNotYet}</td>
              <td data-label={pm.trialsEmails}><code>{trial.emails.filter((email) => email.status === 'sent').map((email) => email.key).join(' ') || '—'}</code>
                {paused && <> <span className="badge" data-tone="warn">{pm.trialsPausedUntil(when(paused))}</span></>}</td>
              <td><button type="button" disabled={busy === trial.workspace_id} onClick={() => pause({ ...trial, paused_until: paused })}>{paused ? pm.trialsResume : pm.trialsPause}</button></td></tr>;
          })}</tbody></table></div>
        {!all && trials.length > shownAtFirst && <div className="button-row"><button type="button" onClick={() => setAll(true)}>{pm.trialsShowMore}</button></div>}
      </>}</div>
    </section>
    {open && <Review draft={open} onClose={() => setOpen(null)} onDone={(words) => { setOpen(null); setSaid(words); loadLists(); }} />}
  </div>;
}

// Review is one help center check draft: its subject and body, editable, then Send (it emails the customer now),
// Discard (asked once more) or Not now.
function Review({ draft, onClose, onDone }: { draft: LifecycleEmail; onClose: () => void; onDone: (said: string) => void }) {
  const [subject, setSubject] = useState(draft.subject ?? '');
  const [body, setBody] = useState(draft.body ?? '');
  const [discarding, setDiscarding] = useState(false);
  // One key per review and per edit: a double press, or Try again after a lost answer, never sends twice; a changed
  // subject or body is a new send.
  const [opened] = useState(() => `review-${Date.now().toString(36)}-${Math.random().toString(36).slice(2, 8)}`);
  const [edits, setEdits] = useState(0);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState('');
  // A send the relay refused for good comes back 200 as rejected: the dialog says so instead of closing. 409 is a draft
  // sent already, or one this workspace may not get any more (paid, or its recipient turned the emails off).
  const run = (action: () => Promise<{ status?: string } | unknown>, said: string) => {
    setBusy(true);
    setError('');
    action().then((answer) => { if ((answer as { status?: string } | undefined)?.status === 'rejected') setError(pm.trialsRejected); else onDone(said); },
      (problem: unknown) => setError(problem instanceof ApiError
        ? (problem.code === 'not_sendable' ? pm.trialsNotSendable : problem.status === 409 ? pm.trialsAlreadySent : problem.message) : m.nothingSaved)).finally(() => setBusy(false));
  };
  return <ConsoleDialog title={pm.trialsReviewTitle(draft.workspace_name)} onClose={onClose} closeLabel={pm.notNow}
    onSubmit={() => { if (!discarding) run(() => api.sendLifecycleEmail(draft, { subject, body }, `${opened}-send-${edits}`), pm.trialsSent(draft.to_email ?? draft.workspace_name)); }}
    footer={discarding ? <>
      <button type="button" onClick={() => setDiscarding(false)}>{pm.trialsKeep}</button>
      <button type="button" className="danger-action" disabled={busy} onClick={() => run(() => api.discardLifecycleEmail(draft, `${opened}-discard`), pm.trialsDiscarded)}>{pm.trialsDiscard}</button>
    </> : <>
      <button type="button" className="danger-action" disabled={busy} onClick={() => setDiscarding(true)}>{pm.trialsDiscardDraft}</button>
      <button type="button" className="link-button" onClick={onClose}>{pm.notNow}</button>
      <button type="submit" className="primary-action" disabled={busy || !subject.trim() || !body.trim()}>{pm.trialsSend}</button>
    </>}>
    {discarding ? <p>{pm.trialsDiscardAsk}</p> : <>
      {draft.to_email && <p>{pm.trialsTo}: {draft.to_name ? `${draft.to_name} <${draft.to_email}>` : draft.to_email}</p>}
      <div className="field"><label className="field-label" htmlFor="draft-subject">{pm.trialsSubject}</label>
        <input id="draft-subject" value={subject} onChange={(event) => { setSubject(event.target.value); setEdits((n) => n + 1); }} /></div>
      <div className="field"><label className="field-label" htmlFor="draft-body">{pm.trialsBody}</label>
        <textarea id="draft-body" rows={14} value={body} onChange={(event) => { setBody(event.target.value); setEdits((n) => n + 1); }} /></div>
      <p className="help" data-quiet="consequence">{pm.trialsConsequence}</p>
    </>}
    {error && <p className="error-copy" role="alert">{error}</p>}
  </ConsoleDialog>;
}

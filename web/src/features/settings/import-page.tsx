import { lazy, Suspense, useId, useRef, useState } from 'react';
import type { FormEvent, ReactNode } from 'react';
import { MoveSteps } from '../onboarding/move-steps';
import type { ImportJob, ImportPreview, ImportReport, UndoReport } from '../../api/imports';
import { reportDownloadPath } from '../../api/imports';
import { formatDate } from '../../lib/format-date';
import { formatWait } from '../../lib/format-wait';
import { HelpTip } from '../../ui/help-tip';
import { estimateRange } from './import-estimate';
import { ImportFieldsPreview, ImportFieldsReport } from './import-fields';
import { ImportGroupsPreview, ImportGroupsReport } from './import-groups';
import { groupImportMessages } from './import-groups-messages';
import { fieldImportMessages } from './import-fields-messages';
import { ImportHelpCenters } from './import-help-centers';
import { ImportLinksSummary } from './import-links';
import { importMessages as m } from './import-messages';
import { Heading, KeyForm, Ledger, ReportLedger, UndoButton } from './import-parts';
import { ImportSteps } from './import-steps';
import { onlyArchiveRefused } from './import-verdict';
import { Sync } from './import-sync';
import type { SyncProps, SwitchMail } from './import-sync';
import './settings-v2.css';

const defaultRecentDays = 90;

// The Search Console section is rarely shown and loads on its own, so the first bundle does not carry it.
const ImportSearchConsoleSummary = lazy(() => import('./import-search-console'));
const ImportPortalHomeSummary = lazy(() => import('./import-portal-home'));

export interface ImportPageProps {
  isAdmin: boolean;
  // showBilling keeps Plan and billing in the settings menu on the hosted cloud.
  showBilling?: boolean;
  // job is the import this page is about: the one running or waiting, else the newest.
  job?: ImportJob;
  // report is the job's report (interim while only the recent tickets are in).
  report?: ImportReport;
  // undoReport is what an undo job removed.
  undoReport?: UndoReport;
  history: ImportJob[];
  // peopleSection lists the Freshdesk agents of the account, once it was read.
  peopleSection?: ReactNode;
  // planLines say what the plan gives the import (ImportPlanLines), above it, for an admin.
  planLines?: ReactNode;
  // backtest is the AI backtest's line under a finished import's ledger; nothing without it.
  backtest?: ReactNode;
  timezone: string;
  loadFailed?: boolean;
  // error is the answer of the last action that failed.
  error?: string;
  busy?: boolean;
  // connecting shows the form even when a job ended, for a new import.
  connecting?: boolean;
  // connectDomain fills the form's address, for Sync again of an account whose sync stopped.
  connectDomain?: string;
  // switchMail is what the email channels say, for the I have switched question of an import kept in sync.
  switchMail?: SwitchMail;
  // oldHelpCenterDomain is the old help center's own domain, only when one was typed; keepInSync keeps the
  // workspace in sync with Freshdesk after the import, until the team switches.
  onPreview: (domain: string, apiKey: string, oldHelpCenterDomain: string | undefined, keepInSync: boolean) => void;
  onStart: (id: string) => void;
  onCancel: (id: string) => void;
  onSetKey: (id: string, apiKey: string) => void;
  onUndo: (id: string) => void;
  // onNewImport opens the form again, with the address of a preview that failed, or the one given (Sync again).
  onNewImport: (domain?: string) => void;
  onSyncNow: SyncProps['onSyncNow'];
  onPauseSync: SyncProps['onPauseSync'];
  onSwitch: SyncProps['onSwitch'];
}

// syncShown is an import kept in sync once its first pass ended: the sync block takes the page.
const syncShown = (job?: ImportJob): job is ImportJob & { sync: NonNullable<ImportJob['sync']> } =>
  Boolean(job && job.kind === 'import' && job.sync && (job.phase === 'sync' || job.phase === 'switch'));
// While the sync goes on, the first import's report stays below it in its own card.
const firstReportShown = (job?: ImportJob) => syncShown(job) && ['on', 'running', 'paused', 'waiting_key', 'switching', 'switch_paused'].includes(job.sync.state);

const recentDays = (job: ImportJob) => job.options.recent_days ?? defaultRecentDays;
// A preview that never started is not an earlier import.
const shownHistory = (history: ImportJob[], job?: ImportJob) => history.filter((item) => item.id !== job?.id && item.phase !== 'preview');

export function ImportPage(props: ImportPageProps) {
  const { isAdmin, job, history, loadFailed } = props;
  const sections = <div className="settings-sections">
    {!isAdmin ? <p className="muted-copy">{m.adminsOnly}</p> : <>
      {loadFailed && <p role="alert" className="error-copy">{m.loadFailed}</p>}
      {props.error && <p role="alert" className="error-copy">{props.error}</p>}
      {/* What the plan gives the import, then the import, then the path off Freshdesk, in every state of the job. */}
      {props.planLines}
      <section className="settings-card" aria-labelledby="import-current-heading">
        <Current {...props} />
      </section>
      {!props.connecting && job && firstReportShown(job) && <section className="settings-card" aria-labelledby="import-first-heading">
        <Finished {...props} job={job} syncing />
      </section>}
      <MoveSteps syncing={!props.connecting && syncShown(job) && !['switched', 'stopped'].includes(job.sync.state)} />
      {props.peopleSection}
      {shownHistory(history, job).length > 0 && <History {...props} />}
    </>}
  </div>;
  // The page around it (Settings → Data, or a step of the setup flow) has the title and the frame.
  return <div className="import-page import-embedded">{sections}</div>;
}

function Current(props: ImportPageProps) {
  const { job, connecting } = props;
  // A preview that failed or was discarded opens the form again with its address.
  const again = props.connectDomain ?? (job && job.phase === 'preview' && (job.state === 'discarded' || connecting) ? job.domain : '');
  if (!job || connecting || job.state === 'discarded') return <ConnectForm {...props} initialDomain={again} />;
  if (syncShown(job)) return <Sync {...props} job={job} onSyncAgain={props.onNewImport} />;
  if (job.kind === 'undo') return <UndoState job={job} report={props.undoReport} onUndo={props.onUndo} onNewImport={props.onNewImport} busy={props.busy} timezone={props.timezone} />;
  switch (job.state) {
    case 'previewing':
      return <Heading title={m.connectHeading}><p role="status">{m.reading(job.domain)}</p>
        <div className="button-row import-actions"><button type="button" onClick={() => props.onCancel(job.id)} disabled={props.busy}>{m.discard}</button></div></Heading>;
    case 'previewed':
      return <Found {...props} job={job} preview={job.preview} />;
    case 'queued': case 'running': case 'retry_wait':
      return <Running {...props} job={job} />;
    case 'waiting_key':
      return <Heading title={m.keyHeading} help={m.keyHelpAgain} tip={{ label: m.keyHeading, text: m.keyAgainWhy }}>
        <KeyForm onSubmit={(key) => props.onSetKey(job.id, key)} busy={props.busy} submit={m.continueImport}
          extra={<button type="button" onClick={() => props.onCancel(job.id)} disabled={props.busy}>{m.stopImport}</button>} />
      </Heading>;
    case 'finished':
      return <Finished {...props} job={job} />;
    default:
      return <Stopped {...props} job={job} />;
  }
}

function ConnectForm({ onPreview, busy, initialDomain = '' }: ImportPageProps & { initialDomain?: string }) {
  const [domain, setDomain] = useState(initialDomain);
  const [key, setKey] = useState('');
  const [oldHelpCenter, setOldHelpCenter] = useState('');
  // Most teams answer in Freshdesk while they try Colliedesk: the sync is on unless they untick it.
  const [keepInSync, setKeepInSync] = useState(true);
  // problem names the field that is wrong and says why, next to it.
  const [problem, setProblem] = useState<{ field: 'domain' | 'key'; text: string }>();
  const ids = { domain: useId(), key: useId(), keyHelp: useId(), keyTip: useId(), problem: useId(), oldHelpCenter: useId(), oldHelpCenterHelp: useId(), oldHelpCenterTip: useId(), keep: useId(), keepHelp: useId(), keepTip: useId() };
  const fields = { domain: useRef<HTMLInputElement>(null), key: useRef<HTMLInputElement>(null) };
  const refuse = (field: 'domain' | 'key', text: string) => { setProblem({ field, text }); fields[field].current?.focus(); };
  const submit = (event: FormEvent) => {
    event.preventDefault();
    const host = domain.trim().toLowerCase().replace(/^https:\/\//, '').replace(/\/$/, '');
    if (!host) return refuse('domain', m.domainMissing);
    if (!/^[a-z0-9]([a-z0-9-]*[a-z0-9])?\.freshdesk\.com$/.test(host)) return refuse('domain', m.domainInvalid);
    if (!key.trim()) return refuse('key', m.keyMissing);
    setProblem(undefined);
    // The server checks it is a host name and says why when it is not.
    const old = oldHelpCenter.trim().toLowerCase().replace(/^https?:\/\//, '').replace(/\/$/, '');
    onPreview(host, key.trim(), old || undefined, keepInSync);
  };
  const invalid = (field: 'domain' | 'key') => (problem?.field === field ? { 'aria-invalid': true as const } : {});
  const describedBy = (field: 'domain' | 'key', ...more: string[]) => [...(problem?.field === field ? [ids.problem] : []), ...more].join(' ') || undefined;
  return <Heading title={m.connectHeading} help={m.connectHelp} tip={{ label: m.connectHeading, text: m.connectWhy }}>
    <form className="import-connect" onSubmit={submit} noValidate>
      <label htmlFor={ids.domain}>{m.domainLabel}</label>
      <input id={ids.domain} ref={fields.domain} name="domain" autoComplete="off" spellCheck={false} placeholder={m.domainPlaceholder} value={domain}
        onChange={(event) => setDomain(event.target.value)} aria-describedby={describedBy('domain')} {...invalid('domain')} />
      {problem?.field === 'domain' && <p id={ids.problem} role="alert" className="error-copy">{problem.text}</p>}
      <div className="heading-with-tip"><label htmlFor={ids.key}>{m.keyLabel}</label><HelpTip label={m.keyLabel} text={m.keyWhy} id={ids.keyTip} /></div>
      <input id={ids.key} ref={fields.key} name="api_key" type="password" autoComplete="off" value={key} onChange={(event) => setKey(event.target.value)}
        aria-describedby={describedBy('key', ids.keyHelp, ids.keyTip)} {...invalid('key')} />
      {problem?.field === 'key' && <p id={ids.problem} role="alert" className="error-copy">{problem.text}</p>}
      <small id={ids.keyHelp} className="muted-copy">{m.keyHelp}</small>
      <div className="heading-with-tip"><label htmlFor={ids.oldHelpCenter}>{m.oldHelpCenterLabel}</label><HelpTip label={m.oldHelpCenterLabel} text={m.oldHelpCenterWhy} id={ids.oldHelpCenterTip} /></div>
      <input id={ids.oldHelpCenter} name="old_help_center_domain" autoComplete="off" spellCheck={false} placeholder={m.oldHelpCenterPlaceholder}
        value={oldHelpCenter} onChange={(event) => setOldHelpCenter(event.target.value)} aria-describedby={`${ids.oldHelpCenterHelp} ${ids.oldHelpCenterTip}`} />
      <small id={ids.oldHelpCenterHelp} className="muted-copy">{m.oldHelpCenterHelp}</small>
      <div className="heading-with-tip sync-keep">
        <label className="field-inline"><input id={ids.keep} type="checkbox" name="keep_in_sync" checked={keepInSync} onChange={(event) => setKeepInSync(event.target.checked)}
          aria-describedby={`${ids.keepHelp} ${ids.keepTip}`} /> <span>{m.keepInSync}</span></label>
        <HelpTip label={m.keepInSync} text={m.keepInSyncWhy} id={ids.keepTip} />
      </div>
      <small id={ids.keepHelp} className="muted-copy">{m.keepInSyncHelp}</small>
      <div className="button-row import-actions"><button type="submit" className="primary-action" disabled={busy}>{m.readAccount}</button></div>
    </form>
  </Heading>;
}

const count = (value: number | null | undefined) => (value === null || value === undefined ? m.unknownCount : value.toLocaleString('en'));

function Found({ job, preview, onStart, onCancel, busy }: ImportPageProps & { job: ImportJob; preview: ImportPreview | null }) {
  if (!preview) return null;
  const tickets = preview.tickets_outside_archive;
  const time = estimateRange(preview);
  return <Heading title={m.foundHeading(job.domain)} help={m.foundHelp}>
    <Ledger imported={false} rows={[
      { label: m.rowTickets, source: tickets === null ? m.unknownCount : m.atLeast(Math.max(tickets, 0)) },
      { label: m.rowContacts, source: count(preview.contacts) },
      { label: m.rowCompanies, source: count(preview.companies) },
      { label: m.rowAgents, source: count(preview.agents.length) },
    ]} />
    <small className="muted-copy">{m.ticketsNote} <HelpTip label={m.rowTickets} text={m.ticketsWhy} /></small>
    {preview.archive === 'refused' && <p className="info-note">{m.archiveRefused}</p>}
    {preview.canned_responses === 'refused' && <p className="warning-note">{m.cannedRefused}</p>}
    {preview.knowledge_base === 'refused' && <p className="warning-note">{m.knowledgeBaseRefused}</p>}
    <ImportGroupsPreview groups={preview.groups} refused={preview.groups_access === 'refused'} />
    <ImportFieldsPreview fields={preview.ticket_fields} refused={preview.ticket_fields_access === 'refused'} />
    <ImportHelpCenters portals={preview.help_centers} />
    {recentDays(job) > 0 && <p>{m.recentFirst(recentDays(job))}</p>}
    {time && <p>{m.estimate(time)}</p>}
    <p>{m.whileItRuns}</p>
    {job.options.keep_in_sync && <p data-quiet="state">{m.staysInSync}</p>}
    <div className="button-row import-actions">
      <button type="button" className="primary-action" onClick={() => onStart(job.id)} disabled={busy}>{m.startImport}</button>
      <button type="button" onClick={() => onCancel(job.id)} disabled={busy}>{m.discard}</button>
    </div>
  </Heading>;
}

function Running({ job, onCancel, busy, timezone, report }: ImportPageProps & { job: ImportJob }) {
  const progress = job.progress;
  const waitingUntil = progress?.rate_limit_until && Date.parse(progress.rate_limit_until) > Date.now() ? progress.rate_limit_until : undefined;
  const when = job.next_run_at ? formatDate(job.next_run_at, timezone) : '';
  const retry = job.state === 'retry_wait'
    ? job.error_code === 'retrying_failed_items' ? m.retryingFailures(when) : job.error_code === 'import_running_elsewhere' ? m.waitingOtherImport(when)
      : job.error_code === 'end_failed' ? m.retryingEnd(job.kind, when) : m.retrying(when)
    : undefined;
  // Conversations are in the inbox from the first minute of the first pass; a pass that found nothing leaves the inbox as it was.
  const recentIn = (report?.interim && (report.tickets?.imported ?? 0) > 0) || (job.imported_conversations ?? 0) > 0;
  const inboxHasTickets = recentIn || (job.phase === 'recent' && job.state === 'running');
  return <Heading title={m.heading} help={job.domain}>
    <ImportSteps job={job} report={report} recentDays={recentDays(job)} />
    {job.phase === 'full' && job.has_interim_report && report?.interim && (recentIn
      ? <p role="status" className="import-ready">{m.recentDone}</p>
      : <p role="status">{m.recentNone(recentDays(job))}</p>)}
    {job.state === 'queued' && <p role="status">{m.queued}</p>}
    {retry && <p className="warning-note">{retry}</p>}
    {progress && job.state === 'running' && progress.eta_seconds !== undefined && !waitingUntil && <p aria-live="polite">{m.eta(formatWait(progress.eta_seconds))}</p>}
    {job.options.keep_in_sync && <p data-quiet="state">{m.syncStartsAfter}</p>}
    <p className="muted-copy">{m.closeNote}</p>
    {report && <ReportLedger report={report} />}
    <div className="button-row import-actions">
      {inboxHasTickets && <a className="button primary-action" href="/">{m.openInbox}</a>}
      {job.cancel_requested ? <p role="status">{m.stopping}</p>
        : <button type="button" onClick={() => onCancel(job.id)} disabled={busy}>{m.stopImport}</button>}
    </div>
    {progress && <small className="muted-copy import-detail">{m.apiCalls(progress.api_calls)}</small>}
    {waitingUntil && <small className="muted-copy import-detail">{m.rateLimitWait(formatDate(waitingUntil, timezone))} <HelpTip label={m.rateLimitLabel} text={m.rateLimitWhy} /></small>}
  </Heading>;
}

// Finished is an import that ended; syncing shows it below the sync that went on after it, with only its report and undo.
function Finished({ job, report, onUndo, onNewImport, busy, backtest, syncing }: ImportPageProps & { job: ImportJob; syncing?: boolean }) {
  const status = job.status ?? (report?.status === 'OK' || report?.status === 'UNVERIFIED' ? report.status : 'FAILED');
  // An archive the plan refuses is not the customer's to fix: the import is done, and the report names what to check.
  const archiveOnly = status === 'UNVERIFIED' && onlyArchiveRefused(report);
  const done = status === 'OK' || archiveOnly;
  const title = archiveOnly ? m.statusDone : m[`status${status}`];
  const note = archiveOnly ? m.archiveNote(report?.tickets?.unresolved_ids?.length ?? 0) : undefined;
  return <Heading id={syncing ? 'import-first-heading' : undefined} title={done ? <><span className="import-check" aria-hidden="true">✓</span>{title}</> : title} help={job.domain}>
    {note ? <p className="import-status info-note" data-status="OK">{note.before}<a href={reportDownloadPath(job.id)} download>{note.link}</a>{note.after}</p>
      : <p className="import-status" data-status={status}>{syncing && status === 'FAILED' ? m.explainFAILEDSyncing : m[`explain${status}`]}</p>}
    {report && <ReportLedger report={report} />}
    {report?.ticket_groups && <ImportGroupsReport report={report.ticket_groups} />}
    {report?.ticket_fields && <ImportFieldsReport report={report.ticket_fields} />}
    {/* A report without a section comes from an import that ran before that part did. */}
    {!syncing && report && !report.interim && (!report.ticket_fields || !report.ticket_groups) && <p>{report.ticket_fields ? groupImportMessages.oldImport
      : report.ticket_groups ? fieldImportMessages.oldImport : groupImportMessages.oldImportBoth}</p>}
    {backtest}
    <ImportHelpCenters portals={report?.knowledge_base?.help_centers} />
    {report?.links && <ImportLinksSummary links={report.links} />}
    {report?.search_console !== undefined && <Suspense fallback={null}><ImportSearchConsoleSummary section={report.search_console} /></Suspense>}
    {report?.portal_home !== undefined && <Suspense fallback={null}><ImportPortalHomeSummary section={report.portal_home} /></Suspense>}
    <div className="button-row">
      <a className="link-action" href={reportDownloadPath(job.id)} download>{m.downloadReport}</a>
      <a className="link-action" href={`/api/v1/imports/${job.id}/report`} download={`freshdesk-import-${job.id}.json`}>{m.downloadReportJSON}</a>
    </div>
    {/* Only the way on stays at the bottom of a phone screen; the report and the undo scroll with the page. */}
    {!syncing && <div className="button-row import-actions">
      <a className="button primary-action" href="/">{m.openInbox}</a>
      <button type="button" onClick={() => onNewImport()}>{m.newImport}</button>
    </div>}
    <div className="import-undo"><UndoButton quiet syncing={syncing} onUndo={() => onUndo(job.id)} busy={busy} /></div>
  </Heading>;
}

function Stopped({ job, report, onUndo, onNewImport, showBilling, busy }: ImportPageProps & { job: ImportJob }) {
  // The count is taken when the import ends; an older row without it falls back to what the job knows.
  // Contacts, saved replies and the knowledge base are written before any ticket, so a stopped full
  // pass may hold data without a conversation: undo stays offered.
  const imported = (job.imported_conversations ?? 0) > 0 || job.has_interim_report || job.has_report || job.phase === 'full';
  const preview = job.phase === 'preview';
  const explain = job.state === 'cancelled' ? m.cancelled
    : preview ? (job.error_code && m.previewFailure[job.error_code]) || m.previewFailureOther
      : (job.error_code && m.failure[job.error_code]) || m.failure.import_error;
  const title = job.state === 'cancelled' ? m.states.cancelled
    : job.error_code === 'freshdesk_plan_no_api' ? m.noAPIHeading : preview ? m.previewFailedHeading : m.failedHeading;
  return <Heading title={title} help={job.domain}>
    <p role={job.state === 'failed' ? 'alert' : undefined} className={job.state === 'failed' ? 'error-copy' : undefined}>{explain}</p>
    {!preview && (job.imported_conversations ?? 0) > 0 && <p>{m.alreadyIn(job.imported_conversations ?? 0)}</p>}
    {job.error_message && job.state === 'failed' && <details><summary>{m.failureDetail}</summary><p className="muted-copy">{job.error_message}</p></details>}
    {report && <ReportLedger report={report} />}
    <div className="button-row import-actions">
      {job.error_code === 'storage_cap' && showBilling && <a className="button primary-action" href="/settings/billing">{m.planAndBilling}</a>}
      <button type="button" className={job.error_code === 'storage_cap' && showBilling ? undefined : 'primary-action'} onClick={() => onNewImport()}>{preview ? m.tryAgain : m.newImport}</button>
      {imported && job.account_source && <UndoButton onUndo={() => onUndo(job.id)} busy={busy} />}
    </div>
  </Heading>;
}

function UndoState({ job, report, onUndo, onNewImport, busy, timezone }: { job: ImportJob; report?: UndoReport } & Pick<ImportPageProps, 'onUndo' | 'onNewImport' | 'busy' | 'timezone'>) {
  const failed = job.state === 'failed';
  // The report is not saved when the server could not record the end of the undo that removed the data.
  if (job.state === 'finished') return <Heading title={m.undoImport} help={job.domain}>
    <p role="status">{!report ? m.undoneNoReport : [m.undone(report.conversations, report.contacts), m.undoneSuggestions(report.suggested_procedures ?? 0, report.kept_suggested_procedures ?? []),
      groupImportMessages.keptGroups(report.kept_groups ?? [], report.kept_groups_total ?? 0)].filter(Boolean).join(' ')}</p>
    <div className="button-row import-actions"><button type="button" className="primary-action" onClick={() => onNewImport()}>{m.newImport}</button></div>
  </Heading>;
  if (failed || job.state === 'cancelled') return <Heading title={m.undoImport} help={job.domain}>
    <p role={failed ? 'alert' : undefined} className={failed ? 'error-copy' : undefined}>{m.undoFailed}</p>
    <div className="button-row import-actions">
      {job.undo_of && <button type="button" className="primary-action" onClick={() => onUndo(job.undo_of ?? '')} disabled={busy}>{m.tryUndoAgain}</button>}
      <button type="button" onClick={() => onNewImport()}>{m.newImport}</button>
    </div>
  </Heading>;
  const when = job.next_run_at ? formatDate(job.next_run_at, timezone) : '';
  if (job.state === 'retry_wait') return <Heading title={m.undoImport} help={job.domain}>
    <p role="status" className="warning-note">{job.error_code === 'end_failed' ? m.retryingEnd(job.kind, when) : m.waitingOtherImport(when)}</p>
  </Heading>;
  return <Heading title={m.undoImport} help={job.domain}><p role="status">{m.undoing}</p></Heading>;
}

function History({ history, job, timezone }: ImportPageProps) {
  // An import whose undo finished is removed, whatever its report said.
  const undone = new Set(history.filter((item) => item.kind === 'undo' && item.state === 'finished' && item.undo_of).map((item) => item.undo_of));
  return <section className="settings-card" aria-labelledby="import-history-heading">
    <div className="section-heading"><h2 id="import-history-heading">{m.historyHeading}</h2></div>
    <div className="settings-body">
      <ul className="import-history">
        {shownHistory(history, job).map((item) => <li key={item.id}>
          <span>{item.kind === 'undo' ? m.kindUndo(item.domain) : item.domain}</span>
          <span className="muted-copy">{undone.has(item.id) ? m.removed : (item.sync && m.syncStates[item.sync.state]) || item.status || m.states[item.state]}</span>
          <time className="muted-copy" dateTime={item.created_at}>{formatDate(item.created_at, timezone)}</time>
        </li>)}
      </ul>
    </div>
  </section>;
}

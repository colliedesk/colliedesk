import { useState } from 'react';
import type { ReactNode } from 'react';
import { InvalidRequestError } from '../../api/client';
import type { ImportJob, ImportReport, ImportSync } from '../../api/imports';
import { reportDownloadPath } from '../../api/imports';
import { formatDate, formatDay } from '../../lib/format-date';
import { Dialog } from '../../ui/dialog';
import { HelpTip } from '../../ui/help-tip';
import { importMessages, syncMessages as m } from './import-messages';
import { Confirm, Heading, KeyForm, ReportLedger, UndoButton } from './import-parts';
import { ImportSteps } from './import-steps';
import { onlyArchiveRefused } from './import-verdict';
import { ImportFieldsReport } from './import-fields';
import { ImportGroupsReport } from './import-groups';
import { fieldImportMessages } from './import-fields-messages';
import './import-sync.css';

// SwitchMail is what the workspace's email channels say for the I have switched question: the newest mail that
// reached Colliedesk, and the support address that still goes to Freshdesk until it is forwarded.
export interface SwitchMail { lastInboundAt: string | null; address: string }

export interface SyncProps {
  job: ImportJob & { sync: ImportSync };
  report?: ImportReport;
  timezone: string;
  busy?: boolean;
  showBilling?: boolean;
  switchMail?: SwitchMail;
  onSyncNow: (id: string) => void;
  onPauseSync: (id: string, paused: boolean) => void;
  // onSwitch ends the sync; acceptIncomplete ends a switch that found something missing with its report. The
  // question asks from its own window, which stays open with what went wrong until it worked.
  onSwitch: (id: string, acceptIncomplete?: boolean, fromQuestion?: boolean) => Promise<unknown> | void;
  onCancel: (id: string) => void;
  onSetKey: (id: string, apiKey: string) => void;
  onUndo: (id: string) => void;
  onSyncAgain: (domain: string) => void;
}

type Tone = 'ok' | 'busy' | 'warn' | undefined;

// The codes a pause on an error names; other errors leave the sync on and retrying.
const pausingErrors = new Set(['freshdesk_plan_no_api', 'storage_cap']);

// Sync is the import kept in sync with Freshdesk until the team switches (#98): where it stands, what it holds and
// the one next step of each state.
export function Sync(props: SyncProps) {
  const { job, timezone } = props;
  const sync = job.sync;
  // Times read as the clock of the agent: only the time today, the date and time otherwise.
  const at = (value: string | null) => {
    if (!value) return m.never;
    return formatDay(value, timezone) === formatDay(new Date().toISOString(), timezone)
      ? new Intl.DateTimeFormat('en', { hour: 'numeric', minute: '2-digit', timeZone: timezone }).format(new Date(value)) : formatDate(value, timezone);
  };
  const key: Fact = [<span className="heading-with-tip" key="key">{m.factKey}<HelpTip label={m.factKey} text={m.keyTip} /></span>,
    sync.key_kept_since ? m.keptSince(formatDate(sync.key_kept_since, timezone)) : m.never];
  const stop = (switching = false) => <div className="import-undo">
    <Confirm quiet label={m.stopSync} question={switching ? m.stopSwitchConfirm : m.stopConfirm} action={m.stopSync} keep={switching ? m.keepSwitching : m.keepSyncing}
      onConfirm={() => props.onCancel(job.id)} busy={props.busy} />
  </div>;
  const block = (children: ReactNode) => <Heading title={m.heading} help={job.domain} tip={{ label: m.heading, text: m.tip }}>{children}</Heading>;
  const error = sync.last_error_code ?? job.error_code;

  switch (sync.state) {
    case 'waiting_key':
      return block(<>
        <StateLine tone="warn" word={m.needsKey} />
        <p role="alert" className="error-copy">{error === 'freshdesk_needs_admin_key' ? importMessages.failure.freshdesk_needs_admin_key
          : error === 'freshdesk_key_rejected' ? m.keyRejected : importMessages.keyHelpAgain}</p>
        <KeyForm onSubmit={(apiKey) => props.onSetKey(job.id, apiKey)} busy={props.busy} submit={m.continueSync} />
        <p className="muted-copy">{m.waitsNote}</p>
        {stop()}
      </>);
    case 'paused': {
      const failed = error && pausingErrors.has(error) ? error : undefined;
      return block(<>
        <StateLine tone={failed ? 'warn' : undefined} word={m.paused} when={sync.last_synced_at ? m.lastSynced(at(sync.last_synced_at)) : undefined} />
        {failed ? <p role="alert" className="error-copy">{m.pausedFailure[failed] ?? m.pausedOther}</p> : <p className="muted-copy">{m.pausedNote}</p>}
        <Facts rows={failed ? [key] : [[m.factBehind, m.notCountedPaused], key]} />
        <div className="button-row import-actions">
          {failed === 'storage_cap' && props.showBilling && <a className="button" href="/settings/billing">{importMessages.planAndBilling}</a>}
          <button type="button" className={failed ? 'primary-action' : undefined} onClick={() => props.onPauseSync(job.id, false)} disabled={props.busy}>{m.resume}</button>
          {!failed && <SwitchButton {...props} />}
        </div>
        {stop()}
      </>);
    }
    case 'on': case 'running': {
      const running = sync.state === 'running';
      const progress = job.progress;
      // An error kept from the last pass, with no pass running now: Freshdesk did not answer, or the server could not
      // record the pass (end_failed), and the sync tries again by itself.
      const retrying = !running && Boolean(sync.last_error_code);
      const endFailed = sync.last_error_code === 'end_failed';
      const next = at(sync.next_sync_at ?? job.next_run_at);
      const behind = sync.behind === null ? retrying && !endFailed ? m.notKnown : m.never : sync.behind > 0 ? m.tickets(sync.behind) : m.none;
      const tone: Tone = retrying ? 'warn' : running ? 'busy' : 'ok';
      const word = retrying ? endFailed ? m.retryingEnd : m.retrying : running ? m.syncingNow : m.inSync;
      const when = running ? (progress && progress.total > 0 ? m.progress(progress.done, progress.total) : undefined)
        : retrying ? undefined : sync.last_synced_at ? m.lastSynced(at(sync.last_synced_at)) : undefined;
      const rows: Fact[] = running || retrying ? [[m.factLast, at(sync.last_synced_at)], [m.factBehind, behind], key]
        : [[m.factNext, at(sync.next_sync_at)], [m.factChanged, m.tickets(sync.changed_last_pass ?? 0)], [m.factBehind, behind], key];
      return block(<>
        <StateLine tone={tone} word={word} when={when} live />
        <Facts rows={rows} />
        {props.report && !props.report.ticket_fields && <p>{fieldImportMessages.oldSync}</p>}
        {retrying && <div className="warning-note">
          <p>{endFailed ? m.retryingEndNote(next) : m.retryingNote(at(sync.last_error_at), next)}</p>
          {sync.last_error_message && <details><summary>{importMessages.failureDetail}</summary><p className="muted-copy sync-error-detail">{sync.last_error_message}</p></details>}
        </div>}
        <div className="button-row import-actions">
          <SwitchButton {...props} />
          {running ? <button type="button" disabled>{m.syncing}</button>
            : <button type="button" onClick={() => props.onSyncNow(job.id)} disabled={props.busy}>{retrying ? m.tryNow : m.syncNow}</button>}
          <button type="button" onClick={() => props.onPauseSync(job.id, true)} disabled={props.busy}>{m.pause}</button>
        </div>
        {stop()}
      </>);
    }
    case 'switching':
      return <Heading title={m.switchingHeading} help={job.domain}>
        <StateLine tone="busy" word={m.switchingLine} live />
        <ImportSteps job={job} report={props.report} recentDays={0} />
        <p className="muted-copy">{m.switchingClose}</p>
        <div className="button-row import-actions"><a className="button primary-action" href="/">{importMessages.openInbox}</a></div>
        {stop(true)}
      </Heading>;
    case 'switch_incomplete':
      return <SwitchIncomplete {...props} stop={stop()} />;
    case 'switch_paused':
      return <SwitchPaused {...props} stop={stop()} />;
    case 'switched':
      return <Switched {...props} at={at} />;
    default:
      return <Heading title={m.stoppedHeading} help={job.domain}>
        <StateLine word={job.finished_at ? m.stoppedLine(formatDate(job.finished_at, timezone)) : m.stoppedHeading} />
        <p>{m.stoppedNote}</p>
        <div className="button-row import-actions"><button type="button" className="primary-action" onClick={() => props.onSyncAgain(job.domain)}>{m.syncAgain}</button></div>
        {job.account_source && <div className="import-undo"><UndoButton quiet onUndo={() => props.onUndo(job.id)} busy={props.busy} /></div>}
      </Heading>;
  }
}

type Fact = [ReactNode, ReactNode];

// The state is a dot and a word, never a colour alone; only the word is read again when it changes (live).
function StateLine({ tone, word, when, live }: { tone?: Tone; word: string; when?: string; live?: boolean }) {
  return <p className="sync-state" data-tone={tone} data-quiet="state">
    <span className="status-dot" aria-hidden="true" />{live ? <span role="status">{word}</span> : word}
    {when && <> <span className="sync-when">· {when}</span></>}
  </p>;
}

function Facts({ rows }: { rows: Fact[] }) {
  return <table className="import-ledger sync-facts"><tbody>
    {rows.map(([label, value], index) => <tr key={index}><th scope="row">{label}</th><td>{value}</td></tr>)}
  </tbody></table>;
}

// The Freshdesk tickets a switch could not bring over or check: those the report names, each once.
function missingTickets(report?: ImportReport): string[] {
  const ids = [...(report?.tickets?.unresolved_ids ?? []),
    ...(report?.failures ?? []).map((failure) => failure.ticket_id ?? (failure.entity === 'ticket' ? failure.freshdesk_id : '')).filter(Boolean)];
  return [...new Set(ids)];
}

const shownMissing = 7;

// SwitchPaused: the last catch-up of a switch stopped on an error (no API calls left, storage full, the knowledge base limit)
// before its check ran. Nothing was checked, so there is no list of what is missing and no Switch anyway: fix it, try again.
function SwitchPaused({ job, showBilling, busy, onSwitch, stop }: SyncProps & { stop: ReactNode }) {
  const code = job.error_code ?? job.sync?.last_error_code ?? '';
  return <Heading title={m.incompleteHeading} help={job.domain}>
    <StateLine tone="warn" word={m.catchUpStopped} />
    <p role="alert" className="error-copy">{m.catchUpFailure[code] ?? job.error_message ?? m.catchUpOther}</p>
    <div className="button-row import-actions">
      {code === 'storage_cap' && showBilling && <a className="button" href="/settings/billing">{importMessages.planAndBilling}</a>}
      <button type="button" className="primary-action" onClick={() => void onSwitch(job.id)} disabled={busy}>{m.tryAgain}</button>
    </div>
    {stop}
  </Heading>;
}

function SwitchIncomplete(props: SyncProps & { stop: ReactNode }) {
  const { job, report } = props;
  const downloads = <div className="button-row"><a className="link-action" href={reportDownloadPath(job.id)} download>{importMessages.downloadReport}</a></div>;
  if (onlyArchiveRefused(report)) {
    const note = m.archiveNote(report?.tickets?.unresolved_ids?.length ?? 0);
    return <Heading title={m.incompleteHeading} help={job.domain}>
      <p className="info-note">{note.before}<a href={reportDownloadPath(job.id)} download>{note.link}</a>{note.after}</p>
      <p data-quiet="consequence">{m.switchAnywayNote}</p>
      <div className="button-row import-actions">
        <button type="button" className="primary-action" onClick={() => void props.onSwitch(job.id, true)} disabled={props.busy}>{m.switchAnyway}</button>
        <button type="button" onClick={() => void props.onSwitch(job.id)} disabled={props.busy}>{m.tryAgain}</button>
      </div>
      {props.stop}
    </Heading>;
  }
  const missing = missingTickets(report);
  return <Heading title={m.incompleteHeading} help={job.domain}>
    <StateLine tone="warn" word={m.incompleteLine} />
    <p className="warning-note">{m.incompleteNote}</p>
    {report && <ReportLedger report={report} />}
    {missing.length > 0 && <>
      <p className="settings-group-label">{m.missingLabel}</p>
      <ul className="sync-missing" aria-label={m.missingLabel}>
        {missing.slice(0, shownMissing).map((id) => <li key={id}>#{id}</li>)}
        {missing.length > shownMissing && <li className="sync-missing-more">{m.missingMore(missing.length - shownMissing)}</li>}
      </ul>
    </>}
    {downloads}
    <div className="button-row import-actions">
      <button type="button" className="primary-action" onClick={() => void props.onSwitch(job.id)} disabled={props.busy}>{m.tryAgain}</button>
      <Confirm label={m.switchAnyway} question={m.switchAnywayConfirm} action={m.switchAnyway} keep={m.keepTrying}
        onConfirm={() => void props.onSwitch(job.id, true)} busy={props.busy} plain />
    </div>
    {props.stop}
  </Heading>;
}

function Switched({ job, report, onUndo, onSyncAgain, busy, at }: SyncProps & { at: (value: string | null) => string }) {
  const sync = job.sync;
  const missing = (report?.failures?.length ?? 0) + (report?.tickets?.unresolved_ids?.length ?? 0);
  const title = sync.accepted_incomplete ? m.switchedMissingHeading : <><span className="import-check" aria-hidden="true">✓</span>{m.switchedHeading}</>;
  return <Heading title={title} help={job.domain}>
    {sync.accepted_incomplete ? <p className="import-status" data-status="FAILED">{m.switchedMissing(missing)}</p>
      : <p className="import-status" data-status="OK">{m.switchedOK}</p>}
    <Facts rows={[[m.factSwitched, at(sync.switched_at)], [m.factLast, at(sync.last_synced_at)]]} />
    {report && <ReportLedger report={report} />}
    {report?.ticket_groups && <ImportGroupsReport report={report.ticket_groups} />}
    {report?.ticket_fields && <ImportFieldsReport report={report.ticket_fields} />}
    <div className="button-row">
      <a className="link-action" href={reportDownloadPath(job.id)} download>{importMessages.downloadReport}</a>
      <a className="link-action" href={`/api/v1/imports/${job.id}/report`} download={`freshdesk-import-${job.id}.json`}>{importMessages.downloadReportJSON}</a>
    </div>
    <div className="button-row import-actions">
      <a className="button primary-action" href="/">{importMessages.openInbox}</a>
      <button type="button" onClick={() => onSyncAgain('')}>{importMessages.newImport}</button>
    </div>
    {job.account_source && <div className="import-undo"><UndoButton quiet onUndo={() => onUndo(job.id)} busy={busy} /></div>}
  </Heading>;
}

// SwitchButton is I have switched: it asks first, in a window that says the order (forward the mail, then switch)
// and whether mail reaches Colliedesk yet. It reminds, it does not block.
function SwitchButton({ job, onSwitch, switchMail, timezone }: SyncProps) {
  const [asking, setAsking] = useState(false);
  const [failed, setFailed] = useState<string>();
  const [sending, setSending] = useState(false);
  const close = () => { setAsking(false); setFailed(undefined); };
  const submit = () => {
    setSending(true);
    setFailed(undefined);
    void Promise.resolve(onSwitch(job.id, false, true)).then(close, (error: unknown) => setFailed(error instanceof InvalidRequestError ? error.message : importMessages.actionFailed))
      .finally(() => setSending(false));
  };
  // Until the channels answer, the window says nothing of the mail rather than a warning that may be wrong.
  const forwarded = Boolean(switchMail?.lastInboundAt);
  return <>
    <button type="button" className="primary-action" onClick={() => setAsking(true)}>{m.iHaveSwitched}</button>
    {asking && <Dialog alert title={m.dialogTitle} closeLabel={m.cancel} className="switch-dialog" onClose={close} onSubmit={submit}
      footer={<><button type="button" className="ghost" autoFocus onClick={close}>{m.cancel}</button><button type="submit" className="primary-action" disabled={sending}>{m.iHaveSwitched}</button></>}>
      <p>{m.dialogOrder}</p>
      <ol className="sync-confirm-steps">
        <li><strong>{m.dialogForward}</strong>
          {!switchMail ? null : forwarded ? <StateLine tone="ok" word={m.dialogMailOK} when={m.dialogMailLast(formatDate(switchMail?.lastInboundAt ?? '', timezone))} />
            : <p className="sync-state" data-tone="warn" data-quiet="state"><span className="status-dot" aria-hidden="true" />{m.dialogMailNone}{' '}
              <a href="/settings/channels/type/email">{m.dialogMailSettings}</a></p>}
        </li>
        <li><strong>{m.dialogThen}</strong> {m.dialogFromThen}</li>
      </ol>
      <ul className="sync-confirm-what" data-quiet="consequence">{m.dialogWhat.map((line) => <li key={line}>{line}</li>)}</ul>
      {switchMail && !forwarded && <p className="warning-note">{m.dialogNotForwarded(switchMail?.address ?? '')}</p>}
      {failed && <p role="alert" className="error-copy">{failed}</p>}
    </Dialog>}
  </>;
}

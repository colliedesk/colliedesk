import { useEffect, useId, useRef, useState } from 'react';
import type { ReactNode } from 'react';
import type { ImportReport } from '../../api/imports';
import { HelpTip } from '../../ui/help-tip';
import { importMessages as m } from './import-messages';

// The pieces the import's screens share: the one-time import (import-page) and its sync with Freshdesk (import-sync).

// Heading is the title of the page's current step and one short line under it; tip is the how or why the step no longer shows.
export function Heading({ title, help, tip, children, id = 'import-current-heading' }: { title: ReactNode; help?: string; tip?: { label: string; text: string }; children: ReactNode; id?: string }) {
  const name = <h2 id={id}>{title}</h2>;
  return <>
    <div className="section-heading">{tip ? <div className="heading-with-tip">{name}<HelpTip label={tip.label} text={tip.text} /></div> : name}{help && <p>{help}</p>}</div>
    <div className="settings-body">{children}</div>
  </>;
}

// Ledger is the page's one table: what Freshdesk holds against what Colliedesk holds, the way the
// reconcile report compares them. Before the import only the Freshdesk column is known.
export function Ledger({ rows, imported }: { rows: { label: string; source: ReactNode; imported?: number; failed?: number }[]; imported: boolean }) {
  return (
    <table className="import-ledger">
      <thead><tr><th scope="col"><span className="sr-only">{m.rowData}</span></th><th scope="col">{m.inFreshdesk}</th>
        {imported && <><th scope="col">{m.inColliedesk}</th><th scope="col">{m.failedColumn}</th></>}</tr></thead>
      <tbody>{rows.map((row) => <tr key={row.label} data-short={imported && row.failed ? true : undefined}>
        <th scope="row">{row.label}</th><td>{row.source}</td>
        {imported && <><td>{(row.imported ?? 0).toLocaleString('en')}</td><td>{row.failed ? row.failed.toLocaleString('en') : '—'}</td></>}
      </tr>)}</tbody>
    </table>
  );
}

export function ReportLedger({ report }: { report: ImportReport }) {
  const rows = ([
    [m.rowTickets, report.tickets], [m.rowMessages, report.messages], [m.rowAttachments, report.attachments], [m.rowContacts, report.contacts],
    [m.rowTimeEntries, report.time_entries], [m.rowSavedReplies, report.saved_replies], [m.rowArticles, report.knowledge_base?.articles],
  ] as const).filter(([, value]) => value && (value.source ?? 0) + (value.imported ?? 0) > 0)
    .map(([label, value]) => ({ label, source: (value?.source ?? 0).toLocaleString('en'), imported: value?.imported, failed: value?.failed }));
  if (rows.length === 0) return null;
  return <figure className="import-report">
    {report.interim && <figcaption className="settings-group-label">{m.interimReport}</figcaption>}
    <Ledger imported rows={rows} />
  </figure>;
}

// Confirm is an action that asks first, inline, with its consequence in sight: the safe answer is focused.
// The button that asks reads as danger, as a quiet link (quiet) or as an ordinary choice beside the primary (plain).
export function Confirm({ label, question, action, keep, onConfirm, busy, quiet, plain }: {
  label: string; question: string; action: string; keep: string; onConfirm: () => void; busy?: boolean; quiet?: boolean; plain?: boolean;
}) {
  const [asking, setAsking] = useState(false);
  const keepButton = useRef<HTMLButtonElement>(null);
  // The question appears below the fold on a phone: it is brought into view and the safe answer focused.
  useEffect(() => {
    if (!asking) return;
    keepButton.current?.scrollIntoView?.({ block: 'nearest' });
    keepButton.current?.focus();
  }, [asking]);
  if (!asking) return <button type="button" className={quiet ? 'link-action quiet-danger' : plain ? undefined : 'danger-action'} onClick={() => setAsking(true)} disabled={busy}>{label}</button>;
  return <div className="import-confirm" role="group" aria-label={label}>
    <p data-quiet="consequence">{question}</p>
    <div className="button-row import-actions">
      <button type="button" className="danger-action" onClick={() => { setAsking(false); onConfirm(); }} disabled={busy}>{action}</button>
      <button type="button" ref={keepButton} onClick={() => setAsking(false)}>{keep}</button>
    </div>
  </div>;
}

export function UndoButton({ onUndo, busy, quiet, syncing }: { onUndo: () => void; busy?: boolean; quiet?: boolean; syncing?: boolean }) {
  return <Confirm label={m.undoImport} question={syncing ? `${m.undoConfirm} ${m.syncStopsFirst}` : m.undoConfirm} action={m.undoConfirmAction} keep={m.keepImport}
    onConfirm={onUndo} busy={busy} quiet={quiet} />;
}

// KeyForm asks for the Freshdesk key once more; submit names what goes on with it (the import, or its sync).
export function KeyForm({ onSubmit, busy, submit, extra }: { onSubmit: (key: string) => void; busy?: boolean; submit: string; extra?: ReactNode }) {
  const [key, setKey] = useState('');
  const id = useId();
  return <form className="import-connect" onSubmit={(event) => { event.preventDefault(); if (key.trim()) onSubmit(key.trim()); }}>
    <label htmlFor={id}>{m.keyLabel}</label>
    <input id={id} name="api_key" type="password" autoComplete="off" value={key} onChange={(event) => setKey(event.target.value)} />
    <div className="button-row import-actions">
      <button type="submit" className="primary-action" disabled={busy || !key.trim()}>{submit}</button>
      {extra}
    </div>
  </form>;
}

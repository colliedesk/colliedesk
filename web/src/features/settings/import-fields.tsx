import { useId, useState } from 'react';
import type { TicketFieldPreview, TicketFieldsReport } from '../../api/imports';
import { fieldImportMessages as m } from './import-fields-messages';
import './import-fields.css';

// Past this many fields the preview shows the first ones and Show all.
const shownAtFirst = 10;

interface Row { key: string; name: string; becomes: string; source: string }

// One row per field; the levels of a dependent field read as one row.
function rowsOf(fields: TicketFieldPreview[]): Row[] {
  const rows: (Row & { levels: string[]; required: boolean; type: string; kind: string; group: string })[] = [];
  for (const field of fields) {
    if (!field.becomes) continue;
    // The levels of one dependent field carry the name of its first.
    const same = field.group ? rows.find((row) => row.group === field.group) : undefined;
    if (same) {
      same.levels.push(field.label);
      same.required ||= field.required_on_close;
      continue;
    }
    rows.push({ key: `${rows.length}`, name: '', becomes: '', source: m.sourceType(field.type), levels: [field.label], required: field.required_on_close, type: field.type, kind: field.becomes, group: field.group });
  }
  return rows.map((row) => ({
    key: row.key, source: row.source, name: row.levels.join(', '),
    becomes: [row.type === 'custom_checkbox' ? m.yesNo : row.levels.length > 1 ? m.levels(row.levels.length) : m.kind(row.kind), row.required ? m.required : ''].filter(Boolean).join(' · '),
  }));
}

// What the preview says about the ticket fields of the account, before anything is imported.
export function ImportFieldsPreview({ fields = [], refused }: { fields?: TicketFieldPreview[]; refused: boolean }) {
  const heading = useId();
  const [all, setAll] = useState(false);
  if (refused) return <p>{m.refused}</p>;
  if (fields.length === 0) return null;
  const rows = rowsOf(fields);
  const unmapped = fields.filter((field) => !field.becomes).map((field) => field.label);
  return <section aria-labelledby={heading}>
    <h3 id={heading} className="settings-group-label">{m.comeAcross(fields.length - unmapped.length)}</h3>
    {rows.length > 0 && <table className="import-ledger import-fields">
      <thead><tr><th scope="col">{m.field}</th><th scope="col">{m.inFreshdesk}</th></tr></thead>
      <tbody>{(all ? rows : rows.slice(0, shownAtFirst)).map((row) => <tr key={row.key}><th scope="row">{row.name}<small>{row.becomes}</small></th><td>{row.source}</td></tr>)}</tbody>
    </table>}
    {!all && rows.length > shownAtFirst && <button type="button" className="link-button" onClick={() => setAll(true)}>{m.showAll(rows.length)}</button>}
    {unmapped.length > 0 && <p>{m.unmapped(unmapped)}</p>}
  </section>;
}

// What the reconcile report says of them: each field as Freshdesk and Colliedesk hold it, and what stayed on the
// conversations only.
export function ImportFieldsReport({ report }: { report: TicketFieldsReport }) {
  const heading = useId();
  const keptHeading = useId();
  if (report.fields.length === 0 && report.not_mapped.length === 0) return null;
  return <>
    {report.fields.length > 0 && <section aria-labelledby={heading}>
      <h3 id={heading} className="settings-group-label">{m.ticketFields}</h3>
      <table className="import-ledger import-fields">
        <thead><tr><th scope="col">{m.field}</th><th scope="col">{m.inFreshdesk}</th><th scope="col">{m.inColliedesk}</th></tr></thead>
        <tbody>{report.fields.map((field) => <tr key={field.name} data-short={field.imported < field.source || undefined}>
          <th scope="row">{field.label}<small>{[field.type === 'custom_checkbox' ? m.yesNo : m.kind(field.becomes), field.required_on_close ? m.required : '',
            field.kept_changed_here > 0 ? m.keptHere(field.kept_changed_here) : '', field.note].filter(Boolean).join(' · ')}</small></th>
          <td>{field.source.toLocaleString('en')}</td><td>{field.imported.toLocaleString('en')}</td></tr>)}</tbody>
      </table>
    </section>}
    {report.not_mapped.length > 0 && <section aria-labelledby={keptHeading}>
      <h3 id={keptHeading} className="settings-group-label">{m.keptOnConversation}</h3>
      <ul className="import-fields-kept">{report.not_mapped.map((field) => <li key={field.name}>{[m.keptTickets(field.label, field.tickets), field.reason].filter(Boolean).join(', ')}</li>)}</ul>
    </section>}
    {report.fields.length > 0 && <div className="button-row"><a className="button" href="/settings/fields">{m.open}</a></div>}
  </>;
}

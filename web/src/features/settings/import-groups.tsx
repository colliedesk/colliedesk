import { useId, useState } from 'react';
import type { TicketGroupsReport } from '../../api/imports';
import { groupImportMessages as m } from './import-groups-messages';
import './import-fields.css';

// Past this many groups the preview shows the first ones and Show all.
const shownAtFirst = 10;

// What the preview says about the groups of the account (#442), before anything is imported.
export function ImportGroupsPreview({ groups = [], refused }: { groups?: { name: string; members: number }[]; refused: boolean }) {
  const heading = useId();
  const [all, setAll] = useState(false);
  if (refused) return <p>{m.refused}</p>;
  if (groups.length === 0) return null;
  return <section aria-labelledby={heading}>
    <h3 id={heading} className="settings-group-label">{m.comeAcross(groups.length)}</h3>
    <table className="import-ledger import-fields">
      <thead><tr><th scope="col">{m.group}</th><th scope="col">{m.people}</th></tr></thead>
      <tbody>{(all ? groups : groups.slice(0, shownAtFirst)).map((group) => <tr key={group.name}><th scope="row">{group.name}</th><td>{group.members.toLocaleString('en')}</td></tr>)}</tbody>
    </table>
    {!all && groups.length > shownAtFirst && <button type="button" className="link-button" onClick={() => setAll(true)}>{m.showAll(groups.length)}</button>}
  </section>;
}

type Item = TicketGroupsReport['groups'][number];

const about = (group: Item) => [
  !group.created && group.group_id ? m.shared : '',
  group.members_source > 0 ? m.membersIn(group.members_in, group.members_source) : '',
  group.members_waiting > 0 ? m.waiting(group.members_waiting) : '',
  group.members_removed_here > 0 ? m.removedHere(group.members_removed_here) : '',
  group.kept_changed_here > 0 ? m.keptHere(group.kept_changed_here) : '',
  group.note,
].filter(Boolean).join(' · ');

// What the reconcile report says of them: each group's tickets as Freshdesk and Colliedesk hold them.
export function ImportGroupsReport({ report }: { report: TicketGroupsReport }) {
  const heading = useId();
  const goneHeading = useId();
  if (report.groups.length === 0 && report.missing_at_source.length === 0) return null;
  return <>
    {report.groups.length > 0 && <section aria-labelledby={heading}>
      <h3 id={heading} className="settings-group-label">{m.groups}</h3>
      <table className="import-ledger import-fields">
        <thead><tr><th scope="col">{m.group}</th><th scope="col">{m.tickets}</th><th scope="col">{m.inColliedesk}</th></tr></thead>
        <tbody>{report.groups.map((group) => <tr key={group.external_id} data-short={group.tickets_imported < group.tickets_source || undefined}>
          <th scope="row">{group.name}<small>{about(group)}</small></th>
          <td>{group.tickets_source.toLocaleString('en')}</td><td>{group.tickets_imported.toLocaleString('en')}</td></tr>)}</tbody>
      </table>
    </section>}
    {report.missing_at_source.length > 0 && <section aria-labelledby={goneHeading}>
      <h3 id={goneHeading} className="settings-group-label">{m.gone}</h3>
      <ul className="import-fields-kept">{report.missing_at_source.map((group) => <li key={group.external_id}>{m.goneGroup(group.external_id, group.tickets)}</li>)}</ul>
    </section>}
    {report.groups.length > 0 && <div className="button-row"><a className="button" href="/settings/members?tab=groups">{m.open}</a></div>}
  </>;
}

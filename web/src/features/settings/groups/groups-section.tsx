import { useEffect, useId, useRef, useState } from 'react';
import type { ReactNode } from 'react';
import { ConflictError, InvalidRequestError } from '../../../api/client';
import type { Group, GroupChange, NewGroup } from '../../../api/groups';
import { HelpTip } from '../../../ui/help-tip';
import { RowMenu } from '../row-menu';
import { GroupDialog } from './group-dialog';
import { WaitingInvite } from './waiting-invite';
import type { Inviting } from './waiting-invite';
import type { Teammate } from './group-dialog';
import { groupsMessages as m } from './messages';
import '../fields/fields-settings.css';

export interface GroupsSectionProps {
  groups: Group[];
  limit: number;
  canEdit: boolean;
  team?: Teammate[];
  // Set for a person who may invite those waiting to join.
  inviting?: Inviting;
  // The way to invite someone deactivated in Freshdesk, for a person who may.
  importPage?: ReactNode;
  // The way to the Freshdesk import and to a rule, for a person who may use them.
  importLink?: ReactNode;
  ruleLink?: ReactNode;
  onCreate: (value: NewGroup) => Promise<unknown>;
  // Resolves with the group as stored.
  onChange: (id: string, value: GroupChange) => Promise<Group>;
  onDelete: (id: string) => Promise<unknown>;
  // Reads the groups again, and answers them.
  onReload: () => Promise<Group[] | undefined>;
  // Opens the inbox on the group's conversations.
  onShow?: (id: string) => void;
}

const reason = (error: unknown) => (error instanceof InvalidRequestError ? error.message : m.failed);
const codeOf = (error: unknown) => (error instanceof ConflictError ? error.detail?.code : undefined);

// Who is in the group: the names of those who can work, and how many cannot. Without team:read, only how many.
function peopleOf(group: Group) {
  const active = group.members?.filter((member) => member.active) ?? [];
  const off = (group.members?.length ?? 0) - active.length;
  const who = !group.members ? (group.member_count ? m.people(group.member_count) : m.noOne)
    : [group.members.length === 0 ? m.noOne : active.length ? m.listed(active.map((member) => member.name)) : m.noOneActive, off ? m.deactivatedCount(off) : ''].filter(Boolean).join(' · ');
  return group.imported_from === 'freshdesk' ? `${who} · ${m.fromFreshdesk}` : who;
}

// The list of the team's groups by name, with the archived ones behind a button.
export function GroupsSection({ groups, limit, canEdit, team, inviting, importPage, importLink, ruleLink, onCreate, onChange, onDelete, onReload, onShow }: GroupsSectionProps) {
  const id = useId();
  const [editing, setEditing] = useState<string | 'new'>();
  const [status, setStatus] = useState<{ text: string; undo?: Group; rule?: boolean }>();
  const [problem, setProblem] = useState<string>();
  const [confirming, setConfirming] = useState<{ id: string; what: 'archive' | 'delete' }>();
  const [showArchived, setShowArchived] = useState(false);
  const [busy, setBusy] = useState(false);
  const statusLine = useRef<HTMLParagraphElement>(null);
  const menus = useRef(new Map<string, HTMLButtonElement>());
  const problemLine = useRef<HTMLParagraphElement>(null);
  // The line that takes the focus once drawn: the button or question that led to it is gone.
  const [toLine, setToLine] = useState<'status' | 'problem'>();
  useEffect(() => { if (toLine) { setToLine(undefined); (toLine === 'status' ? statusLine : problemLine).current?.focus(); } }, [toLine]);
  const active = groups.filter((group) => !group.archived_at);
  const archived = groups.filter((group) => group.archived_at);
  const full = active.length >= limit;
  const edited = groups.find((group) => group.id === editing);
  const say = (next: { text: string; undo?: Group; rule?: boolean }) => { setProblem(undefined); setStatus(next); setToLine('status'); };
  const refuse = (text: string) => { setProblem(text); setToLine('problem'); };

  // One change at a time; what it says, done or refused, takes the focus.
  const act = async (work: () => Promise<void>) => {
    if (busy) return;
    setBusy(true);
    setProblem(undefined);
    setStatus(undefined);
    try {
      await work();
    } catch (error) {
      refuse(reason(error));
      await onReload().catch(() => undefined);
    } finally {
      setBusy(false);
      setConfirming(undefined);
    }
  };
  const archive = (group: Group) => void act(async () => {
    const stored = await onChange(group.id, { updated_at: group.updated_at, archived: true });
    say({ text: m.archived(group.name), undo: stored });
  });
  const restore = (group: Group) => void act(async () => {
    try {
      await onChange(group.id, { updated_at: group.updated_at, archived: false });
      say({ text: m.restored(group.name) });
    } catch (error) {
      if (codeOf(error) !== 'group_name_taken') throw error;
      refuse(m.restoreTaken(group.name));
    }
  });
  const remove = (group: Group) => void act(async () => {
    try {
      await onDelete(group.id);
      say({ text: m.deleted(group.name) });
    } catch (error) {
      if (codeOf(error) !== 'group_in_use') throw error;
      refuse(m.inUse);
      await onReload();
    }
  });
  const cancel = (group: Group) => { setConfirming(undefined); menus.current.get(group.id)?.focus(); };

  const add = <button type="button" className="primary-action" disabled={full} aria-describedby={full ? `${id}-head` : undefined} onClick={() => setEditing('new')}>{m.newGroup}</button>;

  const row = (group: Group) => {
    const about = <><span className="fields-name">{group.name}</span><span className="grp-members" id={`${id}-people-${group.id}`}>{peopleOf(group)}</span></>;
    const open = group.open_conversations;
    const waiting = group.archived_at ? [] : group.waiting ?? [];
    const asked = confirming?.id === group.id ? confirming.what : undefined;
    return <li className="fields-row" key={group.id}>
      {canEdit && !group.archived_at
        ? <button type="button" className="fields-main" aria-label={m.edit(group.name)} aria-describedby={`${id}-people-${group.id} ${id}-open-${group.id}`} onClick={() => setEditing(group.id)}>{about}</button>
        : <div className="fields-main">{about}</div>}
      <span className="grp-open" id={`${id}-open-${group.id}`}>{open === null ? '' : m.open(open)}</span>
      {canEdit && (group.archived_at
        ? <button type="button" aria-label={m.restoreName(group.name)} disabled={busy} onClick={() => restore(group)}>{m.restore}</button>
        : <RowMenu label={group.name} buttonRef={(node: HTMLButtonElement | null) => { if (node) menus.current.set(group.id, node); else menus.current.delete(group.id); }} items={[
          { key: 'edit', label: m.editItem, onSelect: () => setEditing(group.id) },
          ...(onShow ? [{ key: 'show', label: m.show, onSelect: () => onShow(group.id) }] : []),
          { key: 'archive', label: m.archive, onSelect: () => (open ? setConfirming({ id: group.id, what: 'archive' }) : archive(group)) },
          ...(group.conversations === 0 ? [{ key: 'delete', label: m.delete, danger: true, onSelect: () => setConfirming({ id: group.id, what: 'delete' }) }] : []),
        ]} />)}
      {(waiting.length > 0 || asked) && <div className="grp-more">
        {waiting.length > 0 && <WaitingInvite group={group} inviting={canEdit ? inviting : undefined} importPage={importPage} />}
        {asked === 'archive' && <div className="import-confirm" role="group" aria-label={m.archiveName(group.name)}>
          <p>{m.confirmArchive(group.name, open ?? 0)}{onShow && <> <button type="button" className="link-button" onClick={() => onShow(group.id)}>{m.showThem}</button></>}</p>
          <div className="button-row"><button type="button" disabled={busy} onClick={() => archive(group)}>{m.archiveGroup}</button>
            <button type="button" className="ghost" autoFocus onClick={() => cancel(group)}>{m.cancel}</button></div></div>}
        {asked === 'delete' && <div className="import-confirm" role="group" aria-label={m.deleteName(group.name)}>
          <p>{m.confirmDelete}</p>
          <div className="button-row"><button type="button" className="danger-action" disabled={busy} onClick={() => remove(group)}>{m.deleteGroup}</button>
            <button type="button" className="ghost" autoFocus onClick={() => cancel(group)}>{m.cancel}</button></div></div>}
      </div>}
    </li>;
  };

  return <section className="settings-card" aria-labelledby={`${id}-title`}>
    <div className="section-heading"><div className="heading-with-tip"><h2 id={`${id}-title`}>{m.title}</h2><HelpTip label={m.title} text={m.tip} /></div><p>{m.lead}</p></div>
    {groups.length > 0 && <div className="fields-head"><span id={`${id}-head`}>{!canEdit ? m.readOnly(active.length) : full ? m.full(active.length, limit) : m.count(active.length)}</span>{canEdit && add}</div>}
    {/* The line stays in the page, so a screen reader hears each new one. */}
    <p ref={statusLine} tabIndex={-1} role="status" className={status ? 'fields-status' : 'sr-only'}>{status && <><span>{status.text}</span>
      {status.undo && <button type="button" onClick={() => restore(status.undo!)}>{m.undo}</button>}
      {status.rule && ruleLink}</>}</p>
    {problem && <p ref={problemLine} tabIndex={-1} role="alert" className="error-copy">{problem}</p>}
    <div className="settings-body settings-rows">
      {groups.length === 0 ? <div className="fields-empty"><h2>{m.emptyTitle}</h2><p>{m.emptyBody}</p>
        {canEdit ? <div className="button-row">{add}{importLink && <>{importLink}<HelpTip label={m.importLink} text={m.importTip} /></>}</div> : <p>{m.emptyReadOnly}</p>}</div>
        : <ol className="fields-list">{active.map(row)}</ol>}
    </div>
    {archived.length > 0 && <>
      <div className="fields-foot"><button type="button" aria-expanded={showArchived} onClick={() => setShowArchived(!showArchived)}>{m.archivedList(archived.length)}</button></div>
      {showArchived && <div className="settings-body settings-rows"><ol className="fields-list">{archived.map(row)}</ol></div>}
    </>}
    {(editing === 'new' || (edited && !edited.archived_at)) && <GroupDialog key={editing} group={edited} team={team}
      names={active.filter((group) => group.id !== editing).map((group) => group.name)} onClose={() => setEditing(undefined)}
      onCreate={async (value) => { await onCreate(value); say({ text: m.added(value.name, value.agent_ids?.length ?? 0), rule: true }); }}
      onChange={async (value) => { const stored = await onChange(edited!.id, value); say({ text: m.saved(stored.name) }); }}
      onReload={async () => (await onReload())?.find((group) => group.id === editing)} />}
  </section>;
}

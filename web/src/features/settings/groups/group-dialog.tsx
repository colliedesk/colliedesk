import { useEffect, useId, useRef, useState } from 'react';
import { ConflictError, InvalidRequestError } from '../../../api/client';
import type { Group, GroupChange, NewGroup } from '../../../api/groups';
import { Dialog, Field } from '../../../ui/dialog';
import { groupsMessages as m } from './messages';

// Past this many people a search is offered.
const searchPast = 8;

export interface Teammate { id: string; name: string; email: string; deactivated: boolean }

export interface GroupDialogProps {
  // The group being edited; none makes one.
  group?: Group;
  // The names of the other groups in use, so a taken one is said before the save.
  names: string[];
  // Who can be put in a group; none when the role cannot see the team.
  team?: Teammate[];
  onClose: () => void;
  onCreate: (value: NewGroup) => Promise<unknown>;
  onChange: (value: GroupChange) => Promise<unknown>;
  // Reads the group again after someone else changed it, and answers what is stored now.
  onReload: () => Promise<Group | undefined>;
}

// GroupDialog makes or edits one group: its name, its people, who still waits to join, and what it handles.
export function GroupDialog({ group: listed, names, team, onClose, onCreate, onChange, onReload }: GroupDialogProps) {
  const id = useId();
  // The group as opened (or reloaded): a list read again behind the dialog must not slip its updated_at into the
  // save, or what someone else changed would be written over without a word.
  const [group, setGroup] = useState(listed);
  // Who was in it then: they are listed first and stay there while boxes are ticked.
  const [before, setBefore] = useState(() => group?.members?.map((member) => member.id) ?? []);
  const [name, setName] = useState(group?.name ?? '');
  const [chosen, setChosen] = useState(before);
  const [description, setDescription] = useState(group?.description ?? '');
  const [dismissed, setDismissed] = useState<string[]>([]);
  const [find, setFind] = useState('');
  const [problem, setProblem] = useState<{ name?: string; form?: string }>({});
  const [conflict, setConflict] = useState(false);
  const [busy, setBusy] = useState(false);
  const [asking, setAsking] = useState(false);
  const [focus, setFocus] = useState<string>();
  const nameBox = useRef<HTMLInputElement>(null);
  const waits = useRef<HTMLUListElement>(null);
  const describe = useRef<HTMLTextAreaElement>(null);
  const added = chosen.filter((each) => !before.includes(each));
  const removed = before.filter((each) => !chosen.includes(each));
  const dirty = name !== (group?.name ?? '') || description !== (group?.description ?? '') || added.length + removed.length + dismissed.length > 0;
  const waiting = (group?.waiting ?? []).filter((person) => !dismissed.includes(person.external_id));
  const people = (team ?? []).filter((person) => !person.deactivated || before.includes(person.id))
    .sort((a, b) => Number(before.includes(b.id)) - Number(before.includes(a.id)) || a.name.localeCompare(b.name));
  const sought = find.trim().toLowerCase();
  const shown = sought ? people.filter((person) => `${person.name} ${person.email}`.toLowerCase().includes(sought)) : people;
  useEffect(() => {
    if (focus === undefined) return;
    (waits.current?.querySelector<HTMLElement>(`button[data-id="${focus}"]`) ?? describe.current)?.focus();
    setFocus(undefined);
  }, [focus]);
  const close = () => { if (dirty && !asking) setAsking(true); else onClose(); };
  const dismiss = (external: string) => {
    const at = waiting.findIndex((person) => person.external_id === external);
    setFocus(waiting[at + 1]?.external_id ?? '');
    setDismissed((now) => [...now, external]);
  };
  const reload = async () => {
    const stored = await onReload();
    if (!stored) return;
    const members = stored.members?.map((member) => member.id) ?? [];
    setGroup(stored);
    setBefore(members);
    setChosen(members);
    setName(stored.name);
    setDescription(stored.description);
    setDismissed([]);
    setFind('');
    setProblem({});
    setConflict(false);
    nameBox.current?.focus();
  };
  const submit = async () => {
    if (busy || conflict) return;
    const trimmed = name.trim();
    const wrong = !trimmed ? m.nameRequired : names.some((other) => other.toLowerCase() === trimmed.toLowerCase()) ? m.nameTaken : undefined;
    setProblem({ name: wrong });
    if (wrong) {
      nameBox.current?.focus();
      return;
    }
    setBusy(true);
    try {
      if (!group) await onCreate({ name: trimmed, ...(description.trim() ? { description: description.trim() } : {}), ...(chosen.length ? { agent_ids: chosen } : {}) });
      else {
        const changes: GroupChange = {
          ...(trimmed !== group.name ? { name: trimmed } : {}),
          ...(description.trim() !== group.description ? { description: description.trim() } : {}),
          ...(added.length ? { add_agent_ids: added } : {}),
          ...(removed.length ? { remove_agent_ids: removed } : {}),
          ...(dismissed.length ? { dismiss_waiting: dismissed } : {}),
        };
        if (Object.keys(changes).length > 0) await onChange({ updated_at: group.updated_at, ...changes });
      }
      onClose();
    } catch (error) {
      const code = error instanceof ConflictError ? error.detail?.code : undefined;
      if (code === 'changed_elsewhere') setConflict(true);
      else if (code === 'group_name_taken') { setProblem({ name: m.nameTaken }); nameBox.current?.focus(); }
      else setProblem({ form: error instanceof InvalidRequestError ? error.message : m.failed });
    } finally {
      setBusy(false);
    }
  };

  return <Dialog title={group ? m.editTitle(group.name) : m.newGroup} closeLabel={m.close} onClose={close} onSubmit={() => void submit()}
    footer={asking ? <><span role="alert">{m.discardAsk}</span><button type="button" className="ghost" onClick={onClose}>{m.discard}</button><button type="button" autoFocus onClick={() => setAsking(false)}>{m.keep}</button></>
      : <><button type="button" className="ghost" onClick={close}>{m.cancel}</button><button type="submit" className="primary-action" disabled={conflict} aria-disabled={busy || undefined}>{busy ? m.saving : group ? m.save : m.createGroup}</button></>}>
    {conflict && <div className="notice" role="alert"><span>{m.changed}</span> <button type="button" autoFocus onClick={() => void reload()}>{m.reload}</button></div>}
    <Field id={`${id}-name`} label={m.name} error={problem.name}>{(props) => <input {...props} ref={nameBox} autoFocus maxLength={80} autoComplete="off" placeholder={m.namePlaceholder}
      value={name} onChange={(event) => { setName(event.target.value); setProblem((now) => ({ ...now, name: undefined })); }} />}</Field>
    {team ? <fieldset className="grp-people"><legend className="sr-only">{m.peopleTitle}</legend>
      <div className="grp-people-head"><span className="field-label" aria-hidden="true">{m.peopleTitle}</span><span>{m.chosen(chosen.length)}</span></div>
      {people.length > searchPast && <input type="search" aria-label={m.findPerson} placeholder={m.findPerson} value={find} onChange={(event) => setFind(event.target.value)}
        onKeyDown={(event) => { if (event.key === 'Enter') event.preventDefault(); }} />}
      {sought && shown.length === 0 ? <p className="muted-copy">{m.noMatch}</p> : <ul>{shown.map((person) => <li key={person.id}><label>
        <input type="checkbox" checked={chosen.includes(person.id)} onChange={(event) => { const on = event.target.checked; setChosen((now) => (on ? [...now, person.id] : now.filter((each) => each !== person.id))); }} />
        <span>{person.deactivated ? m.deactivated(person.name) : person.name}<small>{person.email}</small></span></label></li>)}</ul>}
    </fieldset> : <p className="muted-copy" data-quiet="state">{m.noTeam}</p>}
    {waiting.length > 0 && <div className="grp-waits"><span className="field-label">{m.waitingTitle}</span>
      <ul ref={waits}>{waiting.map((person) => <li key={person.external_id}><span>{person.name} · {person.invited ? m.invited : person.email}{person.inactive_at_source && !person.invited ? ` · ${m.gone}` : ''}</span>
        <button type="button" className="link-button" data-id={person.external_id} aria-label={m.removeWaiting(person.name)} onClick={() => dismiss(person.external_id)}>{m.remove}</button></li>)}</ul>
      <span className="help field-note">{m.joinWhen}</span></div>}
    <div className="field"><label className="field-label" htmlFor={`${id}-handles`}>{m.handles}</label>
      <textarea id={`${id}-handles`} ref={describe} className="grp-desc" rows={2} maxLength={500} aria-describedby={`${id}-handles-help`} placeholder={m.handlesPlaceholder}
        value={description} onChange={(event) => setDescription(event.target.value)} />
      <span id={`${id}-handles-help`} className="help field-note">{m.handlesHelp}</span></div>
    {problem.form && <p role="alert" className="error-copy">{problem.form}</p>}
  </Dialog>;
}

import { useEffect, useRef, useState } from 'react';
import type { Ref } from 'react';
import type { Group } from '../../../api/groups';
import { messages } from '../../../messages';
import { CheckIcon, MinusIcon } from '../../../ui/icons';
import { groupMessages as m } from './group-messages';
import './group-row.css';

// The choices inside the Group and Assignee menus of the details and the bulk bar (#442). Each sits in a box of its
// own that takes the focus, so a press that blurs a field (Safari gives a pressed button none) or a list that changes
// in place does not leave the menu, which closes when the focus does (action-menu.tsx).

const manyGroups = 10;
const manyPeople = 8;

// As fields/field-messages does it; importing that one here splits its chunk and lists the new one in the first bundle.
const plain = (text: string) => text.normalize('NFD').replace(/\p{Diacritic}/gu, '').toLowerCase();

// name is what the list shows; fullName is searched too, where it says more.
export interface Person { id: string; name: string; fullName?: string; deactivated?: boolean }

// Whether every, some or none of what is picked is there: a tick, a dash or nothing, as the Tags menu has it.
export type Held = boolean | 'mixed';

const Choice = ({ on, label, small, last, onPick }: { on: Held; label: string; small?: string; last?: boolean; onPick: () => void }) => <li className={last ? 'grp-last' : undefined}>
  <button type="button" aria-pressed={on} onClick={onPick}>{on === 'mixed' ? <MinusIcon /> : on ? <CheckIcon /> : <span />}<span>{label}{small && <> <small>{small}</small></>}</span></button></li>;

const Find = ({ label, value, onChange }: { label: string; value: string; onChange: (value: string) => void }) =>
  <input type="search" aria-label={label} placeholder={label} value={value} onChange={(event) => onChange(event.target.value)}
    onKeyDown={(event) => { if (event.key === 'Enter') event.preventDefault(); }} />;

// The groups in use by name, then No group (null). held says whether what is picked is in each.
export function GroupChoices({ groups, held, onPick, box }: { groups: Group[]; held: (id: string | null) => Held; onPick: (id: string | null) => void; box?: Ref<HTMLDivElement> }) {
  const [find, setFind] = useState('');
  const shown = find ? groups.filter((group) => plain(group.name).includes(plain(find))) : groups;
  return <div className="grp-menu" ref={box} tabIndex={-1}>
    {groups.length > manyGroups && <Find label={m.findGroup} value={find} onChange={setFind} />}
    {find && shown.length === 0 && <p>{m.noGroupMatches}</p>}
    <ul>{shown.map((group) => <Choice key={group.id} on={held(group.id)} label={group.name} onPick={() => onPick(group.id)} />)}
      <Choice on={held(null)} label={m.noGroup} last onPick={() => onPick(null)} /></ul>
  </div>;
}

interface PeopleProps {
  group: Group;
  // Everyone who can be assigned, deactivated ones only when they hold it.
  people: Person[];
  // Who holds it: undefined where several conversations are picked, and nothing is ticked.
  holder?: string | null;
  currentAgentId?: string;
  onPick: (id: string | null) => void;
}

// PeopleChoices offers the people of the group, then whoever holds it from outside, and the way to everyone else.
export function PeopleChoices({ group, people, holder, currentAgentId, onPick }: PeopleProps) {
  const box = useRef<HTMLDivElement>(null);
  const [outside, setOutside] = useState(false);
  const [find, setFind] = useState('');
  useEffect(() => {
    if (outside) (box.current?.querySelector<HTMLElement>('input') ?? box.current?.querySelector<HTMLElement>('button'))?.focus();
  }, [outside]);
  const members = (group.members ?? []).filter((member) => member.active);
  const everyone = outside || members.length === 0;
  const inGroup = new Set(members.map((member) => member.id));
  // Me first, then by name; in the short list only the group's people.
  const first = (list: Person[]) => [...list].sort((a, b) => Number(b.id === currentAgentId) - Number(a.id === currentAgentId) || a.name.localeCompare(b.name));
  const listed = first(everyone ? people : people.filter((person) => inGroup.has(person.id)));
  const searching = everyone && people.length > manyPeople;
  const shown = searching && find ? listed.filter((person) => [person.name, person.fullName ?? ''].some((name) => plain(name).includes(plain(find)))) : listed;
  const held = !everyone && holder && !inGroup.has(holder) ? people.find((person) => person.id === holder) : undefined;
  const item = (person: Person, small?: string) => <Choice key={person.id} on={person.id === holder} small={small} onPick={() => onPick(person.id)}
    label={person.id === currentAgentId ? messages.assignToMe : person.name} />;
  return <div className="grp-menu" ref={box} tabIndex={-1}>
    {!outside && members.length === 0 && <p>{m.noOneActive(group.name)}</p>}
    {searching && <Find label={m.findPerson} value={find} onChange={setFind} />}
    {searching && shown.length === 0 && <p>{m.noOneMatches}</p>}
    <ul>
      {shown.map((person) => item(person, person.deactivated ? messages.deactivatedSuffix : undefined))}
      {held && item(held, held.deactivated ? messages.deactivatedSuffix : m.notIn(group.name))}
      <Choice on={holder === null} label={messages.unassigned} last onPick={() => onPick(null)} />
    </ul>
    {!everyone && <button type="button" onClick={() => {
      // The focus stays on the box while the list is drawn anew, then goes into it.
      box.current?.focus();
      setOutside(true);
    }}><span /><span>{m.outside(group.name)}</span></button>}
  </div>;
}

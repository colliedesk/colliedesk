import { QueryClientContext } from '@tanstack/react-query';
import { useContext, useEffect, useState } from 'react';
import { groupsQuery } from '../../../api/groups';
import type { Group } from '../../../api/groups';

// Its own words, as the menus have them: a chunk shared with the menus would be listed in the first bundle.
export const filterWords = {
  group: 'Group',
  noGroup: 'No group',
  myGroups: 'My groups',
  deletedGroup: 'Deleted group',
  archived: (name: string) => `${name} (archived)`,
  findGroup: 'Find a group',
  noGroupMatches: 'No group matches.',
};
const m = filterWords;

// Past this many groups a search is offered.
const manyGroups = 10;

// The workspace's groups, archived ones too, once they are wanted: from the app's query cache, which the sidebar fills.
export function useGroupList(asked: boolean): Group[] | undefined {
  const client = useContext(QueryClientContext);
  const [list, setList] = useState<Group[]>();
  useEffect(() => {
    if (!asked) return undefined;
    let live = true;
    const load = client ? client.fetchQuery({ ...groupsQuery, staleTime: 30_000 }) : groupsQuery.queryFn();
    load.then((value) => { if (live) setList(value.items); }, () => {});
    return () => { live = false; };
  }, [client, asked]);
  return list;
}

// What a value of the group filter is called: a group's id, mine or none. Until the list is read, an id has no name.
export function groupLabel(value: string, list: Group[] | undefined): string {
  if (value === 'mine') return m.myGroups;
  if (value === 'none') return m.noGroup;
  const group = list?.find((item) => item.id === value);
  return !group ? (list ? m.deletedGroup : '…') : group.archived_at ? m.archived(group.name) : group.name;
}

// The Group choices of the Filter menu (#442). A workspace with no group in use has none, unless one is filtered on.
export function GroupFilter({ value, opened, onChange }: { value: string[]; opened: boolean; onChange: (values: string[]) => void }) {
  const list = useGroupList(opened || value.length > 0);
  const [find, setFind] = useState('');
  const offered = (list ?? []).filter((group) => !group.archived_at || value.includes(group.id));
  if (!list || (offered.length === 0 && value.length === 0)) return null;
  const shown = find ? offered.filter((group) => group.name.toLowerCase().includes(find.trim().toLowerCase())) : offered;
  const check = (item: string, label: string) => <label key={item} className="check-row"><input type="checkbox" checked={value.includes(item)}
    onChange={(event) => onChange(event.currentTarget.checked ? [...value, item] : value.filter((each) => each !== item))} /><span>{label}</span></label>;
  return <fieldset><legend>{m.group}</legend>
    {offered.length > manyGroups && <input className="ff-find" type="search" aria-label={m.findGroup} placeholder={m.findGroup} value={find} onChange={(event) => setFind(event.target.value)} />}
    {(value.includes('mine') || list.some((group) => group.mine && !group.archived_at)) && check('mine', m.myGroups)}
    {shown.map((group) => check(group.id, groupLabel(group.id, list)))}
    {shown.length === 0 && find && <p className="filter-hint">{m.noGroupMatches}</p>}
    {check('none', m.noGroup)}
  </fieldset>;
}

import { useQuery } from '@tanstack/react-query';
import { useEffect, useRef, useState } from 'react';
import { groupsQuery, inUse } from '../../api/groups';
import type { InboxQuery } from '../../lib/inbox-query';
import { queryOf } from '../../lib/inbox-query-edit';
import { onView } from '../../lib/inbox-scope';
import { groupMessages as m } from '../inbox/groups/group-messages';
import { SidebarSection } from './sidebar-parts';

// Past this many, the rest wait behind "Show all".
const few = 10;

// SidebarGroups lists your groups, or every one when you are in none (#442), each a link to its conversations, as
// a saved view does. The group on screen is listed whatever else is shown.
export function SidebarGroups({ current, hrefOf }: { current: InboxQuery | undefined; hrefOf: (query: InboxQuery) => string }) {
  const groups = useQuery(groupsQuery);
  const [all, setAll] = useState(false);
  const [opened, setOpened] = useState(false);
  const eleventh = useRef<HTMLAnchorElement>(null);
  useEffect(() => { if (opened) { setOpened(false); eleventh.current?.focus(); } }, [opened]);
  const used = inUse(groups.data?.items);
  const mine = used.filter((group) => group.mine);
  const offered = mine.length ? mine : used;
  const isOpen = (id: string) => current !== undefined && onView(current, { group: [id] });
  const shown = used.filter((group) => isOpen(group.id) || (offered.includes(group) && (all || offered.indexOf(group) < few)));
  if (shown.length === 0) return null;
  return <SidebarSection title={m.groups}>{[
    ...shown.map((group) => <li key={group.id}>
      <a ref={group === offered[few] ? eleventh : undefined} href={hrefOf(queryOf({ group: [group.id] }))} className="rail-link" aria-current={isOpen(group.id) ? 'page' : undefined} title={group.name}>
        <span className="view-mark" data-mark="none" aria-hidden="true" /><span className="rail-label">{group.name}</span></a></li>),
    ...(offered.length > few ? [<li key="more"><button type="button" className="rail-link sidebar-more" aria-expanded={all}
      onClick={() => { setAll(!all); setOpened(!all); }}><span className="view-mark" aria-hidden="true" /><span className="rail-label">{all ? m.showFewer : m.showAll(offered.length)}</span></button></li>] : []),
  ]}</SidebarSection>;
}

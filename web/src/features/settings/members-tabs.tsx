import { useId } from 'react';
import type { ReactNode } from 'react';
import { panelID, tabID, Tabs } from '../../ui/tabs';
import type { TabChange } from '../../ui/tabs';
import type { MembersTab } from './settings-anchors';
import { settingsMessages } from './settings-messages';
import { Part, PartUnavailable } from '../../ui/lazy-part';
import { groupsPart } from './groups/groups-part';

interface MembersTabsProps {
  tab: MembersTab;
  onTab: (tab: MembersTab, how: TabChange) => void;
  people: ReactNode;
  invites: ReactNode;
  advanced: ReactNode;
  // How many people and pending invites the tabs count, once known.
  counts: { people?: number; invites?: number; groups?: number };
}

// MembersTabs is the page's four views: the people, the invites that add to them, the groups they are in, and the
// roles under Advanced. One panel is drawn at a time.
export function MembersTabs({ tab, onTab, people, invites, advanced, counts }: MembersTabsProps) {
  const prefix = useId();
  const tabs = [
    { id: 'people' as const, label: settingsMessages.tabPeople, count: counts.people }, { id: 'invites' as const, label: settingsMessages.tabInvites, count: counts.invites },
    { id: 'groups' as const, label: settingsMessages.tabGroups, count: counts.groups }, { id: 'advanced' as const, label: settingsMessages.tabAdvanced },
  ];
  return <>
    <Tabs label={settingsMessages.membersTabs} variant="underline" tabs={tabs} value={tab} onChange={onTab} prefix={prefix} />
    <div role="tabpanel" id={panelID(prefix, tab)} aria-labelledby={tabID(prefix, tab)} className="settings-tab-panel">
      {tab === 'people' && people}
      {tab === 'invites' && invites}
      {tab === 'groups' && <Part part={groupsPart} failed={<PartUnavailable />} render={({ GroupsTab }) => <GroupsTab />} />}
      {tab === 'advanced' && advanced}
    </div>
  </>;
}

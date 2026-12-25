import { Fragment, useContext } from 'react';
import { QueryClientContext } from '@tanstack/react-query';
import type { Generated } from '../api/schemas';
import { messages } from '../messages';
import { Icon } from '../ui/icons';

// What a saved reply does when it is sent (#117, "macros"): the one summary every place shows, the Settings list,
// history, trash, the reply box picker and its chip. Only lazy parts import this module: the first bundle has none of it.
export type SavedReplyActions = Generated<'SavedReplyActions'>;
type Status = NonNullable<SavedReplyActions['status']>;

export const noActions: SavedReplyActions = { status: null, priority: null, assignee: null, add_tags: [], remove_tags: [] };

// hasActions: whether sending the reply changes anything besides the text.
export const hasActions = (actions: SavedReplyActions | undefined): actions is SavedReplyActions =>
  Boolean(actions && (actions.status || actions.priority || actions.assignee || actions.add_tags.length > 0 || actions.remove_tags.length > 0));

export const onSendMessages = {
  onSend: 'On send:',
  onReply: 'On reply:',
  noActions: 'No actions',
  sets: (status: string) => `Sets ${status}`,
  priority: (priority: string) => `${priority} priority`,
  assignsToMe: 'Assigns to me',
  assignsTo: 'Assigns to ',
  unassigns: 'Unassigns',
  deactivated: (name: string) => `${name} (deactivated)`,
  removedTeammate: 'a removed teammate',
  adds: (tags: string) => `Adds ${tags}`,
  removes: (tags: string) => `Removes ${tags}`,
  more: (count: number) => ` +${count}`,
};

// A part of the summary: its words, and the part that names something gone (a deactivated teammate), marked apart.
export interface OnSendPart { text: string; gone?: string }

interface PartsOptions {
  // Whether a teammate cannot be assigned any more (deactivated or removed); their name is then marked.
  inactive?: (agentId: string) => boolean;
  // The most tag names a list shows before "+n"; every name when left out (the Settings list cuts the line instead).
  most?: number;
}

const tagList = (tags: { name: string }[], most = Infinity) =>
  tags.slice(0, most).map((tag) => tag.name).join(', ') + (tags.length > most ? onSendMessages.more(tags.length - most) : '');

// onSendParts says what the actions do, in a fixed order: status, priority, assignee, tags added, tags removed.
export function onSendParts(actions: SavedReplyActions, { inactive, most }: PartsOptions = {}): OnSendPart[] {
  const m = onSendMessages;
  const parts: OnSendPart[] = [];
  if (actions.status) parts.push({ text: m.sets(messages.statuses[actions.status]) });
  if (actions.priority) parts.push({ text: m.priority(messages.priorities[actions.priority]) });
  const who = actions.assignee;
  if (who === 'me') parts.push({ text: m.assignsToMe });
  else if (who === 'nobody') parts.push({ text: m.unassigns });
  else if (who) {
    const name = who.name ?? m.removedTeammate;
    parts.push(who.name === null || inactive?.(who.agent_id) ? { text: m.assignsTo, gone: m.deactivated(name) } : { text: m.assignsTo + name });
  }
  if (actions.add_tags.length > 0) parts.push({ text: m.adds(tagList(actions.add_tags, most)) });
  if (actions.remove_tags.length > 0) parts.push({ text: m.removes(tagList(actions.remove_tags, most)) });
  return parts;
}

// onSendText is the summary as one line of words, for a title, a label or a screen reader.
export const onSendText = (actions: SavedReplyActions, options?: PartsOptions) =>
  onSendParts(actions, options).map((part) => part.text + (part.gone ?? '')).join(' · ');

// The 12 px bolt that marks the summary wherever it shows.
export const ZapIcon = () => <Icon><path d="M13 2 3 14h9l-1 8 10-12h-9l1-8z" /></Icon>;

// OnSendLine is the summary under a reply's text: "On send: …" in the list, the trash, the history and the requests. A
// reply without actions has no line, except in the history (always), where "No actions" records that a version had none.
export function OnSendLine({ actions, inactive, always = false }: { actions: SavedReplyActions | undefined; inactive?: (agentId: string) => boolean; always?: boolean }) {
  const parts = actions ? onSendParts(actions, { inactive }) : [];
  if (parts.length === 0 && !always) return null;
  const words = parts.length === 0 ? onSendMessages.noActions : `${onSendMessages.onSend} ${parts.map((part) => part.text + (part.gone ?? '')).join(' · ')}`;
  // Plain words but the gone name: .saved-reply-text span (components.css) would grey and clip every span.
  return <p className="on-send-line" title={words}><ZapIcon />
    <span>{parts.length === 0 ? words : <>{`${onSendMessages.onSend} `}{parts.map((part, index) => <Fragment key={index}>{index > 0 && ' · '}{part.text}
      {part.gone && <span className="on-send-gone">{part.gone}</span>}</Fragment>)}</>}</span></p>;
}

// Statuses a saved reply may set (never Spam).
export const actionStatuses: Status[] = ['open', 'pending', 'resolved', 'closed'];

// useInactive says, from the team the app has read (Settings, the inbox's details), whether a teammate is deactivated,
// so the reply box marks them as Settings does. Without that list nobody is marked.
export function useInactive(): (agentId: string) => boolean {
  const team = useContext(QueryClientContext)?.getQueryData<{ items: { id: string; deactivated_at: string | null }[] }>(['agents'])?.items;
  return (agentId) => team?.some((person) => person.id === agentId && person.deactivated_at !== null) ?? false;
}

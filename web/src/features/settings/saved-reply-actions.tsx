import { useEffect, useId, useRef } from 'react';
import type { Generated } from '../../api/schemas';
import { actionStatuses, noActions } from '../../lib/on-send';
import type { SavedReplyActions } from '../../lib/on-send';
import { messages } from '../../messages';
import { HelpTip } from '../../ui/help-tip';
import { PlusIcon, TriangleAlertIcon } from '../../ui/icons';
import { TagPicker } from './action-fields';
import type { TagChoice } from './action-fields';
import { priorityMark } from './rules/rule-summary';
import { savedReplyMessages as m } from './saved-reply-messages';

type Status = NonNullable<SavedReplyActions['status']>;
type Priority = NonNullable<SavedReplyActions['priority']>;
const priorities: Priority[] = ['urgent', 'high', 'normal', 'low'];
// The most tags a reply adds, and the most it removes (the server's limit).
export const maxReplyTags = 20;

// A teammate the Assign to list offers; one who is deactivated is offered only while a reply still names them.
export interface Teammate { id: string; name: string; active: boolean }

// What the form holds: the actions as the person is setting them. assignee is '' (don't change), 'me', 'nobody' or an id.
export interface ActionsDraft { status: Status | ''; priority: Priority | ''; assignee: string; add: string[]; remove: string[] }

export const draftOfActions = (actions: SavedReplyActions = noActions): ActionsDraft => ({
  status: actions.status ?? '', priority: actions.priority ?? '',
  assignee: actions.assignee === null ? '' : typeof actions.assignee === 'string' ? actions.assignee : actions.assignee.agent_id,
  add: actions.add_tags.map((tag) => tag.id), remove: actions.remove_tags.map((tag) => tag.id),
});

export const emptyActions: ActionsDraft = draftOfActions();

// inputOfActions is the request's actions: only what the person set ({} for none, which makes it a plain saved reply).
export const inputOfActions = (draft: ActionsDraft): Generated<'SavedReplyActionsInput'> => ({
  ...(draft.status ? { status: draft.status } : {}), ...(draft.priority ? { priority: draft.priority } : {}),
  ...(draft.assignee === 'me' || draft.assignee === 'nobody' ? { assignee: draft.assignee } : draft.assignee ? { assignee: { agent_id: draft.assignee } } : {}),
  ...(draft.add.length > 0 ? { add_tag_ids: draft.add } : {}), ...(draft.remove.length > 0 ? { remove_tag_ids: draft.remove } : {}),
});

export const sameActions = (a: ActionsDraft, b: ActionsDraft) => JSON.stringify(inputOfActions(a)) === JSON.stringify(inputOfActions(b));
export const anyAction = (draft: ActionsDraft) => Object.keys(inputOfActions(draft)).length > 0;

// bothWays names the tags the draft both adds and removes, which the server refuses.
export function bothWays(draft: ActionsDraft, nameOf: (id: string) => string): string[] {
  return draft.remove.filter((id) => draft.add.includes(id)).map(nameOf);
}

interface ActionFieldsProps {
  draft: ActionsDraft;
  onChange: (draft: ActionsDraft) => void;
  // The actions saved on the reply, so the names of tags and of a teammate the lists lack (deleted, deactivated) still show.
  saved?: SavedReplyActions;
  team: Teammate[];
  tags: TagChoice[];
  // Remove all actions: the fieldset closes and the reply becomes a plain saved reply.
  onRemoveAll: () => void;
  // Opened by Add actions: focus goes to Status.
  focusFirst?: boolean;
}

// ActionFields is the Actions fieldset of the saved reply form (spec #117 §3): status, priority, assignee and the tags
// added and removed when the reply is sent, with Remove all actions at its foot.
export function ActionFields({ draft, onChange, saved, team, tags, onRemoveAll, focusFirst = false }: ActionFieldsProps) {
  const ids = useId();
  const status = useRef<HTMLSelectElement>(null);
  useEffect(() => { if (focusFirst) status.current?.focus(); }, [focusFirst]);
  const set = (change: Partial<ActionsDraft>) => onChange({ ...draft, ...change });
  const known = [...(saved?.add_tags ?? []), ...(saved?.remove_tags ?? [])];
  const nameOf = (id: string) => tags.find((tag) => tag.id === id)?.name ?? known.find((tag) => tag.id === id)?.name ?? id;
  const both = bothWays(draft, nameOf);
  const named = saved?.assignee && typeof saved.assignee === 'object' ? saved.assignee : undefined;
  const chosen = team.find((person) => person.id === draft.assignee);
  const people = team.filter((person) => person.active);
  // A teammate the list does not offer: deactivated or removed (marked, kept chosen until the person picks another), or
  // a team this role cannot read (shown by the name the reply holds, unmarked).
  const unlisted = draft.assignee && draft.assignee !== 'me' && draft.assignee !== 'nobody' && !people.some((person) => person.id === draft.assignee)
    ? chosen?.name ?? (named?.agent_id === draft.assignee ? named.name : null) ?? draft.assignee : undefined;
  const gone = unlisted && team.length > 0 ? unlisted : undefined;
  return (
    <fieldset className="on-send-fields" aria-describedby={`${ids}-tip`}>
      <legend><span className="heading-with-tip"><span>{m.actionsLegend}</span><HelpTip label={m.actionsAbout} text={m.actionsWhy} /></span></legend>
      <span id={`${ids}-tip`} className="sr-only">{m.actionsWhy}</span>
      <div className="rule-actions">
        <div className="rule-action">
          <label htmlFor={`${ids}-status`}>{m.actionStatus}</label>
          <select id={`${ids}-status`} ref={status} value={draft.status} onChange={(event) => set({ status: event.target.value as Status | '' })}>
            <option value="">{m.dontChange}</option>
            {actionStatuses.map((value) => <option key={value} value={value}>{messages.statuses[value]}</option>)}
          </select>
        </div>
        <div className="rule-action">
          <label htmlFor={`${ids}-priority`}>{m.actionPriority}</label>
          <select id={`${ids}-priority`} value={draft.priority} onChange={(event) => set({ priority: event.target.value as Priority | '' })}>
            <option value="">{m.dontChange}</option>
            {priorities.map((value) => <option key={value} value={value}>{`${priorityMark[value]} ${messages.priorities[value]}`}</option>)}
          </select>
        </div>
        <div className="rule-action">
          <label htmlFor={`${ids}-assign`}>{m.actionAssignTo}</label>
          <select id={`${ids}-assign`} value={draft.assignee} onChange={(event) => set({ assignee: event.target.value })}>
            <option value="">{m.dontChange}</option>
            <option value="me">{m.assignMe}</option>
            <option value="nobody">{m.assignNobody}</option>
            {people.map((person) => <option key={person.id} value={person.id}>{person.name}</option>)}
            {unlisted && <option value={draft.assignee}>{gone ? `${gone} (deactivated)` : unlisted}</option>}
          </select>
          {gone && <p className="field-note warn-copy" data-quiet="state"><TriangleAlertIcon /><span>{m.assigneeGone(gone)}</span></p>}
        </div>
        <TagPicker label={m.addTags} menuLabel={m.tagsToAdd} tags={tags} known={known} chosen={draft.add} onChange={(add) => set({ add })} max={maxReplyTags} fullText={m.addTagsFull} />
        <TagPicker label={m.removeTags} menuLabel={m.tagsToRemove} tags={tags} known={known} chosen={draft.remove} onChange={(remove) => set({ remove })} max={maxReplyTags} fullText={m.removeTagsFull}
          problem={both.length > 0 ? both.map((tag) => m.tagInBoth(tag)).join(' ') : undefined} />
      </div>
      <div className="on-send-foot"><button type="button" className="link-action" onClick={onRemoveAll}>{m.removeAllActions}</button></div>
    </fieldset>
  );
}

// AddActions opens the fieldset of a reply that has none, so a plain reply never shows five controls.
export function AddActions({ onOpen }: { onOpen: () => void }) {
  return <button type="button" className="add-actions" aria-expanded={false} onClick={onOpen}><PlusIcon />{m.addActions}</button>;
}

import { lazy, Suspense, useEffect, useRef, useState } from 'react';
import { ChangedElsewhereError, InvalidRequestError } from '../../api/client';
import type { Generated, SavedReply, SavedReplyVersionPage, TrashedSavedReplyPage } from '../../api/schemas';
import { OnSendLine } from '../../lib/on-send';
import { formatDate } from '../../lib/format-date';
import { savedReplyChangeText } from '../../lib/saved-reply-change';
import { messages } from '../../messages';
import { HelpTip } from '../../ui/help-tip';
import type { TagChoice } from './action-fields';
import { ActionFields, AddActions, anyAction, bothWays, draftOfActions, emptyActions, inputOfActions, sameActions } from './saved-reply-actions';
import type { ActionsDraft, Teammate } from './saved-reply-actions';
import { savedReplyMessages } from './saved-reply-messages';
import { Refused, useConfirmDrop, useSaveChanges, useSettingsEdit } from './settings-edits';
import { settingsMessages } from './settings-messages';
import './saved-replies.css';

// History and the trash are opened rarely, so their code loads only when one is opened.
const SavedReplyHistory = lazy(() => import('./saved-reply-panels').then((module) => ({ default: module.SavedReplyHistory })));
const SavedReplyTrash = lazy(() => import('./saved-reply-panels').then((module) => ({ default: module.SavedReplyTrash })));

interface SavedRepliesSectionProps {
  replies: SavedReply[];
  // Each action resolves when the server accepted it and rejects with the reason when it did not.
  // actions is left out for a reply without any (a plain saved reply).
  onCreate: (title: string, body: string, actions?: ActionInput) => Promise<unknown>;
  // updated_at is the version this form was opened on; the server refuses the edit if the reply was saved since.
  // actions is sent only when the form changed them, and then replaces them all.
  onUpdate: (id: string, change: { title: string; body: string; updated_at: string; actions?: ActionInput }) => Promise<unknown>;
  // updatedAt is the version the person saw; the server refuses the delete if the reply was saved since.
  onDelete: (id: string, updatedAt: string) => Promise<unknown>;
  // Loads the list again; used after an edit was refused because someone else saved first.
  onReload?: () => void;
  loadHistory: (id: string, beforeVersion?: number) => Promise<SavedReplyVersionPage>;
  // Makes an earlier version current; updated_at is the version of the reply the list shows.
  onRestoreVersion: (id: string, version: number, updatedAt: string) => Promise<unknown>;
  loadTrash: (cursor?: string) => Promise<TrashedSavedReplyPage>;
  onUndelete: (id: string, updatedAt: string) => Promise<unknown>;
  timezone?: string;
  // now dates the days left in the trash; tests fix it.
  now?: Date;
  // The teammates and tags the actions offer (#117); without them only Me, Nobody and the reply's own show.
  team?: Teammate[];
  tags?: TagChoice[];
}

type ActionInput = Generated<'SavedReplyActionsInput'>;
const noTeam: Teammate[] = [];
const noTags: TagChoice[] = [];
// An edit in progress: its fields, and whether its Actions fieldset is open.
interface Editing { id: string; title: string; body: string; actions: ActionsDraft; open: boolean }

// Every agent manages the shared saved replies, so nothing here depends on the role.
export function SavedRepliesSection({ replies, onCreate, onUpdate, onDelete, onReload, loadHistory, onRestoreVersion, loadTrash, onUndelete, timezone = 'UTC', now, team = noTeam, tags = noTags }: SavedRepliesSectionProps) {
  const [title, setTitle] = useState('');
  const [body, setBody] = useState('');
  const [actions, setActions] = useState<ActionsDraft>(emptyActions);
  // The new reply's Actions fieldset, closed until Add actions; opening it moves focus to Status.
  const [actionsOpen, setActionsOpen] = useState(false);
  const [focusActions, setFocusActions] = useState(false);
  const [editing, setEditing] = useState<Editing | null>(null);
  // A teammate the team list names as deactivated is marked wherever a reply assigns them.
  const inactive = (agentId: string) => team.some((person) => person.id === agentId && !person.active);
  const tagName = (id: string) => tags.find((tag) => tag.id === id)?.name
    ?? replies.flatMap((reply) => [...reply.actions.add_tags, ...reply.actions.remove_tags]).find((tag) => tag.id === id)?.name ?? id;
  // A tag both added and removed is refused before it reaches the server, with the same words the field shows.
  const refuseBoth = (draft: ActionsDraft) => {
    const both = bothWays(draft, tagName);
    if (both.length === 0) return undefined;
    const reason = savedReplyMessages.tagsInBoth(both.join(', '));
    setProblem(reason);
    return Promise.reject(new Refused(reason));
  };
  const resetNew = () => { setTitle(''); setBody(''); setActions(emptyActions); setActionsOpen(false); setFocusActions(false); };
  const [confirming, setConfirming] = useState<string | null>(null);
  const [problem, setProblem] = useState<string>();
  const [busy, setBusy] = useState(false);
  const [stale, setStale] = useState(false);
  // The add form is closed until asked for, so the list is what the section shows first.
  const [adding, setAdding] = useState(false);
  // Closing the form (added or cancelled) puts focus back on the button that opened it.
  const newButton = useRef<HTMLButtonElement>(null);
  const [returnFocus, setReturnFocus] = useState(false);
  useEffect(() => { if (returnFocus && !adding) { newButton.current?.focus(); setReturnFocus(false); } }, [returnFocus, adding]);
  const closeAdd = () => { setAdding(false); setReturnFocus(true); };
  // One panel at a time: a reply's history (its id) or the trash. Closing one puts focus back on its button.
  const [panel, setPanel] = useState<string | null>(null);
  const opener = useRef<HTMLButtonElement | null>(null);
  const openPanel = (name: string, button: HTMLButtonElement) => { opener.current = button; setPanel(name); };
  const closePanel = () => { setPanel(null); opener.current?.focus(); };
  // run keeps the form open with the server's reason when an action is refused.
  // Set from the press until the answer: clicks that land before the buttons turn disabled do nothing.
  const running = useRef(false);
  const run = async (action: () => Promise<unknown>, done: () => void) => {
    if (running.current) return;
    running.current = true;
    setBusy(true);
    setProblem(undefined);
    setStale(false);
    try {
      await action();
      done();
    } catch (error) {
      setStale(error instanceof ChangedElsewhereError);
      setProblem(error instanceof InvalidRequestError ? error.message : savedReplyMessages.savedReplyActionFailed);
    } finally {
      running.current = false;
      setBusy(false);
    }
  };
  // The form being filled or edited is the page's unsaved change: the bar names it, and leaving asks first. A refusal
  // keeps the form open with the server's reason, and stops the page's Save.
  const saveChanges = useSaveChanges();
  const confirmDrop = useConfirmDrop();
  const attempt = async (action: () => Promise<unknown>, done: () => void) => {
    let saved = false;
    await run(async () => { await action(); saved = true; }, done);
    if (!saved) throw new Error('refused');
  };
  const typedReply = adding && (title !== '' || body !== '' || anyAction(actions));
  useSettingsEdit('saved-reply-new', typedReply ? { label: savedReplyMessages.newSavedReply,
    discard: () => { resetNew(); setProblem(undefined); closeAdd(); },
    save: () => {
      if (!title.trim() || !body.trim()) { setProblem(savedReplyMessages.titleAndTextRequired); return Promise.reject(new Refused(savedReplyMessages.titleAndTextRequired)); }
      return refuseBoth(actions) ?? attempt(() => (anyAction(actions) ? onCreate(title, body, inputOfActions(actions)) : onCreate(title, body)), () => { resetNew(); closeAdd(); });
    } } : undefined);
  const editedReply = editing ? replies.find((item) => item.id === editing.id) : undefined;
  const actionsChanged = Boolean(editing && editedReply && !sameActions(editing.actions, draftOfActions(editedReply.actions)));
  const changedReply = editing && editedReply && (editing.title !== editedReply.title || editing.body !== editedReply.body || actionsChanged);
  useSettingsEdit('saved-reply-edit', changedReply ? { label: editedReply.title, discard: () => { setEditing(null); setProblem(undefined); },
    save: () => {
      if (!editing.title.trim() || !editing.body.trim()) { setProblem(savedReplyMessages.titleAndTextRequired); return Promise.reject(new Refused(savedReplyMessages.titleAndTextRequired)); }
      return refuseBoth(editing.actions) ?? attempt(() => onUpdate(editedReply.id, { title: editing.title, body: editing.body, updated_at: editedReply.updated_at,
        ...(actionsChanged ? { actions: inputOfActions(editing.actions) } : {}) }), () => setEditing(null));
    } } : undefined);
  return (
    <section className="settings-card saved-replies" aria-labelledby="saved-replies-heading">
      <div className="section-heading"><h2 id="saved-replies-heading" className="sr-only">{messages.savedReplies}</h2><p className="heading-with-tip"><span>{savedReplyMessages.savedRepliesDescription}</span><HelpTip label={messages.savedReplies} text={savedReplyMessages.savedRepliesWhy} /></p></div>
      <div className="settings-body">
        {problem && <p role="alert" className="error-copy">{problem}</p>}
        {stale && <div className="saved-reply-bar"><button type="button" onClick={() => { setEditing(null); setProblem(undefined); setStale(false); onReload?.(); }}>{settingsMessages.reload}</button></div>}
        {!editing && !adding && <div className="saved-reply-bar"><button type="button" ref={newButton} className="new-saved-reply" onClick={() => { setProblem(undefined); setAdding(true); }}>{savedReplyMessages.newSavedReply}</button></div>}
        {!editing && adding && <form className="saved-reply-form" aria-label={savedReplyMessages.addSavedReply}
          onSubmit={(event) => { event.preventDefault(); if (!busy) void saveChanges(); }}>
          <label className="field"><span>{savedReplyMessages.savedReplyTitle}</span><input autoFocus value={title} maxLength={200} onChange={(event) => setTitle(event.target.value)} /></label>
          <label className="field"><span>{savedReplyMessages.savedReplyText}</span><textarea rows={4} value={body} maxLength={20000} onChange={(event) => setBody(event.target.value)} /></label>
          {actionsOpen ? <ActionFields draft={actions} onChange={setActions} team={team} tags={tags} focusFirst={focusActions}
            onRemoveAll={() => { setActions(emptyActions); setActionsOpen(false); }} />
            : <AddActions onOpen={() => { setActionsOpen(true); setFocusActions(true); }} />}
          <div className="saved-reply-actions">
            <button type="button" className="ghost" disabled={busy} onClick={() => { closeAdd(); resetNew(); setProblem(undefined); }}>{messages.cancel}</button>
          </div>
        </form>}
        {replies.length === 0 ? <p className="empty-copy">{savedReplyMessages.noSavedReplies}</p> : <ul className="saved-reply-list">{replies.map((reply) => (
          <li key={reply.id}>
            {editing?.id === reply.id
              ? <form className="saved-reply-form" aria-label={savedReplyMessages.editSavedReplyName(reply.title)}
                  onSubmit={(event) => { event.preventDefault(); if (!busy) void saveChanges(); }}>
                  <label className="field"><span>{savedReplyMessages.savedReplyTitle}</span><input value={editing.title} maxLength={200} onChange={(event) => setEditing({ ...editing, title: event.target.value })} /></label>
                  <label className="field"><span>{savedReplyMessages.savedReplyText}</span><textarea rows={4} value={editing.body} maxLength={20000} onChange={(event) => setEditing({ ...editing, body: event.target.value })} /></label>
                  {editing.open ? <ActionFields draft={editing.actions} onChange={(next) => setEditing({ ...editing, actions: next })} saved={reply.actions} team={team} tags={tags}
                    focusFirst={!anyAction(draftOfActions(reply.actions))} onRemoveAll={() => setEditing({ ...editing, actions: emptyActions, open: false })} />
                    : <AddActions onOpen={() => setEditing({ ...editing, open: true })} />}
                  <div className="saved-reply-actions">
                    <button type="button" className="ghost" disabled={busy} onClick={() => { setEditing(null); setProblem(undefined); }}>{messages.cancel}</button>
                  </div>
                </form>
              : <>
                  <div className="saved-reply-text"><strong>{reply.title}</strong><span>{reply.body}</span><OnSendLine actions={reply.actions} inactive={inactive} />
                    {reply.last_change && <small className="muted-copy">{savedReplyChangeText(reply.last_change)} · <time dateTime={reply.last_change.created_at}>{formatDate(reply.last_change.created_at, timezone)}</time></small>}</div>
                  {confirming === reply.id
                    ? <div role="group" aria-label={savedReplyMessages.deleteSavedReplyName(reply.title)} className="saved-reply-actions">
                        <span>{savedReplyMessages.confirmDeleteSavedReply(reply.title)}</span>
                        <button type="button" className="danger-action" disabled={busy} onClick={() => void run(() => onDelete(reply.id, reply.updated_at), () => setConfirming(null))}>{settingsMessages.confirmDelete}</button>
                        <button type="button" className="ghost" disabled={busy} onClick={() => setConfirming(null)}>{messages.cancel}</button>
                      </div>
                    : <div className="saved-reply-actions">
                        <button type="button" aria-label={savedReplyMessages.savedReplyHistoryOf(reply.title)} aria-expanded={panel === reply.id}
                          onClick={(event) => (panel === reply.id ? closePanel() : openPanel(reply.id, event.currentTarget))}>{settingsMessages.history}</button>
                        <button type="button" aria-label={savedReplyMessages.editSavedReplyName(reply.title)} onClick={() => { if (!confirmDrop('saved-reply-edit', 'saved-reply-new')) return; if (adding) { resetNew(); closeAdd(); } setProblem(undefined); setConfirming(null);
                          setEditing({ id: reply.id, title: reply.title, body: reply.body, actions: draftOfActions(reply.actions), open: anyAction(draftOfActions(reply.actions)) }); }}>{messages.edit}</button>
                        <button type="button" className="danger-action" aria-label={savedReplyMessages.deleteSavedReplyName(reply.title)} onClick={() => { setProblem(undefined); setConfirming(reply.id); }}>{settingsMessages.confirmDelete}</button>
                      </div>}
                  {panel === reply.id && <Suspense fallback={<p className="muted-copy">{savedReplyMessages.loadingSavedReplyHistory}</p>}>
                    <SavedReplyHistory title={reply.title} timezone={timezone} load={(before) => loadHistory(reply.id, before)} onClose={closePanel}
                      onRestore={(version) => onRestoreVersion(reply.id, version, reply.updated_at)} /></Suspense>}
                </>}
          </li>
        ))}</ul>}
        <div className="saved-reply-bar"><button type="button" className="saved-reply-trash-toggle" aria-expanded={panel === 'trash'}
          onClick={(event) => (panel === 'trash' ? closePanel() : openPanel('trash', event.currentTarget))}>{savedReplyMessages.savedReplyTrash}</button></div>
        {panel === 'trash' && <Suspense fallback={<p className="muted-copy">{savedReplyMessages.loadingSavedReplyHistory}</p>}>
          <SavedReplyTrash timezone={timezone} now={now ?? new Date()} descriptionTip={savedReplyMessages.savedReplyTrashWhy} load={loadTrash} onUndelete={onUndelete} onClose={closePanel} /></Suspense>}
      </div>
    </section>
  );
}

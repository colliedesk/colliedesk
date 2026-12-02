import { lazy, Suspense, useEffect, useLayoutEffect, useRef, useState } from 'react';
import { InvalidRequestError, NotFoundError } from '../../../api/client';
import type { ArrivalRule } from '../../../api/arrival-rules';
import { formatListTime } from '../../../lib/format-date';
import { HelpTip, LockedReason } from '../../../ui/help-tip';
import { CircleAlertIcon, TriangleAlertIcon } from '../../../ui/icons';
import { OrderAnnouncement, OrderButtons } from '../../kb/order-buttons';
import { RowMenu } from '../row-menu';
import { ruleMessages as m } from './rule-messages';
import { RuleEditor, RuleView } from './rule-sheet';
import type { Person, RuleDraft, TagChoice } from './rule-sheet';
import { ruleSummary } from './rule-summary';
import '../../../ui/controls.css';
import '../saved-replies.css';
import './rules.css';

// The trash is opened rarely, so its code loads only when it is opened.
const SavedReplyTrash = lazy(() => import('../saved-reply-panels').then((module) => ({ default: module.SavedReplyTrash })));

export const maxRules = 100;
const day = 24 * 60 * 60 * 1000;

interface RulesSectionProps {
  rules: ArrivalRule[];
  // canEdit: the person may change rules (channels:update); without it the list is read only.
  canEdit: boolean;
  agents: Person[];
  tags: TagChoice[];
  timezone: string;
  // focus is a rule to bring into view, from a timeline's link (?rule=).
  focus?: string;
  // Each resolves with the rule as the server answered it and rejects with the reason it refused.
  onCreate: (draft: RuleDraft) => Promise<ArrivalRule>;
  onUpdate: (rule: ArrivalRule, change: Partial<RuleDraft> & { enabled?: boolean; position?: number }) => Promise<ArrivalRule>;
  onDelete: (rule: ArrivalRule) => Promise<ArrivalRule>;
  onRestore: (id: string) => Promise<ArrivalRule>;
  loadTrash: () => Promise<ArrivalRule[]>;
  // Reads the list again and resolves with it.
  onReload: () => Promise<ArrivalRule[]>;
  // now dates the days left in the trash and the match times; tests fix it.
  now?: Date;
}

interface Status { text: string; alert?: boolean; action?: { label: string; run: () => void } }
type Sheet = { kind: 'new' } | { kind: 'edit' | 'view'; id: string };

// RulesSection is Settings → Rules: the rules in the order they are checked, each with its switch, what it does, how
// often it matched and what needs the admin's eye. A change saves at once and the card's status line says what it did,
// with Undo where there is one; the editor is a sheet. Someone who reads rules without changing them sees the list.
export function RulesSection({ rules, canEdit, agents, tags, timezone, focus, onCreate, onUpdate, onDelete, onRestore, loadTrash, onReload, now }: RulesSectionProps) {
  const [status, setStatus] = useState<Status>();
  const [sheet, setSheet] = useState<Sheet>();
  const [trashOpen, setTrashOpen] = useState(false);
  const [busy, setBusy] = useState<string>();
  const [fresh, setFresh] = useState<string | undefined>(focus);
  const [announcement, setAnnouncement] = useState('');
  const statusLine = useRef<HTMLParagraphElement>(null);
  const list = useRef<HTMLOListElement>(null);
  const trashButton = useRef<HTMLButtonElement>(null);
  const newButton = useRef<HTMLButtonElement>(null);
  // Where the focus goes once the list is drawn again: the status line, or a rule's name.
  const [refocus, setRefocus] = useState<{ to: 'status' } | { to: 'rule'; id: string }>();
  useEffect(() => {
    if (!refocus) return;
    if (refocus.to === 'status') statusLine.current?.focus();
    else list.current?.querySelector<HTMLElement>(`[data-rule="${refocus.id}"] .rule-name`)?.focus();
    setRefocus(undefined);
  }, [refocus, rules]);
  // A rule named by the address is brought into view once the list shows it.
  const focusShown = Boolean(focus && rules.some((rule) => rule.id === focus));
  useLayoutEffect(() => {
    if (focusShown) list.current?.querySelector(`[data-rule="${focus}"]`)?.scrollIntoView?.({ block: 'center' });
  }, [focusShown, focus]);
  // The fill of a row just added or opened fades on its own.
  useEffect(() => {
    if (!fresh) return undefined;
    const timer = window.setTimeout(() => setFresh(undefined), 1200);
    return () => window.clearTimeout(timer);
  }, [fresh]);

  const total = rules.length;
  const off = rules.filter((rule) => !rule.enabled).length;
  const full = total >= maxRules;
  const ids = rules.map((rule) => rule.id);
  const editing = sheet && sheet.kind !== 'new' ? rules.find((rule) => rule.id === sheet.id) : undefined;
  const reason = (error: unknown) => (error instanceof InvalidRequestError ? error.message : m.actionFailed);

  // run sends one change at a time; the rows hold their controls meanwhile.
  const run = async (id: string, action: () => Promise<void>, failed: (error: unknown) => Status) => {
    if (busy) return;
    setBusy(id);
    setStatus(undefined);
    try {
      await action();
    } catch (error) {
      setStatus(failed(error));
      if (error instanceof NotFoundError || (error instanceof InvalidRequestError && error.detail?.code === 'changed_elsewhere')) await onReload().catch(() => undefined);
    } finally {
      setBusy(undefined);
    }
  };

  const toggle = (rule: ArrivalRule) => run(rule.id, async () => { await onUpdate(rule, { enabled: !rule.enabled }); },
    () => ({ text: m.toggleFailed(rule.name, !rule.enabled), alert: true }));
  const restore = (id: string, name: string) => run(id, async () => {
    const back = await onRestore(id);
    setStatus({ text: m.back(name, back.position) });
    setRefocus({ to: 'status' });
  }, (error) => ({ text: reason(error), alert: true }));
  const trash = (rule: ArrivalRule) => run(rule.id, async () => {
    await onDelete(rule);
    setStatus({ text: m.trashed(rule.name), action: { label: m.undo, run: () => void restore(rule.id, rule.name) } });
    setRefocus({ to: 'status' });
  }, (error) => ({ text: reason(error), alert: true }));
  const moveToTop = (rule: ArrivalRule) => run(rule.id, async () => {
    await onUpdate(rule, { position: 1 });
    setStatus({ text: m.movedTop(rule.name) });
    setRefocus({ to: 'rule', id: rule.id });
  }, (error) => ({ text: reason(error), alert: true }));
  // A move of one place, from the arrows: OrderButtons reads where it went out and keeps the focus on the row.
  const move = async (rule: ArrivalRule, next: string[]) => {
    setStatus(undefined);
    setBusy(rule.id);
    try {
      await onUpdate(rule, { position: next.indexOf(rule.id) + 1 });
    } finally {
      setBusy(undefined);
    }
    return next;
  };

  const save = async (draft: RuleDraft) => {
    if (editing) {
      const saved = await onUpdate(editing, draft);
      setSheet(undefined);
      setStatus({ text: m.saved(saved.name) });
      setRefocus({ to: 'rule', id: saved.id });
      return;
    }
    const added = await onCreate(draft);
    setSheet(undefined);
    setFresh(added.id);
    setStatus(added.position > 1
      ? { text: m.added(added.position), action: { label: m.moveToTop, run: () => void moveToTop(added) } }
      : { text: m.addedFirst });
    setRefocus({ to: 'rule', id: added.id });
  };
  const closeSheet = () => {
    const opened = sheet;
    setSheet(undefined);
    if (opened?.kind === 'new') newButton.current?.focus();
    else if (opened) setRefocus({ to: 'rule', id: opened.id });
  };
  const reloadRule = async () => {
    const id = editing?.id;
    const fresh = await onReload();
    return fresh.find((rule) => rule.id === id);
  };

  const meta = (rule: ArrivalRule) => (!rule.enabled ? m.offMeta : rule.matched_count === 0 || !rule.last_matched_at ? m.noMatch
    : m.matched(rule.matched_count, formatListTime(rule.last_matched_at, timezone, now)));
  const newRule = canEdit && <>
    <button ref={newButton} type="button" className="primary-action" disabled={full} onClick={() => { setStatus(undefined); setSheet({ kind: 'new' }); }}>{m.newRule}</button>
    {full && <LockedReason label={m.limitLabel} text={m.limitTip} />}
  </>;

  if (total === 0) {
    return <section className="settings-card rules-settings" aria-labelledby="rules-heading">
      <h2 id="rules-heading" className="sr-only">{m.title}</h2>
      <div className="settings-body">
        <p ref={statusLine} tabIndex={-1} role="status" className={status ? 'rules-status' : 'sr-only'}>
          {status && <span className={status.alert ? 'error-copy' : undefined}>{status.text}</span>}
          {status?.action && <button type="button" onClick={status.action.run}>{status.action.label}</button>}</p>
        <div className="rules-empty">
          <h3>{m.emptyTitle}</h3>
          <p>{m.emptyLine}</p>
          <div className="button-row">{canEdit ? newRule : <span className="rules-locked">{m.adminsOnly}<LockedReason label={m.adminsOnlyLabel} text={m.adminsOnlyTip} /></span>}
            <a className="button" href="https://colliedesk.com/docs/rules" target="_blank" rel="noreferrer">{m.learnMore}</a></div>
        </div>
        {canEdit && <TrashFoot open={trashOpen} button={trashButton} onToggle={() => setTrashOpen(!trashOpen)} />}
        {trashOpen && <Trash timezone={timezone} now={now} load={loadTrash} onRestore={(rule) => restore(rule.id, rule.name)} onClose={() => { setTrashOpen(false); trashButton.current?.focus(); }} />}
      </div>
      {sheet?.kind === 'new' && <RuleEditor agents={agents} tags={tags} onSave={save} onClose={closeSheet} onReload={reloadRule} />}
    </section>;
  }

  return (
    <section className="settings-card rules-settings" aria-labelledby="rules-heading">
      <span id="rules-edit-hint" className="sr-only">{m.editHint}</span><span id="rules-view-hint" className="sr-only">{m.viewHint}</span>
      <div className="section-heading rules-head">
        <h2 id="rules-heading" className="sr-only">{m.title}</h2>
        <p className="heading-with-tip"><span>{m.order}</span><HelpTip label={m.orderTipLabel} text={m.orderTip} /></p>
        <span className="rules-head-end">
          <span className="rules-count">{m.count(total, off, full)}</span>
          {canEdit ? newRule : <span className="rules-locked">{m.adminsOnly}<LockedReason label={m.adminsOnlyLabel} text={m.adminsOnlyTip} /></span>}
        </span>
      </div>
      <div className="settings-body settings-rows">
        {/* The live region stays in the page, so a screen reader hears each new line. */}
        <p ref={statusLine} tabIndex={-1} role={status?.alert ? 'alert' : 'status'} className={status ? 'rules-status' : 'sr-only'}>
          {status && <span className={status.alert ? 'error-copy' : undefined}>{status.text}</span>}
          {status?.action && <button type="button" disabled={Boolean(busy)} onClick={status.action.run}>{status.action.label}</button>}</p>
        <OrderAnnouncement message={announcement} />
        <ol ref={list} className="rule-list" aria-labelledby="rules-heading">
          {rules.map((rule, index) => {
            const summary = ruleSummary(rule);
            const held = Boolean(busy);
            const assignee = rule.actions.assignee;
            const failedRecently = rule.last_error_at && (now ?? new Date()).getTime() - Date.parse(rule.last_error_at) <= 30 * day;
            return <li key={rule.id} className="rule-row" data-rule={rule.id} data-off={!rule.enabled || undefined} data-fresh={fresh === rule.id || undefined}>
              <span className="rule-pos" aria-hidden="true">{index + 1}</span>
              {canEdit
                ? <label className="switch"><input type="checkbox" role="switch" aria-label={m.run(rule.name)} checked={rule.enabled} disabled={held} onChange={() => void toggle(rule)} /></label>
                : <span className="rule-state" data-off={!rule.enabled || undefined}>{rule.enabled ? m.on : m.off}</span>}
              <div className="rule-main">
                <button type="button" className="rule-name" aria-describedby={canEdit ? 'rules-edit-hint' : 'rules-view-hint'}
                  onClick={() => { setStatus(undefined); setSheet({ kind: canEdit ? 'edit' : 'view', id: rule.id }); }}>
                  <span className="rule-pos-inline" aria-hidden="true">{index + 1}. </span>{rule.name}</button>
                <p className="rule-summary rule-when">{summary.when}</p>
                <p className="rule-summary rule-acts">{summary.then}</p>
                <p className="rule-meta">{meta(rule)}</p>
                {rule.warnings.includes('agent_inactive') && assignee && <p className="rule-flag" data-quiet="state"><TriangleAlertIcon /><span>{m.agentInactive(assignee.name)}</span></p>}
                {rule.warnings.includes('no_actions') && <p className="rule-flag" data-quiet="state"><TriangleAlertIcon />
                  <span>{rule.actions.tags.length === 0 && !assignee && !rule.actions.priority && !rule.actions.status ? m.noActions : m.noActionsPlain}</span></p>}
                {failedRecently && rule.last_error_at && <p className="rule-flag" data-quiet="state"><CircleAlertIcon />
                  <span>{m.failedAt(formatListTime(rule.last_error_at, timezone, now))}</span><HelpTip label={m.failureLabel} text={m.failureTip} /></p>}
              </div>
              {canEdit && <OrderButtons ids={ids} id={rule.id} name={rule.name} busy={held} onAnnounce={setAnnouncement} onMove={(next) => move(rule, next)} />}
              {canEdit && <RowMenu label={rule.name} items={[
                { key: 'edit', label: m.edit, onSelect: () => { setStatus(undefined); setSheet({ kind: 'edit', id: rule.id }); } },
                ...(index > 0 ? [{ key: 'top', label: m.moveToTop, onSelect: () => void moveToTop(rule) }] : []),
                { key: 'trash', label: m.moveToTrash, danger: true, onSelect: () => void trash(rule) },
              ]} />}
            </li>;
          })}
        </ol>
      </div>
      {canEdit && <TrashFoot open={trashOpen} button={trashButton} onToggle={() => setTrashOpen(!trashOpen)} />}
      {trashOpen && <Trash timezone={timezone} now={now} load={loadTrash} onRestore={(rule) => restore(rule.id, rule.name)} onClose={() => { setTrashOpen(false); trashButton.current?.focus(); }} />}
      {sheet?.kind === 'new' && <RuleEditor agents={agents} tags={tags} onSave={save} onClose={closeSheet} onReload={reloadRule} />}
      {sheet?.kind === 'edit' && editing && <RuleEditor key={editing.id} rule={editing} agents={agents} tags={tags} onSave={save} onClose={closeSheet} onReload={reloadRule} />}
      {sheet?.kind === 'view' && editing && <RuleView rule={editing} place={ids.indexOf(editing.id) + 1} total={total} onClose={closeSheet} />}
    </section>
  );
}

function TrashFoot({ open, button, onToggle }: { open: boolean; button: React.RefObject<HTMLButtonElement | null>; onToggle: () => void }) {
  return <div className="rules-foot"><button ref={button} type="button" aria-expanded={open} onClick={onToggle}>{m.trash}</button></div>;
}

// Trash is the deleted rules of the last 30 days, each with its days left and Restore, which puts it back in its place.
function Trash({ timezone, now, load, onRestore, onClose }: { timezone: string; now?: Date; load: () => Promise<ArrivalRule[]>; onRestore: (rule: ArrivalRule) => Promise<unknown>; onClose: () => void }) {
  const byId = useRef(new Map<string, ArrivalRule>());
  return <Suspense fallback={null}>
    <SavedReplyTrash timezone={timezone} now={now ?? new Date()} heading={m.trash} description={m.trashLine} descriptionTip={m.trashTip} empty={m.trashEmpty} closeLabel={m.closeTrash}
      failedMessage={m.actionFailed} onClose={onClose}
      load={async () => {
        const items = await load();
        byId.current = new Map(items.map((rule) => [rule.id, rule]));
        return { items: items.flatMap((rule) => (rule.deleted_at && rule.purges_at ? [{ ...rule, title: rule.name, deleted_at: rule.deleted_at, purges_at: rule.purges_at }] : [])) };
      }}
      text={(item) => { const rule = byId.current.get(item.id); if (!rule) return ''; const summary = ruleSummary(rule); return `${summary.whenText} · ${summary.thenText}`; }}
      onUndelete={async (id) => { const rule = byId.current.get(id); if (rule) await onRestore(rule); }} />
  </Suspense>;
}

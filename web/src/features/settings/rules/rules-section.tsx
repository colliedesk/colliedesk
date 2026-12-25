import { lazy, Suspense, useEffect, useLayoutEffect, useRef, useState } from 'react';
import { InvalidRequestError, NotFoundError } from '../../../api/client';
import type { ArrivalRule } from '../../../api/arrival-rules';
import { formatListTime } from '../../../lib/format-date';
import { HelpTip, LockedReason } from '../../../ui/help-tip';
import { CircleAlertIcon, TriangleAlertIcon } from '../../../ui/icons';
import { OrderAnnouncement, OrderButtons } from '../../kb/order-buttons';
import { RowMenu } from '../row-menu';
import { ruleMessages as m } from './rule-messages';
import { RuleEditor, RuleView, type GroupChoice } from './rule-sheet';
import type { Person, RuleDraft, TagChoice, Trigger } from './rule-sheet';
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
  // The groups a rule may put a conversation in, archived ones too.
  teamGroups?: GroupChoice[];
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

interface Status { kind: Trigger; text: string; alert?: boolean; action?: { label: string; run: () => void } }
type Sheet = { kind: 'new'; trigger: Trigger; preset: boolean } | { kind: 'edit' | 'view'; id: string };
const kinds: Trigger[] = ['arrival', 'time'];
const hour = 60 * 60 * 1000;
const docs = 'https://colliedesk.com/docs/rules';

// actsFrom is when a rule after a wait can first act: its hours after it was turned on (or restored while on).
// A rule that is off acts from nothing: its count starts when it is turned on.
export function actsFrom(rule: ArrivalRule): string | undefined {
  if (rule.trigger !== 'time' || !rule.enabled || !rule.wait || !rule.active_since) return undefined;
  return new Date(Date.parse(rule.active_since) + rule.wait.hours * hour).toISOString();
}

// RulesSection is Settings → Rules: the rules in two groups, On arrival (checked in order as a conversation opens) and
// After a wait (each acts once per wait), each in its own order, each rule with its switch, what it does, how often it
// acted and what needs the admin's eye. A change saves at once and the group's status line says what it did, with
// Undo where there is one; the editor is a sheet. Someone who reads rules without changing them sees the lists.
export function RulesSection({ rules, canEdit, agents, teamGroups, tags, timezone, focus, onCreate, onUpdate, onDelete, onRestore, loadTrash, onReload, now }: RulesSectionProps) {
  const [status, setStatus] = useState<Status>();
  const [sheet, setSheet] = useState<Sheet>();
  const [trashOpen, setTrashOpen] = useState(false);
  const [busy, setBusy] = useState<string>();
  const [fresh, setFresh] = useState<string | undefined>(focus);
  const [announcement, setAnnouncement] = useState('');
  const statusLines = useRef<Record<Trigger, HTMLParagraphElement | null>>({ arrival: null, time: null });
  const root = useRef<HTMLDivElement>(null);
  const trashButton = useRef<HTMLButtonElement>(null);
  const newButton = useRef<HTMLButtonElement>(null);
  const presetButtons = useRef<Record<Trigger, HTMLButtonElement | null>>({ arrival: null, time: null });
  // The list as last drawn, for a change that resolves after the list was read again (Move to top from a status line).
  const latest = useRef(rules);
  useEffect(() => { latest.current = rules; }, [rules]);
  // Where the focus goes once the list is drawn again: the status line, or a rule's name.
  const [refocus, setRefocus] = useState<{ to: 'status'; kind: Trigger } | { to: 'rule'; id: string }>();
  useEffect(() => {
    if (!refocus) return;
    if (refocus.to === 'status') statusLines.current[refocus.kind]?.focus();
    else root.current?.querySelector<HTMLElement>(`[data-rule="${refocus.id}"] .rule-name`)?.focus();
    setRefocus(undefined);
  }, [refocus, rules]);
  // A rule named by the address is brought into view once the list shows it.
  const focusShown = Boolean(focus && rules.some((rule) => rule.id === focus));
  useLayoutEffect(() => {
    if (focusShown) root.current?.querySelector(`[data-rule="${focus}"]`)?.scrollIntoView?.({ block: 'center' });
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
  const groups: Record<Trigger, ArrivalRule[]> = { arrival: rules.filter((rule) => rule.trigger !== 'time'), time: rules.filter((rule) => rule.trigger === 'time') };
  const editing = sheet && sheet.kind !== 'new' ? rules.find((rule) => rule.id === sheet.id) : undefined;
  const reason = (error: unknown) => (error instanceof InvalidRequestError ? error.message : m.actionFailed);
  const when = (iso: string) => formatListTime(iso, timezone, now);
  // The rules of a kind as last drawn, the rule itself left out.
  const sameKind = (rule: ArrivalRule) => latest.current.filter((other) => other.trigger === rule.trigger && other.id !== rule.id);
  // The place of a rule in its own group, from where the server put it: the positions are one order for both kinds.
  const placeOf = (rule: ArrivalRule) => sameKind(rule).filter((other) => other.position < rule.position).length + 1;

  // run sends one change at a time; the rows hold their controls meanwhile.
  const run = async (rule: ArrivalRule, action: () => Promise<void>, failed: (error: unknown) => Omit<Status, 'kind'>) => {
    if (busy) return;
    setBusy(rule.id);
    setStatus(undefined);
    try {
      await action();
    } catch (error) {
      setStatus({ kind: rule.trigger, ...failed(error) });
      if (error instanceof NotFoundError || (error instanceof InvalidRequestError && error.detail?.code === 'changed_elsewhere')) await onReload().catch(() => undefined);
    } finally {
      setBusy(undefined);
    }
  };

  // Turning a rule after a wait on says when it can first act; the rest says nothing (the switch shows it).
  const toggle = (rule: ArrivalRule) => run(rule, async () => {
    const saved = await onUpdate(rule, { enabled: !rule.enabled });
    const from = saved.enabled ? actsFrom(saved) : undefined;
    if (from) setStatus({ kind: 'time', text: m.turnedOn(saved.name, when(from)) });
  }, () => ({ text: m.toggleFailed(rule.name, !rule.enabled), alert: true }));
  const restore = (rule: ArrivalRule) => run(rule, async () => {
    const back = await onRestore(rule.id);
    const from = actsFrom(back);
    setStatus({ kind: back.trigger, text: from ? m.backTime(rule.name, placeOf(back), when(from)) : m.back(rule.name, placeOf(back), back.trigger) });
    setRefocus({ to: 'status', kind: back.trigger });
  }, (error) => ({ text: reason(error), alert: true }));
  const trash = (rule: ArrivalRule) => run(rule, async () => {
    await onDelete(rule);
    setStatus({ kind: rule.trigger, text: m.trashed(rule.name), action: { label: m.undo, run: () => void restore(rule) } });
    setRefocus({ to: 'status', kind: rule.trigger });
  }, (error) => ({ text: reason(error), alert: true }));
  // To the top of its own group: the place of the group's first rule.
  const moveToTop = (rule: ArrivalRule) => run(rule, async () => {
    const first = sameKind(rule)[0];
    await onUpdate(rule, { position: first && first.position < rule.position ? first.position : rule.position });
    setStatus({ kind: rule.trigger, text: m.movedTop(rule.name, rule.trigger) });
    setRefocus({ to: 'rule', id: rule.id });
  }, (error) => ({ text: reason(error), alert: true }));
  // A move of one place, from the arrows: the rule takes the place of its neighbour in the group. OrderButtons reads
  // where it went out and keeps the focus on the row.
  const move = async (rule: ArrivalRule, group: ArrivalRule[], next: string[]) => {
    setStatus(undefined);
    setBusy(rule.id);
    try {
      await onUpdate(rule, { position: group[next.indexOf(rule.id)]?.position ?? rule.position });
    } finally {
      setBusy(undefined);
    }
    return next;
  };

  const save = async (draft: RuleDraft) => {
    if (editing) {
      const saved = await onUpdate(editing, draft);
      setSheet(undefined);
      setStatus({ kind: saved.trigger, text: m.saved(saved.name) });
      setRefocus({ to: 'rule', id: saved.id });
      return;
    }
    const added = await onCreate(draft);
    const place = placeOf(added);
    const count = sameKind(added).length + 1;
    const from = actsFrom(added);
    setSheet(undefined);
    setFresh(added.id);
    const top = place > 1 ? { action: { label: m.moveToTop, run: () => void moveToTop(added) } } : {};
    setStatus(added.trigger === 'time' ? { kind: 'time', text: m.addedTime(place, count, from ? when(from) : ''), ...top }
      : place > 1 ? { kind: 'arrival', text: m.added(place, count), ...top } : { kind: 'arrival', text: m.addedFirst });
    setRefocus({ to: 'rule', id: added.id });
  };
  const open = (next: Sheet) => { setStatus(undefined); setSheet(next); };
  const closeSheet = () => {
    const opened = sheet;
    setSheet(undefined);
    if (opened?.kind === 'new') (opened.preset ? presetButtons.current[opened.trigger] ?? newButton.current : newButton.current ?? presetButtons.current[opened.trigger])?.focus();
    else if (opened) setRefocus({ to: 'rule', id: opened.id });
  };
  const reloadRule = async () => {
    const id = editing?.id;
    const fresh = await onReload();
    return fresh.find((rule) => rule.id === id);
  };

  const meta = (rule: ArrivalRule) => {
    if (rule.trigger !== 'time') {
      return !rule.enabled ? m.offMeta : rule.matched_count === 0 || !rule.last_matched_at ? m.noMatch : m.matched(rule.matched_count, when(rule.last_matched_at));
    }
    const from = actsFrom(rule);
    if (!rule.enabled) return m.timeOffMeta;
    if (from && Date.parse(from) > (now ?? new Date()).getTime()) return m.actsFrom(when(from));
    return rule.matched_count === 0 || !rule.last_matched_at ? m.notActed : m.acted(rule.matched_count, when(rule.last_matched_at));
  };
  const locked = <span className="rules-locked">{m.adminsOnly}<LockedReason label={m.adminsOnlyLabel} text={m.adminsOnlyTip} /></span>;
  // With no rule at all the groups' own buttons are the first step, so the head has none.
  const headEnd = !canEdit ? locked : total === 0 ? null : <>
    <button ref={newButton} type="button" className="primary-action" disabled={full} onClick={() => open({ kind: 'new', trigger: 'arrival', preset: false })}>{m.newRule}</button>
    {full && <LockedReason label={m.limitLabel} text={m.limitTip} />}
  </>;

  const group = (kind: Trigger) => {
    const list = groups[kind];
    const ids = list.map((rule) => rule.id);
    const heading = `rules-${kind}-heading`;
    const shown = status?.kind === kind ? status : undefined;
    return <section key={kind} className="settings-card rules-settings rules-group" aria-labelledby={heading}>
      <div className="section-heading">
        <h2 id={heading}>{m.kinds[kind]}</h2>
        <p className="heading-with-tip"><span>{m.groupLine[kind]}</span>
          {kind === 'time' ? <HelpTip label={m.groupTipLabel.time} text={m.timeTip} link={{ href: `${docs}#rules-after-a-wait`, label: m.learnMore }} />
            : <HelpTip label={m.groupTipLabel.arrival} text={m.orderTip} />}</p>
      </div>
      <div className="settings-body settings-rows">
        {/* The live region stays in the page, so a screen reader hears each new line. */}
        <p ref={(line) => { statusLines.current[kind] = line; }} tabIndex={-1} role={shown?.alert ? 'alert' : 'status'} className={shown ? 'rules-status' : 'sr-only'}>
          {shown && <span className={shown.alert ? 'error-copy' : undefined}>{shown.text}</span>}
          {shown?.action && <button type="button" disabled={Boolean(busy)} onClick={shown.action.run}>{shown.action.label}</button>}</p>
        {kind === 'arrival' && <OrderAnnouncement message={announcement} />}
        {list.length === 0
          ? <p className="rules-group-empty"><span>{canEdit ? m.groupEmpty[kind] : m.groupEmptyReadOnly[kind]}</span>
            {canEdit && <span className="rules-group-new">
              <button ref={(button) => { presetButtons.current[kind] = button; }} type="button" disabled={full} onClick={() => open({ kind: 'new', trigger: kind, preset: true })}>{m.newOf[kind]}</button>
              {full && <LockedReason label={m.limitLabel} text={m.limitTip} />}</span>}</p>
          : <ol className="rule-list" aria-labelledby={heading}>
            {list.map((rule, index) => {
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
                    onClick={() => open({ kind: canEdit ? 'edit' : 'view', id: rule.id })}>
                    <span className="rule-pos-inline" aria-hidden="true">{index + 1}. </span>{rule.name}</button>
                  <p className="rule-summary rule-when">{summary.when}</p>
                  <p className="rule-summary rule-acts">{summary.then}</p>
                  <p className="rule-meta">{meta(rule)}</p>
                  {rule.warnings.includes('group_archived') && rule.actions.group && <p className="rule-flag" data-quiet="state"><TriangleAlertIcon /><span>{m.groupInactive(rule.actions.group.name)}</span></p>}
                  {rule.warnings.includes('agent_inactive') && assignee && <p className="rule-flag" data-quiet="state"><TriangleAlertIcon /><span>{m.agentInactive(assignee.name)}</span></p>}
                  {rule.warnings.includes('no_actions') && <p className="rule-flag" data-quiet="state"><TriangleAlertIcon />
                    <span>{rule.actions.tags.length === 0 && !assignee && !rule.actions.priority && !rule.actions.status ? m.noActions : m.noActionsPlain}</span></p>}
                  {failedRecently && rule.last_error_at && <p className="rule-flag" data-quiet="state"><CircleAlertIcon />
                    <span>{m.failedAt(when(rule.last_error_at))}</span><HelpTip label={m.failureLabel} text={kind === 'time' ? m.timeFailureTip : m.failureTip} /></p>}
                </div>
                {canEdit && <OrderButtons ids={ids} id={rule.id} name={rule.name} busy={held} onAnnounce={setAnnouncement} onMove={(next) => move(rule, list, next)} />}
                {canEdit && <RowMenu label={rule.name} items={[
                  { key: 'edit', label: m.edit, onSelect: () => open({ kind: 'edit', id: rule.id }) },
                  ...(index > 0 ? [{ key: 'top', label: m.moveToTop, onSelect: () => void moveToTop(rule) }] : []),
                  { key: 'trash', label: m.moveToTrash, danger: true, onSelect: () => void trash(rule) },
                ]} />}
              </li>;
            })}
          </ol>}
      </div>
    </section>;
  };

  const viewed = editing ? groups[editing.trigger] : [];
  return (
    <div ref={root} className="rules-settings-groups">
      <span id="rules-edit-hint" className="sr-only">{m.editHint}</span><span id="rules-view-hint" className="sr-only">{m.viewHint}</span>
      <div className="rules-head">
        <span className="rules-count">{total === 0 ? <>{m.noRules} · <a href={docs} target="_blank" rel="noreferrer">{m.learnMore}</a></> : m.count(total, off, full)}</span>
        {headEnd && <span className="rules-head-end">{headEnd}</span>}
      </div>
      {kinds.map(group)}
      {canEdit && <TrashFoot open={trashOpen} button={trashButton} onToggle={() => setTrashOpen(!trashOpen)} />}
      {trashOpen && <Trash timezone={timezone} now={now} load={loadTrash} onRestore={(rule) => restore(rule)} onClose={() => { setTrashOpen(false); trashButton.current?.focus(); }} />}
      {sheet?.kind === 'new' && <RuleEditor trigger={sheet.trigger} preset={sheet.preset} agents={agents} groups={teamGroups} tags={tags} onSave={save} onClose={closeSheet} onReload={reloadRule} />}
      {sheet?.kind === 'edit' && editing && <RuleEditor key={editing.id} rule={editing} agents={agents} groups={teamGroups} tags={tags} onSave={save} onClose={closeSheet} onReload={reloadRule} />}
      {sheet?.kind === 'view' && editing && <RuleView rule={editing} place={viewed.indexOf(editing) + 1} total={viewed.length} onClose={closeSheet} />}
    </div>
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
      text={(item) => { const rule = byId.current.get(item.id); if (!rule) return ''; const summary = ruleSummary(rule); return `${m.kinds[rule.trigger]} · ${summary.whenText} · ${summary.thenText}`; }}
      onUndelete={async (id) => { const rule = byId.current.get(id); if (rule) await onRestore(rule); }} />
  </Suspense>;
}

import { useEffect, useId, useRef, useState } from 'react';
import type { ReactNode } from 'react';
import type { AILookupServer } from '../../../api/ai-lookups';
import { aiProcedureApi } from '../../../api/ai-procedures';
import type { AIProcedure, AIProcedureTool, AIProcedureVersion } from '../../../api/ai-procedures';
import { NotFoundError } from '../../../api/client';
import { useCreateAction } from '../../../api/use-create';
import { TriangleAlertIcon } from '../../../ui/icons';
import { SkeletonLine } from '../../../ui/skeleton';
import { Glyph } from '../ai-icons';
import { SavedReplyHistory } from '../saved-reply-panels';
import { useConfirmDrop, useUnsavedText } from '../settings-edits';
import { MakeLiveDialog } from './make-live-dialog';
import { SuggestedNotice } from './suggested-notice';
import { procedureMessages as m } from './procedure-messages';
import { problemCode, problemText } from './procedure-problem';

export const editorGuard = 'ai-procedure';
const toolLimit = 10;
const limits = { name: 80, use_when: 300, steps: 8000, hand_off_when: 1000 } as const;
type Field = keyof typeof limits;
interface ToolRef { server_id: string; tool: string }
type Form = Record<Field, string> & { tools: ToolRef[] };

const blank: Form = { name: '', use_when: '', steps: '', hand_off_when: '', tools: [] };
const example: Form = { name: m.exampleName, use_when: m.exampleWhen, steps: m.exampleSteps, hand_off_when: m.exampleHandOff, tools: [] };
const formOf = (procedure: Pick<AIProcedure, Field | 'tools'>): Form => ({
  name: procedure.name, use_when: procedure.use_when, steps: procedure.steps, hand_off_when: procedure.hand_off_when,
  tools: procedure.tools.map(({ server_id, tool }) => ({ server_id, tool })),
});
const same = (a: ToolRef, b: ToolRef) => a.server_id === b.server_id && a.tool === b.tool;
const toolSet = (tools: ToolRef[]) => tools.map((t) => `${t.server_id}/${t.tool}`).sort().join();
const changedFields = (from: Form, to: Form) => ([
  ['name', m.nameChanged], ['use_when', m.useWhenChanged], ['steps', m.stepsChanged], ['hand_off_when', m.handOffChanged],
] as const).filter(([field]) => from[field] !== to[field]).map(([, words]) => words)
  .concat(toolSet(from.tools) === toolSet(to.tools) ? [] : [m.toolsChanged] as never[]);

export interface EditorProps {
  procedure?: AIProcedure;
  example?: boolean;
  showHistory?: boolean;
  timezone: string;
  readOnly: boolean;
  servers?: AILookupServer[];
  // Lookups could not be read: the ticked tools are then shown as the procedure itself has them.
  serversFailed?: boolean;
  onRetryServers?: () => void;
  liveCount: number;
  liveLimit: number;
  // Unknown until Lookups is read.
  allowedTools?: number;
  auto: boolean;
  onBack: () => void;
  onSaved: (procedure: AIProcedure) => void;
  onCreated: (procedure: AIProcedure) => void;
  onLive: (procedure: AIProcedure) => void;
  // Reads the procedure again, for the person to see what someone else saved.
  onReload: () => Promise<AIProcedure | undefined>;
  onOpenLookups: () => void;
  onTry?: (procedure: AIProcedure) => void;
  // Someone else moved it to the trash while the editor was open; onGone leaves when nothing is typed.
  gone?: boolean;
  onGone?: () => void;
}

// action is the label of the "Make version N live" button under the message.
interface Said { text: string; action?: string; alert?: boolean; reload?: boolean }

export function ProcedureEditor({ procedure, example: fromExample, showHistory, timezone, readOnly, servers, liveCount, liveLimit, allowedTools, auto,
  onBack, onSaved, onCreated, onLive, onReload, onOpenLookups, onTry, serversFailed, onRetryServers, gone = false, onGone }: EditorProps) {
  const ids = useId();
  // What the form was read from: a save goes with its updated_at, so a change made elsewhere is refused.
  const [base, setBase] = useState(() => ({ form: procedure ? formOf(procedure) : fromExample ? example : blank, seen: procedure?.updated_at ?? '' }));
  const [form, setForm] = useState<Form>(base.form);
  const [errors, setErrors] = useState<Partial<Record<Field, string>>>({});
  const [said, setSaid] = useState<Said>();
  const [busy, setBusy] = useState(false);
  const [dialog, setDialog] = useState(false);
  const [history, setHistory] = useState(Boolean(showHistory));
  const [historyRead, setHistoryRead] = useState(0);
  const title = useRef<HTMLHeadingElement>(null);
  const saidText = useRef<HTMLSpanElement>(null);
  const historyBox = useRef<HTMLDivElement>(null);
  const historyButton = useRef<HTMLButtonElement>(null);
  const confirmDrop = useConfirmDrop();
  const createAction = useCreateAction(aiProcedureApi.create);
  const restoreAction = useCreateAction((target: { id: string; version: number; seen: string }, key) => aiProcedureApi.restoreVersion(target.id, target.version, target.seen, key));

  const typed = !readOnly && JSON.stringify(form) !== JSON.stringify(base.form);
  const dirty = typed || (!procedure && Boolean(fromExample));
  useUnsavedText(editorGuard, typed);
  // A procedure that went to the trash takes no typed text with it: the editor stays for the person to copy it.
  useEffect(() => { if (gone && !typed) onGone?.(); }, [gone, typed, onGone]);

  useEffect(() => { if (!showHistory) title.current?.focus(); }, [showHistory]);
  useEffect(() => {
    if (!history) return;
    const heading = historyBox.current?.querySelector<HTMLElement>('.saved-reply-panel-head strong');
    if (!heading) return;
    heading.tabIndex = -1;
    heading.focus();
    heading.scrollIntoView?.({ block: 'start' });
  }, [history]);

  // Save goes disabled once saved, which drops the focus: the result takes it, unless the person has moved on.
  useEffect(() => {
    const now = document.activeElement;
    if (said && !said.alert && (now === document.body || now?.matches(':disabled'))) saidText.current?.focus();
  }, [said]);

  const live = procedure?.live_version ?? null;
  const newer = procedure !== undefined && live !== null && procedure.version > live;
  const notLiveYet = procedure !== undefined && (live === null || newer);
  // Nothing typed and the newest version is not the one AI follows: the one thing left is to make it live.
  const onlyLive = !dirty && notLiveYet;

  const set = (field: Field, value: string) => {
    setForm((f) => ({ ...f, [field]: value }));
    setErrors((e) => ({ ...e, [field]: undefined }));
  };
  // sent is the text a save went with: what was typed while it ran stays in the field, still unsaved.
  const adopt = (next: AIProcedure, sent?: Form) => {
    const fresh = formOf(next);
    setBase({ form: fresh, seen: next.updated_at });
    setForm((now) => (!sent ? fresh : {
      name: now.name === sent.name ? fresh.name : now.name,
      use_when: now.use_when === sent.use_when ? fresh.use_when : now.use_when,
      steps: now.steps === sent.steps ? fresh.steps : now.steps,
      hand_off_when: now.hand_off_when === sent.hand_off_when ? fresh.hand_off_when : now.hand_off_when,
      tools: toolSet(now.tools) === toolSet(sent.tools) ? fresh.tools : now.tools,
    }));
  };
  const focusField = (field: Field) => document.getElementById(`${ids}-${field}`)?.focus();
  const validate = () => {
    const found: Partial<Record<Field, string>> = {
      ...(!form.name.trim() && { name: m.nameMissing }),
      ...(!form.use_when.trim() && { use_when: m.useWhenMissing }),
      ...(!form.steps.trim() && { steps: m.stepsMissing }),
    };
    setErrors(found);
    const first = (['name', 'use_when', 'steps'] as const).find((field) => found[field]);
    if (first) focusField(first);
    return !first;
  };
  const refuse = (error: unknown) => {
    // Gone since the list was read: reading it again says so, and keeps what is typed.
    if (error instanceof NotFoundError) { void onReload(); return; }
    const code = problemCode(error);
    if (code === 'procedure_name_taken') { setErrors({ name: m.nameTaken }); focusField('name'); return; }
    if (code === 'changed_elsewhere') { setSaid({ text: m.conflict, alert: true, reload: true }); return; }
    setSaid({ text: problemText(error), alert: true });
  };
  const changes = () => {
    const body: Record<string, unknown> = {};
    for (const field of Object.keys(limits) as Field[]) if (form[field] !== base.form[field]) body[field] = form[field];
    if (toolSet(form.tools) !== toolSet(base.form.tools)) body.tools = form.tools;
    return body;
  };
  // Saves what is typed and returns the saved procedure; a new one is created once.
  const write = async () => {
    if (!procedure) {
      const made = await createAction.run({ name: form.name, use_when: form.use_when, steps: form.steps, hand_off_when: form.hand_off_when, tools: form.tools });
      adopt(made, form);
      onCreated(made);
      return made;
    }
    if (!dirty) return procedure;
    const next = await aiProcedureApi.update(procedure.id, { updated_at: base.seen, ...changes() });
    adopt(next, form);
    onSaved(next);
    return next;
  };
  const askLive = () => {
    setSaid(undefined);
    if (!validate()) return;
    if (live === null && liveCount >= liveLimit) { setSaid({ text: m.liveFull(liveLimit), alert: true }); return; }
    setDialog(true);
  };
  const savedSaid = (saved: AIProcedure): Said => (saved.live_version !== null && saved.version > saved.live_version
    ? { text: m.savedAsVersion(saved.version, saved.live_version), action: m.makeVersionLive(saved.version) }
    : { text: m.savedNotLive });
  const save = async () => {
    setSaid(undefined);
    if (!validate()) return;
    setBusy(true);
    try {
      const saved = await write();
      setSaid(savedSaid(saved));
      setHistoryRead((n) => n + 1);
      return saved;
    } catch (error) {
      refuse(error);
    } finally {
      setBusy(false);
    }
  };
  const makeLive = async () => {
    // An existing procedure is saved and made live in one call; a new one is created first.
    if (procedure) {
      try {
        const next = await aiProcedureApi.update(procedure.id, { updated_at: base.seen, ...changes(), live: true, ...(procedure.needs_confirmation && { confirm_live: true }) });
        adopt(next, form);
        onLive(next);
      } catch (error) {
        const code = problemCode(error);
        if (code !== 'procedure_name_taken' && code !== 'changed_elsewhere' && !(error instanceof NotFoundError)) throw error;
        setDialog(false);
        refuse(error);
      }
      return;
    }
    let made: AIProcedure;
    try {
      made = await write();
    } catch (error) {
      if (problemCode(error) !== 'procedure_name_taken') throw error;
      setDialog(false);
      refuse(error);
      return;
    }
    try {
      onLive(await aiProcedureApi.update(made.id, { updated_at: made.updated_at, live: true }));
    } catch (error) {
      setDialog(false);
      setSaid({ text: m.liveRefused(problemText(error)), alert: true });
    }
  };
  const tryIt = async () => {
    if (!onTry) return;
    setDialog(false);
    const saved = dirty || !procedure ? await save() : procedure;
    if (saved) onTry(saved);
  };
  const reload = async () => {
    const fresh = await onReload();
    if (!fresh) return;
    adopt(fresh);
    setSaid(undefined);
    setErrors({});
  };

  const status = procedure && (live === null ? <span className="status ai-st-off">{m.notLive}</span>
    : <span className="status ai-st-ok">{newer ? m.liveVersion(live) : m.live}</span>);
  const header = <header><h2 id={`${ids}-title`} ref={title} tabIndex={-1}>{procedure?.name ?? m.newTitle}</h2>{status}
    {procedure && <button type="button" ref={historyButton} aria-expanded={history} onClick={() => setHistory((open) => !open)}>{m.history}</button>}</header>;
  const newerNotice = newer && <div className="notice notice-plain" role="note"><span>{m.editingNewer(procedure.version, live)}</span></div>;
  const suggested = procedure?.needs_confirmation && !readOnly && <SuggestedNotice procedure={procedure} timezone={timezone} />;

  const historyPanel = history && procedure && <div ref={historyBox}>
    <SavedReplyHistory key={historyRead} className="panel" title={procedure.name} timezone={timezone}
      load={async (before) => {
        const page = await aiProcedureApi.versions(procedure.id, before);
        return { items: page.items.map((version: AIProcedureVersion) => ({ ...version, title: version.name, agent_request_id: null })), next_before_version: page.next_before_version };
      }}
      onClose={() => { setHistory(false); historyButton.current?.focus(); }}
      onRestore={readOnly || gone ? undefined : async (version) => {
        if (!confirmDrop(editorGuard)) return;
        const next = await restoreAction.run({ id: procedure.id, version, seen: base.seen });
        adopt(next);
        onSaved(next);
        setSaid({ text: m.restored(version, next.version), action: m.makeVersionLive(next.version) });
      }}
      text={(version) => version.steps}
      changes={(version, previous) => changedFields(formOf(previous), formOf(version))}
      badge={(version) => version.version === live && <span className="status ai-st-ok">{m.live}</span>} />
  </div>;

  const saidLine: ReactNode = <>
    {gone && <div className="notice" role="alert"><span>{m.deletedElsewhere}</span></div>}
    {said?.alert && <div className="notice" role="alert"><span>{said.text}</span> {said.reload && <button type="button" onClick={() => void reload()}>{m.reload}</button>}</div>}
    <p className="pr-said" role="status">{said && !said.alert && <><span ref={saidText} tabIndex={-1}>{said.text}</span>
      {said.action && !dirty && <button type="button" onClick={askLive}>{said.action}</button>}</>}</p>
  </>;

  return <>
    <button type="button" className="pr-back" onClick={onBack}><Glyph><path d="m15 18-6-6 6-6" /></Glyph>{m.back}</button>
    <section className="panel">
      {readOnly ? <div className="pr-form" aria-labelledby={`${ids}-title`}>
        {header}{newerNotice}
        {([['name', m.name], ['use_when', m.useWhen], ['steps', m.steps], ['hand_off_when', m.handOff]] as const).map(([field, label]) => <div key={field} className="field">
          <span className="field-label">{label}</span><p className="pr-text">{form[field] || m.notGiven}</p></div>)}
        <div className="field"><span className="field-label">{m.tools}</span>
          <p className="pr-text">{procedure?.tools.length ? procedure.tools.map((t) => t.title ?? t.tool).join(', ') : m.noToolsPicked}</p></div>
        {saidLine}
      </div> : <form className="pr-form" aria-labelledby={`${ids}-title`} noValidate onSubmit={(event) => { event.preventDefault(); askLive(); }}>
        {header}{newerNotice}{suggested}
        <TextInput id={`${ids}-name`} field="name" label={m.name} value={form.name} placeholder={m.namePlaceholder} error={errors.name} onChange={set} />
        <TextInput id={`${ids}-use_when`} field="use_when" label={m.useWhen} value={form.use_when} placeholder={m.useWhenPlaceholder} help={m.useWhenHelp} error={errors.use_when} onChange={set} area="pr-short" />
        <TextInput id={`${ids}-steps`} field="steps" label={m.steps} value={form.steps} placeholder={m.stepsPlaceholder} help={m.stepsHelp} error={errors.steps} onChange={set} area="pr-steps" />
        <TextInput id={`${ids}-hand_off_when`} field="hand_off_when" label={m.handOff} optional value={form.hand_off_when} placeholder={m.handOffPlaceholder} help={m.handOffHelp} onChange={set} area="pr-short" />
        <Tools servers={servers} failed={serversFailed} onRetry={onRetryServers} saved={procedure?.tools ?? []} ticked={form.tools} onChange={(tools) => setForm((f) => ({ ...f, tools }))} onOpenLookups={onOpenLookups} />
        {saidLine}
        <footer>
          <button type="submit" className="primary-action" disabled={busy || gone || (!!procedure && !dirty && !onlyLive)}>
            {busy ? m.saving : onlyLive ? m.makeLive : m.saveAndLive}</button>
          <button type="button" disabled={busy || gone || (!!procedure && !dirty)} onClick={() => void save()}>{m.save}</button>
          <button type="button" className="ghost" onClick={onBack}>{m.cancel}</button>
          {procedure && onTry && <button type="button" className="pr-more" disabled={busy || gone} onClick={() => void tryIt()}>{m.tryPast}</button>}
        </footer>
      </form>}
    </section>
    {historyPanel}
    {dialog && <MakeLiveDialog name={form.name.trim() || m.newTitle} version={procedure ? (dirty ? procedure.version + 1 : procedure.version) : 1} liveVersion={live}
      replay={procedure?.last_replay ?? null} needsConfirm={procedure?.needs_confirmation} liveCount={liveCount} allowedTools={allowedTools} auto={auto}
      onCancel={() => setDialog(false)} onTry={onTry ? () => void tryIt() : undefined} onConfirm={makeLive} />}
  </>;
}

function TextInput({ id, field, label, value, placeholder, help, error, optional, area, onChange }: {
  id: string; field: Field; label: string; value: string; placeholder: string; help?: string; error?: string; optional?: boolean; area?: 'pr-short' | 'pr-steps';
  onChange: (field: Field, value: string) => void;
}) {
  const max = limits[field];
  const left = max - value.length;
  const near = left < max / 10;
  const described = [error && `${id}-note`, help && `${id}-help`].filter(Boolean).join(' ') || undefined;
  const props = { id, value, placeholder, maxLength: max, 'aria-invalid': error ? true : undefined, 'aria-describedby': described };
  return (
    <div className={`field${error ? ' field-bad' : ''}`}>
      <label className="field-label" htmlFor={id}>{label}{optional && <> <span className="pr-optional">{m.optional}</span></>}</label>
      {area ? <textarea {...props} className={area} rows={area === 'pr-steps' ? 10 : 2} onChange={(event) => onChange(field, event.target.value)} />
        : <input {...props} onChange={(event) => onChange(field, event.target.value)} />}
      {error && <span className="error-copy field-note" id={`${id}-note`}>{error}</span>}
      <span className={near ? 'field-note' : 'sr-only'} aria-live="polite">{near ? m.charactersLeft(left) : ''}</span>
      {help && <span className="field-note" id={`${id}-help`}>{help}</span>}
    </div>
  );
}

function Tools({ servers, failed, onRetry, saved, ticked, onChange, onOpenLookups }: {
  servers?: AILookupServer[]; failed?: boolean; onRetry?: () => void; saved: AIProcedureTool[]; ticked: ToolRef[]; onChange: (tools: ToolRef[]) => void; onOpenLookups: () => void;
}) {
  const offered = (servers ?? []).filter((server) => server.enabled).flatMap((server) => server.tools.filter((tool) => tool.allowed && !tool.blocked_reason)
    .map((tool) => ({ server_id: server.id, tool: tool.name, label: tool.title ?? tool.name, sub: tool.customer_argument && !tool.any_customer ? m.limited(server.label) : m.notLimited(server.label), gone: false })));
  // A tool ticked before that Lookups no longer allows stays in the list, so it can be unticked. Until Lookups is
  // read, the procedure's own word says whether it can be used.
  const kept = saved.filter((tool) => ticked.some((t) => same(t, tool)) && !offered.some((t) => same(t, tool)))
    .map((tool) => ({ server_id: tool.server_id, tool: tool.tool, label: tool.title ?? tool.tool, sub: tool.server_label, gone: Boolean(servers) || !tool.available }));
  const rows = [...offered, ...kept];
  const full = ticked.length >= toolLimit;
  return (
    <fieldset className="pr-tools">
      <legend className="field-label">{m.tools} <span className="pr-optional">{m.optional}</span></legend>
      {servers && rows.length === 0 ? <p>{m.noTools} <button type="button" className="link-button" onClick={onOpenLookups}>{m.openLookups}</button></p> : <>
        <ul>{rows.map((row) => {
          const on = ticked.some((t) => same(t, row));
          return <li key={`${row.server_id}/${row.tool}`}><label className="check-row">
            <input type="checkbox" checked={on} disabled={!on && full} onChange={() => onChange(on ? ticked.filter((t) => !same(t, row)) : [...ticked, { server_id: row.server_id, tool: row.tool }])} />
            <span>{row.label}<small>{row.sub}</small>{row.gone && <small className="pr-gone"><TriangleAlertIcon />{m.toolGone}</small>}</span>
          </label></li>;
        })}</ul>
        {!servers && (failed ? <p>{m.lookupsFailed} <button type="button" className="link-button" onClick={onRetry}>{m.tryAgain}</button></p>
          : <SkeletonLine width="40%" />)}
        {servers && <span className="field-note">{full ? m.toolsFull(toolLimit) : m.toolsHelp}</span>}
      </>}
    </fieldset>
  );
}

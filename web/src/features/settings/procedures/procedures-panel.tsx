import { useCallback, useEffect, useId, useRef, useState } from 'react';
import type { MutableRefObject } from 'react';
import { useQuery, useQueryClient } from '@tanstack/react-query';
import { aiLookupApi } from '../../../api/ai-lookups';
import { aiProcedureApi } from '../../../api/ai-procedures';
import type { AIProcedure } from '../../../api/ai-procedures';
import type { AISettings } from '../../../api/ai';
import { InvalidRequestError, NotFoundError } from '../../../api/client';
import { useCreateAction } from '../../../api/use-create';
import { formatDay } from '../../../lib/format-date';
import { useHolds } from '../../../lib/permissions-context';
import { Dialog } from '../../../ui/dialog';
import { HelpTip } from '../../../ui/help-tip';
import { InfoIcon, PlusIcon, TriangleAlertIcon } from '../../../ui/icons';
import { Part, PartUnavailable } from '../../../ui/lazy-part';
import { SkeletonLine } from '../../../ui/skeleton';
import { backtestPart } from '../../backtest/backtest-part';
import { money } from '../ai-level-dialogs';
import { aiMessages } from '../ai-messages';
import { RowMenu } from '../row-menu';
import { SavedReplyTrash } from '../saved-reply-panels';
import { useConfirmDrop } from '../settings-edits';
import { MakeLiveDialog, tryOf } from './make-live-dialog';
import { ProcedureBehind } from './procedure-behind';
import type { Behind } from './procedure-behind';
import { editorGuard, ProcedureEditor } from './procedure-editor';
import { procedureMessages as m } from './procedure-messages';
import { problemText } from './procedure-problem';
import { runGoes, SuggestDialog, SuggestionCard } from './suggestions';
import './procedures.css';

export const proceduresKey = ['ai-procedures'];

export interface ProceduresPanelProps {
  settings: AISettings;
  timezone: string;
  // The page asks this before it shows another tab: false keeps the person on their unsaved text.
  leaveRef?: MutableRefObject<(() => boolean) | undefined>;
  onOpenProviders: () => void;
  onOpenFeatures: () => void;
  onOpenLookups: () => void;
}

// session keys one editor: it stays when a new procedure gets its id from its first save.
type View = { kind: 'list' } | { kind: 'editor'; session: number; id?: string; example?: boolean; history?: boolean };
// What the last action of a row came to: it stands under the row until the next action.
interface RowSaid { id: string; strong?: string; text: string; undo?: () => void; alert?: boolean }
type Confirm = { kind: 'live' | 'off' | 'trash'; procedure: AIProcedure };

const hashProcedure = () => /^#procedure-(.+)$/.exec(window.location.hash)?.[1];

export function ProceduresPanel({ settings, timezone, leaveRef, onOpenProviders, onOpenFeatures, onOpenLookups }: ProceduresPanelProps) {
  const holds = useHolds();
  const manage = holds('ai_settings:update');
  const read = holds('conversations:read');
  const client = useQueryClient();
  // A run of suggestions writes procedures one by one: the list is read again while it goes.
  const list = useQuery({ queryKey: proceduresKey, queryFn: () => aiProcedureApi.list(), refetchInterval: (query) => (runGoes(query.state.data?.suggestion) ? 3000 : false) });
  const servers = useQuery({ queryKey: ['ai-lookup-servers'], queryFn: aiLookupApi.list });
  const confirmDrop = useConfirmDrop();
  const [view, setView] = useState<View>(() => (hashProcedure() ? { kind: 'editor', session: 0, id: hashProcedure() } : { kind: 'list' }));
  const session = useRef(0);
  const [said, setSaid] = useState<RowSaid>();
  const [top, setTop] = useState<{ text: string; undo?: () => void }>();
  const [confirm, setConfirm] = useState<Confirm>();
  const [behind, setBehind] = useState<Behind>();
  const [trash, setTrash] = useState(false);
  // trial is the dialog that tries procedures on past conversations: all of them, or the one it was opened from.
  const [trial, setTrial] = useState<{ only?: string }>();
  const [busy, setBusy] = useState<string>();
  const [suggesting, setSuggesting] = useState(false);
  const [stopping, setStopping] = useState(false);
  // A run just started is brought into view: the button that started it is gone.
  const started = useRef(false);
  const topRef = useRef<HTMLParagraphElement>(null);
  const reveal = useRef<string>(undefined);
  const whyId = useId();
  // The procedure the open editor shows, kept so typed text stays when someone else moves it to the trash.
  const editing = useRef<AIProcedure>(undefined);
  // Raised after a move to the trash or back, so an open trash reads itself again.
  const [trashRead, setTrashRead] = useState(0);
  const restoreAction = useCreateAction((target: { id: string; updatedAt: string }, key) => aiProcedureApi.restore(target.id, target.updatedAt, key));

  useEffect(() => {
    if (!leaveRef) return;
    leaveRef.current = () => confirmDrop(editorGuard);
    return () => { leaveRef.current = undefined; };
  });
  // The order is taken when the list is first read (live first, then by name), so a row never jumps while it is read.
  const order = useRef<string[]>(undefined);
  const items = list.data?.items ?? [];
  if (!order.current && list.data) {
    order.current = [...items].sort((a, b) => Number(b.live_version !== null) - Number(a.live_version !== null) || a.name.localeCompare(b.name)).map((item) => item.id);
  }
  const place = (item: AIProcedure) => { const at = order.current?.indexOf(item.id) ?? -1; return at < 0 ? Number.MAX_SAFE_INTEGER : at; };
  const rows = [...items].sort((a, b) => place(a) - place(b));

  // An address of a procedure that is not there any more shows the list and says so.
  const found = view.kind === 'editor' ? items.find((item) => item.id === view.id) : undefined;
  const gone = view.kind === 'editor' && view.id !== undefined && list.data !== undefined && !found;
  if (found || view.kind === 'list') editing.current = found;
  const kept = view.kind === 'editor' && editing.current?.id === view.id ? editing.current : undefined;
  const leaveGone = useCallback(() => {
    setView({ kind: 'list' });
    setTop({ text: m.gone });
  }, []);
  // With the editor open on it, the editor decides when to leave.
  const nothingKept = gone && !kept;
  useEffect(() => { if (nothingKept) leaveGone(); }, [nothingKept, leaveGone]);

  // Back from the editor, the row of the procedure comes into view, its name focused.
  const listed = view.kind === 'list';
  useEffect(() => {
    if (!listed || !reveal.current) return;
    const row = document.getElementById(`procedure-row-${reveal.current}`);
    if (!row) return;
    reveal.current = undefined;
    row.scrollIntoView?.({ block: 'nearest' });
    row.querySelector<HTMLElement>('.pr-name > button')?.focus();
  });
  useEffect(() => {
    if (!top) return;
    topRef.current?.scrollIntoView?.({ block: 'nearest' });
    topRef.current?.focus();
  }, [top]);
  // The result of a row is read out and focused: the button that was pressed is often gone by then.
  useEffect(() => {
    if (said) document.querySelector<HTMLElement>(`#procedure-row-${said.id} .pr-note > span`)?.focus();
  }, [said]);

  const run = list.data?.suggestion ?? null;
  useEffect(() => {
    const heading = started.current && document.querySelector<HTMLElement>('.pr-suggest h2');
    if (!heading) return;
    started.current = false;
    heading.tabIndex = -1;
    heading.focus();
    heading.scrollIntoView?.({ block: 'nearest' });
  }, [run?.id, run?.state]);

  if (list.isError && !list.data) {
    return <div className="pr"><section className="panel"><div className="pr-empty"><p role="alert" className="error-copy">{m.loadFailed}</p>
      <button type="button" onClick={() => void list.refetch()}>{m.tryAgain}</button></div></section></div>;
  }
  if (!list.data) return <div className="ai-loading"><SkeletonLine width="40%" /><SkeletonLine width="70%" /></div>;

  const limit = list.data.limit;
  const liveLimit = list.data.live_limit;
  const liveCount = items.filter((item) => item.live_version !== null).length;
  const unread = items.filter((item) => item.needs_confirmation).length;
  const full = items.length >= limit;
  const allowedTools = servers.data?.allowed_tools;
  const draftSlot = settings.slots.find((slot) => slot.slot === 'draft');
  // Auto on the workspace or on any channel: requests that fit no procedure are then answered by AI alone there.
  const auto = draftSlot?.enabled === true && (draftSlot.default_level === 'auto'
    || (settings.channels ?? []).some((channel) => channel.slot === 'draft' && channel.effective_level === 'auto'));

  // The History tab is part of the AI settings: every change here is a line there.
  const readHistory = () => void client.invalidateQueries({ queryKey: ['ai-settings'] });
  const put = (next: AIProcedure) => { readHistory(); client.setQueryData(proceduresKey, (data: typeof list.data) => data && {
    ...data, items: data.items.some((item) => item.id === next.id) ? data.items.map((item) => (item.id === next.id ? next : item)) : [...data.items, next],
  }); };
  const drop = (id: string) => { readHistory(); client.setQueryData(proceduresKey, (data: typeof list.data) => data && { ...data, items: data.items.filter((item) => item.id !== id) }); };
  const reload = () => void client.invalidateQueries({ queryKey: proceduresKey });
  // Every action starts from a clean slate: the last result goes.
  const clear = () => { setSaid(undefined); setTop(undefined); };

  const act = async (id: string, action: () => Promise<void>, failed: (message: string) => void) => {
    clear();
    setBusy(id);
    try {
      await action();
    } catch (error) {
      failed(problemText(error));
      reload();
    } finally {
      setBusy(undefined);
    }
  };
  const setRun = (next: typeof run) => { client.setQueryData(proceduresKey, (data: typeof list.data) => data && { ...data, suggestion: next }); reload(); };
  const suggest = () => { clear(); setSuggesting(true); };
  const stop = async (going: NonNullable<typeof run>) => {
    clear();
    setStopping(true);
    try {
      setRun(await aiProcedureApi.stopSuggestions(going.id));
    } catch (error) {
      setTop({ text: problemText(error) });
      reload();
    } finally {
      setStopping(false);
    }
  };
  const tryOn = (only?: string) => { clear(); setConfirm(undefined); setTrial({ only }); };
  const rowFailed = (id: string) => (message: string) => setSaid({ id, text: message, alert: true });

  const afterOff = (procedure: AIProcedure) => [auto ? m.autoMay : '',
    liveCount === 1 && allowedTools !== 0 && procedure.live_version !== null ? m.lastLiveGone : ''].filter(Boolean).join(' ');

  const saidLive = (next: AIProcedure) => setSaid({ id: next.id, strong: m.liveNow(next.live_version ?? next.version), text: m.liveNowRest });

  // Undo of Turn off goes with what turning off returned: a version someone saved since is refused, not made live.
  const turnOn = (off: AIProcedure) => act(off.id, async () => {
    const next = await aiProcedureApi.update(off.id, { updated_at: off.updated_at, live: true });
    put(next);
    saidLive(next);
  }, rowFailed(off.id));

  const turnOff = (procedure: AIProcedure, undo: boolean) => act(procedure.id, async () => {
    const next = await aiProcedureApi.update(procedure.id, { updated_at: procedure.updated_at, live: false });
    put(next);
    setSaid({ id: next.id, strong: m.turnedOff, text: afterOff(procedure), undo: undo ? () => void turnOn(next) : undefined });
  }, rowFailed(procedure.id));

  const restoreDeleted = (procedure: AIProcedure) => act(procedure.id, async () => {
    const trashed = await aiProcedureApi.get(procedure.id);
    const next = await restoreAction.run({ id: procedure.id, updatedAt: trashed.updated_at });
    put(next);
    setTrashRead((n) => n + 1);
    setTop({ text: m.restoredNotLive(next.name) });
  }, (message) => setTop({ text: message }));

  const remove = (procedure: AIProcedure) => act(procedure.id, async () => {
    await aiProcedureApi.remove(procedure.id, procedure.updated_at);
    drop(procedure.id);
    setTrashRead((n) => n + 1);
    const note = procedure.live_version === null ? '' : afterOff(procedure);
    setTop({ text: [m.movedToTrash(procedure.name), note].filter(Boolean).join(' '), undo: () => void restoreDeleted(procedure) });
  }, rowFailed(procedure.id));

  const askLive = (procedure: AIProcedure) => {
    clear();
    if (procedure.live_version === null && liveCount >= liveLimit) { setSaid({ id: procedure.id, text: m.liveFull(liveLimit), alert: true }); return; }
    setConfirm({ kind: 'live', procedure });
  };
  const askOff = (procedure: AIProcedure) => {
    if (procedure.live_version !== null && procedure.version > procedure.live_version) { clear(); setConfirm({ kind: 'off', procedure }); return; }
    void turnOff(procedure, true);
  };
  const askTrash = (procedure: AIProcedure) => {
    if (procedure.live_version !== null) { clear(); setConfirm({ kind: 'trash', procedure }); return; }
    void remove(procedure);
  };

  const open = (next: { id?: string; example?: boolean; history?: boolean }) => { clear(); session.current += 1; setView({ kind: 'editor', session: session.current, ...next }); };
  const back = (id?: string) => {
    reveal.current = id;
    if (window.location.hash.startsWith('#procedure-')) window.history.replaceState(window.history.state, '', '#procedures');
    setView({ kind: 'list' });
  };

  const noProvider = settings.providers.length === 0 && !settings.server;
  const notice = !manage ? { strong: aiMessages.agentNotice, text: '' }
    : noProvider ? { strong: m.noProvider, text: m.noProviderRest, action: m.openProviders, run: onOpenProviders }
    : !draftSlot?.enabled && items.length > 0 ? { strong: m.draftsOff, text: '', action: m.openFeatures, run: onOpenFeatures } : undefined;

  const again = manage && run && !runGoes(run) && <RowMenu label={m.heading} items={[{ key: 'suggest', label: m.suggestAgain, onSelect: suggest }]} />;
  const card = manage && (run || !noProvider) && <SuggestionCard run={run} hasItems={items.length > 0} unread={unread} stopping={stopping} onSuggest={suggest} onStop={(going) => void stop(going)} />;
  const dialogs = <>
    {suggesting && <SuggestDialog onClose={() => setSuggesting(false)} onOpenFeatures={() => { setSuggesting(false); onOpenFeatures(); }}
      onStarted={(next) => { setSuggesting(false); readHistory(); started.current = true; setRun(next); }}
      onRunning={() => { setSuggesting(false); started.current = true; reload(); }} />}
    {trial && <Part part={backtestPart} failed={<PartUnavailable />} render={({ ProcedureTrialDialog }) => <ProcedureTrialDialog procedures={rows} only={trial.only}
      onClose={() => setTrial(undefined)} onAddProvider={() => { setTrial(undefined); onOpenProviders(); }} />} />}
    {confirm?.kind === 'live' && <MakeLiveDialog name={confirm.procedure.name} version={confirm.procedure.version} liveVersion={confirm.procedure.live_version}
      replay={confirm.procedure.last_replay} needsConfirm={confirm.procedure.needs_confirmation} liveCount={liveCount} allowedTools={allowedTools} auto={auto} onCancel={() => setConfirm(undefined)}
      onTry={() => tryOn(confirm.procedure.id)}
      onConfirm={async () => {
        const before = confirm.procedure;
        clear();
        let next: AIProcedure;
        try {
          next = await aiProcedureApi.update(before.id, { updated_at: before.updated_at, live: true, ...(before.needs_confirmation && { confirm_live: true }) });
        } catch (error) {
          // The row is read again, so the next Make live goes with what is saved now.
          reload();
          if (!(error instanceof NotFoundError)) throw error;
          setConfirm(undefined);
          setTop({ text: m.gone });
          return;
        }
        put(next);
        setConfirm(undefined);
        saidLive(next);
      }} />}
    {confirm?.kind === 'off' && <Dialog alert title={m.turnOffTitle(confirm.procedure.name)} onClose={() => setConfirm(undefined)} closeLabel={m.cancel} className="ai-dialog"
      footer={<><button type="button" className="ghost" autoFocus onClick={() => setConfirm(undefined)}>{m.cancel}</button>
        <button type="button" onClick={() => { const { procedure } = confirm; setConfirm(undefined); void turnOff(procedure, false); }}>{m.turnOff}</button></>}>
      <p>{m.turnOffBody(confirm.procedure.live_version ?? 0, confirm.procedure.version)}</p>
      {auto && <p>{m.autoMay}</p>}
    </Dialog>}
    {confirm?.kind === 'trash' && <Dialog alert title={m.trashTitle(confirm.procedure.name)} onClose={() => setConfirm(undefined)} closeLabel={m.cancel} className="ai-dialog"
      footer={<><button type="button" className="ghost" autoFocus onClick={() => setConfirm(undefined)}>{m.cancel}</button>
        <button type="button" className="danger-action" onClick={() => { const { procedure } = confirm; setConfirm(undefined); void remove(procedure); }}>{m.trash}</button></>}>
      <p>{m.trashBody}</p>
      {auto && <p>{m.autoMay}</p>}
    </Dialog>}
  </>;

  if (view.kind === 'editor') {
    const procedure = found ?? kept;
    // A gone address shows the list with its word (above), never an empty form.
    if (view.id && !procedure) return null;
    return <div className="pr">
      <ProcedureEditor key={view.session} procedure={procedure} example={view.example} showHistory={view.history} timezone={timezone} readOnly={!manage}
        servers={servers.data?.servers} serversFailed={servers.isError} onRetryServers={() => void servers.refetch()} gone={gone} onGone={leaveGone} liveCount={liveCount} liveLimit={liveLimit} allowedTools={allowedTools} auto={auto}
        onBack={() => { if (confirmDrop(editorGuard)) back(procedure?.id); }}
        onSaved={put}
        onCreated={(next) => { put(next); setView((v) => (v.kind === 'editor' ? { ...v, id: next.id } : v)); }}
        onLive={(next) => { put(next); back(next.id); saidLive(next); }}
        onTry={(saved) => tryOn(saved.id)}
        onReload={async () => (await list.refetch()).data?.items.find((item) => item.id === view.id)}
        onOpenLookups={() => { if (confirmDrop(editorGuard)) onOpenLookups(); }} />
      {dialogs}
    </div>;
  }

  return (
    <div className="pr">
      {notice && <div className="notice notice-plain" role="note"><InfoIcon />
        <span><strong>{notice.strong}</strong> {notice.text}</span>
        {notice.action && <div className="notice-actions"><button type="button" onClick={notice.run}>{notice.action}</button></div>}
      </div>}
      <p className="pr-said" role="status" ref={topRef} tabIndex={-1}>{top ? <><span>{top.text}</span>
        {top.undo && <button type="button" onClick={top.undo}>{m.undo}</button>}</> : manage && unread > 0 && <span>{m.waiting(unread)}</span>}</p>
      {/* A run and what came of it stand above the list, where Suggest again is; the offer before the first one below. */}
      {run && card}
      <section className="panel" aria-label={m.heading}>
        {items.length === 0 ? <div className="pr-empty">
          <span className="heading-with-tip"><h2>{m.emptyHeading}</h2><HelpTip label={m.heading} text={m.tip} link={{ href: m.docs, label: m.learnMore }} /></span>
          {!manage ? <p>{m.emptyReader}</p> : <>
            <p>{m.emptyLead}</p>
            <ol>{m.emptySteps.map((step) => <li key={step}>{step}</li>)}</ol>
            <div className="button-row">
              <button type="button" className="primary-action" onClick={() => open({})}><PlusIcon />{m.add}</button>
              <button type="button" onClick={() => open({ example: true })}>{m.fromExample}</button>
              {again}
            </div>
          </>}
        </div> : <>
          <div className="pr-head">
            <div><span className="heading-with-tip"><h2>{m.heading}</h2><HelpTip label={m.heading} text={m.tip} link={{ href: m.docs, label: m.learnMore }} /></span>
              <p>{m.lead}</p></div>
            {manage && <div className="button-row">
              <button type="button" onPointerEnter={backtestPart.preload} onFocus={backtestPart.preload} onClick={() => tryOn()}>{m.tryPast}</button>
              <button type="button" disabled={full} aria-describedby={full ? whyId : undefined} onClick={() => open({})}><PlusIcon />{m.add}</button>
              {again}
            </div>}
          </div>
          <ul className="pr-list" aria-label={m.heading}>{rows.map((procedure) => <ProcedureRow key={procedure.id} procedure={procedure} manage={manage} read={read} timezone={timezone}
            said={said?.id === procedure.id ? said : undefined} busy={busy === procedure.id}
            onOpen={() => open({ id: procedure.id })}
            onHistory={() => open({ id: procedure.id, history: true })}
            onBehind={(what, count) => setBehind({ procedure, what, count })}
            onLive={() => askLive(procedure)} onOff={() => askOff(procedure)} onTrash={() => askTrash(procedure)} onTry={() => tryOn(procedure.id)} />)}</ul>
          <p className="pr-foot">
            <span id={whyId}>{full ? <><strong>{m.full(limit)}</strong> {m.fullRest}</> : m.foot(items.length, limit, liveCount, liveLimit)}</span>
            {manage && <button type="button" className="link-button" aria-expanded={trash} onClick={() => setTrash((open) => !open)}>{m.trashLink}</button>}
          </p>
        </>}
      </section>
      {!run && card}
      {manage && items.length === 0 && <p className="pr-foot"><button type="button" className="link-button" aria-expanded={trash} onClick={() => setTrash((open) => !open)}>{m.trashLink}</button></p>}
      {trash && <SavedReplyTrash key={trashRead} className="panel" timezone={timezone} now={new Date()} heading={m.trashHeading} description={m.trashNote} empty={m.trashEmpty} closeLabel={m.closeTrash}
        text={(item) => item.text} onClose={() => setTrash(false)}
        load={async () => {
          const page = await aiProcedureApi.list(true);
          return { items: page.items.map((item) => ({ id: item.id, title: item.name, text: item.use_when, updated_at: item.updated_at, deleted_at: item.deleted_at ?? item.updated_at,
            deleted_by: item.last_change?.changed_by ?? null, purges_at: item.purges_at ?? item.updated_at })) };
        }}
        onUndelete={async (id, updatedAt) => {
          clear();
          try {
            put(await restoreAction.run({ id, updatedAt }));
          } catch (error) {
            if (error instanceof InvalidRequestError && error.detail?.code === 'procedure_name_taken') {
              const name = (await aiProcedureApi.get(id)).name;
              throw new InvalidRequestError(m.restoreNameTaken(name), error.detail);
            }
            throw error;
          }
        }} />}
      {behind && <ProcedureBehind behind={behind} timezone={timezone} onClose={() => setBehind(undefined)} />}
      {dialogs}
    </div>
  );
}

function ProcedureRow({ procedure, manage, read, timezone, said, busy, onOpen, onHistory, onBehind, onLive, onOff, onTrash, onTry }: {
  procedure: AIProcedure; manage: boolean; read: boolean; timezone: string; said?: RowSaid; busy: boolean;
  onOpen: () => void; onHistory: () => void; onBehind: (what: Behind['what'], count: number) => void; onLive: () => void; onOff: () => void; onTrash: () => void; onTry: () => void;
}) {
  const live = procedure.live_version;
  const newer = live !== null && procedure.version > live;
  const goneTools = procedure.tools.filter((tool) => !tool.available).length;
  const numbers = procedure.numbers_30d;
  const counts: [Behind['what'], number, string][] = [['all', numbers.drafts, m.drafts(numbers.drafts)], ['sent', numbers.sent, m.sent], ['corrected', numbers.corrected, m.corrected],
    ['handed_off', numbers.handed_off, m.handed], ['resolved', numbers.resolved, m.resolved]];
  const replay = procedure.last_replay;
  const tryNote = replay && (replay.used_for === 0 ? m.triedNone : tryOf(replay, replay.version) === 'few' ? m.triedFew : '');
  const menu = [
    { key: 'edit', label: m.edit, onSelect: onOpen },
    { key: 'try', label: m.tryPast, onSelect: onTry },
    { key: 'history', label: m.history, onSelect: onHistory },
    ...(live !== null ? [{ key: 'off', label: m.turnOff, onSelect: onOff }] : []),
    { key: 'trash', label: m.trash, danger: true, onSelect: onTrash },
  ];
  // One note under a row, the one to act on first: a result of the last action, a tool that is gone, a version not live.
  const note = said ? undefined : goneTools > 0 ? { strong: goneTools === 1 ? m.goneOne : m.goneMany(goneTools), rest: m.goneRest, action: manage ? m.chooseTools : undefined, run: onOpen }
    : newer ? { strong: m.newer(procedure.version), rest: m.newerRest(live), action: manage ? m.makeVersionLive(procedure.version) : undefined, run: onLive } : undefined;
  return (
    <li className="pr-row" id={`procedure-row-${procedure.id}`}>
      <div className="pr-name">
        {manage ? <button type="button" aria-label={m.openName(procedure.name)} onClick={onOpen}>{procedure.name}</button> : <strong>{procedure.name}</strong>}
        <span aria-live="polite">{live === null ? <span className="status ai-st-off">{m.notLive}</span>
          : <span className="status ai-st-ok">{newer ? m.liveVersion(live) : m.live}</span>}</span>
        {procedure.needs_confirmation && <span className="pr-when">{m.suggestedFrom}</span>}
      </div>
      <p className="pr-when">{procedure.use_when}</p>
      {numbers.drafts === 0 ? live !== null && <ul className="pr-numbers"><li>{m.noDrafts}</li></ul>
        : <ul className="pr-numbers" aria-label={m.last30}><li>{m.last30}</li>
          {counts.map(([what, count, words]) => <li key={what}>{count && read
            ? <button type="button" aria-label={m.showConversations(`${count} ${words}`)} onClick={() => onBehind(what, count)}>{count} {words}</button>
            : `${count} ${words}`}</li>)}
          {numbers.cost_micro_usd !== null && <li>{m.aiCost(money(numbers.cost_micro_usd))}</li>}
        </ul>}
      {replay && <p className="pr-numbers">{m.tried(replay.version, formatDay(replay.at, timezone))} {tryNote && `${tryNote} `}<a href={`/results/backtest/${replay.run_id}`}>{m.seeReport}</a></p>}
      {manage && <div className="pr-acts">
        {live === null && (procedure.needs_confirmation && procedure.version === 1
          ? <button type="button" aria-label={m.readName(procedure.name)} onClick={onOpen}>{m.readIt}</button>
          : <button type="button" aria-label={m.makeNameLive(procedure.name)} disabled={busy} onClick={onLive}>{m.makeLive}</button>)}
        <RowMenu label={procedure.name} items={menu} />
      </div>}
      {/* The live region stands empty until there is a result to say; the standing note is not read out. */}
      <div className="pr-note" role="status">
        {said && <>{said.alert && <TriangleAlertIcon />}<span tabIndex={-1}>{said.strong && <><b>{said.strong}</b> </>}{said.text}</span>
          {said.undo && <button type="button" className="link-action" onClick={said.undo}>{m.undo}</button>}</>}
      </div>
      {note && <div className="pr-note"><TriangleAlertIcon /><span><b>{note.strong}</b> {note.rest}</span>
        {note.action && <button type="button" className="link-button" onClick={note.run}>{note.action}</button>}</div>}
    </li>
  );
}

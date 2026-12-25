import { useEffect, useRef, useState } from 'react';
import type { ReactNode, RefObject } from 'react';
import { useInfiniteQuery, useQuery } from '@tanstack/react-query';
import { api, ConflictError } from '../../api/client';
import type { AISettings } from '../../api/ai';
import { aiLookupApi } from '../../api/ai-lookups';
import type { AILookupCall, AILookupServer, AILookupServerList } from '../../api/ai-lookups';
import { formatDate } from '../../lib/format-date';
import { useHolds } from '../../lib/permissions-context';
import { HelpTip } from '../../ui/help-tip';
import { CircleAlertIcon, InfoIcon, PlusIcon, TriangleAlertIcon } from '../../ui/icons';
import { aiMessages } from './ai-messages';
import { AddServerDialog, DeleteServerDialog, KeyDialog, lookupDocs, RenameDialog, ToolsDialog, useRefreshLookups } from './ai-lookup-dialogs';
import { aiLookupMessages as m } from './ai-lookup-messages';
import { slotChoices } from './ai-slot-choice';
import { RowMenu } from './row-menu';
import type { RowMenuItem } from './row-menu';
import { useInstantSave } from './settings-edits';
import '../../ui/skeleton.css';
import './ai-lookups.css';

// The Lookups tab of Settings → Built-in AI: the MCP servers drafts may read customer data from, and what was asked
// of them lately. It is a chunk of its own, loaded with the settings it needs already read.

export interface LookupsPanelProps {
  settings: AISettings;
  timezone: string;
  onOpenAutomatic: () => void;
  onOpenFeatures: () => void;
}

export function LookupsPanel(props: LookupsPanelProps) {
  const me = useQuery({ queryKey: ['me'], queryFn: api.me });
  if (!me.data) return <div className="ai-loading" aria-busy="true" />;
  // A sandbox's customers are made up, so nothing is asked of the server there.
  if (me.data.workspace.sandbox) {
    return <div className="lk"><section className="panel"><div className="lk-empty"><h2>{m.sandboxHeading}</h2><p>{m.sandboxLead}</p></div></section></div>;
  }
  return <Lookups {...props} />;
}

type Open = { kind: 'add' } | { kind: 'tools' | 'key' | 'rename' | 'delete'; server: AILookupServer };

function Lookups({ settings, timezone, onOpenAutomatic, onOpenFeatures }: LookupsPanelProps) {
  const holds = useHolds();
  const canUpdate = holds('ai_settings:update');
  const canKey = holds('ai_settings:manage_credentials');
  const servers = useQuery({ queryKey: ['ai-lookup-servers'], queryFn: aiLookupApi.list });
  const calls = useInfiniteQuery({ queryKey: ['ai-lookup-calls'], queryFn: ({ pageParam }) => aiLookupApi.calls(pageParam),
    initialPageParam: undefined as string | undefined, getNextPageParam: (last) => last.next_before ?? undefined });
  const [open, setOpen] = useState<Open>();
  const addButton = useRef<HTMLButtonElement>(null);
  const close = () => {
    const from = open && 'server' in open ? open.server.id : undefined;
    setOpen(undefined);
    // The button that opened the dialog may be gone (the empty screen, a note the change cleared): the focus goes to
    // the server's row, else to Add.
    requestAnimationFrame(() => {
      if (document.activeElement !== document.body) return;
      (document.querySelector<HTMLElement>(`[data-server="${from}"] button`) ?? addButton.current)?.focus();
    });
  };
  const list = servers.data;
  const draft = settings.slots.find((slot) => slot.slot === 'draft');
  const provider = (draft && slotChoices(draft, settings).choice?.label) || m.yourProvider;
  const limit = settings.automatic.lookup_per_day;
  const used = settings.automatic.lookups_today;
  const rows = calls.data?.pages.flatMap((page) => page.items) ?? [];

  if (!list) {
    if (servers.isError) {
      return <div className="lk"><section className="panel" aria-label={m.panelLabel}><div className="lk-empty">
        <p role="alert" className="error-copy">{m.loadFailed}</p><button type="button" onClick={() => void servers.refetch()}>{m.tryAgain}</button></div></section></div>;
    }
    return <div className="lk" aria-busy="true"><section className="panel"><div className="lk-head"><div><span className="skeleton-line" style={{ width: '9rem' }} /><span className="skeleton-line" style={{ width: '17rem' }} /></div></div>
      <ul className="lk-servers">{[1, 2].map((n) => <li className="lk-server" key={n}><span className="skeleton-line" style={{ width: '8rem' }} /><span className="skeleton-line lk-server-meta" style={{ width: '20rem', maxWidth: '100%' }} /></li>)}</ul></section></div>;
  }

  const has = list.servers.length > 0;
  return <div className="lk">
    <Notice canUpdate={canUpdate} has={has} draftOn={Boolean(draft?.enabled)} limit={limit} used={used} onOpenAutomatic={onOpenAutomatic} onOpenFeatures={onOpenFeatures} />
    <section className="panel" aria-label={m.panelLabel}>
      {has ? <ServerList list={list} canUpdate={canUpdate} canKey={canKey} used={used} limit={limit} addButton={addButton} onOpen={setOpen} onOpenAutomatic={onOpenAutomatic} />
        : <Empty canAdd={canKey} addButton={addButton} onAdd={() => setOpen({ kind: 'add' })} />}
    </section>
    {(has || rows.length > 0) && <Recent rows={rows} timezone={timezone} failed={calls.isError} pending={calls.isPending} more={calls.hasNextPage}
      loadingMore={calls.isFetchingNextPage} onMore={() => calls.fetchNextPage()} onRetry={() => void calls.refetch()} />}
    {open?.kind === 'add' && <AddServerDialog list={list} provider={provider} timezone={timezone} anyScheme={settings.allow_private_base_urls} onClose={close} />}
    {open?.kind === 'tools' && <ToolsDialog server={open.server} list={list} provider={provider} timezone={timezone} onClose={close} />}
    {open?.kind === 'key' && <KeyDialog server={open.server} onClose={close} />}
    {open?.kind === 'rename' && <RenameDialog server={open.server} onClose={close} />}
    {open?.kind === 'delete' && <DeleteServerDialog server={open.server} onClose={close}
      onDeleted={() => { setOpen(undefined); requestAnimationFrame(() => addButton.current?.focus()); }} />}
  </div>;
}

// Notice is the one thing above the list that stops lookups, or that the person cannot change them.
function Notice({ canUpdate, has, draftOn, limit, used, onOpenAutomatic, onOpenFeatures }: { canUpdate: boolean; has: boolean; draftOn: boolean; limit: number; used: number;
  onOpenAutomatic: () => void; onOpenFeatures: () => void }) {
  const notice = (text: ReactNode, action?: ReactNode) => <div className="notice notice-plain" role="note"><InfoIcon /><span>{text}</span>{action && <div className="notice-actions">{action}</div>}</div>;
  if (!canUpdate) return notice(<strong>{aiMessages.agentNotice}</strong>);
  if (!has) return null;
  if (limit === 0) return notice(<><strong>{m.offByLimit}</strong> {m.offByLimitRest}</>, <button type="button" onClick={onOpenAutomatic}>{m.changeLimit}</button>);
  if (!draftOn) return notice(<strong>{m.draftsOff}</strong>, <button type="button" onClick={onOpenFeatures}>{m.openFeatures}</button>);
  if (used >= limit) return notice(<><strong>{m.budgetUsed(limit)}</strong> {m.budgetUsedRest}</>, <button type="button" onClick={onOpenAutomatic}>{m.raiseLimit}</button>);
  return null;
}

const Tip = () => <HelpTip label={m.heading} text={m.tip} link={lookupDocs} />;

function Empty({ canAdd, addButton, onAdd }: { canAdd: boolean; addButton: RefObject<HTMLButtonElement | null>; onAdd: () => void }) {
  return <div className="lk-empty">
    <span className="heading-with-tip"><h2>{m.emptyHeading}</h2><Tip /></span>
    <p>{canAdd ? m.emptyLead : m.emptyReader}</p>
    {canAdd && <><ol className="lk-steps">{m.emptySteps.map((step) => <li key={step}>{step}</li>)}</ol>
      <div className="button-row"><button type="button" ref={addButton} className="primary-action lk-add" onClick={onAdd}><PlusIcon />{m.add}</button>
        <a className="button" href={m.docs} target="_blank" rel="noopener noreferrer">{m.howItWorks}</a></div></>}
  </div>;
}

function ServerList({ list, canUpdate, canKey, used, limit, addButton, onOpen, onOpenAutomatic }: { list: AILookupServerList; canUpdate: boolean; canKey: boolean; used: number; limit: number;
  addButton: RefObject<HTMLButtonElement | null>; onOpen: (open: Open) => void; onOpenAutomatic: () => void }) {
  const full = list.servers.length >= list.server_limit;
  return <>
    <div className="lk-head"><div><span className="heading-with-tip"><h2>{m.heading}</h2><Tip /></span><p>{m.lead}</p></div>
      {canKey && <button type="button" ref={addButton} className="lk-add" disabled={full} aria-describedby={full ? 'lk-foot' : undefined} onClick={() => onOpen({ kind: 'add' })}><PlusIcon />{m.add}</button>}
    </div>
    <ul className="lk-servers" aria-label={m.heading}>{list.servers.map((server) => <ServerRow key={server.id} server={server} canUpdate={canUpdate} canKey={canKey} onOpen={onOpen} />)}</ul>
    <p className="ai-foot" id="lk-foot">
      <span>{full ? <><strong>{m.serversFull(list.server_limit)}</strong>{m.serversFullRest(list.allowed_tools, list.tool_limit)}</> : m.serversFoot(list.servers.length, list.server_limit, list.allowed_tools, list.tool_limit)}</span>
      <span>{limit > 0 ? m.usedToday(used, limit) : m.offFoot}{canUpdate && <button type="button" className="link-button lk-foot-change" onClick={onOpenAutomatic}>{m.change}</button>}</span>
    </p>
  </>;
}

// What the row says under a server that needs the person; the first that applies.
function noteOf(server: AILookupServer) {
  if (server.check_status === 'failing') return { kind: 'failing' as const };
  const changed = server.tools.filter((tool) => tool.changed_at !== null);
  if (changed.length > 0) return { kind: changed.every((tool) => tool.blocked_reason === 'not_offered') ? 'gone' as const : 'changed' as const, count: changed.length };
  return server.tools.some((tool) => tool.allowed) ? undefined : { kind: 'none' as const };
}

function ServerRow({ server, canUpdate, canKey, onOpen }: { server: AILookupServer; canUpdate: boolean; canKey: boolean; onOpen: (open: Open) => void }) {
  const refresh = useRefreshLookups();
  const instant = useInstantSave();
  const [pending, setPending] = useState<boolean>();
  const [checking, setChecking] = useState(false);
  const [problem, setProblem] = useState<string>();
  const alive = useRef(true);
  useEffect(() => { alive.current = true; return () => { alive.current = false; }; }, []);
  const on = pending ?? server.enabled;
  const toggle = async (next: boolean) => {
    setProblem(undefined);
    setPending(next);
    try {
      await aiLookupApi.update(server.id, { enabled: next });
      await refresh();
    } catch (error) {
      if (alive.current) setProblem(m.actionFailed);
      throw error;
    } finally {
      if (alive.current) setPending(undefined);
    }
  };
  const check = async () => {
    setProblem(undefined);
    setChecking(true);
    try {
      await aiLookupApi.check(server.id);
      await refresh();
    } catch (error) {
      if (alive.current) setProblem(error instanceof ConflictError && error.detail?.code === 'ai_checks_rate_limited' ? m.rateLimited : m.actionFailed);
    } finally {
      if (alive.current) setChecking(false);
    }
  };
  const failing = server.check_status === 'failing';
  const status = !on ? { tone: 'off', text: m.off } : checking ? { tone: 'off', text: m.checking } : failing ? { tone: 'err', text: m.notWorking } : { tone: 'ok', text: m.working };
  const allowed = server.tools.filter((tool) => tool.allowed).length;
  const items: RowMenuItem[] = [
    ...(canUpdate ? [{ key: 'check', label: m.checkAgain, onSelect: () => void check() }] : []),
    ...(canKey && server.auth_kind !== 'none' ? [{ key: 'key', label: m.changeKey, onSelect: () => onOpen({ kind: 'key', server }) }] : []),
    ...(canUpdate ? [{ key: 'rename', label: m.rename, onSelect: () => onOpen({ kind: 'rename', server }) },
      { key: 'delete', label: m.remove, danger: true, onSelect: () => onOpen({ kind: 'delete', server }) }] : []),
  ];
  const note = on ? noteOf(server) : undefined;
  return <li className="lk-server" data-server={server.id} data-off={!on || undefined}>
    <div className="lk-server-name"><strong>{server.label}</strong><span aria-live="polite"><span className={`status ai-st-${status.tone}`}>{status.text}</span></span></div>
    <p className="lk-server-meta"><span className="ai-mono">{server.url}</span> · {m.toolsAllowed(allowed)}{server.calls_30d > 0 && <> · {m.lookups(server.calls_30d, server.failed_30d)}</>}</p>
    {(canUpdate || items.length > 0) && <div className="lk-server-actions">
      {canUpdate && <><button type="button" aria-label={m.chooseToolsOf(server.label)} onClick={() => onOpen({ kind: 'tools', server })}>{m.chooseTools}</button>
        <label className="switch"><input type="checkbox" role="switch" aria-label={m.use(server.label)} checked={on} disabled={pending !== undefined}
          onChange={(event) => void instant(toggle, event.target.checked, server.enabled)} /></label></>}
      {items.length > 0 && <RowMenu label={server.label} items={items} />}
    </div>}
    {problem ? <div className="lk-note" role="alert"><CircleAlertIcon /><span>{problem}</span></div>
      : note && <Note server={server} note={note} canUpdate={canUpdate} canKey={canKey} checking={checking} onCheck={() => void check()} onOpen={onOpen} />}
  </li>;
}

function Note({ server, note, canUpdate, canKey, checking, onCheck, onOpen }: { server: AILookupServer; note: NonNullable<ReturnType<typeof noteOf>>; canUpdate: boolean; canKey: boolean;
  checking: boolean; onCheck: () => void; onOpen: (open: Open) => void }) {
  const row = (icon: ReactNode, text: ReactNode, action?: ReactNode) => <div className="lk-note" data-quiet="state">{icon}<span>{text}</span>{action}</div>;
  if (note.kind === 'none') return row(<InfoIcon />, <><b>{m.nothingAllowed}</b> {m.nothingAllowedRest}</>);
  if (note.kind === 'failing') {
    const code = server.check_error_code ?? 'other';
    const key = code === 'auth' && server.auth_kind !== 'none';
    const [why, fix] = m.rowProblem[code === 'auth' && !key ? 'authNoKey' : code] ?? m.rowProblem.other!;
    const action = key ? canKey && <button type="button" aria-label={m.changeKeyOf(server.label)} onClick={() => onOpen({ kind: 'key', server })}>{m.changeKey}</button>
      : canUpdate && <button type="button" aria-label={m.checkAgainOf(server.label)} disabled={checking} onClick={onCheck}>{m.checkAgain}</button>;
    return row(<CircleAlertIcon />, <><b>{why}</b> {m.draftsWithout} {fix}</>, action);
  }
  const review = canUpdate && <button type="button" aria-label={m.reviewToolsOf(server.label)} onClick={() => onOpen({ kind: 'tools', server })}>{m.reviewTools}</button>;
  const one = note.count === 1;
  return note.kind === 'gone' ? row(<TriangleAlertIcon />, <><b>{one ? m.goneOne : m.goneMany(note.count)}</b> {m.goneRest}</>, review)
    : row(<TriangleAlertIcon />, <><b>{one ? m.changedOne : m.changedMany(note.count)}</b> {one ? m.changedOneRest : m.changedManyRest}</>, review);
}

// callResult is how one lookup of the log ended, in a few words.
function callResult(call: AILookupCall) {
  if (call.status === 'ok') return m.answeredIn(call.latency_ms ?? 0);
  if (call.status === 'started') return m.lookingUp;
  const words = m.callError[call.error_code ?? ''] ?? m.failed;
  // The provider refusing the tools is not about one call, so nothing was held back by Colliedesk.
  const held = !call.sent && call.error_code !== 'tools_refused';
  return <span className="error-copy">{held ? `${m.notSent}${words[0]!.toLowerCase()}${words.slice(1)}` : words}</span>;
}

function Recent({ rows, timezone, failed, pending, more, loadingMore, onMore, onRetry }: { rows: AILookupCall[]; timezone: string; failed: boolean; pending: boolean; more: boolean;
  loadingMore: boolean; onMore: () => Promise<unknown>; onRetry: () => void }) {
  const list = useRef<HTMLUListElement>(null);
  // Once Show older is gone, the focus goes to the first row it brought.
  const firstNew = useRef<number>(undefined);
  useEffect(() => {
    if (firstNew.current === undefined || rows.length <= firstNew.current) return;
    if (!more) {
      const row = list.current?.children[firstNew.current] as HTMLElement | undefined;
      row?.setAttribute('tabindex', '-1');
      row?.focus();
    }
    firstNew.current = undefined;
  }, [rows.length, more]);
  return <section className="panel" aria-labelledby="lk-log">
    <div className="lk-log-head"><h2 id="lk-log">{m.recent}</h2><p>{m.recentLead}</p></div>
    {failed && <div className="lk-log-empty"><p role="alert" className="error-copy">{m.recentFailed}</p><button type="button" onClick={onRetry}>{m.tryAgain}</button></div>}
    {!failed && !pending && rows.length === 0 && <p className="lk-log-empty muted-copy">{m.recentEmpty}</p>}
    {rows.length > 0 && <ul className="lk-log" ref={list}>{rows.map((call) => <li key={call.id}>
      <time dateTime={call.started_at}>{formatDate(call.started_at, timezone)}</time>
      <b>{call.error_code === 'tools_refused' ? m.forDraft : m.callName(call.tool, call.server_label)}</b>
      <span>{callResult(call)} · {call.automatic ? m.automaticDraft : m.askedByTeam}</span>
      {call.conversation_id ? <a href={`/conversations/${call.conversation_id}`} aria-label={m.openConversation(call.conversation_ref ?? '')}>{call.conversation_ref}</a> : <span>{m.deleted}</span>}
    </li>)}</ul>}
    {more && <div className="lk-log-more"><button type="button" disabled={loadingMore} onClick={() => { firstNew.current = rows.length; void onMore(); }}>{loadingMore ? m.loading : m.showOlder}</button></div>}
  </section>;
}

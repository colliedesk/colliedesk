import { useEffect, useId, useRef, useState } from 'react';
import type { ReactNode, RefObject } from 'react';
import { useQueryClient } from '@tanstack/react-query';
import { aiLookupApi } from '../../api/ai-lookups';
import type { AILookupServer, AILookupServerInput, AILookupServerList, AILookupTool } from '../../api/ai-lookups';
import { InvalidRequestError } from '../../api/client';
import { useCreateAction } from '../../api/use-create';
import { selfHostGuide } from '../../lib/self-host-guide';
import { Field } from '../../ui/dialog';
import { HelpTip } from '../../ui/help-tip';
import { aiMessages } from './ai-messages';
import { aiLookupMessages as m } from './ai-lookup-messages';
import { allowedTools, choiceOnOpen, reviewedTools, ToolPicker, unsaid } from './ai-lookup-tools';
import type { Choice, Choices } from './ai-lookup-tools';
import { AIDialog as Dialog } from './ai-level-dialogs';
import { KeyIcon } from './ai-icons';
import { useSettingsSaved } from './settings-edits';
import { TipField } from './tip-field';
import './ai-lookups.css';

export const lookupDocs = { href: m.docs, label: m.learnMore };
const serversKey = ['ai-lookup-servers'];

// useRefreshLookups reads again everything a change to a lookup server shows: the servers, their log and the history.
export function useRefreshLookups() {
  const client = useQueryClient();
  return () => Promise.all([serversKey, ['ai-lookup-calls'], ['ai-settings']].map((queryKey) => client.invalidateQueries({ queryKey })));
}

const codeOf = (error: unknown) => (error instanceof InvalidRequestError ? String(error.detail?.code ?? '') : '');
const boxError = (error: unknown) => {
  const code = codeOf(error);
  if (code === 'ai_checks_rate_limited') return m.rateLimited;
  if (code === 'sandbox_refused') return m.sandboxRefused;
  return code === 'invalid_request' ? (error as InvalidRequestError).message : m.actionFailed;
};
const checkCode = (error: unknown) => (codeOf(error) === 'lookup_check_failed' ? String((error as InvalidRequestError).detail?.check_error_code ?? '') : undefined);
const BoxError = ({ children }: { children: ReactNode }) => <p role="alert" className="error-copy lk-error">{children}</p>;

// A name for the server from its address: the first word of the host, without the usual mcp., api. and www.
function nameFrom(address: string): string {
  try {
    const host = new URL(address).hostname;
    if (host === 'localhost' || host.includes(':') || /^[\d.]+$/.test(host)) return '';
    const word = host.replace(/^(?:(?:www|mcp|api)\.)+/, '').split('.')[0] ?? '';
    return word ? word[0]!.toUpperCase() + word.slice(1) : '';
  } catch {
    return '';
  }
}

function addressProblem(address: string, anyScheme: boolean): string | undefined {
  if (!address) return m.addressMissing;
  let url: URL;
  try { url = new URL(address); } catch { return anyScheme ? m.addressSchemeAny : m.addressScheme; }
  if (url.protocol !== 'https:' && !(anyScheme && url.protocol === 'http:')) return anyScheme ? m.addressSchemeAny : m.addressScheme;
  return /[?#]/.test(address) || url.username || url.password ? m.addressExtra : undefined;
}

type AuthKind = AILookupServerInput['auth_kind'];
type AddField = 'url' | 'label' | 'auth_kind' | 'header_name' | 'credential' | 'form';

interface PickerContext { list: AILookupServerList; provider: string; timezone: string }

// The first thing to do in a dialog of tools: the search box, else the first tool that can be ticked, else the
// button marked data-lk-first.
const focusTools = (search: RefObject<HTMLInputElement | null>) => requestAnimationFrame(() =>
  (search.current ?? document.querySelector<HTMLElement>('.lk-tool > input:not(:disabled)') ?? document.querySelector<HTMLElement>('[data-lk-first]'))?.focus());

// useToolChoices holds what a tool dialog shows ticked, and what stops it being saved.
function useToolChoices(server: AILookupServer | undefined, setServer: (server: AILookupServer) => void) {
  const client = useQueryClient();
  const [choices, setChoices] = useState<Choices>(() => Object.fromEntries((server?.tools ?? []).map((tool) => [tool.name, choiceOnOpen(tool)])));
  const [missing, setMissing] = useState<ReadonlySet<string>>(new Set());
  const [conflicted, setConflicted] = useState<ReadonlySet<string>>(new Set());
  // After a refused save the focus goes to the tool the server named, else to another that changed: once it is drawn
  // in its new group, where it is a new element.
  const namedTool = useRef('');
  useEffect(() => {
    if (conflicted.size === 0) return;
    const boxes = [...document.querySelectorAll<HTMLInputElement>('[data-tool]')].filter((node) => !node.disabled && conflicted.has(node.dataset.tool ?? ''));
    (boxes.find((node) => node.dataset.tool === namedTool.current) ?? boxes[0])?.focus();
  }, [conflicted]);
  const choose = (name: string, choice: Choice) => {
    setChoices((all) => ({ ...all, [name]: choice }));
    setMissing((all) => (all.has(name) ? new Set([...all].filter((other) => other !== name)) : all));
  };
  // check marks the ticked tools that do not say how they find the customer and goes to the first of them.
  const check = (): boolean => {
    const bad = (server?.tools ?? []).filter((tool) => unsaid(choices[tool.name] ?? { on: false })).map((tool) => tool.name);
    setMissing(new Set(bad));
    if (bad.length === 0) return true;
    requestAnimationFrame(() => {
      const control = [...document.querySelectorAll<HTMLElement>('[data-who]')].find((node) => bad.includes(node.dataset.who ?? ''));
      control?.scrollIntoView?.({ block: 'center' });
      control?.focus();
    });
    return false;
  };
  // changedMeanwhile handles a save refused because a tool changed while the dialog was open: it shows the server as
  // it is now, takes the tick off every tool that is no longer what was on the screen, not only the one the answer
  // names, and returns what to say. Other refusals return nothing.
  const changedMeanwhile = (failure: unknown): string | undefined => {
    if (codeOf(failure) !== 'lookup_tool_changed' || !server) return undefined;
    const named = String((failure as InvalidRequestError).detail?.tool ?? '');
    const read = (client.getQueryData(serversKey) as AILookupServerList | undefined)?.servers.find((item) => item.id === server.id) ?? server;
    const moved = server.tools.filter((tool) => {
      const now: AILookupTool | undefined = read.tools.find((item) => item.name === tool.name);
      return tool.name === named || !now || now.fingerprint !== tool.fingerprint || (tool.blocked_reason === null && now.blocked_reason !== null);
    });
    if (moved.length === 0) return undefined;
    const names = new Set(moved.map((tool) => tool.name));
    namedTool.current = named;
    setServer(read);
    setConflicted((all) => new Set([...all, ...names]));
    setChoices((all) => ({ ...all, ...Object.fromEntries([...names].map((name) => [name, { on: false }])) }));
    return m.toolChanged(moved.map((tool) => tool.title || tool.name));
  };
  return { choices, setChoices, missing, conflicted, choose, check, changedMeanwhile };
}

const elsewhereOf = (list: AILookupServerList, server: AILookupServer) => list.allowed_tools - server.tools.filter((tool) => tool.allowed).length;

export function AddServerDialog({ list, provider, timezone, anyScheme, onClose }: PickerContext & { anyScheme: boolean; onClose: () => void }) {
  const client = useQueryClient();
  const refresh = useRefreshLookups();
  const saved = useSettingsSaved();
  const [url, setURL] = useState('');
  const [label, setLabel] = useState('');
  const [auth, setAuth] = useState<AuthKind>('bearer');
  const [header, setHeader] = useState('');
  const [credential, setCredential] = useState('');
  const [error, setError] = useState<{ field: AddField; text: string }>();
  const [noKeysSaid, setNoKeysSaid] = useState(false);
  const [busy, setBusy] = useState(false);
  // The server once saved: the dialog then asks which of its tools AI may use.
  const [server, setServer] = useState<AILookupServer>();
  const tools = useToolChoices(server, setServer);
  const add = useCreateAction((input: AILookupServerInput, key: string) => aiLookupApi.add(input, key));
  const id = useId();
  const open = useRef(true);
  useEffect(() => { open.current = true; return () => { open.current = false; }; }, []);
  const noKeys = !list.can_store_credentials || noKeysSaid;
  const search = useRef<HTMLInputElement>(null);
  const choosing = server !== undefined;
  useEffect(() => { if (choosing) focusTools(search); }, [choosing]);
  const refuse = (field: AddField, text: string) => {
    setError({ field, text });
    if (field !== 'form') requestAnimationFrame(() => document.getElementById(`${id}-${field}`)?.focus());
  };
  const edit = (field: AddField, next: () => void) => { next(); if (error?.field === field) setError(undefined); };
  const submit = async () => {
    if (busy) return;
    const problem = addressProblem(url.trim(), anyScheme);
    if (problem) return refuse('url', problem);
    if (!label.trim()) return refuse('label', m.nameMissing);
    if (auth === 'header' && !header.trim()) return refuse('header_name', m.headerMissing);
    if (auth !== 'none' && !credential.trim()) return refuse('credential', auth === 'header' ? m.keyMissing : m.tokenMissing);
    setBusy(true);
    setError(undefined);
    try {
      const made = await add.run({ label: label.trim(), url: url.trim(), auth_kind: auth,
        ...(auth === 'header' ? { header_name: header.trim() } : {}), ...(auth !== 'none' ? { credential: credential.trim() } : {}) });
      // Saved, whether or not the dialog is still open.
      await refresh();
      if (!open.current) return;
      setCredential('');
      setServer(made);
      tools.setChoices(Object.fromEntries(made.tools.map((tool) => [tool.name, choiceOnOpen(tool)])));
    } catch (failure) {
      if (!open.current) return;
      const code = checkCode(failure);
      if (code !== undefined) {
        if (code === 'auth') return refuse(auth === 'none' ? 'auth_kind' : 'credential', auth === 'none' ? m.boxProblem.authNoKey! : m.boxProblem.auth!);
        const text = m.boxProblem[code];
        return refuse(text ? 'url' : 'form', text ?? m.boxProblem.other!);
      }
      if (codeOf(failure) === 'lookup_server_name_taken') return refuse('label', m.nameTaken);
      if (codeOf(failure) === 'secret_keys_missing') { setNoKeysSaid(true); return; }
      refuse('form', codeOf(failure) === 'lookup_server_limit' ? m.serverLimit(list.server_limit) : boxError(failure));
    } finally {
      if (open.current) setBusy(false);
    }
  };
  const allow = async () => {
    if (busy || !server || !tools.check()) return;
    setBusy(true);
    setError(undefined);
    try {
      await aiLookupApi.update(server.id, { tools: allowedTools(server.tools, tools.choices), reviewed: reviewedTools(server.tools) });
      await refresh();
      saved();
      if (open.current) onClose();
    } catch (failure) {
      await refresh();
      if (!open.current) return;
      setBusy(false);
      refuse('form', tools.changedMeanwhile(failure) ?? (codeOf(failure) === 'lookup_tool_limit' ? m.toolLimit(list.tool_limit) : boxError(failure)));
    }
  };
  const recheck = async () => {
    if (!server) return;
    setBusy(true);
    setError(undefined);
    try {
      const checked = await aiLookupApi.check(server.id);
      await refresh();
      if (!open.current) return;
      setServer(checked);
      tools.setChoices(Object.fromEntries(checked.tools.map((tool) => [tool.name, choiceOnOpen(tool)])));
      focusTools(search);
    } catch (failure) {
      if (open.current) refuse('form', boxError(failure));
    } finally {
      if (open.current) setBusy(false);
    }
  };
  const fieldError = (field: AddField) => (error?.field === field ? error.text : undefined);
  if (server) {
    const usable = server.tools.some((tool) => tool.blocked_reason === null);
    const ticked = server.tools.filter((tool) => tools.choices[tool.name]?.on).length;
    const nothing = server.tools.length === 0 ? m.noTools : server.tools.every((tool) => tool.blocked_reason === 'not_read_only') ? m.noneReadOnly : m.noneUsable;
    return <Dialog title={m.chooseHeading} help={m.step2(server.label)} onClose={onClose} onSubmit={() => void (usable ? allow() : onClose())}
      footer={usable ? <><button type="button" onClick={onClose}>{m.later}</button><button type="submit" className="primary-action" disabled={busy || ticked === 0}>{busy ? m.allowing : m.allowTools(ticked)}</button></>
        : <><button type="button" disabled={busy} onClick={() => void recheck()}>{busy ? m.checking : m.checkAgain}</button><button type="submit" className="primary-action" data-lk-first>{m.done}</button></>}>
      {error && <BoxError>{error.text}</BoxError>}
      {!usable && <p className="warning-note">{nothing}</p>}
      {server.tools.length > 0 && <ToolPicker tools={server.tools} choices={tools.choices} onChoose={tools.choose} missing={tools.missing} disabled={busy} counted="found"
        toolLimit={list.tool_limit} elsewhere={elsewhereOf((client.getQueryData(serversKey) as AILookupServerList | undefined) ?? list, server)}
        provider={provider} manyServers={list.servers.length + (list.servers.some((item) => item.id === server.id) ? 0 : 1) >= 2} timezone={timezone}
        conflicted={tools.conflicted} searchRef={search} />}
    </Dialog>;
  }
  return <Dialog title={m.addHeading} titleTip={<HelpTip label={m.heading} text={m.tip} link={lookupDocs} />} help={m.step1} onClose={onClose} onSubmit={() => void submit()}
    footer={<><button type="button" onClick={onClose}>{m.cancel}</button><button type="submit" className="primary-action" disabled={busy || (noKeys && auth !== 'none')}>{busy ? m.checking : m.checkContinue}</button></>}>
    {noKeys && <div className="notice notice-danger" role="alert"><span><strong>{aiMessages.noKeysNotice}</strong> {aiMessages.noKeysBody}{' '}
      <a href={selfHostGuide('environment-variables.md', 'variables')} target="_blank" rel="noopener noreferrer">{aiMessages.noKeysGuide}</a></span></div>}
    {error?.field === 'form' && <BoxError>{error.text}</BoxError>}
    <Field label={m.address} id={`${id}-url`} error={fieldError('url')} help={m.addressHelp}>
      {(attrs) => <input {...attrs} type="url" inputMode="url" value={url} placeholder={m.addressPlaceholder} disabled={busy} autoFocus
        onChange={(event) => edit('url', () => setURL(event.target.value))} onBlur={() => { if (!label.trim()) setLabel(nameFrom(url.trim())); }} />}</Field>
    <Field label={m.name} id={`${id}-label`} error={fieldError('label')} help={m.nameHelp}>
      {(attrs) => <input {...attrs} value={label} maxLength={80} disabled={busy} onChange={(event) => edit('label', () => setLabel(event.target.value))} />}</Field>
    <TipField label={m.asksFor} tip={m.asksTip} id={`${id}-auth_kind`} error={fieldError('auth_kind')}>
      {(attrs) => <select {...attrs} value={auth} disabled={busy} onChange={(event) => edit('auth_kind', () => { setAuth(event.target.value as AuthKind); setError(undefined); })}>
        <option value="bearer">{m.asksBearer}</option><option value="header">{m.asksHeader}</option><option value="none">{m.asksNone}</option></select>}</TipField>
    {auth === 'header' && <Field label={m.headerName} id={`${id}-header_name`} error={fieldError('header_name')}>
      {(attrs) => <input {...attrs} value={header} maxLength={64} placeholder={m.headerPlaceholder} disabled={busy} onChange={(event) => edit('header_name', () => setHeader(event.target.value))} />}</Field>}
    {auth !== 'none' && <Field label={auth === 'header' ? m.key : m.accessToken} id={`${id}-credential`} error={fieldError('credential')} help={m.keyHelp}>
      {(attrs) => <input {...attrs} type="password" autoComplete="off" value={credential} maxLength={4000} disabled={busy} onChange={(event) => edit('credential', () => setCredential(event.target.value))} />}</Field>}
  </Dialog>;
}

export function ToolsDialog({ server: opened, list, provider, timezone, onClose }: PickerContext & { server: AILookupServer; onClose: () => void }) {
  const refresh = useRefreshLookups();
  const saved = useSettingsSaved();
  const [server, setServer] = useState(opened);
  const [error, setError] = useState<string>();
  const [busy, setBusy] = useState(false);
  const tools = useToolChoices(server, setServer);
  const open = useRef(true);
  useEffect(() => { open.current = true; return () => { open.current = false; }; }, []);
  const search = useRef<HTMLInputElement>(null);
  useEffect(() => { focusTools(search); }, []);
  const save = async () => {
    if (busy || !tools.check()) return;
    setBusy(true);
    setError(undefined);
    try {
      await aiLookupApi.update(server.id, { tools: allowedTools(server.tools, tools.choices), reviewed: reviewedTools(server.tools) });
      await refresh();
      saved();
      if (open.current) onClose();
    } catch (failure) {
      await refresh();
      if (!open.current) return;
      setBusy(false);
      setError(tools.changedMeanwhile(failure) ?? (codeOf(failure) === 'lookup_tool_limit' ? m.toolLimit(list.tool_limit) : boxError(failure)));
    }
  };
  return <Dialog title={m.toolsOf(server.label)} help={m.toolsHelp} onClose={onClose} onSubmit={() => void save()}
    footer={<><button type="button" data-lk-first onClick={onClose}>{m.cancel}</button><button type="submit" className="primary-action" disabled={busy}>{busy ? m.saving : m.save}</button></>}>
    {error && <BoxError>{error}</BoxError>}
    <ToolPicker tools={server.tools} choices={tools.choices} onChoose={tools.choose} missing={tools.missing} disabled={busy} counted="ticked"
      toolLimit={list.tool_limit} elsewhere={elsewhereOf(list, server)} provider={provider} manyServers={list.servers.length >= 2} timezone={timezone} conflicted={tools.conflicted} searchRef={search} />
  </Dialog>;
}

// useSend runs one change of a small dialog: one press, the refusal kept in the dialog, the list read again after.
function useSend(onClose: () => void) {
  const refresh = useRefreshLookups();
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<unknown>();
  const open = useRef(true);
  useEffect(() => { open.current = true; return () => { open.current = false; }; }, []);
  const send = async (change: () => Promise<unknown>) => {
    if (busy) return;
    setBusy(true);
    setError(undefined);
    try {
      await change();
      await refresh();
      if (open.current) onClose();
    } catch (failure) {
      await refresh();
      if (open.current) { setError(failure); setBusy(false); }
    }
  };
  return { busy, error, send };
}

export function KeyDialog({ server, onClose }: { server: AILookupServer; onClose: () => void }) {
  const [key, setKey] = useState('');
  const [empty, setEmpty] = useState(false);
  const { busy, error, send } = useSend(onClose);
  const id = useId();
  const code = checkCode(error);
  const failed = code !== undefined ? `${m.boxProblem[code] ?? m.boxProblem.other}${server.credential_hint ? m.stillInUse(server.credential_hint) : ''}` : undefined;
  return <Dialog title={m.keyHeading(server.label)} help={m.keyRotateHelp} onClose={onClose}
    onSubmit={() => { if (!key.trim()) { setEmpty(true); return; } void send(() => aiLookupApi.setCredential(server.id, key.trim())); }}
    footer={<><button type="button" onClick={onClose}>{m.cancel}</button><button type="submit" className="primary-action" disabled={busy}>{busy ? m.checking : m.replace}</button></>}>
    {error !== undefined && failed === undefined && <BoxError>{boxError(error)}</BoxError>}
    {server.credential_hint && <p className="ai-current"><KeyIcon />{m.keyOld} <span className="ai-mono">••••{server.credential_hint}</span></p>}
    <Field label={m.newKey} id={`${id}-key`} error={empty ? m.newKeyMissing : failed}>
      {(attrs) => <input {...attrs} type="password" autoComplete="off" value={key} maxLength={4000} autoFocus onChange={(event) => { setEmpty(false); setKey(event.target.value); }} />}</Field>
  </Dialog>;
}

export function RenameDialog({ server, onClose }: { server: AILookupServer; onClose: () => void }) {
  const [label, setLabel] = useState(server.label);
  const [empty, setEmpty] = useState(false);
  const { busy, error, send } = useSend(onClose);
  const saved = useSettingsSaved();
  const id = useId();
  const input = useRef<HTMLInputElement>(null);
  useEffect(() => input.current?.select(), []);
  const taken = codeOf(error) === 'lookup_server_name_taken';
  return <Dialog title={m.renameHeading(server.label)} onClose={onClose}
    onSubmit={() => { if (!label.trim()) { setEmpty(true); return; } void send(async () => { await aiLookupApi.update(server.id, { label: label.trim() }); saved(); }); }}
    footer={<><button type="button" onClick={onClose}>{m.cancel}</button><button type="submit" className="primary-action" disabled={busy}>{busy ? m.saving : m.save}</button></>}>
    {error !== undefined && !taken && <BoxError>{boxError(error)}</BoxError>}
    <Field label={m.name} id={`${id}-name`} help={m.nameHelp} error={empty ? m.nameMissing : taken ? m.nameTaken : undefined}>
      {(attrs) => <input {...attrs} ref={input} value={label} maxLength={80} autoFocus onChange={(event) => { setEmpty(false); setLabel(event.target.value); }} />}</Field>
  </Dialog>;
}

export function DeleteServerDialog({ server, onClose, onDeleted }: { server: AILookupServer; onClose: () => void; onDeleted: () => void }) {
  const { busy, error, send } = useSend(onDeleted);
  return <Dialog alert title={m.deleteHeading(server.label)} onClose={onClose} onSubmit={() => void send(() => aiLookupApi.remove(server.id))}
    footer={<><button type="button" onClick={onClose} autoFocus>{m.cancel}</button><button type="submit" className="ai-danger-solid" disabled={busy}>{busy ? m.deleting : m.deleteConfirm}</button></>}>
    {error !== undefined && <BoxError>{m.actionFailed}</BoxError>}
    <p>{m.deleteBody}</p>
    <p>{m.deleteBody2}</p>
  </Dialog>;
}

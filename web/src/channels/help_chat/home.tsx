import { useCallback, useEffect, useId, useRef, useState } from 'react';
import type { ReactNode } from 'react';
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { api, ConflictError, InvalidRequestError, NotFoundError, PermissionError } from '../../api/client';
import { channelsApi } from '../../api/channels';
import type { HelpChatConfig } from '../../api/channels';
import { helpChatApi } from '../../api/help-chat';
import type { HelpChatChanged, HelpChatLiveInput, HelpChatSetup } from '../../api/help-chat';
import { useCreateAction } from '../../api/use-create';
import { useBillingShown } from '../../features/billing/billing-shown';
import { NameForm } from '../../features/settings/name-form';
import { saveState } from '../../features/settings/save-feedback';
import { SettingsFrame } from '../../features/settings/settings-frame';
import { useInstantSave } from '../../features/settings/settings-edits';
import type { Shown } from '../../features/settings/settings-nav';
import { ChannelAITab } from '../../features/settings/channels/channel-ai-tab';
import { History } from '../../features/settings/channels/channel-history';
import { channelsMessages } from '../../features/settings/channels/channels-messages';
import '../../features/settings/channels/channels.css';
import '../../features/inbox/live-chat.css';
import { can } from '../../lib/can';
import { selfHostGuide } from '../../lib/self-host-guide';
import { Dialog } from '../../ui/dialog';
import { LockedReason } from '../../ui/help-tip';
import { ChevronDownIcon, PlusIcon, TriangleAlertIcon } from '../../ui/icons';
import { SkeletonLine } from '../../ui/skeleton';
import { OpenRow, SetupRows } from './deploy-rows';
import type { RowID } from './deploy-rows';
import { helpChatMessages as m } from './help-chat-messages';
import { TestChat } from './test-chat';
import { helpChatKey, useHelpChat, useReloadHelpChat, useSaveConfig } from './use-help-chat';
import './help-chat.css';

// Settings → Help chat (#405, docs/user/help-chat.md): one page holds everything that decides what customers see
// of the help chat, a test chat beside it that answers before anything is public, and one switch, Customers can
// chat, that turns it on (adding the channel, AI chat and the help center as needed, in one call) or pauses it.
// /settings/help-chat?channel=<id> shows one help chat of several; every channel page of a help chat opens here.

export interface HelpChatRouteProps {
  channel?: string;
  navigate: (href: string, replace?: boolean) => void;
}

const page = '/settings/help-chat';

export function HelpChatRoute({ channel, navigate }: HelpChatRouteProps) {
  const me = useQuery({ queryKey: ['me'], queryFn: api.me });
  const isAdmin = can(me.data, 'channels:update');
  const billingShown = useBillingShown(isAdmin);
  const shown: Shown = { general: isAdmin, team: isAdmin, channels: true, savedReplies: true, exportData: isAdmin, billing: billingShown, importData: isAdmin, ai: true };
  return <SettingsFrame page={page} title={m.title} lead={m.lead} shown={shown} className="channels-settings help-chat-page">
    {me.data ? <HelpChatPage channel={channel} navigate={navigate} timezone={me.data.timezone ?? 'UTC'} canManage={isAdmin}
      canTest={can(me.data, 'ai_assist:create')} /> : <Loading />}
  </SettingsFrame>;
}

function Loading() {
  return <div className="hc-page" aria-busy="true"><span className="sr-only" role="status">{m.loading}</span>
    <div className="hc-main">
      <section className="hc-live"><SkeletonLine width="40%" /><SkeletonLine width="60%" /></section>
      <ul className="hc-rows">{Array.from({ length: 7 }, (_, at) => <li className="hc-row" key={at}><span className="hc-row-head"><SkeletonLine width={`${50 + ((at * 13) % 40)}%`} /></span></li>)}</ul>
    </div>
    <aside className="hc-test"><div className="hc-transcript"><SkeletonLine width="70%" /><SkeletonLine width="50%" /><SkeletonLine width="60%" /></div></aside>
  </div>;
}

interface PageProps extends HelpChatRouteProps { timezone: string; canManage: boolean; canTest: boolean }

function HelpChatPage({ channel, navigate, timezone, canManage, canTest }: PageProps) {
  const setup = useHelpChat(channel);
  // What the page says at its top once it moved away from a help chat: removed here, or one the address named
  // that is not there (removed, mistyped, another workspace's).
  const [note, setNote] = useState<string>();
  const [removals, setRemovals] = useState(0);
  const noteRef = useRef<HTMLParagraphElement>(null);
  const missing = Boolean(channel) && setup.error instanceof NotFoundError;
  useEffect(() => {
    if (!missing) return;
    setNote(m.missing);
    navigate(page, true);
  }, [missing, navigate]);
  useEffect(() => { if (note) noteRef.current?.focus(); }, [note]);
  const noteLine = note && <p className="notice notice-plain" role="status" tabIndex={-1} ref={noteRef}><span>{note}</span></p>;
  if (setup.isError && !missing) {
    return <p className="error-copy" role="alert">{m.loadFailed} <button type="button" className="link-action" onClick={() => void setup.refetch()}>{m.tryAgain}</button></p>;
  }
  if (!setup.data) return <Loading />;
  // The page starts over for another help chat (the address) or after a removal, never when the switch or a first Save
  // adds the help chat shown: the test chat and the open rows stay.
  return <Setup key={`${channel ?? 'default'}:${removals}`} setup={setup.data} channel={channel} navigate={navigate} timezone={timezone} canManage={canManage} canTest={canTest}
    note={noteLine} onRemoved={(name) => { setNote(m.removed(name)); setRemovals((count) => count + 1); navigate(page, true); }} />;
}

interface SetupProps extends PageProps { setup: HelpChatSetup; note: ReactNode; onRemoved: (name: string) => void }

function Setup({ setup, channel, navigate, timezone, canManage, canTest, note, onRemoved }: SetupProps) {
  const saveConfig = useSaveConfig(setup);
  const [open, setOpen] = useState<Record<RowID, boolean>>({ where: false, follows: false, hands: false, surface: false });
  const [dirty, setDirty] = useState({ surface: false, instructions: false });
  const greetingRef = useRef<HTMLTextAreaElement>(null);
  const answerLiveRef = useRef<HTMLInputElement>(null);
  // Introduces itself opens the greeting under the test chat, somewhere else on the page: the focus goes there.
  const focusGreeting = useRef(false);
  useEffect(() => {
    if (!open.surface || !focusGreeting.current) return;
    focusGreeting.current = false;
    greetingRef.current?.scrollIntoView?.({ block: 'center' });
    greetingRef.current?.focus({ preventScroll: true });
  }, [open.surface]);
  const focusLive = useRef(false);
  useEffect(() => {
    if (!open.hands || !focusLive.current) return;
    focusLive.current = false;
    answerLiveRef.current?.focus();
  }, [open.hands]);
  const toggle = (row: RowID) => setOpen((now) => {
    if (row === 'surface' && !now.surface) focusGreeting.current = true;
    return { ...now, [row]: !now[row] };
  });
  const answerLiveWithoutAI = () => { focusLive.current = true; setOpen((now) => ({ ...now, hands: true })); if (open.hands) answerLiveRef.current?.focus(); };
  const onDirty = useCallback((part: 'surface' | 'instructions', value: boolean) => setDirty((now) => (now[part] === value ? now : { ...now, [part]: value })), []);
  const onSurfaceDirty = useCallback((value: boolean) => onDirty('surface', value), [onDirty]);
  return <>
    {note}
    {setup.channels.length >= 2 && <Picker setup={setup} canManage={canManage} navigate={navigate} />}
    <div className="hc-page">
      <div className="hc-main">
        <LiveCard setup={setup} channel={channel} canManage={canManage} onAnswerLiveWithoutAI={answerLiveWithoutAI} />
        <a className="hc-jump" href="#hc-test"><ChevronDownIcon />{m.jump}</a>
        <SetupRows setup={setup} canManage={canManage} open={open} onToggle={toggle} saveConfig={saveConfig} onDirty={onDirty} answerLiveRef={answerLiveRef} />
      </div>
      <TestChat setup={setup} timezone={timezone} canTest={canTest} canManage={canManage} surfaceOpen={open.surface} onToggleSurface={() => toggle('surface')}
        greetingRef={greetingRef} unsaved={dirty.surface || dirty.instructions} onDirty={onSurfaceDirty} saveConfig={saveConfig} />
      {setup.channel && <ThisChat setup={setup} canManage={canManage} timezone={timezone} navigate={navigate} onRemoved={onRemoved} />}
    </div>
  </>;
}

// stateOf is the line under Customers can chat: Live, Paused or Off, and why customers see no chat when it is Off.
function stateOf(setup: HelpChatSetup): { word: string; tone: 'ch-st-ok' | 'ch-st-off'; text: string } {
  const channel = setup.channel;
  if (!channel) return { word: m.stateOff, tone: 'ch-st-off', text: m.noChannelYet };
  const config = channel.config as HelpChatConfig;
  if (setup.live) return { word: m.stateLive, tone: 'ch-st-ok', text: setup.ai.active ? m.liveOn(setup.help_center.name, config.widget_origins.length) : m.liveNoAI };
  if (!channel.enabled) return { word: m.statePaused, tone: 'ch-st-off', text: m.paused };
  if (!setup.help_center.enabled) return { word: m.stateOff, tone: 'ch-st-off', text: m.helpCenterOff };
  return { word: m.stateOff, tone: 'ch-st-off', text: m.aiChatOff };
}

// consequenceOf says what else turning it on changes, the same things Undo puts back: AI chat, the help center.
function consequenceOf(setup: HelpChatSetup): string | undefined {
  if (setup.live || setup.blockers.length > 0) return undefined;
  const ai = !setup.ai.active && setup.ai.source !== 'none';
  const center = !setup.help_center.enabled;
  return ai && center ? m.alsoBoth(setup.articles) : center ? m.alsoHelpCenter(setup.articles) : ai ? m.alsoAI : undefined;
}

function Blocker({ setup, id, onAnswerLiveWithoutAI }: { setup: HelpChatSetup; id: string; onAnswerLiveWithoutAI: () => void }) {
  const blocker = setup.blockers[0];
  if (!blocker) return null;
  const withoutAI = <button type="button" className="link-action" onClick={onAnswerLiveWithoutAI}>{m.answerLiveWithoutAI}</button>;
  const [text, action] = blocker.fix === 'write_article' ? [m.noArticles, <a className="button" href="/knowledge/new">{m.writeArticle}</a>]
    : blocker.fix === 'provider' ? [m.noProvider, <a className="button" href={setup.ai.settings_url}>{m.chooseProvider}</a>]
      : blocker.fix === 'operator' ? [m.noServerAI, <>
          <a href={selfHostGuide('environment-variables.md', 'ai-provider')} target="_blank" rel="noopener noreferrer">{m.howSetUp} ↗</a>{withoutAI}</>]
        : blocker.fix === 'server_off' ? [m.serverOff, withoutAI] : [blocker.message, null];
  return <div className="notice hc-blocker" role="status"><TriangleAlertIcon />{' '}<span id={id}>{text}</span>
    {action && <span className="notice-actions">{action}</span>}</div>;
}

// LiveCard is the one control: Customers can chat. It saves at once (PUT /api/v1/help-chat/live) and says so with
// Undo, which puts back what turning it on changed; turning it off pauses the chat (only the channel goes off).
function LiveCard({ setup, channel, canManage, onAnswerLiveWithoutAI }: { setup: HelpChatSetup; channel?: string; canManage: boolean; onAnswerLiveWithoutAI: () => void }) {
  const reload = useReloadHelpChat();
  const client = useQueryClient();
  const instant = useInstantSave();
  const ids = useId();
  // What the last turn-on changed, for its Undo: sent back whole, it names the help chat to turn back off.
  const turnedOn = useRef<HelpChatChanged>(undefined);
  const [asked, setAsked] = useState<boolean>();
  const [failure, setFailure] = useState<string>();
  const channelID = setup.channel?.id;
  const put = async (input: HelpChatLiveInput) => {
    try {
      const result = await helpChatApi.setLive(input);
      client.setQueryData(helpChatKey(channel), result.setup);
      return result;
    } finally { await reload(); }
  };
  const set = async (live: boolean) => {
    setAsked(live); setFailure(undefined);
    try {
      const result = await put({ live, ...(channelID ? { channel_id: channelID } : {}) });
      if (live) turnedOn.current = result.changed;
    } catch (error) {
      // A blocker refused (409) shows as the banner once the page reads again; a missing permission says which.
      if (!(error instanceof ConflictError)) setFailure(error instanceof PermissionError || error instanceof InvalidRequestError ? error.message : live ? m.turnOnFailed : m.pauseFailed);
      throw error;
    } finally { setAsked(undefined); }
  };
  const undo = (previous: boolean) => (previous ? put({ live: true, ...(channelID ? { channel_id: channelID } : {}) })
    : put({ live: false, ...(turnedOn.current ? { restore: turnedOn.current } : channelID ? { channel_id: channelID } : {}) }));
  const turn = (live: boolean) => void instant(set, live, setup.live, undo, live ? m.saidLive : m.saidPaused);
  const state = stateOf(setup);
  const consequence = canManage ? consequenceOf(setup) : undefined;
  // A blocker keeps the chat from going live, never from pausing: a live chat that lost its articles stays pausable.
  const blocked = setup.blockers.length > 0;
  const chatPage = `${setup.help_center.url.replace(/\/$/, '')}/chat`;
  const described = [`${ids}-state`, blocked && `${ids}-blocker`, !canManage && `${ids}-why`].filter(Boolean).join(' ');
  return <section className="hc-live" aria-labelledby="hc-live-title">
    {blocked && <Blocker setup={setup} id={`${ids}-blocker`} onAnswerLiveWithoutAI={onAnswerLiveWithoutAI} />}
    <div className="hc-live-row">
      <h2 id="hc-live-title">{m.live}</h2>
      <p className="hc-live-state" id={`${ids}-state`}><span className={`status ${state.tone}`}>{state.word}</span>{' '}<span>{state.text}</span>
        {setup.live && <>{' '}<a href={chatPage} target="_blank" rel="noreferrer">{m.openChatPage} ↗</a></>}</p>
      <span className="hc-live-switch">
        {!canManage && <LockedReason label={m.live} text={m.locked} id={`${ids}-why`} />}
        {asked !== undefined && <span className="save-status" role="status">{m.saving}</span>}
        <label className="switch"><input type="checkbox" role="switch" aria-labelledby="hc-live-title" aria-describedby={described}
          checked={asked ?? setup.live} disabled={!canManage || (blocked && !setup.live) || asked !== undefined} onChange={(event) => turn(event.target.checked)} /></label>
      </span>
    </div>
    {consequence && <p className="hc-consequence" data-quiet="consequence">{consequence}</p>}
    {failure && <p className="error-copy" role="alert">{failure}</p>}
  </section>;
}

// channelState names a help chat in the picker: Live while it is on, else Paused; the one shown reads its full state.
function channelState(setup: HelpChatSetup, item: HelpChatSetup['channels'][number]): string {
  if (item.id === setup.channel?.id) return stateOf(setup).word;
  return item.enabled ? m.stateLive : m.statePaused;
}

function useAddAnother(setup: HelpChatSetup, navigate: HelpChatRouteProps['navigate']) {
  const reload = useReloadHelpChat();
  const create = useCreateAction((input: Parameters<typeof channelsApi.create>[0], key: string) => channelsApi.create(input, key));
  return useMutation({
    mutationFn: () => create.run({ type: 'help_chat', enabled: false, config: { greeting: setup.defaults.greeting, suggestions: setup.defaults.suggestions } }),
    onSuccess: async (made) => { await reload(); navigate(`${page}?channel=${made.id}`, true); },
  });
}

function Picker({ setup, canManage, navigate }: { setup: HelpChatSetup; canManage: boolean; navigate: HelpChatRouteProps['navigate'] }) {
  const id = useId();
  const add = useAddAnother(setup, navigate);
  return <div className="hc-pick">
    <label className="field" htmlFor={id}><span>{m.pick}</span>
      <select id={id} value={setup.channel?.id ?? ''} onChange={(event) => navigate(`${page}?channel=${event.target.value}`, true)}>
        {setup.channels.map((item) => <option key={item.id} value={item.id}>{m.pickOption(item.name, channelState(setup, item))}</option>)}
      </select></label>
    {canManage && <button type="button" disabled={add.isPending} onClick={() => add.mutate()}><PlusIcon /> {m.addAnother}</button>}
    {add.isError && <p className="error-copy" role="alert">{m.addFailed}</p>}
  </div>;
}

type MoreRow = 'name' | 'default' | 'conversations' | 'history';

// ThisChat is what else a help chat channel has, kept from its old channel page: its name, whether it is the default,
// what AI does on the conversations it opens, its history, another help chat and removing it.
function ThisChat({ setup, canManage, timezone, navigate, onRemoved }: { setup: HelpChatSetup; canManage: boolean; timezone: string;
  navigate: HelpChatRouteProps['navigate']; onRemoved: (name: string) => void }) {
  const channel = setup.channel!;
  const reload = useReloadHelpChat();
  const [open, setOpen] = useState<Record<MoreRow, boolean>>({ name: false, default: false, conversations: false, history: false });
  const toggle = (row: MoreRow) => setOpen((now) => ({ ...now, [row]: !now[row] }));
  const rename = useMutation({ mutationFn: (name: string) => channelsApi.update(channel.id, { name }), onSuccess: reload });
  const makeDefault = useMutation({ mutationFn: () => channelsApi.update(channel.id, { is_default: true }), onSuccess: reload });
  const [removing, setRemoving] = useState(false);
  const remove = useMutation({ mutationFn: () => channelsApi.remove(channel.id), onSuccess: async () => { await reload(); onRemoved(channel.name); } });
  const add = useAddAnother(setup, navigate);
  const several = setup.channels.length >= 2;
  const next = setup.channels.filter((item) => item.id !== channel.id)[0];
  return <section className="hc-more" aria-labelledby="hc-more-h">
    <div className="hc-rows-head"><h2 id="hc-more-h">{m.thisChat}</h2></div>
    {channel.enabled && channel.unsent_count > 0 && <div className="notice notice-plain" role="status"><span>{channelsMessages.unsent(channel.unsent_count, channel.name)}</span>
      <span className="notice-actions"><a href={`/?delivery_failed=true&channel_id=${channel.id}`}>{channelsMessages.seeThem}</a></span></div>}
    <ul className="hc-rows">
      <OpenRow label={m.name} value={channel.name} body="hc-row-name" open={open.name} onToggle={() => toggle('name')}>
        {canManage ? <NameForm label={m.name} hint={m.nameHint} tip={m.nameWhy} value={channel.name} canManage maxLength={80} save={saveState(rename)} onSave={(name) => rename.mutateAsync(name)} />
          : <dl className="hc-readonly"><dt>{m.name}</dt><dd>{channel.name}</dd></dl>}
      </OpenRow>
      {several && <OpenRow label={m.defaultRow} value={channel.is_default ? m.defaultValue : m.notDefault} body="hc-row-default" open={open.default} onToggle={() => toggle('default')}>
        {channel.is_default ? <p><span className="ch-default">{m.defaultBadge}</span></p>
          : canManage && <span className="button-row"><button type="button" disabled={makeDefault.isPending} onClick={() => makeDefault.mutate()}>{makeDefault.isPending ? channelsMessages.saving : channelsMessages.makeDefault}</button></span>}
        {makeDefault.isError && <span role="alert" className="error-copy">{makeDefault.error instanceof InvalidRequestError ? makeDefault.error.message : channelsMessages.actionFailed}</span>}
      </OpenRow>}
      <OpenRow label={m.conversations} value={m.conversationsValue} body="hc-row-conv" open={open.conversations} onToggle={() => toggle('conversations')} lazy>
        <ChannelAITab channel={channel} isAdmin={canManage} timezone={timezone} />
      </OpenRow>
      <OpenRow label={m.history} value={m.historyValue} body="hc-row-history" open={open.history} onToggle={() => toggle('history')} lazy>
        <History timezone={timezone} channelID={channel.id} />
      </OpenRow>
    </ul>
    {canManage && <span className="button-row">
      {!several && <button type="button" disabled={add.isPending} onClick={() => add.mutate()}><PlusIcon /> {m.addAnother}</button>}
      <button type="button" className="danger-action" onClick={() => setRemoving(true)}>{m.remove}</button>
      {(remove.isError || add.isError) && <span role="alert" className="error-copy">{remove.isError ? (remove.error instanceof InvalidRequestError ? remove.error.message : channelsMessages.actionFailed) : m.addFailed}</span>}
    </span>}
    {removing && <Dialog alert title={channelsMessages.removeTitle(channel.name)} closeLabel={channelsMessages.close} onClose={() => setRemoving(false)}
      onSubmit={() => { setRemoving(false); remove.mutate(); }}
      footer={<><button type="button" className="ghost" autoFocus onClick={() => setRemoving(false)}>{channelsMessages.cancel}</button>
        <button type="submit" className="danger-action">{channelsMessages.removeConfirm}</button></>}>
      <p>{channelsMessages.removeBody}</p>
      {channel.is_default && <p>{next ? channelsMessages.removeDefaultNext(next.name) : channelsMessages.removeDefaultNone(m.title)}</p>}
    </Dialog>}
  </section>;
}

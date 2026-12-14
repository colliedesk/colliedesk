import { useEffect, useId, useRef, useState } from 'react';
import type { KeyboardEvent, Ref } from 'react';
import { useMutation } from '@tanstack/react-query';
import { aiApi } from '../../api/ai';
import type { AIChatPreview } from '../../api/ai';
import { ConflictError } from '../../api/client';
import type { HelpChatConfig } from '../../api/channels';
import type { HelpChatSetup } from '../../api/help-chat';
import { useCreateAction } from '../../api/use-create';
import { MarkdownBody } from '../../features/inbox/markdown-body';
import { saveState } from '../../features/settings/save-feedback';
import { formatListTime } from '../../lib/format-date';
import { HelpTip } from '../../ui/help-tip';
import { ArrowUpIcon, ChevronDownIcon, ExternalLinkIcon, RotateCcwIcon } from '../../ui/icons';
import { panelID, tabID, Tabs } from '../../ui/tabs';
import { configOf } from './deploy-rows';
import { helpChatMessages as m } from './help-chat-messages';
import { SurfaceForm } from './panels';
import { teamLink, teamRel } from '../../features/kb/team-link';

// The test chat (#405, design spec A.4): always open beside the rows, it asks as a customer would and shows the
// answer as the customer's chat does: the AI's words, the articles it read, Did this answer your question? and Talk
// to a person. Nothing it does reaches a customer or the inbox: the answer is POST /api/v1/ai/chat/preview's, and
// Yes, No and Talk to a person send nothing.

interface Turn {
  id: string;
  question: string;
  at: string;
  locale?: string;
  state: 'asking' | 'answered' | 'failed' | 'no_model';
  result?: AIChatPreview;
  rating?: 'yes' | 'no';
  // said: a press of Yes, No or Talk to a person, which the turn answers with the line that a test sends nothing.
  said?: boolean;
}

// cited writes an answer's markers ([#article number]) as the numbers of its sources in their order, as the
// customer's chat does; a marker of no source goes.
export function cited(answer: string, sources: Array<{ number: number }>) {
  return answer.replace(/\s*\[#(\d+)\]/g, (_, number: string) => {
    const at = sources.findIndex((item) => String(item.number) === number);
    return at < 0 ? '' : ` [${at + 1}]`;
  });
}

// languageName is a language in its own words (Deutsch, Tiếng Việt), as a customer of it picks it.
function languageName(code: string): string {
  try {
    const name = new Intl.DisplayNames([code], { type: 'language' }).of(code);
    return name ? name.charAt(0).toLocaleUpperCase(code) + name.slice(1) : code;
  } catch {
    return code;
  }
}

// spoken is the last answer as words to read out, once it is written: no Markdown marks, no source markers.
function spoken(turn: Turn | undefined): string {
  if (turn?.state !== 'answered' || !turn.result) return '';
  return turn.result.answer.replace(/\s*\[#\d+\]/g, '').replace(/\*+/g, '').replace(/^\s*(?:[-•]|\d+[.)])\s+/gm, '');
}

const reducedMotion = () => typeof window.matchMedia === 'function' && window.matchMedia('(prefers-reduced-motion: reduce)').matches;

interface TestChatProps {
  setup: HelpChatSetup;
  timezone: string;
  // canTest: the person may ask the AI (ai_assist:create); canManage: may change what the chat says.
  canTest: boolean;
  canManage: boolean;
  surfaceOpen: boolean;
  onToggleSurface: () => void;
  greetingRef: Ref<HTMLTextAreaElement>;
  // unsaved: the greeting, the questions or the instructions are changed and not saved: the test answers from what is saved.
  unsaved: boolean;
  onDirty: (dirty: boolean) => void;
  saveConfig: (config: Partial<Omit<HelpChatConfig, 'channel_id' | 'enabled'>>) => Promise<unknown>;
}

export function TestChat({ setup, timezone, canTest, canManage, surfaceOpen, onToggleSurface, greetingRef, unsaved, onDirty, saveConfig }: TestChatProps) {
  const config = configOf(setup);
  const center = setup.help_center;
  const [turns, setTurns] = useState<Turn[]>([]);
  const [question, setQuestion] = useState('');
  const [tab, setTab] = useState<'chat' | 'log'>('chat');
  const [locale, setLocale] = useState(center.locale);
  useEffect(() => setLocale(center.locale), [center.locale]);
  const prefix = useId();
  const box = useRef<HTMLTextAreaElement>(null);
  const transcript = useRef<HTMLDivElement>(null);
  const channelID = setup.channel?.id;
  const noModel = setup.blockers.some((blocker) => blocker.code === 'no_ai_model');
  const noArticles = setup.articles === 0;
  const asking = turns.some((turn) => turn.state === 'asking');
  const closed = !canTest || noModel || noArticles;
  // A help chat that has no questions of its own yet offers the ones written from the articles, which Use these keeps.
  const offered = config.suggestions.length > 0 ? config.suggestions : setup.defaults.suggestions;
  const useThese = useMutation({ mutationFn: () => saveConfig({ suggestions: setup.defaults.suggestions }) });
  const offerDefaults = Boolean(setup.channel) && config.suggestions.length === 0 && setup.defaults.suggestions.length > 0 && canManage;

  const update = (id: string, change: Partial<Turn>) => setTurns((list) => list.map((turn) => (turn.id === id ? { ...turn, ...change } : turn)));
  // One key per question asked: Try again after a lost answer gets the first answer, not a second paid one.
  const preview = useCreateAction((input: { turn: string; question: string; locale?: string }, key: string) =>
    aiApi.chatPreview(input.question, key, { channel: channelID, locale: input.locale }));
  const send = (id: string, text: string, asked: string | undefined) => {
    preview.run({ turn: id, question: text, locale: asked }).then(
      (result) => update(id, { state: 'answered', result }),
      (error: unknown) => update(id, { state: error instanceof ConflictError && error.detail?.code === 'no_ai_model' ? 'no_model' : 'failed' }));
  };
  const ask = (text: string) => {
    const words = text.trim();
    if (!words || asking || closed) return;
    const id = `${Date.now()}-${turns.length}`;
    const asked = center.languages.length > 1 ? locale : undefined;
    setTurns((list) => [...list, { id, question: words, at: new Date().toISOString(), locale: asked, state: 'asking' }]);
    setQuestion('');
    if (box.current) box.current.style.height = '';
    setTab('chat');
    send(id, words, asked);
  };
  // The question just asked goes to the top of the transcript, so the answer reads from its start.
  const last = turns.at(-1)?.id;
  useEffect(() => {
    if (!last) return;
    transcript.current?.querySelector(`[data-turn="${last}"]`)?.scrollIntoView?.({ block: 'start', behavior: reducedMotion() ? 'auto' : 'smooth' });
  }, [last]);
  const startOver = () => { setTurns([]); setQuestion(''); transcript.current?.scrollTo?.({ top: 0 }); box.current?.focus(); };
  const keys = (event: KeyboardEvent<HTMLTextAreaElement>) => {
    if (event.key === 'Enter' && !event.shiftKey && !event.nativeEvent.isComposing) { event.preventDefault(); ask(question); }
  };
  const grow = (element: HTMLTextAreaElement) => { element.style.height = 'auto'; element.style.height = `${element.scrollHeight}px`; };

  return <aside className="hc-test" id="hc-test" aria-labelledby="hc-test-h">
    <div className="hc-test-head">
      <span className="heading-with-tip"><h2 id="hc-test-h">{m.test}</h2><HelpTip label={m.test} text={m.testWhy} /></span>
      {center.languages.length > 1 && <label className="field-inline"><span>{m.testingAs}</span>
        <select value={locale} onChange={(event) => setLocale(event.target.value)}>
          {center.languages.map((code) => <option key={code} value={code}>{languageName(code)}</option>)}
        </select></label>}
      <button type="button" className="hc-icon-button" aria-label={m.startOver} data-tip={m.startOver} onClick={startOver}><RotateCcwIcon /></button>
    </div>
    <p className="hc-test-note">{m.testNote}</p>
    <Tabs label={m.test} prefix={prefix} value={tab} onChange={setTab} tabs={[{ id: 'chat', label: m.tabChat }, { id: 'log', label: m.tabLog }]} />
    <div ref={transcript} className="hc-transcript" role="tabpanel" id={panelID(prefix, 'chat')} aria-labelledby={tabID(prefix, 'chat')} hidden={tab !== 'chat'}
      aria-busy={asking || undefined}>
      {!canTest ? <p className="hc-empty">{m.noAssist}</p> : <>
        <p className="hc-assistant">{m.assistant(center.name)}</p>
        {/* The greeting customers get: the chat's own (none when it has none); a chat not added yet starts with the default. */}
        {config.greeting && <div className="chat-group" data-side="ai"><div className="chat-group-meta"><span className="hc-ai-tag" title={m.aiTagTitle}>{m.aiTag}</span></div>
          <div className="chat-line"><div className="chat-bubble"><p>{config.greeting}</p></div></div></div>}
        {noModel ? <p className="hc-empty">{m.noModel}</p> : noArticles ? <p className="hc-empty">{m.noArticlesToTest}</p> : <>
          {/* The questions offered start a chat, as on the customer's chat: once one is asked they go. */}
          {offered.length > 0 && turns.length === 0 && <div className="hc-chips" role="group" aria-label={m.suggested}>
            {offered.map((text) => <button type="button" key={text} disabled={asking} onClick={() => ask(text)}>{text}</button>)}</div>}
          {offerDefaults && <p className="hc-defaults-line"><span>{m.notSavedYet}</span>
            <button type="button" disabled={useThese.isPending} onClick={() => useThese.mutate()}>{m.useThese}</button></p>}
        </>}
        {turns.map((turn) => <TurnView key={turn.id} turn={turn} timezone={timezone} articles={center.enabled ? center.url.replace(/\/$/, '') : undefined}
          onRate={(rating) => update(turn.id, { rating, said: true })} onPerson={() => update(turn.id, { said: true })}
          onRetry={() => { update(turn.id, { state: 'asking' }); send(turn.id, turn.question, turn.locale); }} />)}
        {/* What a screen reader hears once an answer is written: its words, without the Markdown marks. */}
        <p className="sr-only" aria-live="polite">{spoken(turns.at(-1))}</p>
      </>}
    </div>
    <div className="hc-transcript" role="tabpanel" id={panelID(prefix, 'log')} aria-labelledby={tabID(prefix, 'log')} hidden={tab !== 'log'}>
      <Log turns={turns} />
    </div>
    {canTest && <>
      {unsaved && <p className="hc-unsaved" data-quiet="state">{m.unsaved}</p>}
      <form className="hc-composer" onSubmit={(event) => { event.preventDefault(); ask(question); }}>
        <label htmlFor={`${prefix}-ask`}>{m.ask}</label>
        <div className="hc-composer-box">
          <textarea id={`${prefix}-ask`} ref={box} rows={1} maxLength={1000} value={question} disabled={closed}
            onChange={(event) => { setQuestion(event.target.value); grow(event.target); }} onKeyDown={keys} />
          <button type="submit" className="hc-send" aria-label={asking ? m.sending : m.send} data-tip={asking ? m.sending : m.send} disabled={closed || asking || !question.trim()}><ArrowUpIcon /></button>
        </div>
      </form>
      {!noModel && <p className="hc-test-foot">
        <span>{setup.ai.source === 'provider' ? m.footProvider : m.footServer}</span>
        <HelpTip label={m.footLabel} text={setup.ai.source === 'provider' ? m.footProviderWhy : m.footServerWhy} /></p>}
    </>}
    <div className="hc-surface">
      <button type="button" className="hc-surface-toggle" aria-expanded={surfaceOpen} aria-controls="hc-surface-body" onClick={onToggleSurface}>
        <span><strong>{m.surfaceTitle}</strong>{' '}<small>{m.introducesValue(config.greeting, config.suggestions.length)}</small></span><ChevronDownIcon /></button>
      <div className="hc-surface-body" id="hc-surface-body" hidden={!surfaceOpen}>
        <SurfaceFormSaving config={config} canManage={canManage} saveConfig={saveConfig} onDirty={onDirty} greetingRef={greetingRef} />
      </div>
    </div>
  </aside>;
}

function SurfaceFormSaving({ config, canManage, saveConfig, onDirty, greetingRef }: { config: HelpChatConfig; canManage: boolean;
  saveConfig: TestChatProps['saveConfig']; onDirty: (dirty: boolean) => void; greetingRef: Ref<HTMLTextAreaElement> }) {
  const save = useMutation({ mutationFn: (value: Partial<HelpChatConfig>) => saveConfig(value) });
  return <SurfaceForm config={config} fields="surface" canManage={canManage} save={saveState(save)} onSave={(value) => save.mutateAsync(value)} onDirty={onDirty} greetingRef={greetingRef} />;
}

// articles: the help center's address while it is on, where a source opens as customers read it; off, a source is its title.
function TurnView({ turn, timezone, articles, onRate, onPerson, onRetry }: { turn: Turn; timezone: string; articles?: string; onRate: (rating: 'yes' | 'no') => void; onPerson: () => void; onRetry: () => void }) {
  const result = turn.result;
  const sources = result?.sources ?? [];
  const sourcesID = `hc-src-${turn.id}`;
  const askedID = `hc-dta-${turn.id}`;
  return <div className="hc-turn" data-turn={turn.id}>
    <div className="chat-group" data-side="customer"><div className="chat-group-meta"><span>{m.you}</span><span>{formatListTime(turn.at, timezone)}</span></div>
      <div className="chat-line"><div className="chat-bubble"><p>{turn.question}</p></div></div></div>
    {turn.state === 'asking' && <div className="chat-group" data-side="ai"><div className="chat-line"><div className="chat-bubble">
      <span className="hc-holding" role="status"><i /><i /><i />{m.writing}</span></div></div></div>}
    {turn.state === 'failed' && <p className="error-copy" role="alert">{m.failed} <button type="button" className="link-action" onClick={onRetry}>{m.tryAgain}</button></p>}
    {turn.state === 'no_model' && <p className="hc-empty">{m.noModel}</p>}
    {result && <>
      {result.status === 'answered' && result.answer && <div className="chat-group" data-side="ai">
        <div className="chat-group-meta"><span className="hc-ai-tag" title={m.aiTagTitle}>{m.aiTag}</span><span>{formatListTime(turn.at, timezone)}</span></div>
        <div className="chat-line"><div className="chat-bubble"><MarkdownBody text={cited(result.answer, sources)} /></div></div></div>}
      {result.status === 'no_source' && <div className="hc-turn-note"><span>{m.noSource}</span><span>{m.noSourcePerson}</span></div>}
      {result.status === 'over_limit' && <p className="hc-turn-note" data-quiet="state">{m.overLimit}</p>}
      <div className="hc-answer-end">
        {sources.length > 0 && <div className="hc-sources"><p id={sourcesID}>{m.learnMore}</p>
          <ol aria-labelledby={sourcesID}>{sources.map((source, at) => {
            const words = <><b>{at + 1}</b><span>{source.folder && <small>{source.folder}</small>}{source.title}</span></>;
            return <li key={source.number}>{articles
              ? <a href={teamLink(`${articles}/a/${source.number}`)} target="_blank" rel={teamRel}>{words}<ExternalLinkIcon /></a>
              : <span className="hc-source">{words}</span>}</li>;
          })}</ol></div>}
        {result.status !== 'no_source' && <div className="hc-resolved"><span id={askedID}>{m.resolved}</span>
          <button type="button" aria-pressed={turn.rating === 'yes'} aria-describedby={askedID} onClick={() => onRate('yes')}>{m.yes}</button>
          <button type="button" aria-pressed={turn.rating === 'no'} aria-describedby={askedID} onClick={() => onRate('no')}>{m.no}</button></div>}
        <button type="button" className="hc-person" onClick={onPerson}>{m.person}</button>
        {turn.said && <p className="hc-test-said" role="status">{m.testSaid}</p>}
      </div>
    </>}
  </div>;
}

// Log is What the AI did: the steps of each answer, from the preview's own answer (no request of its own).
function Log({ turns }: { turns: Turn[] }) {
  const done = turns.filter((turn) => turn.result);
  if (done.length === 0) return <p className="hc-empty">{m.logEmpty}</p>;
  return <ol className="hc-log">{done.map((turn) => {
    const result = turn.result as AIChatPreview;
    return <li key={turn.id}><p className="hc-log-q">{turn.question}</p>
      <ol className="hc-steps">
        <li>{result.whole ? m.logWhole(result.articles) : m.logBest(result.articles)}</li>
        {result.redacted && <li>{m.logRedacted}</li>}
        <li>{m.logAnsweredWith(result.answered_by.label, result.answered_by.model)}</li>
        <li>{result.status === 'no_source' ? m.logNoSource : result.status === 'over_limit' ? m.logOverLimit
          : m.logCited(result.sources.length, result.sources.map((source) => source.title).join(' · '))}</li>
        <li>{m.logTook((result.took_ms / 1000).toFixed(1))}</li>
      </ol></li>;
  })}</ol>;
}

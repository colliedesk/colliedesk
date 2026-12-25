import { useEffect, useId, useState } from 'react';
import type { ReactNode, Ref } from 'react';
import type { HelpChatConfig } from '../../api/channels';
import { CopyButton } from '../../features/settings/copy-button';
import { HelpTip, LockedReason } from '../../ui/help-tip';
import { useSaveFeedback } from '../../features/settings/save-feedback';
import { useInstantSave, useSaveChanges, useSettingsEdit } from '../../features/settings/settings-edits';
import { settingsMessages } from '../../features/settings/settings-messages';
import type { SaveState } from '../../features/settings/save-feedback';
import type { ChannelPanelProps } from '../registry';
import type { ComponentType } from 'react';

// The parts of a help chat's settings, as Settings → Help chat (home.tsx) places them: what the chat says first and
// the questions it offers (under the test chat), the AI's extra instructions (Follows), the sites that may embed it
// (Where) and Answer live (Hands over). Each saves through the page's Save, or at once for a switch.

const limits = { greeting: 300, suggestions: 4, suggestion: 120, instructions: 2000 };

export const panelMessages = {
  surface: 'Greeting and questions',
  greeting: 'Greeting',
  greetingHint: 'Shown first when a chat starts.',
  greetingWhy: 'It shows under “AI assistant · answers from your help articles”.',
  suggestions: 'Suggested questions',
  suggestionsHint: 'A customer selects one to ask it.',
  suggestion: (n: number) => `Suggested question ${n}`,
  remove: (text: string) => `Remove “${text || 'empty question'}”`,
  addQuestion: 'Add a question',
  full: (n: number) => `${n} of ${limits.suggestions}. Remove one to add another.`,
  instructions: 'Extra instructions',
  instructionsHint: 'Answers still come only from published articles.',
  instructionsWhy: 'Instructions change how the AI answers; they cannot add facts.',
  count: (n: number, max: number) => `${n.toLocaleString()} / ${max.toLocaleString()}`,
  origins: 'Sites that may embed the chat',
  originsHint: 'One per line, like https://shop.example.com.',
  originsWhy: 'Write each site exactly as the browser shows it. No path, no wildcard. At most 20.',
  code: 'Code for your site',
  codeHelp: 'Paste it before </body> on each page with the chat.',
  codeWhy: 'The button takes your help center’s brand colour and adds no cookie to your site.',
  copyCode: 'Copy code',
  codeCopied: 'Code copied',
  chatPage: 'Open the chat page',
  live: 'Answer live',
  liveLine: 'Reply in the chat while the visitor is on the page.',
  liveWhy: 'Visitors who choose Talk to a person can chat with whoever is signed in. A reply not seen in 2 minutes, or sent after the visitor leaves, goes by email. A visitor who gives no email gets replies only while the chat is open.',
  liveSwitch: (name: string) => `Answer live on ${name}`,
  liveLocked: 'Only admins can change channels.',
  liveFailed: 'Couldn’t save. Try again.',
};
const m = panelMessages;

function lines(text: string): string[] {
  return text.split('\n').map((line) => line.trim()).filter(Boolean);
}

export type Surface = Pick<HelpChatConfig, 'greeting' | 'suggestions' | 'instructions'>;

interface SurfaceFormProps {
  // config: what is saved (a chat not added yet: what it would start with).
  config: Surface;
  canManage: boolean;
  save: SaveState;
  // fields: the greeting and the questions (under the test chat), or the extra instructions (Follows).
  fields: 'surface' | 'instructions';
  onSave: (value: Partial<Surface>) => Promise<unknown>;
  // onDirty says whether what is typed differs from what is saved: the test chat answers from what is saved.
  onDirty?: (dirty: boolean) => void;
  greetingRef?: Ref<HTMLTextAreaElement>;
}

// SurfaceForm is what the chat says and offers, or the AI's extra instructions; the page's Save saves it.
export function SurfaceForm({ config, canManage, save, fields, onSave, onDirty, greetingRef }: SurfaceFormProps) {
  const [greeting, setGreeting] = useState(config.greeting);
  const [suggestions, setSuggestions] = useState<string[]>(config.suggestions);
  const [instructions, setInstructions] = useState(config.instructions);
  useEffect(() => setGreeting(config.greeting), [config.greeting]);
  useEffect(() => setSuggestions(config.suggestions), [config.suggestions]);
  useEffect(() => setInstructions(config.instructions), [config.instructions]);
  const feedback = useSaveFeedback(save);
  const greetingHint = useId();
  const suggestionsHint = useId();
  const instructionsHint = useId();
  const saveChanges = useSaveChanges();
  const surface = fields === 'surface';
  const value = (): Partial<Surface> => (surface
    ? { greeting: greeting.trim(), suggestions: suggestions.map((item) => item.trim()).filter(Boolean) }
    : { instructions: instructions.trim() });
  const saved: Partial<Surface> = surface ? { greeting: config.greeting, suggestions: config.suggestions } : { instructions: config.instructions };
  // What would be saved, against what is saved: spaces at the ends and empty questions are not a change.
  const changed = canManage && JSON.stringify(value()) !== JSON.stringify(saved);
  useEffect(() => onDirty?.(changed), [changed, onDirty]);
  const discard = () => { setGreeting(config.greeting); setSuggestions(config.suggestions); setInstructions(config.instructions); };
  useSettingsEdit(surface ? 'help-chat-surface' : 'help-chat-instructions', changed ? { label: surface ? m.surface : m.instructions, save: () => onSave(value()), discard } : undefined);
  if (!canManage) {
    return <dl className="hc-readonly">
      {surface ? <>
        <dt>{m.greeting}</dt><dd>{config.greeting || '—'}</dd>
        <dt>{m.suggestions}</dt><dd>{config.suggestions.join(' · ') || '—'}</dd>
      </> : <><dt>{m.instructions}</dt><dd>{config.instructions || '—'}</dd></>}
    </dl>;
  }
  const change = (index: number, text: string) => { feedback.touch(); setSuggestions((list) => list.map((item, i) => (i === index ? text : item))); };
  return <form className="stacked-form" onSubmit={(event) => { event.preventDefault(); if (!feedback.pending) void saveChanges(); }}>
    {surface ? <>
      <label className="field"><span>{m.greeting}</span>
        <textarea ref={greetingRef} rows={2} value={greeting} maxLength={limits.greeting} aria-describedby={`${greetingHint} ${greetingHint}-why`} onChange={(event) => { feedback.touch(); setGreeting(event.target.value); }} /></label>
      <div className="heading-with-tip field-hint"><small id={greetingHint} className="muted-copy">{m.greetingHint} {m.count(greeting.length, limits.greeting)}</small>
        <HelpTip id={`${greetingHint}-why`} label={m.greeting} text={m.greetingWhy} /></div>
      <fieldset className="field"><legend>{m.suggestions}</legend>
        {suggestions.map((suggestion, index) => <span className="input-with-actions" key={index}>
          <input aria-label={m.suggestion(index + 1)} value={suggestion} maxLength={limits.suggestion} aria-describedby={suggestionsHint}
            onChange={(event) => change(index, event.target.value)} />
          <button type="button" className="icon-button" aria-label={m.remove(suggestion)} title={m.remove(suggestion)}
            onClick={() => { feedback.touch(); setSuggestions((list) => list.filter((_, i) => i !== index)); }}>×</button>
        </span>)}
        {suggestions.length < limits.suggestions
          ? <span className="button-row"><button type="button" onClick={() => { feedback.touch(); setSuggestions((list) => [...list, '']); }}>{m.addQuestion}</button></span>
          : <small className="muted-copy">{m.full(suggestions.length)}</small>}
      </fieldset>
      <small id={suggestionsHint} className="muted-copy">{m.suggestionsHint}</small>
    </> : <>
      <label className="field"><span>{m.instructions}</span>
        <textarea rows={4} value={instructions} maxLength={limits.instructions} aria-describedby={`${instructionsHint} ${instructionsHint}-why`}
          onChange={(event) => { feedback.touch(); setInstructions(event.target.value); }} /></label>
      <div className="heading-with-tip field-hint"><small id={instructionsHint} className="muted-copy">{m.instructionsHint} {m.count(instructions.length, limits.instructions)}</small>
        <HelpTip id={`${instructionsHint}-why`} label={m.instructions} text={m.instructionsWhy} /></div>
    </>}
    {feedback.pending ? <span className="save-status">{settingsMessages.saving}</span> : feedback.status}
  </form>;
}

interface EmbedProps {
  origins: string[];
  canManage: boolean;
  save: SaveState;
  onSave: (origins: string[]) => Promise<unknown>;
  // channelID and home (the help center's address, while it is on) make the code for a site; without both there is none yet.
  channelID?: string;
  home?: string;
  // without: what shows where the code would be.
  without?: ReactNode;
}

// Embed is the sites that may frame the chat and the code that puts its button on them.
export function Embed({ origins: saved, canManage, save, onSave, channelID, home, without }: EmbedProps) {
  const [origins, setOrigins] = useState(saved.join('\n'));
  useEffect(() => setOrigins(saved.join('\n')), [saved]);
  const feedback = useSaveFeedback(save);
  const hint = useId();
  const saveChanges = useSaveChanges();
  useSettingsEdit('help-chat-origins', canManage && lines(origins).join('\n') !== saved.join('\n')
    ? { label: m.origins, save: () => onSave(lines(origins)), discard: () => setOrigins(saved.join('\n')) } : undefined);
  const address = home?.replace(/\/$/, '');
  const code = address && channelID ? `<script src="${address}/chat/widget.js" data-channel="${channelID}" async></script>` : undefined;
  return <>
    {canManage
      ? <form className="stacked-form" onSubmit={(event) => { event.preventDefault(); if (!feedback.pending) void saveChanges(); }}>
          <label className="field"><span>{m.origins}</span>
            <textarea rows={3} value={origins} placeholder="https://shop.example.com" aria-describedby={`${hint} ${hint}-why`} onChange={(event) => { feedback.touch(); setOrigins(event.target.value); }} /></label>
          <div className="heading-with-tip field-hint"><small id={hint} className="muted-copy">{m.originsHint}</small>
            <HelpTip id={`${hint}-why`} label={m.origins} text={m.originsWhy} /></div>
          {feedback.pending ? <span className="save-status">{settingsMessages.saving}</span> : feedback.status}
        </form>
      : <dl className="hc-readonly"><dt>{m.origins}</dt><dd>{saved.join(' · ') || '—'}</dd></dl>}
    {code && address
      ? <section className="embed-code" aria-labelledby="help-chat-code-heading">
          <div className="heading-with-tip"><h4 id="help-chat-code-heading" className="field-label">{m.code}</h4><HelpTip label={m.code} text={m.codeWhy} /></div>
          <pre><code>{code}</code></pre>
          <p className="muted-copy">{m.codeHelp}</p>
          <span className="button-row"><CopyButton value={code} copiedText={m.codeCopied}>{m.copyCode}</CopyButton>
            <a href={`${address}/chat`} target="_blank" rel="noreferrer">{m.chatPage} ↗</a></span>
        </section>
      : without}
  </>;
}

interface AnswerLiveProps {
  name: string;
  live: boolean;
  canManage: boolean;
  onSave: (live: boolean) => Promise<unknown>;
  // lines: what the row adds under its own line (AI answers off, no email channel), each with its way to fix it.
  lines?: ReactNode;
  inputRef?: Ref<HTMLInputElement>;
}

// AnswerLive turns live chat on for the channel (#124): Talk to a person then chats with whoever of the team is
// around. It saves at once, says Saved with Undo, as a feature switch does.
export function AnswerLive({ name, live, canManage, onSave, lines: more, inputRef }: AnswerLiveProps) {
  const instant = useInstantSave();
  const line = useId();
  // The switch shows the asked state at once, until the saved channel is back (Undo goes the same way).
  const [asked, setAsked] = useState<boolean>();
  const [state, setState] = useState<'idle' | 'saving' | 'failed'>('idle');
  const set = (value: boolean) => {
    setAsked(value); setState('saving');
    return onSave(value).then(() => setState('idle'), (error: unknown) => { setState('failed'); throw error; }).finally(() => setAsked(undefined));
  };
  const turn = (next: boolean) => void instant(set, next, live);
  return <div className="live-row">
    <span className="heading-with-tip"><strong>{m.live}</strong><HelpTip label={m.live} text={m.liveWhy} /></span>
    <span className="live-row-line" id={line}>{m.liveLine}</span>
    {more}
    {state === 'failed' && <span className="live-row-line error-copy" role="alert">{m.liveFailed}</span>}
    <span className="ch-switch live-row-switch">
      {!canManage && <LockedReason label={m.live} text={m.liveLocked} id={`${line}-why`} />}
      {state === 'saving' && <span className="save-status" role="status">{settingsMessages.saving}</span>}
      <label className="switch"><input ref={inputRef} type="checkbox" role="switch" aria-label={m.liveSwitch(name)} aria-describedby={canManage ? line : `${line} ${line}-why`}
        checked={asked ?? live} disabled={!canManage || state === 'saving'} onChange={(event) => turn(event.target.checked)} /></label>
    </span>
  </div>;
}

// A help chat has no tabs of its own on a channel page: Settings → Help chat is its page (index.ts page).
export const Tabs: Record<string, ComponentType<ChannelPanelProps>> = {};

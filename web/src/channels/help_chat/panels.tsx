import { useEffect, useId, useState } from 'react';
import type { ReactNode } from 'react';
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { channelsApi } from '../../api/channels';
import type { HelpChatConfig } from '../../api/channels';
import { z } from 'zod';
import { request } from '../../api/client';
import { CopyButton } from '../../features/settings/copy-button';
import { HelpTip } from '../../ui/help-tip';
import { saveState, useSaveFeedback } from '../../features/settings/save-feedback';
import { useInstantSave, useSaveChanges, useSettingsEdit, useUnsavedText } from '../../features/settings/settings-edits';
import { aiApi } from '../../api/ai';
import { LockedReason } from '../../ui/help-tip';
import { settingsMessages } from '../../features/settings/settings-messages';
import type { SaveState } from '../../features/settings/save-feedback';
import type { ChannelPanelProps, ConnectProps } from '../registry';

const limits = { greeting: 300, suggestions: 4, suggestion: 120, instructions: 2000 };

// The help center's address, for the chat page and the code for a site; read here so this part needs
// none of the knowledge base's code.
const helpCenterSchema = z.object({ enabled: z.boolean(), url: z.string() });
const helpCenter = () => request('/api/v1/help-center', helpCenterSchema);

const m = {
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
  name: 'Name',
  nameHint: 'Names this chat in the inbox and in Settings.',
  nameWhy: 'Leave it empty to number it.',
  add: 'Add help chat',
  origins: 'Sites that may embed the chat',
  originsHint: 'One per line, like https://shop.example.com.',
  originsWhy: 'Write each site exactly as the browser shows it. No path, no wildcard. At most 20.',
  code: 'Code for your site',
  codeHelp: 'Paste it before </body> on each page with the chat.',
  codeWhy: 'The button takes your help center’s brand colour and adds no cookie to your site.',
  copyCode: 'Copy code',
  codeCopied: 'Code copied',
  chatPage: 'Open the chat page',
  noHelpCenter: 'Turn the help center on in Knowledge base to get the chat page and the code for your site.',
  live: 'Answer live',
  liveLine: 'Reply in the chat while the visitor is on the page.',
  liveWhy: 'Visitors who choose Talk to a person can chat with whoever is signed in. A reply not seen in 2 minutes, or sent after the visitor leaves, goes by email. A visitor who gives no email gets replies only while the chat is open.',
  liveSwitch: (name: string) => `Answer live on ${name}`,
  liveLocked: 'Only admins can change channels.',
  liveNoAI: 'AI answers are off: the chat opens on Talk to a person.',
  liveFailed: 'Couldn’t save. Try again.',
};

function lines(text: string): string[] {
  return text.split('\n').map((line) => line.trim()).filter(Boolean);
}

interface SurfaceFormProps {
  config?: HelpChatConfig;
  canManage: boolean;
  save: SaveState;
  // label names the button that adds the chat; a chat that exists is saved by the page's Save.
  label?: string;
  onSave: (value: { greeting: string; suggestions: string[]; instructions: string }) => Promise<unknown> | void;
  nameField?: ReactNode;
}

// SurfaceForm is what the chat says and offers: the greeting, up to 4 questions and the AI's extra instructions.
function SurfaceForm({ config, canManage, save, label, onSave, nameField }: SurfaceFormProps) {
  const [greeting, setGreeting] = useState(config?.greeting ?? '');
  const [suggestions, setSuggestions] = useState<string[]>(config?.suggestions ?? []);
  const [instructions, setInstructions] = useState(config?.instructions ?? '');
  useEffect(() => setGreeting(config?.greeting ?? ''), [config?.greeting]);
  useEffect(() => setSuggestions(config?.suggestions ?? []), [config?.suggestions]);
  useEffect(() => setInstructions(config?.instructions ?? ''), [config?.instructions]);
  const feedback = useSaveFeedback(save);
  const greetingHint = useId();
  const suggestionsHint = useId();
  const instructionsHint = useId();
  const adding = nameField !== undefined;
  // A chat being added has its own button, but what is typed in it counts when the page is left.
  useUnsavedText('help-chat-add', adding && (greeting.trim() !== '' || suggestions.some((item) => item.trim() !== '') || instructions.trim() !== ''));
  const saveChanges = useSaveChanges();
  const value = () => ({ greeting: greeting.trim(), suggestions: suggestions.map((item) => item.trim()).filter(Boolean), instructions: instructions.trim() });
  // What would be saved, against what is saved: spaces at the ends and empty questions are not a change.
  const changed = JSON.stringify(value()) !== JSON.stringify({ greeting: config?.greeting ?? '', suggestions: config?.suggestions ?? [], instructions: config?.instructions ?? '' });
  const discard = () => { setGreeting(config?.greeting ?? ''); setSuggestions(config?.suggestions ?? []); setInstructions(config?.instructions ?? ''); };
  useSettingsEdit('help-chat-surface', !adding && canManage && changed ? { label: m.surface, save: () => onSave(value()), discard } : undefined);
  if (!canManage) {
    return <dl className="settings-body">
      <dt>{m.greeting}</dt><dd>{config?.greeting || '—'}</dd>
      <dt>{m.suggestions}</dt><dd>{(config?.suggestions ?? []).join(' · ') || '—'}</dd>
      <dt>{m.instructions}</dt><dd>{config?.instructions || '—'}</dd>
    </dl>;
  }
  const change = (index: number, value: string) => { feedback.touch(); setSuggestions((list) => list.map((item, i) => (i === index ? value : item))); };
  return <form className="stacked-form settings-body" onSubmit={(event) => {
    event.preventDefault();
    if (feedback.pending) return;
    if (adding) void onSave(value()); else void saveChanges();
  }}>
    {nameField}
    <label className="field"><span>{m.greeting}</span>
      <textarea rows={2} value={greeting} maxLength={limits.greeting} aria-describedby={`${greetingHint} ${greetingHint}-why`} onChange={(event) => { feedback.touch(); setGreeting(event.target.value); }} /></label>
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
    <label className="field"><span>{m.instructions}</span>
      <textarea rows={4} value={instructions} maxLength={limits.instructions} aria-describedby={`${instructionsHint} ${instructionsHint}-why`}
        onChange={(event) => { feedback.touch(); setInstructions(event.target.value); }} /></label>
    <div className="heading-with-tip field-hint"><small id={instructionsHint} className="muted-copy">{m.instructionsHint} {m.count(instructions.length, limits.instructions)}</small>
      <HelpTip id={`${instructionsHint}-why`} label={m.instructions} text={m.instructionsWhy} /></div>
    <span className="button-row">{adding && <button className="primary-action" type="submit" disabled={feedback.pending}>{feedback.saveLabel(label ?? '')}</button>}
      {feedback.pending && !adding ? <span className="save-status">{settingsMessages.saving}</span> : feedback.status}</span>
  </form>;
}

function useSave(channelID: string) {
  const client = useQueryClient();
  return useMutation({
    mutationFn: (config: Partial<Omit<HelpChatConfig, 'channel_id' | 'enabled'>>) => channelsApi.update(channelID, { config }),
    // The list and the channel's own page both show what was saved.
    onSuccess: () => Promise.all([client.invalidateQueries({ queryKey: ['channels'] }), client.invalidateQueries({ queryKey: ['channel', channelID] })]),
  });
}

// AnswerLive turns live chat on for the channel (#124): Talk to a person then chats with whoever of the team is
// around. It saves at once, says Saved with Undo, as a feature switch does.
function AnswerLive({ channel, canManage }: ChannelPanelProps) {
  const config = channel.config as HelpChatConfig;
  const save = useSave(channel.id);
  const instant = useInstantSave();
  const line = useId();
  // With AI answers off, the chat opens on Talk to a person: the row says so while live is on.
  const ai = useQuery({ queryKey: ['ai-settings'], queryFn: aiApi.settings, enabled: canManage && config.live });
  const aiOff = ai.data?.slots.some((slot) => slot.slot === 'chat' && !slot.active);
  // The switch shows the asked state at once, until the saved channel is back (Undo goes the same way).
  const [asked, setAsked] = useState<boolean>();
  const set = (value: boolean) => { setAsked(value); return save.mutateAsync({ live: value }).finally(() => setAsked(undefined)); };
  const turn = (live: boolean) => void instant(set, live, config.live);
  return <div className="live-row">
    <span className="heading-with-tip"><strong>{m.live}</strong><HelpTip label={m.live} text={m.liveWhy} /></span>
    <span className="live-row-line" id={line}>{m.liveLine}</span>
    {aiOff && <span className="live-row-line" data-quiet="state">{m.liveNoAI}</span>}
    {save.isError && <span className="live-row-line error-copy" role="alert">{m.liveFailed}</span>}
    <span className="ch-switch live-row-switch">
      {!canManage && <LockedReason label={m.live} text={m.liveLocked} id={`${line}-why`} />}
      {save.isPending && <span className="save-status" role="status">{settingsMessages.saving}</span>}
      <label className="switch"><input type="checkbox" role="switch" aria-label={m.liveSwitch(channel.name)} aria-describedby={canManage ? line : `${line} ${line}-why`}
        checked={asked ?? config.live} disabled={!canManage || save.isPending} onChange={(event) => turn(event.target.checked)} /></label>
    </span>
  </div>;
}

function Setup(props: ChannelPanelProps) {
  const { channel, canManage } = props;
  const save = useSave(channel.id);
  return <>
    <AnswerLive {...props} />
    <SurfaceForm config={channel.config as HelpChatConfig} canManage={canManage} save={saveState(save)} onSave={(value) => save.mutateAsync(value)} />
  </>;
}

// Embed is the sites that may frame the chat and the code that puts its button on them.
function Embed({ channel, canManage }: ChannelPanelProps) {
  const config = channel.config as HelpChatConfig;
  const save = useSave(channel.id);
  const [origins, setOrigins] = useState(config.widget_origins.join('\n'));
  useEffect(() => setOrigins(config.widget_origins.join('\n')), [config.widget_origins]);
  const feedback = useSaveFeedback(saveState(save));
  const hint = useId();
  const saveChanges = useSaveChanges();
  useSettingsEdit('help-chat-origins', canManage && lines(origins).join('\n') !== config.widget_origins.join('\n')
    ? { label: m.origins, save: () => save.mutateAsync({ widget_origins: lines(origins) }), discard: () => setOrigins(config.widget_origins.join('\n')) } : undefined);
  const center = useQuery({ queryKey: ['help-center', 'address'], queryFn: helpCenter });
  const home = center.data?.enabled ? center.data.url.replace(/\/$/, '') : undefined;
  const code = home ? `<script src="${home}/chat/widget.js" data-channel="${channel.id}" async></script>` : undefined;
  return <div className="settings-body">
    {canManage
      ? <form className="stacked-form" onSubmit={(event) => { event.preventDefault(); if (!feedback.pending) void saveChanges(); }}>
          <label className="field"><span>{m.origins}</span>
            <textarea rows={3} value={origins} placeholder="https://shop.example.com" aria-describedby={`${hint} ${hint}-why`} onChange={(event) => { feedback.touch(); setOrigins(event.target.value); }} /></label>
          <div className="heading-with-tip field-hint"><small id={hint} className="muted-copy">{m.originsHint}</small>
            <HelpTip id={`${hint}-why`} label={m.origins} text={m.originsWhy} /></div>
          <span className="button-row">{feedback.pending ? <span className="save-status">{settingsMessages.saving}</span> : feedback.status}</span>
        </form>
      : <ul className="muted-copy">{config.widget_origins.map((origin) => <li key={origin}>{origin}</li>)}</ul>}
    {code && home
      ? <section className="embed-code" aria-labelledby="help-chat-code-heading">
          <div className="heading-with-tip"><h3 id="help-chat-code-heading" className="field-label">{m.code}</h3><HelpTip label={m.code} text={m.codeWhy} /></div>
          <pre><code>{code}</code></pre>
          <p className="muted-copy">{m.codeHelp}</p>
          <span className="button-row"><CopyButton value={code} copiedText={m.codeCopied}>{m.copyCode}</CopyButton>
            <a href={`${home}/chat`} target="_blank" rel="noreferrer">{m.chatPage} ↗</a></span>
        </section>
      : center.isSuccess && <p className="notice notice-plain" role="status"><span>{m.noHelpCenter}</span></p>}
  </div>;
}

// Connect adds the chat, on, with what it says first; a name left empty is the type's.
function Connect({ canManage, create }: ConnectProps) {
  const [name, setName] = useState('');
  const save = useMutation({
    mutationFn: (value: { greeting: string; suggestions: string[]; instructions: string }) =>
      create({ ...(name.trim() ? { name: name.trim() } : {}), enabled: true, config: value }),
  });
  useUnsavedText('help-chat-name', name.trim() !== '');
  const hint = useId();
  const nameField = <>
    <label className="field"><span>{m.name}</span>
      <input value={name} maxLength={80} aria-describedby={`${hint} ${hint}-why`} onChange={(event) => setName(event.target.value)} /></label>
    <div className="heading-with-tip field-hint"><small id={hint} className="muted-copy">{m.nameHint}</small><HelpTip id={`${hint}-why`} label={m.name} text={m.nameWhy} /></div>
  </>;
  return <SurfaceForm canManage={canManage} save={saveState(save)} label={m.add} nameField={nameField} onSave={(value) => save.mutate(value)} />;
}

export const Tabs = { setup: Setup, embed: Embed };
export { Connect };

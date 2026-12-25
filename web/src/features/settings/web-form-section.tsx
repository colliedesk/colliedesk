import { useEffect, useId, useState } from 'react';
import { z } from 'zod';
import { InvalidRequestError, request } from '../../api/client';
import { useCreateAction } from '../../api/use-create';
import type { ReactNode } from 'react';
import type { WebFormSettings } from '../../api/schemas';
import { messages } from '../../messages';
import { HelpTip } from '../../ui/help-tip';
import { settingsMessages } from './settings-messages';
import { channelSetupMessages } from './channel-setup-messages';
import { CopyButton } from './copy-button';
import { useSaveFeedback } from './save-feedback';
import { useInstantSave, useSaveChanges, useSettingsEdit, useUnsavedText } from './settings-edits';
import type { SaveState } from './save-feedback';

interface WebFormSectionProps {
  settings?: WebFormSettings;
  canManage: boolean;
  save?: SaveState;
  onSave?: (enabled: boolean, origins: string[]) => Promise<unknown> | void;
  // part 'embed' is the form as a channel tab shows it: no section frame, and no on/off checkbox, since the
  // channel's own switch turns it on and off.
  part?: 'all' | 'embed';
  // nameField is the form's name, first, where the form is being added.
  nameField?: ReactNode;
  // onSuggestions saves the form's article suggestions (the Embed tab of a form with its own address).
  onSuggestions?: (on: boolean) => Promise<unknown>;
}

function parseOrigins(text: string): string[] {
  return text.split('\n').map((line) => line.trim()).filter(Boolean);
}

export function WebFormSection({ settings, canManage, save, onSave, part = 'all', nameField, onSuggestions }: WebFormSectionProps) {
  const originsHelp = useId();
  const [enabled, setEnabled] = useState(settings?.enabled ?? false);
  const [origins, setOrigins] = useState((settings?.allowed_origins ?? []).join('\n'));
  useEffect(() => setEnabled(settings?.enabled ?? false), [settings?.enabled]);
  useEffect(() => setOrigins((settings?.allowed_origins ?? []).join('\n')), [settings?.allowed_origins]);
  const feedback = useSaveFeedback(save);
  // A form being added is saved by its own button, which adds it. A form that exists waits for the page's Save.
  const adding = nameField !== undefined;
  const saveChanges = useSaveChanges();
  const savedOrigins = settings?.allowed_origins ?? [];
  const nowOrigins = parseOrigins(origins);
  // Accepting submissions is one choice: it saves when it is made, with Saved and Undo. The sites are text: they wait for Save.
  const instant = useInstantSave();
  const changed = nowOrigins.length !== savedOrigins.length || nowOrigins.some((origin, index) => origin !== savedOrigins[index]);
  useSettingsEdit('web-form', !adding && canManage && changed ? { label: settingsMessages.webFormOrigins, save: () => onSave?.(settings?.enabled ?? false, nowOrigins),
    discard: () => setOrigins(savedOrigins.join('\n')) } : undefined);
  // A form being added has its own button, but what is typed in it still counts when the page is left.
  useUnsavedText('web-form-add', adding && (origins.trim() !== '' || enabled));
  const state = settings?.enabled ? settingsMessages.webFormOn : settingsMessages.webFormOff;
  const embed = part === 'embed';
  // A form that also answers the workspace's older address shows its own address, the one a new site uses;
  // the older one stays under a detail for a site that already sends to it.
  const ownPath = settings?.legacy_slug && settings.channel_id ? `/api/v1/public/web-forms/${settings.channel_id}` : settings?.submit_path;
  const submitURL = `${window.location.origin}${ownPath ?? ''}`;
  const older = ownPath !== settings?.submit_path && settings ? `${window.location.origin}${settings.submit_path}` : undefined;
  const body = <div className="settings-body">
        {!embed && <p role="status" className="saved-state" data-on={settings?.enabled ? 'true' : 'false'}>{state}</p>}
        {canManage
          ? <form className="stacked-form" onSubmit={(event) => { event.preventDefault(); if (feedback.pending) return; if (adding) void onSave?.(enabled, nowOrigins); else void saveChanges(); }}>
              {nameField}
              {!embed && <label className="field-inline"><input type="checkbox" checked={adding ? enabled : settings?.enabled ?? false}
                onChange={(event) => { if (adding) { feedback.touch(); setEnabled(event.target.checked); } else void instant((value: boolean) => onSave?.(value, savedOrigins), event.target.checked, settings?.enabled ?? false); }} /><span>{settingsMessages.webFormAccept}</span></label>}
              <label className="field"><span>{settingsMessages.webFormOrigins}</span>
                <textarea rows={3} value={origins} placeholder="https://www.example.com" aria-describedby={`${originsHelp} ${originsHelp}-why`} onChange={(event) => { feedback.touch(); setOrigins(event.target.value); }} /></label>
              <div className="heading-with-tip field-hint"><small id={originsHelp} className="muted-copy">{channelSetupMessages.webFormOriginsHelp}</small>
                <HelpTip id={`${originsHelp}-why`} label={settingsMessages.webFormOrigins} text={channelSetupMessages.webFormOriginsWhy} /></div>
              <span className="button-row">{adding && <button className="primary-action" type="submit" disabled={feedback.pending}>{feedback.saveLabel(settingsMessages.saveWebForm)}</button>}
                {feedback.pending && !adding ? <span className="save-status">{settingsMessages.saving}</span> : feedback.status}</span>
            </form>
          : <ul className="muted-copy">{(settings?.allowed_origins ?? []).map((origin) => <li key={origin}>{origin}</li>)}</ul>}
        {settings && <p>{tryMessages.what}</p>}
        {settings && <TryForm path={settings.submit_path} />}
        {settings && <label className="invite-link"><span className="field-label">{settingsMessages.webFormSubmitUrl}</span>
          <input readOnly value={submitURL} /><small>{settingsMessages.webFormSubmitHelp}{' '}
            <a className="web-form-guide" href={tryMessages.guideURL} target="_blank" rel="noreferrer">{tryMessages.guide}</a></small></label>}
        {settings && embed && <EmbedCode url={submitURL} />}
        {settings?.channel_id && embed && <Suggestions base={`${window.location.origin}/api/v1/public/web-forms/${settings.channel_id}`}
          on={settings.request_suggestions} canManage={canManage} onChange={onSuggestions} />}
        {older && <details className="muted-copy"><summary>{olderMessages.summary}</summary><p>{olderMessages.body(older)} <HelpTip label={olderMessages.summary} text={olderMessages.why} /></p></details>}
      </div>;
  if (embed) return body;
  return (
    <section className="settings-card" aria-labelledby="web-form-heading">
      <div className="section-heading"><div className="heading-with-tip"><h2 id="web-form-heading">{settingsMessages.webForm}</h2><HelpTip label={settingsMessages.webForm} text={settingsMessages.webFormWhy} /></div><p>{settingsMessages.webFormDescription}</p></div>
      {body}
    </section>
  );
}

const tryMessages = {
  what: 'Your website\'s contact form sends each visitor\'s email and message here, and each one opens a conversation in your inbox. Try it below to see one arrive.',
  guide: 'Read the web form guide',
  guideURL: 'https://colliedesk.com/docs/web-form',
  heading: 'Try the form',
  email: 'Your email',
  message: 'Message',
  messageDefault: 'Hello, this is a test of our web form.',
  send: 'Try the form',
  sending: 'Sending…',
  source: 'Test from Colliedesk',
  arrived: (email: string) => `It arrived: a conversation from ${email} is in your inbox.`,
  openInbox: 'Open the inbox',
  failed: 'The test did not arrive. Check that the form is on, then try again.',
};

// TryForm sends one submission to the form from this page, the way a visitor's browser would, so a team
// sees it work before anyone touches their website. This page is on Colliedesk's own origin, which the
// allowed origins do not need to list.
function TryForm({ path }: { path: string }) {
  const [email, setEmail] = useState('');
  const [message, setMessage] = useState(tryMessages.messageDefault);
  const [state, setState] = useState<{ sending?: boolean; arrived?: string; failed?: string }>({});
  // A press sent again after a lost answer goes under the same key, so the inbox gets one test message.
  const submit = useCreateAction(({ from, text }: { from: string; text: string }, key: string) =>
    request(path, z.object({ ok: z.boolean() }), { method: 'POST', headers: { 'Idempotency-Key': key }, body: JSON.stringify({ email: from, message: text, source: tryMessages.source, website: '' }) }));
  const send = () => {
    if (submit.pending) return;
    const from = email.trim();
    setState({ sending: true });
    submit.run({ from, text: message })
      .then(() => setState({ arrived: from }), (error: unknown) => setState({ failed: error instanceof InvalidRequestError ? error.message : tryMessages.failed }));
  };
  return <section className="embed-code" aria-labelledby="try-form-heading">
    <h3 id="try-form-heading" className="field-label">{tryMessages.heading}</h3>
    <form className="stacked-form" onSubmit={(event) => { event.preventDefault(); send(); }}>
      <label className="field"><span>{tryMessages.email}</span><input type="text" inputMode="email" autoComplete="email" value={email} onChange={(event) => setEmail(event.target.value)} /></label>
      <label className="field"><span>{tryMessages.message}</span><textarea rows={2} value={message} onChange={(event) => setMessage(event.target.value)} /></label>
      <span className="button-row"><button type="submit" disabled={state.sending}>{state.sending ? tryMessages.sending : tryMessages.send}</button></span>
    </form>
    {state.arrived && <p role="status">{tryMessages.arrived(state.arrived)} <a href="/">{tryMessages.openInbox}</a></p>}
    {state.failed && <p role="alert" className="error-copy">{state.failed}</p>}
  </section>;
}

// The words of the Embed tab, which the Settings page never had; they load with the channel pages.
const embedMessages = {
  copyUrl: 'Copy submit URL',
  code: 'Code for your page',
  codeHelp: 'Send it from a page on an allowed origin.',
  codeWhy: 'Include the visitor\'s email and message. Keep the field named website empty: it is a trap for spam bots, and a message with it filled in is thrown away.',
  copyCode: 'Copy code',
  codeCopied: 'Code copied',
};

// EmbedCode is the submit URL and the request a page sends to it, each with its copy button.
function EmbedCode({ url }: { url: string }) {
  const code = `// One key per press of the button: send the same key again if the page retries that press.
const key = crypto.randomUUID();
await fetch('${url}', {
  method: 'POST',
  headers: { 'Content-Type': 'application/json', 'Idempotency-Key': key },
  body: JSON.stringify({ email, message, source: 'contact-page', website: '' }),
});`;
  return <>
    <span className="button-row"><CopyButton value={url} copiedText={settingsMessages.urlCopied}>{embedMessages.copyUrl}</CopyButton></span>
    <section className="embed-code" aria-labelledby="embed-code-heading">
      <div className="heading-with-tip"><h3 id="embed-code-heading" className="field-label">{embedMessages.code}</h3><HelpTip label={embedMessages.code} text={embedMessages.codeWhy} /></div>
      <pre><code>{code}</code></pre>
      <p className="muted-copy">{embedMessages.codeHelp}</p>
      <span className="button-row"><CopyButton value={code} copiedText={embedMessages.codeCopied}>{embedMessages.copyCode}</CopyButton></span>
    </section>
  </>;
}

const suggestMessages = {
  heading: 'Article suggestions',
  why: 'Show up to 3 articles while the visitor writes. A press on This answered my question counts as a request avoided. If the visitor sends the message after all, it no longer counts as avoided.',
  label: 'Suggest articles before a message is sent',
  counted: 'Counted in Results as requests avoided.',
};

// suggestCode is what a page adds to its form: it asks for articles as the visitor writes (the server's rules: 12
// characters or more, after 400 ms without typing), counts the one that answered, and sends the token with the message.
const suggestCode = (base: string) => `// Suggest articles while the visitor writes (12 characters or more, 400 ms after typing stops).
let token = null;
let timer;
function suggest() {
  clearTimeout(timer);
  timer = setTimeout(async () => {
    if (\`\${subject.value} \${message.value}\`.trim().length < 12) return;
    const answer = await fetch('${base}/suggestions', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ subject: subject.value, message: message.value }),
    }).then((response) => response.json());
    token = answer.token;
    showArticles(answer.articles); // up to 3: title, collection, excerpt, url
  }, 400);
}
subject.addEventListener('input', suggest);
message.addEventListener('input', suggest);

// The visitor pressed "This answered my question": count it, send nothing.
function answered(article) {
  fetch('${base}/avoided', {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({ token, article: article.number }),
  });
}
// When the message is sent anyway, add suggestion_token: token to its body.`;

// Suggestions is the form's switch of the articles suggested while a visitor writes, saved on the click, and the
// code a page adds for them while it is on.
function Suggestions({ base, on, canManage, onChange }: { base: string; on: boolean; canManage: boolean; onChange?: (on: boolean) => Promise<unknown> }) {
  const [pending, setPending] = useState<boolean>();
  const [failed, setFailed] = useState<string>();
  const shown = pending ?? on;
  const change = (next: boolean) => {
    if (!onChange) return;
    setPending(next);
    setFailed(undefined);
    onChange(next).then(() => setPending(undefined), (error: unknown) => {
      setPending(undefined);
      setFailed(error instanceof InvalidRequestError ? error.message : messages.settingsActionFailed);
    });
  };
  const code = suggestCode(base);
  return <section className="embed-code" aria-labelledby="suggestions-heading">
    <div className="heading-with-tip"><h3 id="suggestions-heading" className="field-label">{suggestMessages.heading}</h3><HelpTip label={suggestMessages.heading} text={suggestMessages.why} /></div>
    <label className="field-inline"><input type="checkbox" checked={shown} disabled={!canManage || pending !== undefined}
      onChange={(event) => change(event.target.checked)} /><span>{suggestMessages.label}</span></label>
    {failed && <p role="alert" className="error-copy">{failed}</p>}
    {shown && <>
      <pre><code>{code}</code></pre>
      <p className="muted-copy">{suggestMessages.counted}</p>
      <span className="button-row"><CopyButton value={code} copiedText={embedMessages.codeCopied}>{embedMessages.copyCode}</CopyButton></span>
    </>}
  </section>;
}

const olderMessages = {
  summary: 'Older address',
  body: (address: string) => `This form also answers ${address}.`,
  why: 'Use it only if your website already sends to it; it keeps working. A new website uses the Submit URL above.',
};

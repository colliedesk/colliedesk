import { useEffect, useId, useRef, useState } from 'react';
import { ConflictError, InvalidRequestError } from '../../../api/client';
import type { CreatedWebhook, NewWebhook, Webhook, WebhookChange, WebhookDelivery, WebhookEventType } from '../../../api/webhooks';
import { Dialog, Field } from '../../../ui/dialog';
import { HelpTip } from '../../../ui/help-tip';
import { webhookMessages as m } from './messages';
import { SecretField } from './secret-field';
import { testText } from './webhook-words';
import type { State } from './webhook-words';

const allEvents: WebhookEventType[] = ['conversation.created', 'conversation.assigned', 'conversation.status_changed', 'conversation.customer_replied'];
const replies: WebhookEventType = 'conversation.customer_replied';

interface Form { url: string; events: WebhookEventType[]; include: boolean; name: string }
const formOf = (hook?: Webhook): Form => ({ url: hook?.url ?? '', events: hook?.events ?? allEvents, include: hook?.include_message ?? false, name: hook?.name ?? '' });
const written = (form: Form) => JSON.stringify([form.url, form.events, form.include, form.name]);

function addressOf(url: string): URL | undefined {
  try {
    const parsed = new URL(url);
    return (parsed.protocol === 'https:' || parsed.protocol === 'http:') && parsed.hostname ? parsed : undefined;
  } catch {
    return undefined;
  }
}

interface Problem { url?: string; events?: string; name?: string; form?: string }
type Test = { state: 'idle' } | { state: 'sending' } | { state: 'done'; answer: State } | { state: 'refused'; text: string };

export interface WebhookDialogProps {
  // The webhook being edited; none adds one.
  hook?: Webhook;
  onClose: () => void;
  // Closes after a new webhook was made, naming it so the page can put the focus on its row.
  onMade: (id: string) => void;
  onCreate: (value: NewWebhook) => Promise<CreatedWebhook>;
  onChange: (hook: Webhook, value: Omit<WebhookChange, 'updated_at'>) => Promise<Webhook>;
  onTest: (id: string) => Promise<WebhookDelivery>;
  // Reads the webhooks again and answers the one with this id.
  onReload: (id: string) => Promise<Webhook | undefined>;
}

// WebhookDialog adds or edits one webhook. After adding, the same box shows the signing secret, once, with a
// test to send; "Edit address" there opens the form again without losing the secret.
export function WebhookDialog({ hook, onClose, onMade, onCreate, onChange, onTest, onReload }: WebhookDialogProps) {
  const id = useId();
  const [made, setMade] = useState<{ hook: Webhook; secret?: string }>();
  const [fixing, setFixing] = useState(false);
  const [form, setForm] = useState(() => formOf(hook));
  const [first, setFirst] = useState(() => written(formOf(hook)));
  const [edited, setEdited] = useState(hook);
  const [problem, setProblem] = useState<Problem>({});
  const [conflict, setConflict] = useState(false);
  const [busy, setBusy] = useState(false);
  const [asking, setAsking] = useState(false);
  const [test, setTest] = useState<Test>({ state: 'idle' });
  // Where the focus goes when the secret is shown again after the form.
  const [back, setBack] = useState<'edit' | 'test'>();
  const urlBox = useRef<HTMLInputElement>(null);
  const firstEvent = useRef<HTMLInputElement>(null);
  const nameBox = useRef<HTMLInputElement>(null);
  const secretBox = useRef<HTMLInputElement>(null);
  const editButton = useRef<HTMLButtonElement>(null);
  const testButton = useRef<HTMLButtonElement>(null);
  const reloadButton = useRef<HTMLButtonElement>(null);
  const wasConflict = useRef(false);

  const showsSecret = made !== undefined && !fixing;
  const set = (change: Partial<Form>) => setForm((current) => ({ ...current, ...change }));
  const dirty = written(form) !== first;
  const open = (target: Webhook) => {
    setForm(formOf(target));
    setFirst(written(formOf(target)));
    setEdited(target);
    setProblem({});
    setConflict(false);
    setAsking(false);
  };
  // The secret takes the focus when the box turns to it; coming back from the form, the button that led there does.
  useEffect(() => {
    if (!showsSecret) return;
    if (back === 'edit') editButton.current?.focus();
    else if (back === 'test') testButton.current?.focus();
    else (secretBox.current ?? testButton.current)?.focus();
  }, [showsSecret, back]);
  // Save is off after a change made elsewhere, so Reload takes the focus; what it brought, the address.
  useEffect(() => {
    if (conflict) reloadButton.current?.focus();
    else if (wasConflict.current) urlBox.current?.focus();
    wasConflict.current = conflict;
  }, [conflict]);

  const close = () => { if (made) onMade(made.hook.id); else onClose(); };
  // Leaving the form: back to the secret, or out of the box.
  const leave = () => {
    if (!fixing) return onClose();
    setBack('edit');
    setFixing(false);
  };
  // While it is saving the box stays: a webhook made behind a closed box would lose its secret.
  const cancel = () => {
    if (busy) return;
    if (showsSecret) close();
    else if (dirty && !asking) setAsking(true);
    else leave();
  };

  const events = allEvents.filter((event) => form.events.includes(event));
  const answers = events.includes(replies);
  const host = addressOf(form.url.trim())?.hostname;

  const check = (): boolean => {
    const url = form.url.trim();
    const found: Problem = {};
    if (!url) found.url = m.addressRequired;
    else if (!addressOf(url)) found.url = m.addressNotFull;
    if (events.length === 0) found.events = m.pickOne;
    setProblem(found);
    if (found.url) urlBox.current?.focus();
    else if (found.events) firstEvent.current?.focus();
    return !found.url && !found.events;
  };
  const refused = (error: unknown) => {
    const detail = error instanceof InvalidRequestError ? error.detail : undefined;
    const fields = (detail?.fields ?? {}) as Record<string, unknown>;
    const message = error instanceof InvalidRequestError ? error.message : m.failed;
    if (detail?.code === 'changed_elsewhere') return setConflict(true);
    if (fields.url || detail?.code === 'invalid_url' || detail?.code === 'blocked_address') {
      setProblem({ url: detail?.code === 'blocked_address' ? message || m.addressPrivate : message });
      return urlBox.current?.focus();
    }
    if (fields.events) {
      setProblem({ events: message });
      return firstEvent.current?.focus();
    }
    if (fields.name) {
      setProblem({ name: message });
      return nameBox.current?.focus();
    }
    setProblem({ form: error instanceof InvalidRequestError || error instanceof ConflictError ? message : m.failed });
  };
  const submit = async () => {
    if (showsSecret || busy || conflict || !check()) return;
    setBusy(true);
    setAsking(false);
    const url = form.url.trim();
    const value = { name: form.name.trim() || (addressOf(url)?.hostname ?? url).slice(0, 80), url, events, include_message: form.include && answers };
    try {
      if (!edited) {
        const created = await onCreate(value);
        setMade({ hook: created.webhook, secret: created.secret });
      } else {
        const changes: Omit<WebhookChange, 'updated_at'> = {
          ...(value.name !== edited.name ? { name: value.name } : {}),
          ...(value.url !== edited.url ? { url: value.url } : {}),
          ...(JSON.stringify(value.events) !== JSON.stringify(allEvents.filter((event) => edited.events.includes(event))) ? { events: value.events } : {}),
          ...(value.include_message !== edited.include_message ? { include_message: value.include_message } : {}),
        };
        const stored = Object.keys(changes).length > 0 ? await onChange(edited, changes) : edited;
        if (!fixing) return onClose();
        setMade((current) => current && { ...current, hook: stored });
        setTest({ state: 'idle' });
        setBack('test');
        setFixing(false);
      }
    } catch (error) {
      refused(error);
    } finally {
      setBusy(false);
    }
  };
  const reload = async () => {
    if (!edited) return;
    const latest = await onReload(edited.id);
    if (latest) open(latest);
    else onClose();
  };
  const send = async () => {
    if (!made || test.state === 'sending') return;
    setTest({ state: 'sending' });
    try {
      setTest({ state: 'done', answer: testText(await onTest(made.hook.id)) });
    } catch (error) {
      const code = error instanceof InvalidRequestError ? error.detail?.code : undefined;
      setTest({ state: 'refused', text: code === 'rate_limited' ? m.testLimit : error instanceof InvalidRequestError ? error.message : m.failed });
    }
  };
  const fix = () => {
    if (!made) return;
    open(made.hook);
    setFixing(true);
  };

  const sent = test.state === 'done' && test.answer.tone === 'ok';
  const failed = test.state === 'done' && test.answer.tone === 'bad';
  const testControl = <button key="test" ref={testButton} type="button" className={sent ? undefined : 'primary-action'} aria-disabled={test.state === 'sending' || undefined}
    onClick={() => void send()}>{test.state === 'sending' ? m.sending : sent ? m.sendAgain : m.sendTest}</button>;
  const done = <button key="done" type="button" className={sent ? 'primary-action' : undefined} onClick={close}>{m.done}</button>;

  const title = showsSecret ? m.isOn(made.hook.name) : edited ? m.editTitle(edited.name) : m.add;
  const footer = showsSecret
    ? <><a href={m.docsURL} target="_blank" rel="noopener noreferrer" style={{ marginRight: 'auto' }}>{m.howToCheck}</a>{sent ? [testControl, done] : [done, testControl]}</>
    : asking
      ? <><span role="alert">{m.discardAsk}</span><button type="button" className="ghost" onClick={leave}>{m.discard}</button><button type="button" autoFocus onClick={() => setAsking(false)}>{m.keep}</button></>
      : <><button type="button" className="ghost" aria-disabled={busy || undefined} onClick={cancel}>{m.cancel}</button><button type="submit" className="primary-action" disabled={conflict} aria-disabled={busy || undefined}>{busy ? m.saving : edited ? m.save : m.add}</button></>;

  return <Dialog className="wh-dialog" title={title} closeLabel={m.close} onClose={cancel} onSubmit={() => void submit()} footer={footer}>
    {showsSecret
      ? <>
        <SecretField secret={made.secret} inputRef={secretBox}>{m.secretOnce}</SecretField>
        <div className="wh-answer">
          <span role="status">
            {test.state === 'idle' && <span className="muted-copy">{m.nextTest}</span>}
            {test.state === 'sending' && m.waitingAnswer}
            {test.state === 'done' && <span className="wh-state" data-state={test.answer.tone}>{test.answer.text}</span>}
            {test.state === 'refused' && <span className="wh-state" data-state="bad">{test.text}</span>}
          </span>
          {failed && <button ref={editButton} type="button" onClick={fix}>{m.editAddress}</button>}
        </div>
      </>
      : <>
        {conflict && <div className="notice" role="alert"><span>{m.changed}</span> <button ref={reloadButton} type="button" onClick={() => void reload()}>{m.reload}</button></div>}
        <Field id={`${id}-url`} label={m.address} error={problem.url} help={m.addressHelp} announce>{(props) => <input {...props} ref={urlBox} type="url" autoFocus maxLength={2000} autoComplete="off" spellCheck={false}
          placeholder={m.addressPlaceholder} value={form.url} onChange={(event) => set({ url: event.target.value })} />}</Field>
        <fieldset className="wh-events">
          <legend className="field-label">{m.sendWhen}</legend>
          {allEvents.map((event, at) => <label className="check-row" key={event}>
            <input ref={at === 0 ? firstEvent : undefined} type="checkbox" checked={form.events.includes(event)}
              onChange={(change) => set({ events: change.target.checked ? [...form.events, event] : form.events.filter((each) => each !== event) })} />
            <span>{m.events[event]}</span>
          </label>)}
          {problem.events && <span className="error-copy field-note" role="alert">{problem.events}</span>}
        </fieldset>
        <div className="wh-include">
          <label className="field-inline">
            <input type="checkbox" checked={form.include && answers} disabled={!answers} aria-describedby={`${id}-include`} onChange={(event) => set({ include: event.target.checked })} />
            <span>{m.include}</span>
          </label>
          <HelpTip label={m.include} text={m.includeTip} />
          <small id={`${id}-include`} data-quiet="consequence">{!answers ? `${m.includeNeeds} ` : form.include ? `${m.includeOn} ` : ''}{m.includeAlways}</small>
        </div>
        <Field id={`${id}-name`} label={m.name} error={problem.name} announce>{(props) => <input {...props} ref={nameBox} maxLength={80} autoComplete="off" placeholder={host ?? m.nameFromAddress}
          value={form.name} onChange={(event) => set({ name: event.target.value })} />}</Field>
        {problem.form && <p className="error-copy" role="alert">{problem.form}</p>}
      </>}
  </Dialog>;
}

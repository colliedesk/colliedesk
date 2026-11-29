import { useRef, useState } from 'react';
import type { FormEvent } from 'react';
import { useQuery, useQueryClient } from '@tanstack/react-query';
import { api, InvalidRequestError } from '../../api/client';
import { useCreateAction } from '../../api/use-create';
import { flowMessages } from './setup-flow-messages';
import { CheckCircleIcon } from '../../ui/icons';
import { savedReplyMessages } from '../settings/saved-reply-messages';
import { savedReplyStepMessages as m } from './setup-plan-messages';
import { useSetupFollows } from './use-setup-follows';
import '../settings/saved-replies.css';
import '../settings/purchase.css';

const shown = 5;

// SavedRepliesStep is /setup/saved_replies: three examples that fill the form, the form Settings → Saved replies adds
// with (its title and text, the same create call), and the replies the team has, imported ones too. The form here
// saves at once: the setup flow has no Settings save bar.
export function SavedRepliesStep() {
  const client = useQueryClient();
  const list = useQuery({ queryKey: ['saved-replies'], queryFn: api.savedReplies });
  useSetupFollows(list.dataUpdatedAt);
  const create = useCreateAction((input: { title: string; body: string }, key: string) => api.createSavedReply(input.title, input.body, key));
  const [title, setTitle] = useState('');
  const [body, setBody] = useState('');
  const [problem, setProblem] = useState<string>();
  const [saved, setSaved] = useState(false);
  const text = useRef<HTMLTextAreaElement>(null);
  const submit = (event: FormEvent) => {
    event.preventDefault();
    if (create.pending) return;
    setSaved(false);
    if (!title.trim() || !body.trim()) { setProblem(savedReplyMessages.titleAndTextRequired); return; }
    setProblem(undefined);
    create.run({ title: title.trim(), body }).then(() => {
      setTitle('');
      setBody('');
      setSaved(true);
      return client.invalidateQueries({ queryKey: ['saved-replies'] });
    }, (error: unknown) => setProblem(error instanceof InvalidRequestError ? error.message : savedReplyMessages.savedReplyActionFailed));
  };
  const replies = list.data?.items ?? [];
  return <div className="setup-step-stack">
    <div className="plan-examples"><span>{m.examplesLabel}</span>
      {m.examples.map((example) => <button key={example.title} type="button" onClick={() => { setTitle(example.title); setBody(example.body); setSaved(false); text.current?.focus(); }}>{example.title}</button>)}
    </div>
    <section className="saved-replies"><form className="saved-reply-form" aria-label={savedReplyMessages.addSavedReply} onSubmit={submit}>
      <label className="field"><span>{savedReplyMessages.savedReplyTitle}</span><input value={title} maxLength={200} onChange={(event) => setTitle(event.target.value)} /></label>
      <label className="field"><span>{savedReplyMessages.savedReplyText}</span><textarea ref={text} rows={4} value={body} maxLength={20000} onChange={(event) => setBody(event.target.value)} /></label>
      {problem && <p role="alert" className="error-copy">{problem}</p>}
      <div className="saved-reply-actions"><button type="submit" disabled={create.pending}>{m.save}</button></div>
    </form></section>
    <p role="status" className={saved ? 'sent-note' : 'sr-only'}>{saved && <><CheckCircleIcon /><span>{m.saved}</span></>}</p>
    {list.isError && <p role="alert" className="error-copy">{flowMessages.loadFailed}</p>}
    {replies.length > 0 && <>
      {!saved && <p className="muted-copy">{m.have(replies.length)}</p>}
      <div className="data-list" aria-label={m.listLabel}>{replies.slice(0, shown).map((reply) => <article key={reply.id}><div>
        <strong>{reply.title}</strong><span>{reply.created_by_agent_id === null ? m.imported : ''}</span></div></article>)}</div>
      {replies.length > shown && <a href="/settings/saved-replies">{m.seeAll(replies.length)}</a>}
    </>}
  </div>;
}

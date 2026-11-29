import { useState } from 'react';
import type { FormEvent } from 'react';
import { useQuery, useQueryClient } from '@tanstack/react-query';
import { api } from '../../api/client';
import type { Tag } from '../../api/schemas';
import { useCreateAction } from '../../api/use-create';
import { CheckIcon } from '../../ui/icons';
import { flowMessages } from './setup-flow-messages';
import { tagStepMessages as m } from './setup-plan-messages';
import { useSetupFollows } from './use-setup-follows';

const listed = 20;
// Tags are kept in lower case, as Settings → Tags and the inbox name them.
const normal = (name: string) => name.trim().toLowerCase();

// TagsStep is /setup/tags: five reason tags made with one press each (a second press here takes one back), a box for
// another, how many there are of the three the step asks for, and the tags the team already has (an import's too).
export function TagsStep() {
  const client = useQueryClient();
  const tags = useQuery({ queryKey: ['tags'], queryFn: api.tags });
  useSetupFollows(tags.dataUpdatedAt);
  const create = useCreateAction((name: string, key: string) => api.createTag(name, key));
  // The tags made on this screen, by name: only those can be taken back with a press.
  const [made, setMade] = useState<Record<string, Tag>>({});
  const [busy, setBusy] = useState<string>();
  const [failed, setFailed] = useState<string>();
  const [typed, setTyped] = useState('');
  const have = tags.data?.items ?? [];
  const known = (name: string) => have.find((tag) => tag.name.toLowerCase() === name);
  const refresh = () => client.invalidateQueries({ queryKey: ['tags'] });

  const add = (raw: string) => {
    const name = normal(raw);
    if (!name || busy || known(name)) return Promise.resolve(Boolean(name));
    setBusy(name);
    setFailed(undefined);
    return create.run(name).then((tag) => { setMade((current) => ({ ...current, [name]: tag })); return refresh().then(() => true); },
      () => { setFailed(m.failed(name)); return false; }).finally(() => setBusy(undefined));
  };
  const remove = (name: string) => {
    const tag = made[name];
    if (!tag || busy) return;
    setBusy(name);
    setFailed(undefined);
    api.deleteTag(tag.id).then(() => {
      setMade((current) => { const next = { ...current }; delete next[name]; return next; });
      return refresh();
    }, () => setFailed(m.removeFailed(name))).finally(() => setBusy(undefined));
  };
  const submit = (event: FormEvent) => {
    event.preventDefault();
    void add(typed).then((added) => { if (added) setTyped(''); });
  };
  return <div className="setup-step-stack">
    <div className="tag-suggest" role="group" aria-label={m.suggestedLabel}>
      {m.suggested.map((name) => {
        const mine = Boolean(made[name]);
        const before = !mine && Boolean(known(name));
        return <button key={name} type="button" aria-pressed={mine || before} aria-disabled={before || undefined} aria-busy={busy === name || undefined}
          data-tip={before ? m.already : undefined} onClick={() => { if (mine) remove(name); else if (!before) void add(name); }}>
          {(mine || before) && <CheckIcon />}#{name}</button>;
      })}
    </div>
    <form className="input-with-actions" aria-label={m.addLabel} onSubmit={submit}>
      <label className="sr-only" htmlFor="setup-new-tag">{m.addLabel}</label>
      <input id="setup-new-tag" value={typed} placeholder={m.addLabel} maxLength={64} onChange={(event) => setTyped(event.target.value)} />
      <button type="submit" disabled={busy !== undefined}>{m.add}</button>
    </form>
    {failed && <p role="alert" className="error-copy">{failed}</p>}
    {tags.isError && <p role="alert" className="error-copy">{flowMessages.loadFailed}</p>}
    <p role="status" className="muted-copy">{tags.data ? m.count(have.length) : ''}</p>
    {have.length > 0 && <>
      <div className="tags-have" aria-label={m.haveLabel}>{have.slice(0, listed).map((tag) => <span key={tag.id}>#{tag.name}</span>)}
        {have.length > listed && <span>{m.more(have.length - listed)}</span>}</div>
      <a href="/settings/tags">{m.manage}</a>
    </>}
  </div>;
}

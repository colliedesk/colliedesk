import { useMutation, useQueryClient } from '@tanstack/react-query';
import type { FormEvent } from 'react';
import { updateOwnNames } from '../../api/own-names';
import type { Me } from '../../api/schemas';
import { messages } from '../../messages';
import { LogoMark } from '../../ui/logo';
import { useNameFields } from './name-fields';
import { nameMessages as copy } from './name-messages';
import './auth.css';

// AskNamePage asks a person who has no name for one, once, after they signed in (Paper "05 Access", A1-f). It stands
// in place of the page they were going to, whose address does not change: Save and Not now both open it.
export function AskNamePage({ me }: { me: Me }) {
  const client = useQueryClient();
  const { fields, read } = useNameFields({ autoFocus: true });
  const answer = useMutation({
    mutationFn: updateOwnNames,
    onSuccess: (agent) => {
      client.setQueryData<Me>(['me'], (now) => now && { ...now, agent, ask_name: false });
      void client.invalidateQueries({ queryKey: ['agents'] });
    },
  });
  const save = (event: FormEvent) => {
    event.preventDefault();
    const name = read();
    if (name) answer.mutate(name);
  };
  return (
    <main className="redeem-page invite-page">
      <section className="redeem-panel">
        <div className="brand-lockup"><LogoMark size={20} /><span>{messages.brand}</span></div>
        <h1>{copy.askTitle}</h1>
        <p>{copy.askWhy(me.agent.email)}</p>
        {answer.isError && <p role="alert" className="error-copy">{copy.notSaved}</p>}
        <form className="name-form" onSubmit={save} noValidate>
          {fields}
          <button type="submit" className="primary-action" disabled={answer.isPending}>{answer.isPending ? copy.saving : copy.saveAndContinue}</button>
          <button type="button" className="link-button" disabled={answer.isPending} onClick={() => answer.mutate({ ask_name: false })}>{copy.notNow}</button>
        </form>
      </section>
    </main>
  );
}

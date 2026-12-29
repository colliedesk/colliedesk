import { useEffect, useRef, useState } from 'react';
import { InvalidRequestError } from '../../../api/client';
import type { RotatedSecret, Webhook } from '../../../api/webhooks';
import { formatDate } from '../../../lib/format-date';
import { Dialog } from '../../../ui/dialog';
import { webhookMessages as m } from './messages';
import { SecretField } from './secret-field';

// SecretDialog makes a new signing secret after saying the old one keeps working, and shows it once.
export function SecretDialog({ hook, timezone, onRotate, onClose }: {
  hook: Webhook; timezone: string; onRotate: (id: string) => Promise<RotatedSecret>; onClose: () => void;
}) {
  const [made, setMade] = useState<RotatedSecret>();
  const [busy, setBusy] = useState(false);
  const [problem, setProblem] = useState<string>();
  const secretBox = useRef<HTMLInputElement>(null);
  const done = useRef<HTMLButtonElement>(null);
  useEffect(() => { if (made) (secretBox.current ?? done.current)?.focus(); }, [made]);
  // While the new secret is on its way the box stays: closing it would lose the only time it is shown.
  const close = () => { if (!busy) onClose(); };
  const make = async () => {
    if (busy || made) return;
    setBusy(true);
    setProblem(undefined);
    try {
      setMade(await onRotate(hook.id));
    } catch (error) {
      setProblem(error instanceof InvalidRequestError ? error.message : m.failed);
    } finally {
      setBusy(false);
    }
  };
  return <Dialog className="wh-dialog" title={m.secretTitle(hook.name)} closeLabel={m.close} onClose={close} onSubmit={() => void make()}
    footer={made ? <button ref={done} type="button" className="primary-action" onClick={onClose}>{m.done}</button>
      : <><button type="button" className="ghost" aria-disabled={busy || undefined} onClick={close}>{m.cancel}</button><button type="submit" className="primary-action" aria-disabled={busy || undefined}>{busy ? m.saving : m.makeSecret}</button></>}>
    {made ? <SecretField secret={made.secret} inputRef={secretBox}>{m.secretUntil(formatDate(made.old_secret_until, timezone))}</SecretField>
      : <p data-quiet="consequence">{m.secretAsk}</p>}
    {problem && <p className="error-copy" role="alert">{problem}</p>}
  </Dialog>;
}

import { useId } from 'react';
import type { ReactNode, Ref } from 'react';
import { CopyButton } from '../copy-button';
import { webhookMessages as m } from './messages';

// A signing secret is shown once, in a field to copy from (the look of an invite's one-time link). Without
// one (the answer to a repeated press) it says why.
// children is what to know before closing: a consequence, so it stays on screen.
export function SecretField({ secret, children, inputRef }: { secret?: string; children: ReactNode; inputRef?: Ref<HTMLInputElement> }) {
  const id = useId();
  if (!secret) return <p data-quiet="consequence">{m.secretGone}</p>;
  return <div className="wh-secret">
    <span className="field-label" id={id}>{m.secret}</span>
    <div className="inv-link">
      <input ref={inputRef} readOnly aria-labelledby={id} value={secret} onFocus={(event) => event.currentTarget.select()} />
      <CopyButton value={secret} label={m.copySecret}>{m.copy}</CopyButton>
      <small data-quiet="consequence">{children}</small>
    </div>
  </div>;
}

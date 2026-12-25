import { useCallback, useEffect, useRef, useState } from 'react';
import { CopyButton } from './copy-button';
import { invitesMessages as m } from './invites-messages';

// InviteLink is a one-time link, shown once: the field and Copy. With fresh it takes the focus, selects the link and
// copies it, and says whether the browser let it (a server on plain http gives the page no clipboard).
export function InviteLink({ url, email, note, fresh, onFresh }: { url: string; email: string; note?: string; fresh?: boolean; onFresh?: () => void }) {
  const field = useRef<HTMLInputElement>(null);
  const [said, setSaid] = useState<'copied' | 'failed'>();
  const copy = useCallback(() => {
    const write = navigator.clipboard?.writeText(url) ?? Promise.reject(new Error('no clipboard'));
    void write.then(() => setSaid('copied'), () => setSaid('failed'));
  }, [url]);
  useEffect(() => {
    if (!fresh) return;
    field.current?.focus();
    field.current?.select();
    copy();
    onFresh?.();
  }, [fresh, copy, onFresh]);
  return <div className="inv-link">
    <input ref={field} readOnly aria-label={m.linkFor(email)} value={url} onFocus={(event) => event.target.select()} />
    <button type="button" aria-label={m.copyFor(email)} onClick={copy}>{m.copy}</button>
    {said && <span role="status">{said === 'copied' ? m.copiedOnce : m.pressCopy}</span>}
    {note && <small data-quiet="consequence">{note}</small>}
  </div>;
}

// ListedLink is one of many links of one press: its field and Copy, which says copied by itself.
export function ListedLink({ url, email }: { url: string; email: string }) {
  return <div className="inv-link">
    <input readOnly aria-label={m.linkFor(email)} value={url} onFocus={(event) => event.target.select()} />
    <CopyButton value={url} label={m.copyFor(email)}>{m.copy}</CopyButton>
  </div>;
}

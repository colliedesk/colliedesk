import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { Link, useRouter, useRouterState } from '@tanstack/react-router';
import { useEffect, useRef, useState } from 'react';
import { api, ConflictError } from '../../api/client';
import type { Me } from '../../api/schemas';
import { can } from '../../lib/can';
import { leaveTo } from '../../lib/leave-to';
import { sandboxApi, sandboxKey, useReloadOnReturn, type SandboxStatus } from './sandbox';
import { dropSandboxContent } from './sandbox-content';
import { ResetSandboxDialog } from './sandbox-dialogs';
import { sandboxMessages as m } from './sandbox-messages';
import './sandbox.css';

const noWayBack = (error: unknown) => error instanceof ConflictError && error.detail?.code === 'no_way_back';

// SandboxStrip says on every page that this is a sandbox, and holds the next steps: connect an agent while no
// token exists, start over, and go back to the workspace. It cannot be closed.
export function SandboxStrip({ me }: { me: Me }) {
  useReloadOnReturn();
  const client = useQueryClient();
  const router = useRouter();
  const href = useRouterState({ select: (state) => state.location.href });
  const reads = can(me, 'team:create_tokens');
  const status = useQuery({ queryKey: sandboxKey, queryFn: sandboxApi.status, enabled: reads });
  const sessions = useQuery({ queryKey: ['sessions'], queryFn: api.sessions, enabled: reads });
  const [asking, setAsking] = useState(false);
  // What a reset said, on the page it was said on: the next page no longer shows it.
  const [said, setSaid] = useState<{ text: string; href: string }>();
  if (said && said.href !== href) setSaid(undefined);
  const signIn = useRef<HTMLButtonElement>(null);
  const open = useMutation({
    mutationFn: sandboxApi.open,
    onSuccess: (link) => leaveTo(link.url),
    onError: (error) => {
      if (noWayBack(error)) client.setQueryData<SandboxStatus>(sandboxKey, (old) => old && { ...old, can_return: false });
    },
  });
  const reset = useMutation({
    mutationFn: sandboxApi.reset,
    onSuccess: (next) => {
      client.setQueryData(sandboxKey, next);
      dropSandboxContent(client);
      setSaid({ text: m.resetDone(next.sandbox?.conversations ?? 0), href: router.state.location.href });
      setAsking(false);
    },
  });
  // The conversation on screen is one the reset deletes, so the inbox opens first. That also asks about unsaved
  // changes before anything is deleted: a person who stays keeps the dialog, and nothing has happened.
  const asked = useRef(0);
  const closeReset = () => { asked.current += 1; setAsking(false); };
  const confirmReset = async () => {
    const turn = ++asked.current;
    await router.navigate({ to: '/' });
    if (turn === asked.current && router.state.location.pathname === '/') reset.mutate();
  };
  // Where the workspace is on this same address, its link would open the sandbox again: signed out, it asks who.
  const signOut = useMutation({ mutationFn: api.logout, onSettled: () => { if (data?.parent) leaveTo(data.parent.url); } });
  const data = status.data;
  const parent = data?.parent;
  const refused = noWayBack(open.error);
  // A browser that cannot go back without signing in is told so, with the link that signs in.
  const stranded = Boolean(parent && data && !data.can_return);
  useEffect(() => { if (refused && stranded) signIn.current?.focus(); }, [refused, stranded]);
  const opening = open.isPending || open.isSuccess;
  const connect = data && sessions.data && !sessions.data.items.some((session) => session.token
    && !session.revoked_at && Date.parse(session.expires_at) > Date.now());
  const act = (action: () => void) => () => {
    if (opening) return;
    setSaid(undefined);
    action();
  };
  return <>
    <section className="sandbox-strip" aria-label={m.name}>
      <p><strong>{m.name}</strong><span className="sandbox-long">{m.stripLong}</span><span className="sandbox-short" aria-hidden="true">{m.stripShort}</span></p>
      {connect && <Link to="/settings/ai/$" params={{ _splat: '' }} search={{ tab: 'external' }} className="sandbox-connect">{m.connect}</Link>}
      {data && can(me, 'workspace:update') && <button type="button" className="sandbox-reset" aria-disabled={opening || undefined}
        onClick={act(() => { reset.reset(); setAsking(true); })}>{m.reset}</button>}
      {parent && !stranded && <button type="button" className="sandbox-back" aria-disabled={opening || undefined}
        aria-label={opening ? m.openingName(parent.name) : m.backTo(parent.name)} onClick={act(() => open.mutate())}>
        <span className="sandbox-long" aria-hidden="true">{opening ? m.opening : m.backTo(parent.name)}</span>
        <span className="sandbox-short" aria-hidden="true">{opening ? m.opening : m.back}</span>
      </button>}
      <p className="sandbox-strip-line" role="status">{said?.text}</p>
      {parent && stranded && <p className="sandbox-strip-line" role="alert">{m.signedOut(parent.name)} <button type="button" ref={signIn} aria-disabled={signOut.isPending || undefined} onClick={() => { if (!signOut.isPending) signOut.mutate(); }}>{m.signIn(parent.name)}</button></p>}
      {parent && open.isError && !refused && <p className="sandbox-strip-line" role="alert">{m.notOpenedBack(parent.name)}</p>}
    </section>
    {asking && <ResetSandboxDialog pending={reset.isPending} failed={reset.isError} onClose={closeReset} onConfirm={() => void confirmReset()} />}
  </>;
}

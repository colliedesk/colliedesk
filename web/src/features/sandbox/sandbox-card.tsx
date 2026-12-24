import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { useEffect, useRef, useState } from 'react';
import type { Me } from '../../api/schemas';
import { can } from '../../lib/can';
import { formatDay } from '../../lib/format-date';
import { leaveTo } from '../../lib/leave-to';
import { HelpTip } from '../../ui/help-tip';
import { sandboxApi, sandboxKey, useReloadOnReturn, type SandboxStatus } from './sandbox';
import { dropSandboxContent } from './sandbox-content';
import { DeleteSandboxDialog, ResetSandboxDialog } from './sandbox-dialogs';
import { sandboxMessages as m } from './sandbox-messages';
import './sandbox.css';

// SandboxCard is the sandbox in Settings → AI & agents → External AI agents: create, open, start over, delete. In
// the sandbox itself only Reset is there; it is deleted from the workspace it came from.
export function SandboxCard({ me }: { me: Me }) {
  useReloadOnReturn();
  const client = useQueryClient();
  const status = useQuery({ queryKey: sandboxKey, queryFn: sandboxApi.status });
  const [said, setSaid] = useState('');
  const [asking, setAsking] = useState<'reset' | 'delete'>();
  const openButton = useRef<HTMLButtonElement>(null);
  const createButton = useRef<HTMLButtonElement>(null);
  const create = useMutation({ mutationFn: sandboxApi.create, onSuccess: (next) => { client.setQueryData(sandboxKey, next); setSaid(m.ready); } });
  // A call that failed may mean the sandbox was deleted elsewhere: the card reads again where it stands.
  const recheck = () => { void client.invalidateQueries({ queryKey: sandboxKey }); };
  const open = useMutation({ mutationFn: sandboxApi.open, onSuccess: (link) => leaveTo(link.url), onError: recheck });
  const reset = useMutation({
    mutationFn: sandboxApi.reset,
    onError: recheck,
    onSuccess: (next) => {
      client.setQueryData(sandboxKey, next);
      if (next.in_sandbox) dropSandboxContent(client);
      setSaid(m.resetDone(next.sandbox?.conversations ?? 0));
      setAsking(undefined);
    },
  });
  const remove = useMutation({
    mutationFn: sandboxApi.remove,
    onError: recheck,
    onSuccess: () => {
      client.setQueryData<SandboxStatus>(sandboxKey, (old) => old && { ...old, sandbox: null });
      setSaid(m.deleted);
      setAsking(undefined);
    },
  });
  // The button that was pressed is gone once the sandbox is made or deleted: the next step takes the focus.
  useEffect(() => {
    if (said === m.ready) openButton.current?.focus();
    else if (said === m.deleted) createButton.current?.focus();
  }, [said]);

  const data = status.data;
  const sandbox = data?.sandbox;
  // A sandbox that is gone takes its question with it: it must not come back over the next one.
  if (asking && data && !sandbox) setAsking(undefined);
  const inside = data?.in_sandbox === true;
  const changes = can(me, 'workspace:update');
  const opening = open.isPending || open.isSuccess;
  const incomplete = Boolean(sandbox) && sandbox?.seeded_at === null;
  // The same address: opening the sandbox replaces this workspace's session in every tab.
  const inPlace = !inside && sandbox && sameHost(sandbox.url);
  const ask = (which: 'reset' | 'delete') => () => {
    setSaid('');
    (which === 'reset' ? reset : remove).reset();
    setAsking(which);
  };
  const press = (action: () => void) => () => { setSaid(''); create.reset(); open.reset(); action(); };

  const heading = inside ? m.insideHeading(data?.parent?.name ?? sandbox?.name ?? '') : sandbox ? sandbox.name : m.name;
  // Keyed: once the samples are whole again Reset changes place, and keeps the focus the dialog gave back.
  const resetButton = <button key="reset" type="button" disabled={opening} onClick={ask('reset')}>{m.reset}</button>;
  const openSandbox = <button key="open" type="button" ref={openButton} disabled={opening} onClick={press(() => open.mutate())}>{opening ? m.opening : m.open}</button>;
  return (
    <section className="settings-card sandbox-card" aria-labelledby="sandbox-heading">
      <div className="settings-body">
        {status.isPending ? <>
          <h2 id="sandbox-heading" className="sr-only">{m.name}</h2>
          <div className="sandbox-row" aria-hidden="true"><div><i className="skeleton-line" style={{ width: '9rem' }} /><i className="skeleton-line" style={{ width: '18rem', maxWidth: '100%' }} /></div></div>
          <p className="sr-only" role="status">{m.loading}</p>
        </> : <>
          <div className="sandbox-row">
            <div>
              <div className="heading-with-tip"><h2 id="sandbox-heading">{heading}</h2><HelpTip label={m.about} text={m.help} /></div>
              {status.isError ? <p className="error-copy" role="alert">{m.notLoaded}</p>
                : !sandbox ? <p>{changes ? m.pitch : m.pitchReadOnly}</p>
                  : incomplete ? <p className="warning" data-quiet="state">{m.incomplete}</p>
                    : <p className="sandbox-facts">{m.facts(sandbox.conversations, added(sandbox.seeded_at ?? sandbox.created_at, me.timezone))}</p>}
              {inside && <p>{m.createToken}</p>}
              {inPlace && <p data-quiet="consequence">{m.opensInPlace}</p>}
            </div>
            {status.isError ? <div className="button-row"><button type="button" onClick={() => void status.refetch()}>{m.tryAgain}</button></div>
              : inside ? changes && <div className="button-row">{resetButton}</div>
                : !sandbox ? changes && <div className="button-row">
                  <button type="button" ref={createButton} disabled={create.isPending} onClick={press(() => create.mutate())}>{create.isPending ? m.creating : m.create}</button>
                </div>
                  : <div className="button-row">
                    {changes && incomplete && resetButton}
                    {openSandbox}
                    {changes && !incomplete && resetButton}
                    {changes && <button type="button" className="danger-action" disabled={opening} onClick={ask('delete')}>{m.remove}</button>}
                  </div>}
          </div>
          <p className="sandbox-said" role="status">{create.isPending ? m.adding : said}</p>
          {create.isError && <p className="error-copy" role="alert">{m.notCreated}</p>}
          {open.isError && sandbox && <p className="error-copy" role="alert">{m.notOpened}</p>}
        </>}
      </div>
      {asking === 'reset' && <ResetSandboxDialog pending={reset.isPending} failed={reset.isError} onClose={() => setAsking(undefined)} onConfirm={() => reset.mutate()} />}
      {asking === 'delete' && <DeleteSandboxDialog workspace={me.workspace.name} pending={remove.isPending} failed={remove.isError}
        onClose={() => setAsking(undefined)} onConfirm={() => remove.mutate()} />}
    </section>
  );
}

function added(at: string, timezone: string): string {
  const day = formatDay(at, timezone);
  return day === formatDay(new Date().toISOString(), timezone) ? m.today : day;
}

function sameHost(url: string): boolean {
  try { return new URL(url, window.location.origin).host === window.location.host; } catch { return false; }
}


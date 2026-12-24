import { useQuery, useQueryClient } from '@tanstack/react-query';
import { useEffect, useState } from 'react';
import { api, InvalidRequestError } from '../../api/client';
import { SettingsNav } from '../settings/settings-nav';
import { autofixApi, keys } from './autofix-api';
import type { AutofixSettings, FixConnector } from './autofix-api';
import { goTo, useAutofixSettings } from './autofix-conversation';
import { autofixMessages } from './autofix-messages';
import { RedirectRefused } from './fix-view';
import { AutofixSettingsPage } from './autofix-settings-page';
import type { SettingsActions } from './autofix-settings-page';
import { can } from '../../lib/can';
import { useBillingShown } from '../billing/billing-shown';
import { SandboxNote } from '../sandbox/sandbox';

// The vendor-side checklist (Claude workflow, Copilot turned on) is the admin's own ticks: Colliedesk can't see those
// from its app, so they stay in this browser, per workspace (decided for the first release).
const checklistKey = (workspace: string, kind: FixConnector) => `colliedesk:autofix-checklist:${workspace}:${kind}`;
export function readChecklist(workspace: string, kind: FixConnector): boolean[] {
  try {
    const value: unknown = JSON.parse(window.localStorage.getItem(checklistKey(workspace, kind)) ?? '[]');
    return Array.isArray(value) ? value.map((item) => item === true) : [];
  } catch {
    return [];
  }
}
function writeChecklist(workspace: string, kind: FixConnector, ticks: boolean[]) {
  try {
    window.localStorage.setItem(checklistKey(workspace, kind), JSON.stringify(ticks));
  } catch {
    // A browser without storage keeps the ticks for this page only.
  }
}

// githubReturn reads the outcome of installing the App (`?github=connected`, `?github=requested` when an organization
// member asked an owner to install it, or `?github_error=<reason>`) and cleans
// the address, so a reload does not repeat it.
export function githubReturn(): { notice?: string; problem?: string } | undefined {
  const params = new URLSearchParams(window.location.search);
  const done = params.get('github');
  const error = params.get('github_error');
  if (done === null && error === null) return undefined;
  params.delete('github');
  params.delete('github_error');
  const rest = params.toString();
  window.history.replaceState(window.history.state, '', `${window.location.pathname}${rest ? `?${rest}` : ''}${window.location.hash}`);
  if (error === null) return { notice: done === 'requested' ? autofixMessages.set.githubReturn.requested : autofixMessages.set.githubReturn.connected };
  return { problem: autofixMessages.returnErrors[error] ?? autofixMessages.returnUnknown };
}

export function AutofixSettingsRoute() {
  const client = useQueryClient();
  const me = useQuery({ queryKey: ['me'], queryFn: api.me });
  const config = useQuery({ queryKey: ['public-config'], queryFn: api.config });
  const available = config.data?.autofix.available ?? true;
  const settings = useAutofixSettings();
  const installation = settings.data?.installations[0];
  const github = useQuery({
    queryKey: ['autofix-github-repos', installation?.id],
    queryFn: () => autofixApi.githubRepos(installation!.id),
    enabled: Boolean(installation && installation.status === 'active'),
    staleTime: 30_000,
  });
  const [back] = useState(githubReturn);
  const [problem, setProblem] = useState(back?.problem);
  const [ticks, setTicks] = useState<Partial<Record<FixConnector, boolean[]>>>({});
  const workspace = me.data?.workspace.id ?? '';
  useEffect(() => { if (back) void client.invalidateQueries({ queryKey: keys.settings }); }, [back, client]);
  // Every change refreshes what it touches; a refusal is said in words and nothing else moves.
  const change = (task: () => Promise<unknown>) => async () => {
    setProblem(undefined);
    let done = true;
    try {
      await task();
    } catch (error) {
      done = false;
      setProblem(error instanceof InvalidRequestError || error instanceof RedirectRefused ? error.message : autofixMessages.actionFailed);
    }
    // The settings first, then the repositories of the installation they still name: a removed installation's list answers 404.
    await client.invalidateQueries({ queryKey: keys.settings });
    const current = client.getQueryData<AutofixSettings>(keys.settings)?.installations[0];
    client.removeQueries({ queryKey: ['autofix-github-repos'], predicate: (query) => query.queryKey[1] !== current?.id });
    await Promise.all([current ? client.invalidateQueries({ queryKey: ['autofix-github-repos', current.id] }) : undefined, client.invalidateQueries({ queryKey: keys.status })]);
    return done;
  };
  const actions: SettingsActions = {
    connectGitHub: () => change(async () => goTo((await autofixApi.connectGitHub()).authorize_url))(),
    disconnectGitHub: (item) => change(() => autofixApi.disconnectGitHub(item.id))(),
    connectRepo: (item, repo) => change(() => autofixApi.connectRepo(item.id, repo.github_repo_id))(),
    disconnectRepo: (repo) => change(() => autofixApi.disconnectRepo(repo.id))(),
    setDefault: (repo, connector) => change(() => autofixApi.setDefaultConnector(repo.id, connector))(),
    setNotes: (repo, on) => change(() => autofixApi.includeNotes(repo.id, on))(),
    enable: (kind) => change(() => autofixApi.enableConnector(kind, settings.data?.consent_version ?? ''))(),
    disable: (kind) => change(() => autofixApi.disableConnector(kind))(),
    check: (kind) => change(() => autofixApi.checkConnector(kind))(),
    setKey: (key) => change(() => autofixApi.setCursorKey(key))(),
    removeKey: () => change(() => autofixApi.removeCursorKey())(),
  };
  const billingShown = useBillingShown(can(me.data, 'billing:read'));
  if (!me.data) return <main className="settings-page" aria-busy="true" />;
  const isAdmin = can(me.data, 'autofix_settings:update');
  return <main className="settings-page panel">
    <div className="settings-layout">
      <SettingsNav page="/settings/autofix" shown={{ general: isAdmin, team: isAdmin, channels: true, savedReplies: true, exportData: isAdmin,
        billing: billingShown, importData: isAdmin, ai: true, autofix: true }} />
      <AutofixSettingsPage note={me.data.workspace?.sandbox ? <SandboxNote page="autofix" /> : undefined} load={settings.isPending ? 'loading' : settings.isError ? 'error' : 'ready'} available={available}
        offReason={config.data?.autofix.off_reason ?? null} isAdmin={isAdmin} settings={settings.data}
        githubRepos={{ load: installation?.status !== 'active' ? 'ready' : github.isPending ? 'loading' : github.isError ? 'error' : 'ready', items: github.data?.items ?? [], onRetry: () => void github.refetch() }}
        timezone={me.data.timezone ?? 'UTC'} now={Date.now()} actions={actions} notice={back?.notice} problem={problem} onRetry={() => void settings.refetch()}
        checklist={(kind) => ticks[kind] ?? readChecklist(workspace, kind)}
        onChecklist={(kind, next) => { setTicks({ ...ticks, [kind]: next }); writeChecklist(workspace, kind, next); }} />
    </div>
  </main>;
}

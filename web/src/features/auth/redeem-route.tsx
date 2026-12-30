import { useCallback, useEffect, useState } from 'react';
import { markSignInFormReady } from '../../lib/sign-in-ready';
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { useNavigate } from '@tanstack/react-router';
import { api, InvalidRequestError, PlanLimitError, UnauthorizedError } from '../../api/client';
import { CloudWorkspaceChoiceError, exchangeCloudSession, NotAnAgentError, signUpCloud } from '../../api/cloud-signup';
import type { SignupAnswers } from '../../api/cloud-signup';
import type { WorkspaceChoice } from '../../api/schemas';
import { signInMessages } from './sign-in-messages';
import { leaveTo } from '../../lib/leave-to';
import { readCheckoutIntent } from '../settings/checkout-intent';
import { readPlanIntent } from '../settings/plan-intent';
import { preconnectClerk } from './clerk-appearance';
import { InvitePage, LinkPageLoading } from './invite-page';
import { clerkNeededNow } from './clerk-session-hint';
import { CloudSignInStart, loadCloudSignIn } from './cloud-sign-in-start';
import type { PersonName } from './name-fields';
import { RedeemPage } from './redeem-page';
import { useInviteOpened } from './use-invite-opened';

// buy is the plan named in the sign-in address when a visitor came from the website to buy it.
// signedOut marks the arrival right after the browser's session ended. trial marks the website's
// "Start free trial" link. On APP_ORIGIN of a server whose workspaces each have a host of their own, a
// completed sign-in continues on the workspace's host; on a workspace host, the server signs in to that
// workspace only, and an email that is not an agent there is pointed to APP_ORIGIN to find its workspace.
// returnTo is an AI app's consent page (/oauth/authorize?…) or a trial offer link (/trial-offer?…) that sent
// the person here to sign in: the sign-in goes back to it, on the workspace's own host where workspaces have one.
export function returnToConsent(next: string | undefined): string | undefined {
  return next?.startsWith('/oauth/authorize?') || next?.startsWith('/trial-offer?') ? next : undefined;
}

// workspace is the workspace chosen ahead, by the account menu's switch: the sign-in opens it without the chooser.
export function RedeemRoute({ token, buy, trial = false, signedOut = false, next: asked, workspace }: { token: string; buy?: string; trial?: boolean; signedOut?: boolean; next?: string; workspace?: string }) {
  const consent = returnToConsent(asked);
  const navigate = useNavigate();
  const client = useQueryClient();
  // A visitor who came to buy a plan lands on the billing page, which carries the purchase out.
  // The new session starts from a fresh me: the refused answer of the ended one would send the app
  // straight back here.
  const config = useQuery({ queryKey: ['public-config'], queryFn: api.config });
  // On APP_ORIGIN of a server with workspace hosts the server answers where the browser continues
  // (continue_url): the workspace's own host, signed in there. landing is where a sign-in without a plan
  // opens: the inbox, or the setup flow for a team that just signed up.
  const goAfterSignIn = useCallback(async (result?: { continue_url?: string }, landing: '/' | '/setup/about/agents' = '/') => {
    if (result?.continue_url) {
      leaveTo(result.continue_url);
      return undefined;
    }
    await client.resetQueries({ queryKey: ['me'] });
    if (consent) return navigate({ href: consent });
    return readCheckoutIntent() ? navigate({ to: '/settings/billing', search: { checkout: '' } }) : navigate({ href: landing });
  }, [client, consent, navigate]);
  // The page a sign-in here opens on the workspace host. A plan to buy rides in it: that host's storage
  // is not this page's. So does the plan a trial visitor came for, which opens the inbox, not a checkout.
  const plan = readCheckoutIntent();
  const planIntent = readPlanIntent();
  const nextFor = (landing: '/' | '/setup/about/agents') => consent ?? (plan ? `/settings/billing?buy=${encodeURIComponent(plan)}` : planIntent ? `${landing}?plan=${planIntent}` : undefined);
  const next = nextFor('/');
  // A new team opens About your team, then its setup plan (#242); the plan it came for rides along to that page.
  const signUpNext = nextFor('/setup/about/agents') ?? '/setup/about/agents';
  const [workspaceSlug, setWorkspaceSlug] = useState<string | undefined>(workspace);
  const [workspaces, setWorkspaces] = useState<WorkspaceChoice[]>([]);
  // The chooser's email, the workspace being opened from it, and a sign-in begun again for another email
  // (round remounts the form, which ends the identity provider session first).
  const [chooserEmail, setChooserEmail] = useState<string | undefined>(undefined);
  const [opening, setOpening] = useState<string | undefined>(undefined);
  const [round, setRound] = useState(0);
  const [anotherEmail, setAnotherEmail] = useState(false);
  // Whether the chooser's email can still start a trial, and whether it is naming that new workspace now.
  const [trialAvailable, setTrialAvailable] = useState(false);
  const [creating, setCreating] = useState(false);
  const [cloudPending, setCloudPending] = useState(false);
  const [cloudFailed, setCloudFailed] = useState(false);
  // True while the cloud sign-in shows the form that names a new workspace (its code is already entered).
  const [signingUp, setSigningUp] = useState(false);
  // The website's trial and buy links only lead to cloud sign-in. Where Clerk is needed at once, its chunk
  // downloads beside the config instead of after it; otherwise it waits for a touch of the page's own form.
  useEffect(() => {
    if (!token && (trial || buy) && clerkNeededNow({ hash: window.location.hash, cookie: document.cookie, workspace: workspaceSlug, anotherEmail })) void loadCloudSignIn().catch(() => undefined);
  }, [anotherEmail, token, trial, buy, workspaceSlug]);
  const redeem = useMutation({ mutationFn: (name: PersonName | undefined) => api.redeem(token, navigator.userAgent, next, name), onSuccess: (result) => goAfterSignIn(result) });
  // Only the server's 401 is about the link, and a refused link never works again. Any other failure (no network, a
  // server in trouble, too many tries from this address) leaves the link as good as it was.
  const refused = redeem.error instanceof UnauthorizedError;
  const planLimited = redeem.error instanceof PlanLimitError;
  const notOpened = !redeem.isError || refused || planLimited ? undefined
    : redeem.error instanceof InvalidRequestError ? redeem.error.message : signInMessages.linkNotOpened;
  // An invite link shows its workspace, inviter and roles before it is used; any other token (pairing,
  // unknown) answers 401 and keeps the link page. The preview never uses the link up.
  // The route's loader asked already (app.tsx): a refused preview (a pairing link) is not asked again on mount.
  const preview = useQuery({ queryKey: ['invite-preview', token], queryFn: () => api.previewInvite(token), enabled: token !== '', retry: false, retryOnMount: false, staleTime: Infinity });
  useInviteOpened(token, preview.data?.state === 'pending');
  const exchange = useCallback(async (sessionToken: string) => {
    // A token means the sign-in for another email is done: a later remount (a workspace chosen) keeps it.
    setAnotherEmail(false);
    // The email has workspaces and the person wants a new one: the sign-in goes on to the form that names it.
    if (creating) throw new NotAnAgentError();
    setCloudPending(true);
    setCloudFailed(false);
    try {
      await goAfterSignIn(await exchangeCloudSession(sessionToken, workspaceSlug, next, trial || undefined));
    } catch (error) {
      if (error instanceof CloudWorkspaceChoiceError) {
        setWorkspaces(error.choices.workspaces);
        setChooserEmail(error.choices.email);
        setTrialAvailable(error.choices.trial_available);
      } else {
        // A workspace that could not be opened from the chooser leaves it for the sign-in's own failure.
        setOpening(undefined);
        setWorkspaces([]);
        if (!(error instanceof NotAnAgentError)) setCloudFailed(true);
      }
      throw error;
    } finally {
      setCloudPending(false);
    }
  }, [creating, goAfterSignIn, next, trial, workspaceSlug]);
  // A new team opens the setup flow, also when the sign-up continues on the workspace's own host.
  const signUp = useCallback(async (sessionToken: string, workspaceName: string, answers: Partial<SignupAnswers>) => {
    await goAfterSignIn(await signUpCloud(sessionToken, workspaceName, answers, signUpNext), '/setup/about/agents');
  }, [goAfterSignIn, signUpNext]);
  const cloudConfig = config.data?.cloud_sign_in;
  const cloudOn = cloudConfig?.enabled === true && cloudConfig.publishable_key !== null;
  const cloudEnabled = !token && cloudOn;
  useEffect(() => { if (config.data && !cloudEnabled) markSignInFormReady(); }, [config.data, cloudEnabled]);
  useEffect(() => { if (cloudEnabled && cloudConfig?.publishable_key) preconnectClerk(cloudConfig.publishable_key); }, [cloudEnabled, cloudConfig?.publishable_key]);
  // Where there is a sign-in form, a refused link gives way to it, and the dead token leaves the address: the
  // identity provider returns to this address, and would find the link's page again instead of the form.
  const givesWayToForm = refused && cloudOn && token !== '' && !preview.data;
  useEffect(() => {
    if (givesWayToForm) void navigate({ to: '/sign-in', search: ({ token: _dead, ...rest }) => rest, replace: true });
  }, [navigate, givesWayToForm]);
  const buying = buy ?? readCheckoutIntent();
  const appOrigin = config.data?.app_origin ?? '';
  // On a workspace's own host a new team cannot start here: sign-up and finding a workspace are on APP_ORIGIN.
  const findWorkspaceAt = config.data?.workspace_hosts && appOrigin !== '' && appOrigin !== window.location.origin ? `${appOrigin}/sign-in` : undefined;
  const hostedCloud = cloudConfig?.enabled === true && config.data?.billing.enabled === true;

  if (token && preview.isPending) return <LinkPageLoading />;
  if (token && preview.data) {
    return <InvitePage preview={preview.data} cloud={cloudConfig?.enabled === true} pending={redeem.isPending} failed={refused} notOpened={notOpened}
      planLimited={planLimited} onJoin={(name) => redeem.mutate(name)} />;
  }
  return <RedeemPage token={refused ? '' : token} refused={refused} notOpened={notOpened} cloudEnabled={cloudEnabled} hostedCloud={hostedCloud} signupEnabled={cloudEnabled && config.data?.signup.enabled === true} workspaces={workspaces}
    buying={buying} trial={trial} signingUp={signingUp} signedOut={signedOut && cloudEnabled} pending={redeem.isPending || cloudPending} failed={(redeem.isError && !refused) || cloudFailed} planLimited={planLimited}
    onRedeem={() => redeem.mutate(undefined)} onSelectWorkspace={(slug) => { setOpening(slug); setWorkspaceSlug(slug); }}
    signedInEmail={chooserEmail} openingWorkspace={opening} creating={creating} onCreateWorkspace={trialAvailable ? () => setCreating(true) : undefined}
    onUseAnotherEmail={() => { setWorkspaces([]); setChooserEmail(undefined); setWorkspaceSlug(undefined); setAnotherEmail(true); setRound((count) => count + 1); }}
    cloudSignIn={cloudEnabled && <CloudSignInStart key={`${workspaceSlug ?? 'default'}-${round}-${creating}`} quick={hostedCloud && !creating} workspace={workspaceSlug} anotherEmail={anotherEmail}
      publishableKey={cloudConfig.publishable_key ?? ''} onSessionToken={exchange}
      onSignUp={config.data?.signup.enabled && !findWorkspaceAt ? signUp : undefined} findWorkspaceAt={findWorkspaceAt} buying={buying !== undefined} optionalQuestions={buying !== undefined || planIntent !== undefined} endSession={(signedOut || anotherEmail) && !creating} onBackToWorkspaces={creating ? () => setCreating(false) : undefined} onSignupShown={setSigningUp} />} />;
}

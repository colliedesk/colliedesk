import { useEffect } from 'react';
import type { ReactNode } from 'react';
import { NotAnAgentError } from '../../api/cloud-signup';
import type { SignupAnswers } from '../../api/cloud-signup';
import { messages } from '../../messages';
import { signupMessages } from './signup-messages';
import { ClerkLoadGuard } from './clerk-load-guard';
import { ClerkSession } from './clerk-session';
import type { ClerkSessionProps, RefusedIdentity } from './clerk-session';
import { CloudSignup } from './cloud-signup';
import { SignInLoading } from './sign-in-loading';
import { signInMessages } from './sign-in-messages';

export interface CloudSignInProps extends Pick<ClerkSessionProps, 'start' | 'onReady' | 'onReveal' | 'onFailed'> {
  publishableKey: string;
  // onSessionToken rejects with NotAnAgentError when the verified email belongs to no workspace.
  onSessionToken: (token: string) => Promise<void>;
  // onSignUp creates a trial workspace; present only where the server offers sign-up.
  onSignUp?: (token: string, workspaceName: string, answers: Partial<SignupAnswers>) => Promise<void>;
  // buying is true when the visitor came to buy a plan; sign-up then leads to payment.
  buying?: boolean;
  // optionalQuestions is true when the visitor came to buy a plan or for one: sign-up then asks for the person's and the workspace's name only.
  optionalQuestions?: boolean;
  // onBackToWorkspaces returns to the list of workspaces this email has; given only while it names a new one beside them.
  onBackToWorkspaces?: () => void;
  // findWorkspaceAt is APP_ORIGIN's sign-in page, given on a workspace's own host: an email that is not an
  // agent of this workspace is sent there to find its own.
  findWorkspaceAt?: string;
  // endSession is true right after the Colliedesk session ended (ClerkSession).
  endSession?: boolean;
  // onSignupShown is told true when the form that names a new workspace shows and false when it goes, so the page
  // around it stops describing the email step. Pass a stable function (a state setter).
  onSignupShown?: (shown: boolean) => void;
}

// SignupShown tells onShown while its sign-up form is on the page: an effect, so nothing is set during a render.
function SignupShown({ onShown, children }: { onShown?: (shown: boolean) => void; children: ReactNode }) {
  useEffect(() => {
    if (!onShown) return undefined;
    onShown(true);
    return () => onShown(false);
  }, [onShown]);
  return children;
}

const copy = {
  signingOut: signupMessages.signingOut, signOutFailed: messages.signOutFailed, tryAgain: messages.tryAgain,
  signingIn: signupMessages.cloudSigningIn, retry: signupMessages.retryCloudSignIn,
};

const loadCopy = { notLoaded: signInMessages.signInNotLoaded, notSetUp: signupMessages.cloudSignInNotSetUp, retry: messages.tryAgain };

const isNotAnAgent = (error: unknown) => error instanceof NotAnAgentError;

export function CloudSignIn({ publishableKey, onSessionToken, onSignUp, buying, optionalQuestions, findWorkspaceAt, endSession, onBackToWorkspaces, onSignupShown, start, onReady, onReveal, onFailed }: CloudSignInProps) {
  // A verified email of no workspace: sign up where the server offers it, else say so.
  const noWorkspace = ({ leave, getToken, signOutFailed, known }: RefusedIdentity) => {
    if (onSignUp) {
      const create = async (name: string, answers: Partial<SignupAnswers>) => { await onSignUp(await getToken(), name, answers); };
      return <SignupShown onShown={onSignupShown}>
        <CloudSignup known={known} buying={buying} optionalQuestions={optionalQuestions} onCreate={create} onSignIn={leave} onUseAnotherAccount={leave} onBackToWorkspaces={onBackToWorkspaces} />
        {signOutFailed && <p role="alert" className="error-copy">{messages.signOutFailed}</p>}
      </SignupShown>;
    }
    return <div className="cloud-signup">
      <p role="alert" className="error-copy">{findWorkspaceAt ? signupMessages.notAnAgentHere : signupMessages.noWorkspaceForEmail}</p>
      {findWorkspaceAt && <a href={findWorkspaceAt}>{signupMessages.findYourWorkspace}</a>}
      <button type="button" onClick={() => void leave()}>{signupMessages.useAnotherAccount}</button>
      {signOutFailed && <p role="alert" className="error-copy">{messages.signOutFailed}</p>}
    </div>;
  };
  // The page's own form (it passes onFailed) says itself that Clerk could not load, and keeps the typed email. A key
  // Clerk refuses is said in its place at once: nothing that form offers can work.
  return <ClerkLoadGuard publishableKey={publishableKey} copy={loadCopy} saysNotLoaded={!onFailed} onKeyRefused={() => onReveal?.(false)}>
    <ClerkSession copy={copy} onSessionToken={onSessionToken} isRefused={isNotAnAgent} refused={noWorkspace} endSession={endSession} placeholder={<SignInLoading />}
      start={start} onReady={onReady} onReveal={onReveal} onFailed={onFailed} />
  </ClerkLoadGuard>;
}

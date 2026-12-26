import { ClerkProvider, useClerk } from '@clerk/clerk-react';
import { Component, useCallback, useEffect, useState } from 'react';
import type { ReactNode } from 'react';

export interface ClerkLoadCopy {
  // Clerk could not download or start its script: the visitor's connection or blocker, so a retry can help.
  notLoaded: string;
  // Clerk refused the server's publishable key: only whoever runs the server can fix it.
  notSetUp: string;
  retry: string;
}

// ClerkProvider throws while rendering only when the publishable key is missing or malformed, with
// messages of its own error thrower ("@clerk/clerk-react: Missing publishableKey…", "…: The publishableKey
// passed to Clerk is invalid…").
const clerkKeyError = /^@clerk\/clerk-react: (Missing publishableKey|The publishableKey passed to Clerk is invalid)/;
const isClerkKeyError = (error: unknown) => error instanceof Error && clerkKeyError.test(error.message);

class KeyBoundary extends Component<{ refused?: ReactNode; onKeyRefused?: (error: unknown) => void; children: ReactNode }, { error?: unknown }> {
  state: { error?: unknown } = {};
  static getDerivedStateFromError(error: unknown) { return { error }; }
  componentDidCatch(error: unknown) { if (isClerkKeyError(error)) this.props.onKeyRefused?.(error); }
  render() {
    if (this.state.error === undefined) return this.props.children;
    if (isClerkKeyError(this.state.error)) return this.props.refused ?? null;
    throw this.state.error;
  }
}

// KeyedClerkProvider is ClerkProvider with refused in its place when Clerk refuses the server's key, which would
// otherwise replace the whole page with the app's error screen. Any other throw under it (a bug in the form) goes
// on to that screen. A corrected key, once the page reads it, starts Clerk again.
export function KeyedClerkProvider({ publishableKey, refused, onKeyRefused, children }: {
  publishableKey: string; refused?: ReactNode; onKeyRefused?: (error: unknown) => void; children: ReactNode;
}) {
  return <KeyBoundary key={publishableKey} refused={refused} onKeyRefused={onKeyRefused}>
    <ClerkProvider publishableKey={publishableKey}>{children}</ClerkProvider>
  </KeyBoundary>;
}

// Clerk that cannot download or start its script (a blocker, a network that cannot reach it) sets its status
// to error and stays there.
function LoadFailure({ onFailed }: { onFailed: () => void }) {
  const { status } = useClerk();
  useEffect(() => { if (status === 'error') onFailed(); }, [onFailed, status]);
  return null;
}

// ClerkLoadGuard is the ClerkProvider of a sign-in form: when Clerk cannot start, only the form says so.
// A script that could not load gets a retry, unless saysNotLoaded is false (the caller says it). Retry unmounts
// the provider first: Clerk keeps one instance until its provider unmounts, so a provider mounted again starts a
// new one and downloads the script again. A key Clerk refuses gets no retry: the same key fails the same way.
export function ClerkLoadGuard({ publishableKey, copy, saysNotLoaded = true, onKeyRefused, children }: {
  publishableKey: string; copy: ClerkLoadCopy; saysNotLoaded?: boolean; onKeyRefused?: () => void; children: ReactNode;
}) {
  const [failed, setFailed] = useState(false);
  const onFailed = useCallback(() => setFailed(true), []);
  if (failed) return <div className="cloud-signup">
    <p role="alert" className="error-copy">{copy.notLoaded}</p>
    <button type="button" onClick={() => setFailed(false)}>{copy.retry}</button>
  </div>;
  return <KeyedClerkProvider publishableKey={publishableKey} onKeyRefused={onKeyRefused}
    refused={<div className="cloud-signup"><p role="alert" className="error-copy">{copy.notSetUp}</p></div>}>
    {saysNotLoaded && <LoadFailure onFailed={onFailed} />}
    {children}
  </KeyedClerkProvider>;
}

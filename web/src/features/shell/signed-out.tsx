import { signedOutMessages as copy } from './signed-out-messages';

// SignedOut is the screen of a browser without a session where there is no cloud sign-in: the way back in is a new
// link. selfHosted is true once the server is known not to be hosted: only there can the reader be the one who runs it.
export function SignedOut({ selfHosted }: { selfHosted?: boolean }) {
  return <main className="redeem-page"><section className="redeem-panel">
    <p role="alert" className="error-copy">{copy.signedOut}</p>
    {selfHosted && <p className="muted-copy">{copy.selfHosted} <a className="link-action" href={copy.printLinkURL} target="_blank" rel="noreferrer">{copy.printLink}</a></p>}
  </section></main>;
}

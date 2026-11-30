import { useState } from 'react';
import type { Me, OAuthClient } from '../../api/schemas';
import { LogoMark } from '../../ui/logo';
import { initials } from '../../ui/avatar';
import { CheckIcon, CopyIcon, LockIcon } from '../../ui/icons';
import { AppMarkIcon, appMark } from './app-marks';
import { consentCapabilities } from './consent-capabilities';
import { oauthConsentMessages as text } from './oauth-consent-messages';

// loopbackHosts are the redirect hosts on this computer (the server's host field drops IPv6 brackets):
// any program here can listen on such a port and claim to be the app, so the page warns about them.
const loopbackHosts = ['localhost', '127.0.0.1', '::1'];

interface ConsentAllowProps {
  app: OAuthClient;
  me: Me;
  // otherWorkspace is the sign-in address that chooses another workspace (Cloud), or null (self-hosted).
  otherWorkspace: string | null;
  allowing: boolean;
  allowError: string | null;
  onAllow: () => void;
  onCancel: () => void;
}

// ConsentAllow is the signed-in consent page (Paper "05 Access" A5-d, A5-e): the app and Colliedesk, who it works
// as, what it can do from the person's permissions, a warning only where one applies, Allow and Cancel.
export function ConsentAllow({ app, me, otherWorkspace, allowing, allowError, onAllow, onCancel }: ConsentAllowProps) {
  const person = me.agent.display_name?.trim() || me.agent.email;
  const roles = me.agent.roles.map((role) => role.name).join(', ');
  const locked = me.plan?.locked === true;
  const mark = appMark(app.client_host, app.verified);
  const warnings = [loopbackHosts.includes(app.host) && text.returnsToThisComputer, !app.verified && text.unverifiedName].filter(Boolean);
  const where = [text.returnsTo(app.host), app.client_host && text.publishedBy(app.client_host)].filter(Boolean).join(' · ');
  return <>
    <div className="consent-pair">
      <span className="consent-app-tile">{mark ? <AppMarkIcon mark={mark} /> : <span aria-hidden="true">{initials(app.name).slice(0, 1)}</span>}</span>
      <svg className="consent-pair-arrows" aria-hidden="true" viewBox="0 0 20 20" fill="none"><path d="M4 7h12m0 0-3-3m3 3-3 3M16 13H4m0 0 3-3m-3 3 3 3" /></svg>
      <LogoMark size={40} />
    </div>
    <h1>{text.title(app.name)}</h1>
    <p>{text.lede(app.name)}</p>
    <div className="consent-workspace">
      <span className="consent-workspace-tile" aria-hidden="true">{initials(me.workspace.name)}</span>
      <div>
        <strong>{me.workspace.name}</strong>
        <span>{text.signedInAs(person, roles)}</span>
        {otherWorkspace ? <a href={otherWorkspace}>{text.otherWorkspace}</a> : <span>{text.otherWorkspaceSelfHost}</span>}
      </div>
    </div>
    <CapabilityList app={app.name} permissions={me.permissions} />
    {warnings.length > 0 && <div role="status" className="warn-copy">{warnings.join(' ')}</div>}
    {locked && <p role="alert" className="error-copy">{text.locked}</p>}
    {allowError && <p role="alert" className="error-copy">{allowError}</p>}
    <div className="consent-actions">
      <button type="button" className="primary-action" disabled={allowing || locked} onClick={onAllow}>{allowing ? text.allowing : text.allow}</button>
      <button type="button" className="secondary-action" disabled={allowing} onClick={onCancel}>{text.cancel}</button>
    </div>
    <div className="consent-footer"><span>{where}</span><span>{text.follows}</span></div>
  </>;
}

function CapabilityList({ app, permissions }: { app: string; permissions: readonly string[] }) {
  const label = text.canDo(app);
  return <section className="consent-capabilities">
    <h2>{label}</h2>
    <ul aria-label={label}>
      {consentCapabilities(permissions).map((line) => <li key={line.key} className={line.held ? undefined : 'not-held'}>
        <span className="consent-capability-icon" aria-hidden="true">{line.held ? <CheckIcon /> : <LockIcon />}</span>
        <span className="consent-capability-text"><span>{line.title}</span><span>{line.held ? line.detail : text.notInRoles}</span></span>
        {line.held && line.sendsEmail && <span className="consent-capability-tag">{text.sendsEmail}</span>}
      </li>)}
    </ul>
  </section>;
}

// FirstPrompts sits beside the consent page: what to ask the app once it is connected, each one a copy away.
export function FirstPrompts({ app }: { app: string }) {
  const [copied, setCopied] = useState<number | null>(null);
  const copy = (index: number, prompt: string) => {
    void navigator.clipboard?.writeText(prompt).then(() => setCopied(index), () => setCopied(null));
  };
  return <aside className="consent-prompts">
    <h2>{text.promptsTitle(app)}</h2>
    <p>{text.promptsLede}</p>
    <ul>
      {text.prompts.map((prompt, index) => <li key={prompt}>
        <span>{prompt}</span>
        <button type="button" className="icon-button" aria-label={copied === index ? text.copied : text.copy(prompt)} onClick={() => copy(index, prompt)}>
          {copied === index ? <CheckIcon /> : <CopyIcon />}
        </button>
      </li>)}
    </ul>
    <p className="consent-prompts-note">{text.promptsEmpty(app)}</p>
  </aside>;
}

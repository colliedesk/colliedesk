import { useId } from 'react';
import type { ReactNode } from 'react';
import { agentTokenMessages as text } from './agent-tokens-messages';
import { HelpTip } from '../../ui/help-tip';
import { CopyButton } from './copy-button';
import { QuietNote } from './quiet-note';
import { connectHosts, connectSnippets, exampleOrigin, mcpServerName, pluginMCPURL, tokenEnv } from './connect-snippets.generated';
import type { ConnectHostID } from './connect-snippets.generated';

// A sandbox's server, input, token file and variable carry its own name, so that connecting it never writes over the
// workspace's configuration.
const sandboxName = `${mcpServerName}-sandbox`;
const sandboxTokenEnv = tokenEnv.replace('_TOKEN', '_SANDBOX_TOKEN');
const forSandbox = (code: string) => code.replaceAll(tokenEnv, sandboxTokenEnv).replace(/\bcolliedesk(?=[" ]|-token|$)/g, sandboxName);

// cursorInstallLink is Cursor's install deeplink (cursor.com/docs/context/mcp/install-links): the server
// entry alone, as base64 JSON. It holds the token, so it exists only while the token is shown.
function cursorInstallLink(origin: string, token: string, name: string): string {
  const config = btoa(JSON.stringify({ url: `${origin}/mcp`, headers: { Authorization: `Bearer ${token}` } }));
  return `cursor://anysphere.cursor-deeplink/mcp/install?${new URLSearchParams({ name, config }).toString()}`;
}

interface ConnectAgentProps {
  host: ConnectHostID;
  onHost: (host: ConnectHostID) => void;
  origin: string;
  mcpAddress: string;
  // token is the one just created, while it is shown; hidden says one was created and hidden since.
  token?: string;
  hidden: boolean;
  sandbox?: boolean;
}

// ConnectAgent is "Connect your agent": a tab per AI host and its steps with this server's address. It is on
// the page under the token list and, with the token in it, in the dialog that shows a new token once.
export function ConnectAgent({ host, onHost, origin, mcpAddress, token, hidden, sandbox }: ConnectAgentProps) {
  const name = useId();
  return <>
    <h3 className="step-title">{text.connectStep}</h3>
    {sandbox && <p className="muted-copy" data-quiet="consequence">{text.sandboxToken}</p>}
    <div className="status-tabs scroll-x-fade host-tabs" role="radiogroup" aria-label={text.host}>
      {connectHosts.map((item) => <label key={item.id}><input type="radio" name={name} value={item.id} checked={host === item.id}
        onChange={() => onHost(item.id)} />{item.name}</label>)}
    </div>
    <HostSteps host={host} origin={origin} mcpAddress={mcpAddress} token={token} hidden={hidden} sandbox={sandbox} />
    <QuietNote className="check-it" note={text.checkIt} label={text.checkItLabel} tip={text.checkItWhy} />
  </>;
}

// hidden is a token just created and hidden: the steps say so instead of asking for a first one.
function HostSteps({ host, origin, mcpAddress, token, hidden, sandbox }: Omit<ConnectAgentProps, 'onHost'>) {
  const item = connectHosts.find((candidate) => candidate.id === host)!;
  const own = (code: string) => (sandbox ? forSandbox(code) : code);
  const snippet = (name: keyof typeof connectSnippets) => own(connectSnippets[name]).replaceAll(exampleOrigin, origin);
  // Claude Code signs in with OAuth: the Colliedesk plugin on Cloud, this server's address elsewhere.
  const plugin = mcpAddress === pluginMCPURL;
  const [before, command] = host === 'claude-code' && (sandbox || !plugin) ? text.claudeCodeRemove
    : host === 'claude-desktop' && sandbox ? text.desktopSandboxRemove : text.disconnects[host];
  const tip = host === 'claude-desktop' && sandbox ? undefined : text.disconnectTips[host];
  const after = [tip && own(tip), host === 'claude-code' && !sandbox ? text.disconnectAfter : text.revokeAfter].filter(Boolean).join(' ');
  const learnMore = { href: item.guide, label: text.learnMore };
  let steps: ReactNode;
  if (host === 'claude-code' && sandbox) {
    steps = <ol className="host-steps">
      <li><Snippet label={text.shellProfile} code={snippet('tokenEnv')} /></li>
      <li><Snippet label={text.thenRun} code={`${snippet('claudeCodeCLI')} --header "Authorization: Bearer $${sandboxTokenEnv}"`} /></li>
    </ol>;
  } else if (host === 'claude-code') {
    steps = <>
      <QuietNote note={text.claudeCodeOAuth} label={text.claudeCodeOAuthLabel} tip={text.claudeCodeOAuthWhy} />
      <ol className="host-steps">
        {plugin ? <>
          <li><Snippet label={text.runInTerminal} code={connectSnippets.claudeCodePlugin} />
            <QuietNote note={text.pluginInstalls} label={text.pluginInstallsLabel} tip={text.pluginInstallsWhy} link={learnMore} /></li>
          <li><Snippet label={text.thenSignIn} code={connectSnippets.claudeCodeLogin} />
            <QuietNote note={text.claudeCodeAllow} label={text.claudeCodeAllowLabel} tip={text.claudeCodeAllowWhy} link={learnMore} /></li>
        </> : <>
          <li><Snippet label={text.runInTerminal} code={connectSnippets.claudeCodeCLI.replaceAll(`${exampleOrigin}/mcp`, mcpAddress)} /></li>
          <li><Snippet label={text.thenSignIn} code={connectSnippets.claudeCodeCLILogin} />
            <QuietNote note={text.claudeCodeAllow} label={text.claudeCodeAllowLabel} tip={text.claudeCodeAllowWhy} link={learnMore} /></li>
        </>}
      </ol>
      {!plugin && <QuietNote note={text.claudeCodeSkills} label={text.claudeCodeSkillsLabel} tip={text.claudeCodeSkillsWhy} link={learnMore} />}
    </>;
  } else if (host === 'codex') {
    steps = <ol className="host-steps">
      <li><Snippet label={text.shellProfile} code={snippet('tokenEnv')} /><QuietNote note={text.codexReadsEnv} label={text.codexReadsEnvLabel} tip={text.codexReadsEnvWhy} /></li>
      <li><Snippet label={text.thenRun} code={snippet('codex')} /></li>
    </ol>;
  } else if (host === 'cursor') {
    steps = <>
      <div className="deeplink">
        {token ? <a className="button primary-action" href={cursorInstallLink(origin, token, sandbox ? sandboxName : mcpServerName)}>{text.addToCursor}</a>
          : <button type="button" className="primary-action" aria-disabled="true">{text.addToCursor}</button>}
        <QuietNote note={token ? text.cursorWithToken : hidden ? text.cursorHidden : text.cursorNoToken} label={text.cursorLabel}
          tip={token ? text.cursorWithTokenWhy : hidden ? text.cursorHiddenWhy : text.cursorNoTokenWhy} />
      </div>
      <details className="host-alt"><summary>{text.byHand}</summary>
        <ol className="host-steps">
          <li><Snippet label={text.shellProfile} code={snippet('tokenEnv')} /></li>
          <li><Snippet label={text.cursorFile} code={snippet('cursor')} /><p className="muted-copy">{text.cursorEnv}</p></li>
        </ol>
      </details>
    </>;
  } else if (host === 'vscode') {
    steps = <ol className="host-steps">
      <li><p>{text.vscodeOpen}<strong>{text.vscodeCommand}</strong>.</p></li>
      <li><Snippet label={text.vscodeFile} code={snippet('vscode')} /><p className="muted-copy">{text.vscodePrompt}</p></li>
    </ol>;
  } else if (sandbox) {
    steps = <>
      <p className="muted-copy">{text.desktopSandbox}</p>
      <ol className="host-steps">
        <li><Snippet label={text.installCollie} code={snippet('collieUnix')} /></li>
        <li><Snippet label={text.saveToken} code={snippet('collieTokenFile')} /></li>
        <li><Snippet label={text.desktopConfig} code={snippet('stdio')} /><p className="muted-copy">{text.desktopPaths}</p></li>
      </ol>
      <details className="host-alt"><summary>{text.onWindows}</summary>
        <ol className="host-steps">
          <li><Snippet label={text.installCollieWindows} code={snippet('collieWindows')} /></li>
          <li><Snippet label={text.saveTokenWindows} code={snippet('collieTokenFileWindows')} /></li>
        </ol>
      </details>
    </>;
  } else {
    steps = <ol className="host-steps">
      <li><p>{text.desktopDownloadStep}</p>
        <span className="button-row"><a className="button" href={connectSnippets.desktopBundle}>{text.desktopDownload}</a>
          <a className="link-button" href={text.releasePage} target="_blank" rel="noopener noreferrer">{text.desktopChecksums}</a></span></li>
      <li><p>{text.desktopOpen}</p>
        <div className="copy-field"><label className="invite-link"><span className="field-label">{text.desktopAddress}</span><input readOnly value={origin} /></label>
          <span className="button-row"><CopyButton value={origin}>{text.copyAddress}</CopyButton></span></div>
        <p className="muted-copy">{text.desktopToken}</p></li>
    </ol>;
  }
  return (
    <div className="host-panel" role="group" aria-label={item.name}>
      {steps}
      <p className="muted-copy host-foot heading-with-tip">{!sandbox && <a href={item.guide} target="_blank" rel="noopener noreferrer">{text.fullGuide}</a>}
        <span>{!sandbox && ' · '}{text.disconnect}{own(before)}{command && <code>{own(command)}</code>}</span><HelpTip label={text.disconnectLabel} text={after} /></p>
    </div>
  );
}

function Snippet({ label, code }: { label: string; code: string }) {
  return (
    <div className="snippet">
      <div className="snippet-head"><span className="field-label">{label}</span>
        <span className="button-row"><CopyButton value={code} label={text.copySnippet(label)}>{text.copy}</CopyButton></span></div>
      <pre tabIndex={0} role="group" aria-label={label}><code>{code}</code></pre>
    </div>
  );
}

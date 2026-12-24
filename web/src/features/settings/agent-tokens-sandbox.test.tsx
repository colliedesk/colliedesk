import { fireEvent, render, screen, within } from '@testing-library/react';
import { expect, test, vi } from 'vitest';
import { permissionsOf, rolesOf } from '../../test-roles';
import { AgentTokensSection } from './agent-tokens-section';
import { ConnectedAppsSection } from './connected-apps-section';
import { connectHosts } from './connect-snippets.generated';

const origin = 'https://acme-sandbox.example.com';
const app = 'https://app.colliedesk.com/mcp';

function connect(sandbox: boolean) {
  render(<AgentTokensSection sandbox={sandbox} roles={rolesOf('admin')} held={permissionsOf('admin')} origin={origin} mcpAddress={app} onCreate={vi.fn()} />);
}
// Everything a person can read or copy in one app's panel, the links too.
function panel(name: string) {
  fireEvent.click(screen.getByRole('radio', { name }));
  const group = screen.getByRole('group', { name });
  return `${group.textContent} ${[...group.querySelectorAll('a')].map((link) => link.getAttribute('href')).join(' ')}`;
}

test('a sandbox connects every app with a token made there, under its own name', () => {
  connect(true);
  expect(screen.getByText('In a sandbox, connect with a token made here. Signing in from the app would connect your real workspace.')).toBeTruthy();
  for (const { name } of connectHosts) {
    const shown = panel(name);
    expect(shown, name).toContain('colliedesk-sandbox');
    // No sign-in from the app, no address that leads to the real workspace, no guide that shows how.
    expect(shown, name).not.toMatch(/mcp login|OAuth|needs no token|plugin|colliedesk\.com\/docs|app\.colliedesk\.com/i);
    // Nothing that would write over the real workspace's configuration.
    expect(shown, name).not.toMatch(/(add|remove) colliedesk(?!-sandbox)|"colliedesk"|colliedesk-token\b|COLLIEDESK_TOKEN=|\bcolliedesk entry/);
  }
});

test('the sandbox commands carry the sandbox address and the token', () => {
  connect(true);
  expect(panel('Claude Code')).toContain(`claude mcp add --transport http colliedesk-sandbox ${origin}/mcp --header "Authorization: Bearer $COLLIEDESK_SANDBOX_TOKEN"`);
  expect(panel('Codex')).toContain(`codex mcp add colliedesk-sandbox --url ${origin}/mcp --bearer-token-env-var COLLIEDESK_SANDBOX_TOKEN`);
  expect(panel('Cursor')).toContain('${env:COLLIEDESK_SANDBOX_TOKEN}');
  expect(panel('VS Code')).toContain('${input:colliedesk-sandbox-token}');
  // Its extension holds one connection: the sandbox is added by hand, beside it.
  expect(panel('Claude Desktop')).toContain('.colliedesk-sandbox-token');
  expect(panel('Claude Desktop')).not.toContain('colliedesk.mcpb');
});

test('outside a sandbox the steps are as before', () => {
  connect(false);
  expect(panel('Claude Code')).toContain('claude mcp login');
});

test('the account page of a sandbox shows no address to sign an app in with', () => {
  render(<ConnectedAppsSection sandbox sessions={[]} timezone="UTC" mcpAddress={app} />);
  expect(within(document.body).queryByText(app)).toBeNull();
  expect(screen.queryByRole('heading', { name: 'Connected AI apps' })).toBeNull();
});

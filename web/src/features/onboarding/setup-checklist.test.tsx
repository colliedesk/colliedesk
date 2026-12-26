import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { fireEvent, render as renderPlain, screen, within } from '@testing-library/react';
import type { ReactElement, ReactNode } from 'react';
import { afterEach, expect, test, vi } from 'vitest';
import { SetupChecklist } from './setup-checklist';
import { quickStartCount } from './setup-steps';
import type { SetupProgress, SetupStepKey } from '../../api/schemas';
import { defaultPlan, setupProgress } from '../../test-setup-progress';
import { permissionsOf } from '../../test-roles';

// Who looks at the checklist: the built-in roles' permissions decide which steps they take.
const adminMe = { permissions: permissionsOf('admin') };
const agentMe = { permissions: permissionsOf('agent') };

const client = new QueryClient();
const render = (ui: ReactElement) => renderPlain(ui, { wrapper: ({ children }: { children: ReactNode }) => <QueryClientProvider client={client}>{children}</QueryClientProvider> });

const tracked = vi.hoisted(() => vi.fn());
vi.mock('../../lib/product-analytics', () => ({ track: tracked }));

afterEach(() => { tracked.mockReset(); });

// The setup as the server gives it (#242): the plan's six steps, then the three offers.
function progress(states: Record<string, string> = {}, plan: SetupStepKey[] = defaultPlan, recommended: SetupProgress['recommended'] = null): SetupProgress {
  return setupProgress(states, { plan, recommended });
}

// The rows of one group (Set up, Try more), by their step keys.
const keysOf = (name: string) => within(screen.getByRole('region', { name })).queryAllByRole('listitem').map((row) => row.getAttribute('data-step'));
const row = (key: string) => document.querySelector(`[data-step="${key}"]`) as HTMLElement;

test('Set up holds the plan in its order; Try more AI drafts, reply targets and an AI agent', () => {
  render(<SetupChecklist progress={progress({ email: 'waiting' })} me={adminMe} workspaceName="Beta Desk" onSkip={vi.fn()} />);
  expect(screen.getByRole('heading', { level: 2, name: 'Get Beta Desk ready' })).toBeInTheDocument();
  expect(keysOf('Set up')).toEqual(['email', 'import', 'invite', 'saved_replies', 'tags', 'first_reply']);
  expect(keysOf('Try more')).toEqual(['ai_drafts', 'reply_targets', 'agent']);
  expect(screen.getByText('0 of 9')).toBeInTheDocument();
  expect(row('saved_replies')).toHaveTextContent('Answer common questions in one click');
  expect(row('tags')).toHaveTextContent('See why customers write in');
  expect(row('email')).toHaveTextContent('Waiting for the first email');
  expect(row('import')).toHaveTextContent('Moves your history over');
  expect(row('invite')).toHaveTextContent('Just you so far');
  expect(row('first_reply')).toHaveTextContent('Not yet');
  expect(row('agent')).toHaveTextContent('Connect your AI agent');
  expect(row('agent')).toHaveTextContent('Let Claude, ChatGPT or Cursor work the queue');
});

test('finished steps are ticked and struck through, and the bar has one segment per step, the done ones first', () => {
  render(<SetupChecklist progress={progress({ email: 'working', import: 'done' })} me={adminMe} workspaceName="Beta Desk" onSkip={vi.fn()} />);
  expect(screen.getByText('2 of 9')).toBeInTheDocument();
  const bar = screen.getByRole('progressbar', { name: 'Setup progress' });
  expect(bar).toHaveAttribute('aria-valuenow', '2');
  expect(bar).toHaveAttribute('aria-valuemax', '9');
  expect([...bar.children].map((segment) => segment.getAttribute('data-done'))).toEqual(['true', 'true', null, null, null, null, null, null, null]);
  expect(row('email')).toHaveAttribute('data-state', 'done');
  expect(row('email').querySelector('.setup-mark svg')).not.toBeNull();
  expect(row('email')).toHaveTextContent('Done');
  expect(row('import').querySelector('.setup-mark svg')).not.toBeNull();
  expect(row('first_reply').querySelector('.setup-mark svg')).toBeNull();
});

test('each open step shows its minutes; a done one does not', () => {
  render(<SetupChecklist progress={progress({ email: 'working' })} me={adminMe} workspaceName="Beta Desk" onSkip={vi.fn()} />);
  expect(row('email').querySelector('.setup-time')).toBeNull();
  expect(row('import')).toHaveTextContent('10 min');
  expect(row('first_reply')).toHaveTextContent('2 min');
  expect(row('invite')).toHaveTextContent('1 min');
  expect(row('agent')).toHaveTextContent('3 min');
});

test('the email step shows its minutes only on a server with forwarding addresses; the other steps always do', () => {
  client.setQueryData(['public-config'], { features: { hosted_mail: { enabled: true } } });
  const hosted = render(<SetupChecklist progress={progress()} me={adminMe} workspaceName="Beta Desk" onSkip={vi.fn()} />);
  expect(row('email')).toHaveTextContent('5 min');
  hosted.unmount();
  client.setQueryData(['public-config'], { features: { hosted_mail: { enabled: false } } });
  render(<SetupChecklist progress={progress()} me={adminMe} workspaceName="Beta Desk" onSkip={vi.fn()} />);
  expect(row('email')).not.toHaveTextContent(/\d min/);
  expect(row('import')).toHaveTextContent('10 min');
});

test('every step links to its screen of the setup flow, with plain links', () => {
  render(<SetupChecklist progress={progress()} me={adminMe} workspaceName="Beta Desk" onSkip={vi.fn()} />);
  expect(screen.getByRole('link', { name: /Receive customer email/ })).toHaveAttribute('href', '/setup/email');
  expect(screen.getByRole('link', { name: /Import your history/ })).toHaveAttribute('href', '/setup/import');
  expect(screen.getByRole('link', { name: /Invite your team/ })).toHaveAttribute('href', '/setup/invite');
  expect(screen.getByRole('link', { name: /Answer your first email/ })).toHaveAttribute('href', '/setup/first_reply');
  expect(screen.getByRole('link', { name: /Connect your AI agent/ })).toHaveAttribute('href', '/setup/agent');
});

test('only the next step to do is highlighted, Set up first', () => {
  render(<SetupChecklist progress={progress({ email: 'working' })} me={adminMe} workspaceName="Beta Desk" onSkip={vi.fn()} />);
  const links = screen.getAllByRole('link');
  expect(links.filter((link) => link.classList.contains('primary-action')).map((link) => link.textContent)).toEqual([expect.stringContaining('Import your history')]);
});

test('an address waiting for its first email is still the highlighted step, and the empty inbox offers the same address', () => {
  render(<SetupChecklist progress={progress({ email: 'waiting' })} me={adminMe} workspaceName="Beta Desk" onSkip={vi.fn()} />);
  const highlighted = screen.getAllByRole('link').filter((link) => link.classList.contains('primary-action'));
  expect(highlighted).toHaveLength(1);
  expect(highlighted[0]).toHaveAttribute('href', '/setup/email');
});

test('with the plan done but one step dismissed, the next step is the first of Try more', () => {
  render(<SetupChecklist progress={progress({ email: 'working', import: 'done', invite: 'joined', saved_replies: 'added', tags: 'dismissed', first_reply: 'sent' })} me={adminMe} workspaceName="Beta Desk" onSkip={vi.fn()} />);
  expect(screen.getAllByRole('link').filter((link) => link.classList.contains('primary-action')).map((link) => link.textContent)).toEqual([expect.stringContaining('Turn on AI drafts')]);
});

test('the recommended step from the sign-up goal is marked', () => {
  render(<SetupChecklist progress={progress({}, defaultPlan, 'import')} me={adminMe} workspaceName="Beta Desk" onSkip={vi.fn()} />);
  expect(row('import')).toHaveTextContent('Recommended');
  expect(row('email')).not.toHaveTextContent('Recommended');
});

test('a goal of inviting the team marks the invite, and email stays the highlighted step', () => {
  render(<SetupChecklist progress={progress({}, defaultPlan, 'invite')} me={adminMe} workspaceName="Beta Desk" onSkip={vi.fn()} />);
  expect(row('invite')).toHaveTextContent('Recommended');
  expect(screen.getAllByRole('link').filter((link) => link.classList.contains('primary-action')).map((link) => link.getAttribute('href'))).toEqual(['/setup/email']);
});

test('the answers name the import and the invites, and a team of one has no invite step', () => {
  const answers = { agent_count: 5, current_tool: 'helpscout' as const, tickets_per_month: null, renewal_month: null, pain: null, answered_at: null };
  const { unmount } = render(<SetupChecklist progress={setupProgress({}, { answers })} me={adminMe} workspaceName="Beta Desk" onSkip={vi.fn()} />);
  expect(row('import')).toHaveTextContent('Import from Help Scout');
  expect(row('invite')).toHaveTextContent('Invite your 4 teammates');
  unmount();
  render(<SetupChecklist progress={setupProgress({}, { plan: ['email', 'saved_replies', 'tags', 'first_reply'] })} me={adminMe} workspaceName="Beta Desk" onSkip={vi.fn()} />);
  expect(keysOf('Set up')).toEqual(['email', 'saved_replies', 'tags', 'first_reply']);
});

test('an agent who is not an admin sees only the steps they can take', () => {
  render(<SetupChecklist progress={progress()} me={agentMe} workspaceName="Beta Desk" onSkip={vi.fn()} />);
  expect(keysOf('Set up')).toEqual(['saved_replies', 'tags', 'first_reply']);
  expect(keysOf('Try more')).toEqual(['agent']);
  expect(screen.getByText('0 of 4')).toBeInTheDocument();
});

test('the goal ai_agents makes connecting an AI agent recommended and highlighted while it is not done', () => {
  const { rerender } = render(<SetupChecklist progress={progress({ email: 'working' }, defaultPlan, 'agent')} me={adminMe} workspaceName="Beta Desk" onSkip={vi.fn()} />);
  expect(row('agent')).toHaveTextContent('Recommended');
  expect(screen.getByText('1 of 9')).toBeInTheDocument();
  const highlighted = () => screen.getAllByRole('link').filter((link) => link.classList.contains('primary-action')).map((link) => link.getAttribute('href'));
  expect(highlighted()).toEqual(['/setup/agent']);
  // Connected, the step is done and counted, and the next step to do is highlighted instead.
  rerender(<SetupChecklist progress={progress({ email: 'working', agent: 'connected' })} me={adminMe} workspaceName="Beta Desk" onSkip={vi.fn()} />);
  expect(row('agent')).toHaveAttribute('data-state', 'done');
  expect(screen.getByText('2 of 9')).toBeInTheDocument();
  expect(highlighted()).toEqual(['/setup/import']);
});

test('connecting an AI agent flows through the step events with its key, as every step does', () => {
  const { rerender } = render(<SetupChecklist progress={progress()} me={adminMe} workspaceName="Beta Desk" onSkip={vi.fn()} />);
  fireEvent.click(screen.getByRole('link', { name: /Connect your AI agent/ }));
  expect(tracked).toHaveBeenCalledWith('onboarding_step_started', { step: 'agent' });
  rerender(<SetupChecklist progress={progress({ agent: 'connected' })} me={adminMe} workspaceName="Beta Desk" onSkip={vi.fn()} />);
  expect(tracked).toHaveBeenCalledWith('onboarding_step_completed', { step: 'agent' });
});

test('Skip these asks to skip Try more; skipped, the group keeps its heading and offers Show these', () => {
  const onSkip = vi.fn();
  const { rerender } = render(<SetupChecklist progress={progress()} me={adminMe} workspaceName="Beta Desk" onSkip={onSkip} />);
  fireEvent.click(screen.getByRole('button', { name: 'Skip these' }));
  expect(onSkip).toHaveBeenLastCalledWith(true);
  rerender(<SetupChecklist progress={progress()} me={adminMe} workspaceName="Beta Desk" skipped onSkip={onSkip} />);
  expect(keysOf('Try more')).toEqual([]);
  expect(screen.getByText('0 of 6')).toBeInTheDocument();
  fireEvent.click(screen.getByRole('button', { name: 'Show these' }));
  expect(onSkip).toHaveBeenLastCalledWith(false);
});

test('selecting a step reports it started, with the step key only', () => {
  render(<SetupChecklist progress={progress()} me={adminMe} workspaceName="Beta Desk" onSkip={vi.fn()} />);
  fireEvent.click(screen.getByRole('link', { name: /Invite your team/ }));
  expect(tracked).toHaveBeenCalledWith('onboarding_step_started', { step: 'invite' });
});

test('a step that turns done while the checklist is on screen is reported once, and the first render reports nothing', () => {
  const { rerender } = render(<SetupChecklist progress={progress({ email: 'waiting' })} me={adminMe} workspaceName="Beta Desk" onSkip={vi.fn()} />);
  expect(tracked).not.toHaveBeenCalled();
  rerender(<SetupChecklist progress={progress({ email: 'working' })} me={adminMe} workspaceName="Beta Desk" onSkip={vi.fn()} />);
  expect(tracked).toHaveBeenCalledTimes(1);
  expect(tracked).toHaveBeenCalledWith('onboarding_step_completed', { step: 'email' });
  rerender(<SetupChecklist progress={progress({ email: 'working' })} me={adminMe} workspaceName="Beta Desk" onSkip={vi.fn()} />);
  expect(tracked).toHaveBeenCalledTimes(1);
});

test('AI drafts and reply targets link to their screens and read Done once they are on', () => {
  render(<SetupChecklist progress={progress({ ai_drafts: 'nothing_to_read', reply_targets: 'on' })} me={adminMe} workspaceName="Beta Desk" onSkip={vi.fn()} />);
  expect(screen.getByRole('link', { name: /Turn on AI drafts/ })).toHaveAttribute('href', '/setup/ai_drafts');
  expect(screen.getByRole('link', { name: /Set reply targets/ })).toHaveAttribute('href', '/setup/reply_targets');
  expect(row('ai_drafts')).toHaveTextContent('Better after an import or an article');
  expect(row('reply_targets')).toHaveTextContent('Done');
  expect(row('reply_targets')).toHaveAttribute('data-state', 'done');
});

test('without built-in AI the drafts row has nothing to do and is not counted', () => {
  render(<SetupChecklist progress={progress({ email: 'working', import: 'done', ai_drafts: 'unavailable', reply_targets: 'on' })} me={adminMe} workspaceName="Beta Desk" onSkip={vi.fn()} />);
  expect(row('ai_drafts')).toHaveTextContent('Nothing to do: no built-in AI on this server');
  expect(row('ai_drafts')).toHaveAttribute('data-state', 'none');
  expect(row('ai_drafts').querySelector('.setup-time')).toBeNull();
  expect(screen.getByText('3 of 8')).toBeInTheDocument();
});

test('the count leaves out steps with nothing to do and, once skipped, Try more; the dot follows the plan only', () => {
  const almost = { email: 'working', import: 'done', invite: 'joined', saved_replies: 'added', tags: 'some', first_reply: 'sent' };
  expect(quickStartCount(progress({ ai_drafts: 'unavailable' }), adminMe, false)).toEqual({ done: 0, total: 8, left: 8, setUpLeft: true });
  expect(quickStartCount(progress(almost), adminMe, false)).toEqual({ done: 5, total: 9, left: 4, setUpLeft: true });
  expect(quickStartCount(progress({ ...almost, tags: 'done', reply_targets: 'on' }), adminMe, false)).toEqual({ done: 7, total: 9, left: 0, setUpLeft: false });
});

// Each offer follows the permission its own call needs: turning drafts on is ai_settings:update, saving
// targets workspace:update; managing channels gives neither.
test('a person sees AI drafts only with ai_settings:update and ai_settings:read, and reply targets only with workspace:update', () => {
  const without = (name: string) => ({ permissions: permissionsOf('admin').filter((item) => item !== name) });
  const { unmount } = render(<SetupChecklist progress={progress()} me={without('ai_settings:update')} workspaceName="Beta Desk" onSkip={vi.fn()} />);
  expect(keysOf('Try more')).toEqual(['reply_targets', 'agent']);
  unmount();
  const again = render(<SetupChecklist progress={progress()} me={without('workspace:update')} workspaceName="Beta Desk" onSkip={vi.fn()} />);
  expect(keysOf('Try more')).toEqual(['ai_drafts', 'agent']);
  again.unmount();
  render(<SetupChecklist progress={progress()} me={without('ai_settings:read')} workspaceName="Beta Desk" onSkip={vi.fn()} />);
  expect(keysOf('Try more')).toEqual(['reply_targets', 'agent']);
});

test('an agent whose role may change AI settings and targets, but not channels, gets both offers', () => {
  render(<SetupChecklist progress={progress()} me={{ permissions: [...permissionsOf('agent'), 'ai_settings:update', 'workspace:update'] }} workspaceName="Beta Desk" onSkip={vi.fn()} />);
  expect(keysOf('Set up')).toEqual(['saved_replies', 'tags', 'first_reply']);
  expect(keysOf('Try more')).toEqual(['ai_drafts', 'reply_targets', 'agent']);
});

test('a person without workspace:update gets no Dismiss menu in Quick start', () => {
  render(<SetupChecklist progress={progress()} me={agentMe} workspaceName="Beta Desk" onSkip={vi.fn()} />);
  expect(screen.queryByRole('button', { name: /^Actions for/ })).not.toBeInTheDocument();
});

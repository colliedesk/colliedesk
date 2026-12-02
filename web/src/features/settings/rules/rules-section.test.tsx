import { act, fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import { expect, test, vi } from 'vitest';
import { ConflictError, InvalidRequestError } from '../../../api/client';
import type { ArrivalRule } from '../../../api/arrival-rules';
import { RulesSection } from './rules-section';

const now = new Date('2026-12-02T12:00:00Z');
const ana = { id: '55555555-5555-4555-8555-555555555555', name: 'Ana Lima' };
const billingTag = { id: '66666666-6666-4666-8666-666666666661', name: 'billing' };
let n = 0;
function rule(change: Partial<ArrivalRule> = {}): ArrivalRule {
  n += 1;
  return { id: `00000000-0000-4000-8000-${String(n).padStart(12, '0')}`, name: `Rule ${n}`, enabled: true, position: n, match: 'all',
    conditions: [{ field: 'subject', value: 'invoice' }], actions: { assignee: null, tags: [], priority: 'high', status: null },
    matched_count: 0, last_matched_at: null, last_error: null, last_error_at: null, warnings: [], created_at: '2026-11-01T00:00:00Z', updated_at: '2026-11-01T00:00:00Z',
    deleted_at: null, purges_at: null, deleted_by: null, ...change };
}

const statusLine = () => document.querySelector('.rules-settings p[tabindex="-1"]') as HTMLElement;
const handlers = () => ({ onCreate: vi.fn(), onUpdate: vi.fn(), onDelete: vi.fn(), onRestore: vi.fn(), loadTrash: vi.fn(async (): Promise<ArrivalRule[]> => []), onReload: vi.fn(async (): Promise<ArrivalRule[]> => []) });

test('each rule says when it runs, what it does, how often it matched and what needs the admin, in the order they are checked', () => {
  const billing = rule({ name: 'Billing → Ana', match: 'any', conditions: [{ field: 'subject', value: 'invoice' }, { field: 'to', value: 'billing@acme.io' }],
    actions: { assignee: { ...ana, active: true }, tags: [billingTag], priority: 'urgent', status: null }, matched_count: 42, last_matched_at: '2026-12-02T10:24:00Z' });
  const bao = rule({ name: 'Ex-team: Bao', actions: { assignee: { id: ana.id, name: 'Bao Nguyen', active: false }, tags: [], priority: null, status: null }, warnings: ['agent_inactive'],
    last_error: 'boom', last_error_at: '2026-12-02T09:00:00Z' });
  const old = rule({ name: 'Old campaign', enabled: false, actions: { assignee: null, tags: [], priority: null, status: null }, warnings: ['no_actions'] });
  render(<RulesSection rules={[billing, bao, old]} canEdit agents={[ana]} tags={[billingTag]} timezone="UTC" now={now} {...handlers()} />);
  expect(screen.getByText('3 rules · 1 off')).toBeInTheDocument();
  const rows = within(screen.getByRole('list')).getAllByRole('listitem');
  expect(rows).toHaveLength(3);
  expect(rows[0]).toHaveTextContent('When subject contains invoice or sent to billing@acme.io');
  expect(rows[0]).toHaveTextContent(/Then assign Ana Lima, priority\s↑\sUrgent, add billing/);
  expect(rows[0]).toHaveTextContent(/Matched 42 times in 30 days · last match 10:24/);
  expect(within(rows[0]).getByRole('switch', { name: 'Run Billing → Ana' })).toBeChecked();
  expect(within(rows[0]).queryByRole('button', { name: 'Move Billing → Ana up' })).toBeNull();
  expect(within(rows[0]).getByRole('button', { name: 'Move Billing → Ana down' })).toBeInTheDocument();
  expect(rows[1]).toHaveTextContent('Bao Nguyen is deactivated: assign is skipped');
  expect(rows[1]).toHaveTextContent(/Failed 9:00( AM)? and was skipped|Failed 09:00 and was skipped/);
  expect(rows[1]).not.toHaveTextContent('boom');
  expect(rows[2]).toHaveTextContent('Off: skipped on new conversations');
  expect(rows[2]).toHaveTextContent('This rule no longer does anything: its tags were deleted');
  expect(within(rows[2]).getByRole('switch', { name: 'Run Old campaign' })).not.toBeChecked();
});

test('no rules: one line saying what rules do and the first step', () => {
  render(<RulesSection rules={[]} canEdit agents={[]} tags={[]} timezone="UTC" {...handlers()} />);
  expect(screen.getByText('No rules yet')).toBeInTheDocument();
  expect(screen.getByRole('button', { name: 'New rule' })).toBeEnabled();
  expect(screen.getByRole('link', { name: 'Learn more' })).toHaveAttribute('href', 'https://colliedesk.com/docs/rules');
});

test('someone who may not change rules reads them: no switch, no order, no menu, a rule opens to view', () => {
  const one = rule({ name: 'VIP', matched_count: 1, last_matched_at: '2026-12-01T08:00:00Z' });
  render(<RulesSection rules={[one]} canEdit={false} agents={[]} tags={[]} timezone="UTC" now={now} {...handlers()} />);
  expect(screen.queryByRole('switch')).toBeNull();
  expect(screen.queryByRole('button', { name: 'New rule' })).toBeNull();
  expect(screen.queryByRole('button', { name: /Actions for/ })).toBeNull();
  expect(screen.queryByRole('button', { name: 'Trash' })).toBeNull();
  expect(screen.getByText('Only admins change rules')).toBeInTheDocument();
  fireEvent.click(screen.getByRole('button', { name: 'VIP' }));
  const sheet = screen.getByRole('dialog', { name: 'VIP' });
  expect(sheet).toHaveTextContent('Subject contains invoice');
  expect(sheet).toHaveTextContent('On · rule 1 of 1 · matched 1 time in 30 days');
  expect(within(sheet).queryByRole('button', { name: /Save rule|Add rule/ })).toBeNull();
});

test('at 100 rules New rule is locked and says why', () => {
  const many = Array.from({ length: 100 }, () => rule());
  render(<RulesSection rules={many} canEdit agents={[]} tags={[]} timezone="UTC" {...handlers()} />);
  expect(screen.getByText('100 of 100 rules')).toBeInTheDocument();
  expect(screen.getByRole('button', { name: 'New rule' })).toBeDisabled();
  expect(screen.getByRole('button', { name: 'Why New rule is locked' })).toBeInTheDocument();
});

test('a new rule is checked before it is sent, then added at the end with Move to top', async () => {
  const first = rule({ name: 'First' });
  const h = handlers();
  const added = rule({ name: 'Refunds → Ana', position: 2 });
  h.onCreate.mockResolvedValue(added);
  const { rerender } = render(<RulesSection rules={[first]} canEdit agents={[ana]} tags={[billingTag]} timezone="UTC" {...h} />);
  fireEvent.click(screen.getByRole('button', { name: 'New rule' }));
  const sheet = screen.getByRole('dialog', { name: 'New rule' });
  fireEvent.click(within(sheet).getByRole('button', { name: 'Add rule' }));
  expect(within(sheet).getByText('Fix the 3 problems marked below, then save.')).toBeInTheDocument();
  expect(within(sheet).getByText('Give the rule a name.')).toBeInTheDocument();
  expect(within(sheet).getByText('Enter the words to look for.')).toBeInTheDocument();
  expect(within(sheet).getByText('Pick at least one thing to change.')).toBeInTheDocument();
  expect(h.onCreate).not.toHaveBeenCalled();
  fireEvent.change(within(sheet).getByLabelText('Name'), { target: { value: 'Refunds → Ana' } });
  fireEvent.change(within(sheet).getByLabelText('Condition 1: value'), { target: { value: 'refund' } });
  fireEvent.click(within(sheet).getByRole('button', { name: 'Add condition' }));
  fireEvent.change(within(sheet).getByLabelText('Condition 2: what to check'), { target: { value: 'from_domain' } });
  fireEvent.change(within(sheet).getByLabelText('Condition 2: value'), { target: { value: '@globex' } });
  expect(within(sheet).getByText('Enter a domain, such as example.com.')).toBeInTheDocument();
  fireEvent.change(within(sheet).getByLabelText('Condition 2: value'), { target: { value: 'globex.com' } });
  fireEvent.click(within(sheet).getByRole('radio', { name: 'any' }));
  fireEvent.change(within(sheet).getByLabelText('Assign to'), { target: { value: ana.id } });
  fireEvent.click(within(sheet).getByRole('button', { name: 'Add tag' }));
  fireEvent.click(within(sheet).getByRole('checkbox', { name: 'billing' }));
  await act(async () => { fireEvent.click(within(sheet).getByRole('button', { name: 'Add rule' })); });
  expect(h.onCreate).toHaveBeenCalledWith({ name: 'Refunds → Ana', match: 'any', conditions: [{ field: 'subject', value: 'refund' }, { field: 'from_domain', value: 'globex.com' }],
    assigneeId: ana.id, tagIds: [billingTag.id], priority: '', status: '' });
  rerender(<RulesSection rules={[first, added]} canEdit agents={[ana]} tags={[billingTag]} timezone="UTC" {...h} />);
  expect(screen.queryByRole('dialog')).toBeNull();
  expect(statusLine()).toHaveTextContent('Added as rule 2 of 2. A rule above it is checked first.');
  h.onUpdate.mockResolvedValue({ ...added, position: 1 });
  await act(async () => { fireEvent.click(screen.getByRole('button', { name: 'Move to top' })); });
  expect(h.onUpdate).toHaveBeenCalledWith(added, { position: 1 });
});

test('a refusal goes beside its field: the server names a condition from 0, a name taken, someone else saving first', async () => {
  const one = rule({ name: 'VIP' });
  const h = handlers();
  render(<RulesSection rules={[one]} canEdit agents={[ana]} tags={[]} timezone="UTC" {...h} />);
  fireEvent.click(screen.getByRole('button', { name: 'VIP' }));
  const sheet = screen.getByRole('dialog', { name: 'Edit rule' });
  h.onUpdate.mockRejectedValueOnce(new InvalidRequestError('Fix the fields.', { code: 'validation_failed', fields: { 'conditions.0.value': 'Use fewer than 200 characters.' } }));
  await act(async () => { fireEvent.click(within(sheet).getByRole('button', { name: 'Save rule' })); });
  expect(within(sheet).getByLabelText('Condition 1: value')).toHaveAttribute('aria-invalid', 'true');
  expect(within(sheet).getByText('Use fewer than 200 characters.')).toBeInTheDocument();
  h.onUpdate.mockRejectedValueOnce(new ConflictError('Taken.', { code: 'rule_name_taken' }));
  await act(async () => { fireEvent.click(within(sheet).getByRole('button', { name: 'Save rule' })); });
  expect(within(sheet).getByText('Another rule is named “VIP”. Pick another name.')).toBeInTheDocument();
  const { ChangedElsewhereError } = await import('../../../api/client');
  h.onUpdate.mockRejectedValueOnce(new ChangedElsewhereError('Changed.', { code: 'changed_elsewhere' }));
  await act(async () => { fireEvent.click(within(sheet).getByRole('button', { name: 'Save rule' })); });
  expect(within(sheet).getByText('Someone changed this rule since you opened it.')).toBeInTheDocument();
  expect(within(sheet).getByRole('button', { name: 'Reload' })).toBeInTheDocument();
});

test('a switch saves at once; a refusal says so and leaves it as it was', async () => {
  const one = rule({ name: 'VIP' });
  const h = handlers();
  h.onUpdate.mockRejectedValueOnce(new Error('API 500'));
  render(<RulesSection rules={[one]} canEdit agents={[]} tags={[]} timezone="UTC" {...h} />);
  await act(async () => { fireEvent.click(screen.getByRole('switch', { name: 'Run VIP' })); });
  expect(h.onUpdate).toHaveBeenCalledWith(one, { enabled: false });
  expect(screen.getByRole('alert')).toHaveTextContent('Could not turn VIP off. Try again.');
  expect(screen.getByRole('switch', { name: 'Run VIP' })).toBeChecked();
});

test('Move to trash needs no confirm: the status line has Undo, which brings the rule back to its place', async () => {
  const first = rule({ name: 'First' });
  const second = rule({ name: 'Second', position: 2 });
  const h = handlers();
  h.onDelete.mockResolvedValue({ ...second, deleted_at: now.toISOString() });
  h.onRestore.mockResolvedValue(second);
  const { rerender } = render(<RulesSection rules={[first, second]} canEdit agents={[]} tags={[]} timezone="UTC" {...h} />);
  fireEvent.click(screen.getByRole('button', { name: 'Actions for Second' }));
  await act(async () => { fireEvent.click(screen.getByRole('menuitem', { name: 'Move to trash' })); });
  expect(h.onDelete).toHaveBeenCalledWith(second);
  rerender(<RulesSection rules={[first]} canEdit agents={[]} tags={[]} timezone="UTC" {...h} />);
  const line = statusLine();
  expect(line).toHaveTextContent('“Second” moved to the trash.');
  await waitFor(() => expect(line).toHaveFocus());
  await act(async () => { fireEvent.click(within(line).getByRole('button', { name: 'Undo' })); });
  expect(h.onRestore).toHaveBeenCalledWith(second.id);
  expect(statusLine()).toHaveTextContent('“Second” is back as rule 2.');
});

test('the trash lists deleted rules with what they did and the days left, and restores one', async () => {
  const gone = rule({ name: 'Spring sale', deleted_at: '2026-11-30T14:20:00Z', purges_at: '2026-12-30T14:20:00Z', deleted_by: { agent_id: ana.id, name: 'Ana Lima' } });
  const h = handlers();
  h.loadTrash.mockResolvedValue([gone]);
  h.onRestore.mockResolvedValue({ ...gone, deleted_at: null, purges_at: null, position: 1 });
  render(<RulesSection rules={[rule({ name: 'Live' })]} canEdit agents={[]} tags={[]} timezone="UTC" now={now} {...h} />);
  fireEvent.click(screen.getByRole('button', { name: 'Trash' }));
  const panel = await screen.findByRole('region', { name: 'Trash' });
  await waitFor(() => expect(panel).toHaveTextContent('Spring sale'));
  expect(panel).toHaveTextContent('When subject contains invoice · Then priority ↑ High');
  expect(panel).toHaveTextContent('Deleted by Ana Lima');
  expect(panel).toHaveTextContent('29 days left');
  await act(async () => { fireEvent.click(within(panel).getByRole('button', { name: /Restore Spring sale/ })); });
  expect(h.onRestore).toHaveBeenCalledWith(gone.id);
});

import { act, cleanup, fireEvent, render, screen, waitFor, within } from '@testing-library/react';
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
  return { id: `00000000-0000-4000-8000-${String(n).padStart(12, '0')}`, name: `Rule ${n}`, enabled: true, position: n, match: 'all', trigger: 'arrival', wait: null, active_since: null,
    conditions: [{ field: 'subject', value: 'invoice' }], actions: { assignee: null, tags: [], priority: 'high', status: null },
    matched_count: 0, last_matched_at: null, last_error: null, last_error_at: null, warnings: [], created_at: '2026-11-01T00:00:00Z', updated_at: '2026-11-01T00:00:00Z',
    deleted_at: null, purges_at: null, deleted_by: null, ...change };
}

// The status line of a group (On arrival first).
const statusLine = (group = 0) => document.querySelectorAll<HTMLElement>('.rules-group p[tabindex="-1"]')[group]!;
const groupOf = (name: 'On arrival' | 'After a wait') => screen.getByRole('region', { name });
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

test('no rules: each group says what it is for and has its own first step; the head links the docs and has no New rule', () => {
  render(<RulesSection rules={[]} canEdit agents={[]} tags={[]} timezone="UTC" {...handlers()} />);
  expect(document.querySelector('.rules-head')).toHaveTextContent('No rules yet · Learn more');
  expect(screen.getByRole('link', { name: 'Learn more' })).toHaveAttribute('href', 'https://colliedesk.com/docs/rules');
  expect(screen.queryByRole('button', { name: 'New rule' })).toBeNull();
  expect(groupOf('On arrival')).toHaveTextContent('Assign, tag or prioritize new mail by sender or words.');
  expect(within(groupOf('On arrival')).getByRole('button', { name: 'New rule on arrival' })).toBeEnabled();
  expect(groupOf('After a wait')).toHaveTextContent('Escalate a conversation that waited too long.');
  expect(within(groupOf('After a wait')).getByRole('button', { name: 'New rule after a wait' })).toBeEnabled();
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
  // The empty group's own button is locked too, for the same reason.
  expect(within(groupOf('After a wait')).getByRole('button', { name: 'New rule after a wait' })).toBeDisabled();
  expect(screen.getAllByRole('button', { name: 'Why New rule is locked' })).toHaveLength(2);
});

test('a new rule is checked before it is sent, then added at the end with Move to top', async () => {
  const first = rule({ name: 'First', position: 1 });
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
  expect(h.onCreate).toHaveBeenCalledWith({ trigger: 'arrival', waitState: 'waiting_on_team', waitHours: '24', name: 'Refunds → Ana', match: 'any', conditions: [{ field: 'subject', value: 'refund' }, { field: 'from_domain', value: 'globex.com' }],
    assigneeId: ana.id, tagIds: [billingTag.id], priority: '', status: '' });
  rerender(<RulesSection rules={[first, added]} canEdit agents={[ana]} tags={[billingTag]} timezone="UTC" {...h} />);
  expect(screen.queryByRole('dialog')).toBeNull();
  expect(statusLine()).toHaveTextContent('Added as rule 2 of 2 on arrival. A rule above it is checked first.');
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
  const first = rule({ name: 'First', position: 1 });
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
  expect(statusLine()).toHaveTextContent('“Second” is back as rule 2 on arrival.');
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
  expect(panel).toHaveTextContent('On arrival · When subject contains invoice · Then priority ↑ High');
  expect(panel).toHaveTextContent('Deleted by Ana Lima');
  expect(panel).toHaveTextContent('29 days left');
  await act(async () => { fireEvent.click(within(panel).getByRole('button', { name: /Restore Spring sale/ })); });
  expect(h.onRestore).toHaveBeenCalledWith(gone.id);
});

// Rules after a wait (#867).
const waitRule = (change: Partial<ArrivalRule> = {}) => rule({ trigger: 'time', wait: { state: 'waiting_on_team', hours: 24 }, active_since: '2026-11-01T00:00:00Z', conditions: [], ...change });

test('two groups, each in its own order: positions are one order for both kinds, so a move takes the neighbour’s place in the group', async () => {
  const billing = rule({ name: 'Billing', position: 1 });
  const escalate = waitRule({ name: 'Escalate', position: 2, actions: { assignee: { ...ana, active: true }, tags: [], priority: 'urgent', status: null }, matched_count: 7, last_matched_at: '2026-12-02T09:15:00Z' });
  const vip = rule({ name: 'VIP', position: 3 });
  const nudge = waitRule({ name: 'Nudge', position: 4, wait: { state: 'pending', hours: 72 }, conditions: [{ field: 'from_domain', value: 'acme.com' }], active_since: '2026-12-01T14:15:00Z',
    actions: { assignee: null, tags: [], priority: null, status: 'open' } });
  const sweep = waitRule({ name: 'Sweep', position: 5, enabled: false, wait: { state: 'open_unassigned', hours: 4 } });
  const h = handlers();
  h.onUpdate.mockImplementation(async (changed: ArrivalRule) => changed);
  render(<RulesSection rules={[billing, escalate, vip, nudge, sweep]} canEdit agents={[ana]} tags={[]} timezone="UTC" now={now} {...h} />);
  expect(screen.getByText('5 rules · 1 off')).toBeInTheDocument();
  const arrival = within(groupOf('On arrival')).getAllByRole('listitem');
  const time = within(groupOf('After a wait')).getAllByRole('listitem');
  expect(arrival.map((row) => row.querySelector('.rule-name')?.textContent)).toEqual(['1. Billing', '2. VIP']);
  expect(time.map((row) => row.querySelector('.rule-name')?.textContent)).toEqual(['1. Escalate', '2. Nudge', '3. Sweep']);
  expect(groupOf('On arrival')).toHaveTextContent('Checked in order as a conversation opens. First match wins.');
  expect(groupOf('After a wait')).toHaveTextContent('Acts once per wait. Response targets only warn.');
  expect(time[0]).toHaveTextContent('After 24 h waiting on the team');
  expect(time[0]).toHaveTextContent(/Then assign Ana Lima, priority\s↑\sUrgent/);
  expect(time[0]).toHaveTextContent(/Acted on 7 conversations in 30 days · last 9:15/);
  expect(time[1]).toHaveTextContent('After 72 h in Pending, and from anyone at acme.com');
  // Turned on Dec 1, 2:15 PM with 72 hours: it cannot act before Dec 4.
  expect(time[1]).toHaveTextContent(/Acts from Dec 4.* at the earliest/);
  expect(time[2]).toHaveTextContent('After 4 h open and unassigned');
  expect(time[2]).toHaveTextContent('Off: waiting conversations are left as they are');
  // The arrows stop at the edge of the group.
  expect(within(time[0]!).queryByRole('button', { name: 'Move Escalate up' })).toBeNull();
  await act(async () => { fireEvent.click(within(time[0]!).getByRole('button', { name: 'Move Escalate down' })); });
  expect(h.onUpdate).toHaveBeenLastCalledWith(escalate, { position: 4 });
  await act(async () => { fireEvent.click(within(arrival[1]!).getByRole('button', { name: 'Move VIP up' })); });
  expect(h.onUpdate).toHaveBeenLastCalledWith(vip, { position: 1 });
  // Move to top is the top of its own group.
  fireEvent.click(screen.getByRole('button', { name: 'Actions for Sweep' }));
  await act(async () => { fireEvent.click(screen.getByRole('menuitem', { name: 'Move to top' })); });
  expect(h.onUpdate).toHaveBeenLastCalledWith(sweep, { position: 2 });
  expect(statusLine(1)).toHaveTextContent('Moved “Sweep” to the top of After a wait.');
  expect(statusLine(0)).toHaveTextContent('');
});

test('New rule after a wait opens the form on that kind, waiting on the team for 24 hours, with no condition; added, it says when it can first act', async () => {
  const billing = rule({ name: 'Billing', position: 1 });
  const h = handlers();
  const added = waitRule({ name: 'Escalate', position: 2, active_since: '2026-12-02T12:00:00Z', actions: { assignee: { ...ana, active: true }, tags: [], priority: 'urgent', status: null } });
  h.onCreate.mockResolvedValue(added);
  const { rerender } = render(<RulesSection rules={[billing]} canEdit agents={[ana]} tags={[]} timezone="UTC" now={now} {...h} />);
  fireEvent.click(within(groupOf('After a wait')).getByRole('button', { name: 'New rule after a wait' }));
  const sheet = screen.getByRole('dialog', { name: 'New rule' });
  expect(within(sheet).getByRole('radio', { name: 'After a wait' })).toBeChecked();
  expect(sheet).toHaveTextContent('Acts on a conversation that waited too long.');
  expect(within(sheet).getByLabelText('A conversation is')).toHaveValue('waiting_on_team');
  expect(within(sheet).getByLabelText('For more than, hours')).toHaveValue('24');
  expect(within(sheet).queryByLabelText('Condition 1: what to check')).toBeNull();
  expect(within(sheet).queryByRole('radio', { name: 'any' })).toBeNull();
  expect(sheet).toHaveTextContent('Added at the end of After a wait');
  await waitFor(() => expect(within(sheet).getByLabelText('Name')).toHaveFocus());
  fireEvent.change(within(sheet).getByLabelText('Name'), { target: { value: 'Escalate' } });
  fireEvent.change(within(sheet).getByLabelText('Assign to'), { target: { value: ana.id } });
  fireEvent.change(within(sheet).getByLabelText('Priority'), { target: { value: 'urgent' } });
  await act(async () => { fireEvent.click(within(sheet).getByRole('button', { name: 'Add rule' })); });
  expect(h.onCreate).toHaveBeenCalledWith({ trigger: 'time', waitState: 'waiting_on_team', waitHours: '24', name: 'Escalate', match: 'all', conditions: [],
    assigneeId: ana.id, tagIds: [], priority: 'urgent', status: '' });
  rerender(<RulesSection rules={[billing, added]} canEdit agents={[ana]} tags={[]} timezone="UTC" now={now} {...h} />);
  expect(statusLine(1)).toHaveTextContent(/^Added as rule 1 of 1 after a wait\. It acts from (Dec 3, )?12:00( PM)? at the earliest\.$/);
  expect(within(statusLine(1)).queryByRole('button', { name: 'Move to top' })).toBeNull();
});

test('New rule in the head opens on Runs (On arrival), its checked option focused', async () => {
  render(<RulesSection rules={[rule({ name: 'Billing' })]} canEdit agents={[]} tags={[]} timezone="UTC" {...handlers()} />);
  fireEvent.click(screen.getByRole('button', { name: 'New rule' }));
  const sheet = screen.getByRole('dialog', { name: 'New rule' });
  await waitFor(() => expect(within(sheet).getByRole('radio', { name: 'On arrival' })).toHaveFocus());
  expect(within(sheet).getByRole('radio', { name: 'On arrival' })).toBeChecked();
});

test('turning a rule after a wait on says when it can first act; the trash says the kind of each rule; read only, a group says it has none', async () => {
  const off = waitRule({ name: 'Escalate', enabled: false, position: 1 });
  const h = handlers();
  h.onUpdate.mockResolvedValue({ ...off, enabled: true, active_since: '2026-12-02T12:00:00Z' });
  h.loadTrash.mockResolvedValue([waitRule({ name: 'Old wait', deleted_at: '2026-11-30T14:20:00Z', purges_at: '2026-12-30T14:20:00Z' })]);
  render(<RulesSection rules={[off]} canEdit agents={[]} tags={[]} timezone="UTC" now={now} {...h} />);
  await act(async () => { fireEvent.click(screen.getByRole('switch', { name: 'Run Escalate' })); });
  expect(statusLine(1)).toHaveTextContent(/^“Escalate” is on\. It acts from .+ at the earliest\.$/);
  fireEvent.click(screen.getByRole('button', { name: 'Trash' }));
  const panel = await screen.findByRole('region', { name: 'Trash' });
  await waitFor(() => expect(panel).toHaveTextContent('After a wait · After 24 h waiting on the team · Then priority ↑ High'));
  cleanup();
  render(<RulesSection rules={[off]} canEdit={false} agents={[]} tags={[]} timezone="UTC" now={now} {...handlers()} />);
  expect(groupOf('On arrival')).toHaveTextContent('No rules on arrival.');
  expect(within(groupOf('On arrival')).queryByRole('button', { name: /New rule/ })).toBeNull();
  fireEvent.click(screen.getByRole('button', { name: 'Escalate' }));
  const view = screen.getByRole('dialog', { name: 'Escalate' });
  expect(view).toHaveTextContent('RunsAfter a wait');
  expect(view).toHaveTextContent('WhenAfter 24 h waiting on the team');
  expect(view).toHaveTextContent('Off · rule 1 of 1 after a wait · acted on 0 conversations in 30 days');
});

test('a rule after a wait restored while off says it is back and nothing about when it acts: its count starts when it is turned on', async () => {
  const sweep = waitRule({ name: 'Sweep', position: 1, enabled: false, active_since: '2026-11-01T00:00:00Z' });
  const h = handlers();
  h.onDelete.mockResolvedValue({ ...sweep, deleted_at: now.toISOString() });
  h.onRestore.mockResolvedValue(sweep);
  const { rerender } = render(<RulesSection rules={[sweep]} canEdit agents={[]} tags={[]} timezone="UTC" now={now} {...h} />);
  fireEvent.click(screen.getByRole('button', { name: 'Actions for Sweep' }));
  await act(async () => { fireEvent.click(screen.getByRole('menuitem', { name: 'Move to trash' })); });
  rerender(<RulesSection rules={[]} canEdit agents={[]} tags={[]} timezone="UTC" now={now} {...h} />);
  await act(async () => { fireEvent.click(within(statusLine(1)).getByRole('button', { name: 'Undo' })); });
  expect(statusLine(1)).toHaveTextContent('“Sweep” is back as rule 1 after a wait.');
  expect(statusLine(1)).not.toHaveTextContent('acts from');
});

test('a rule that puts in a group says so first, and warns when the group is archived', () => {
  const invoices = rule({ name: 'Invoices', actions: { assignee: null, tags: [], priority: 'high', status: null, group: { id: ana.id, name: 'Billing', archived: false } } });
  const old = rule({ name: 'Region', actions: { assignee: null, tags: [], priority: null, status: null, group: { id: ana.id, name: 'Old region', archived: true } }, warnings: ['group_archived'] });
  render(<RulesSection rules={[invoices, old]} canEdit agents={[ana]} tags={[]} timezone="UTC" now={now} {...handlers()} />);
  const rows = within(screen.getByRole('list')).getAllByRole('listitem');
  expect(rows[0]).toHaveTextContent(/Then put in Billing, priority\s↑\sHigh/);
  expect(rows[1]).toHaveTextContent('Old region is archived: put in group is skipped');
});

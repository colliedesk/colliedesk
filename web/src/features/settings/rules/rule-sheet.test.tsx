import { act, fireEvent, render, screen, within } from '@testing-library/react';
import { expect, test, vi } from 'vitest';
import { InvalidRequestError } from '../../../api/client';
import type { ArrivalRule } from '../../../api/arrival-rules';
import { inputOf, RuleEditor } from './rule-sheet';
import type { RuleDraft } from './rule-sheet';

// The editor of a rule after a wait (#867): Runs, the wait, conditions that are optional, and what it sends.
const ana = { id: '55555555-5555-4555-8555-555555555555', name: 'Ana Lima' };
const waiting: ArrivalRule = {
  id: '00000000-0000-4000-8000-000000000001', name: 'Escalate', enabled: true, position: 2, match: 'all', trigger: 'time', wait: { state: 'open_unassigned', hours: 4 },
  active_since: '2026-12-01T00:00:00Z', conditions: [{ field: 'subject', value: 'refund' }], actions: { assignee: null, tags: [], priority: 'high', status: null },
  matched_count: 0, last_matched_at: null, last_error: null, last_error_at: null, warnings: [], created_at: '2026-11-01T00:00:00Z', updated_at: '2026-11-01T00:00:00Z',
  deleted_at: null, purges_at: null, deleted_by: null,
};
const editor = (props: Partial<Parameters<typeof RuleEditor>[0]> = {}) => {
  const onSave = vi.fn(async (_draft: RuleDraft) => undefined);
  render(<RuleEditor agents={[ana]} tags={[]} onSave={onSave} onClose={vi.fn()} onReload={vi.fn(async () => undefined)} {...props} />);
  return { onSave, sheet: screen.getByRole('dialog') };
};

test('switching a new rule to After a wait keeps what was typed: Sent to and a tenth condition stay, marked on the field at fault; any becomes all', () => {
  const { sheet } = editor();
  const form = within(sheet);
  fireEvent.change(form.getByLabelText('Condition 1: what to check'), { target: { value: 'to' } });
  fireEvent.change(form.getByLabelText('Condition 1: value'), { target: { value: 'partners@acme.com' } });
  for (let n = 2; n <= 10; n += 1) {
    fireEvent.click(form.getByRole('button', { name: 'Add condition' }));
    fireEvent.change(form.getByLabelText(`Condition ${n}: value`), { target: { value: `keyword ${n}` } });
  }
  fireEvent.click(form.getByRole('radio', { name: 'any' }));
  fireEvent.click(form.getByRole('radio', { name: 'After a wait' }));
  expect(form.getByLabelText('Condition 1: what to check')).toHaveAttribute('aria-invalid', 'true');
  expect(form.getByLabelText('Condition 1: value')).not.toHaveAttribute('aria-invalid');
  expect(form.getByLabelText('Condition 1: what to check')).toHaveAccessibleDescription('A rule after a wait cannot use Sent to. Pick another check or remove it.');
  expect(form.getByLabelText('Condition 10: value')).toHaveAccessibleDescription('A rule after a wait has at most 9 conditions. Remove one.');
  expect(sheet).toHaveTextContent('Every condition must match on a rule after a wait.');
  expect(form.getByLabelText('Condition 1: value')).toHaveValue('partners@acme.com');
  expect(form.queryByRole('radio', { name: 'any' })).toBeNull();
  // A condition without Sent to cannot pick it on a rule after a wait.
  expect(within(form.getByLabelText('Condition 2: what to check')).queryByRole('option', { name: 'Sent to' })).toBeNull();
  // Back to On arrival: nothing lost, nothing marked.
  fireEvent.click(form.getByRole('radio', { name: 'On arrival' }));
  expect(form.getByLabelText('Condition 1: what to check')).not.toHaveAttribute('aria-invalid');
  expect(form.getAllByRole('textbox', { name: /Condition \d+: value/ })).toHaveLength(10);
  expect(form.getByRole('radio', { name: 'any' })).toBeChecked();
  expect(sheet).not.toHaveTextContent('Every condition must match on a rule after a wait.');
});

test('an untouched empty condition goes when switching to After a wait and comes back when switching back; the last condition can be removed', () => {
  const { sheet } = editor();
  const form = within(sheet);
  fireEvent.click(form.getByRole('radio', { name: 'After a wait' }));
  expect(form.queryByLabelText('Condition 1: value')).toBeNull();
  expect(form.getByRole('group', { name: /Only when every condition matches \(optional\)/ })).toBeInTheDocument();
  fireEvent.click(form.getByRole('button', { name: 'Add condition' }));
  fireEvent.click(form.getByRole('button', { name: 'Remove condition 1' }));
  expect(form.queryByLabelText('Condition 1: value')).toBeNull();
  expect(form.getByRole('button', { name: 'Add condition' })).toHaveFocus();
  fireEvent.click(form.getByRole('radio', { name: 'On arrival' }));
  expect(form.getByLabelText('Condition 1: value')).toHaveValue('');
});

test('the hours are checked: empty, not whole, out of 1 to 8760; then the rule is sent with its wait and match all', async () => {
  const { sheet, onSave } = editor({ trigger: 'time', preset: true });
  const form = within(sheet);
  const hours = form.getByLabelText('For more than, hours');
  fireEvent.change(form.getByLabelText('Name'), { target: { value: 'Escalate' } });
  fireEvent.change(form.getByLabelText('Priority'), { target: { value: 'urgent' } });
  fireEvent.change(hours, { target: { value: '' } });
  await act(async () => { fireEvent.click(form.getByRole('button', { name: 'Add rule' })); });
  expect(hours).toHaveAttribute('aria-invalid', 'true');
  expect(hours).toHaveAccessibleDescription('Enter the hours to wait, from 1 to 8760.');
  expect(sheet).toHaveTextContent('Fix the problem marked below, then save.');
  for (const value of ['2.5', '0', '8761']) {
    fireEvent.change(hours, { target: { value } });
    expect(hours).toHaveAccessibleDescription('Enter whole hours, from 1 to 8760 (a year).');
  }
  fireEvent.change(hours, { target: { value: '8760' } });
  fireEvent.change(form.getByLabelText('A conversation is'), { target: { value: 'pending' } });
  await act(async () => { fireEvent.click(form.getByRole('button', { name: 'Add rule' })); });
  expect(onSave).toHaveBeenCalledTimes(1);
  const draft = onSave.mock.calls[0]![0];
  expect(inputOf(draft)).toEqual({ name: 'Escalate', enabled: true, trigger: 'time', wait: { state: 'pending', hours: 8760 }, match: 'all', conditions: [],
    actions: { assignee_id: null, tag_ids: [], priority: 'urgent', status: null } });
});

test('an arrival rule sends no wait', () => {
  const draft: RuleDraft = { trigger: 'arrival', waitState: 'pending', waitHours: '5', name: 'VIP', match: 'any', conditions: [{ field: 'to', value: 'a@b.co' }],
    assigneeId: '', tagIds: [], priority: 'high', status: '' };
  expect(inputOf(draft)).toEqual({ name: 'VIP', enabled: true, trigger: 'arrival', match: 'any', conditions: [{ field: 'to', value: 'a@b.co' }],
    actions: { assignee_id: null, tag_ids: [], priority: 'high', status: null } });
});

test('editing, Runs is words and a lock, not a control; the server’s refusals go beside the wait and the condition’s check', async () => {
  const onSave = vi.fn(async (_draft: RuleDraft) => undefined);
  onSave.mockRejectedValueOnce(new InvalidRequestError('Fix the fields.', { code: 'validation_failed',
    fields: { 'wait.hours': 'Use 1 to 8760 hours.', 'wait.state': 'Pick a state.', 'conditions.0.field': 'Sent to cannot be used here.', match: 'A rule after a wait matches every condition.' } }));
  render(<RuleEditor rule={waiting} agents={[ana]} tags={[]} onSave={onSave} onClose={vi.fn()} onReload={vi.fn(async () => undefined)} />);
  const sheet = within(screen.getByRole('dialog', { name: 'Edit rule' }));
  expect(sheet.queryByRole('radio', { name: 'After a wait' })).toBeNull();
  expect(screen.getByRole('dialog')).toHaveTextContent('RunsAfter a wait');
  expect(sheet.getByRole('button', { name: 'Why Runs is locked' })).toBeInTheDocument();
  expect(sheet.getByLabelText('A conversation is')).toHaveValue('open_unassigned');
  expect(sheet.getByLabelText('For more than, hours')).toHaveValue('4');
  await act(async () => { fireEvent.click(sheet.getByRole('button', { name: 'Save rule' })); });
  expect(sheet.getByLabelText('For more than, hours')).toHaveAccessibleDescription('Use 1 to 8760 hours.');
  expect(sheet.getByLabelText('A conversation is')).toHaveAccessibleDescription('Pick a state.');
  expect(sheet.getByLabelText('Condition 1: what to check')).toHaveAccessibleDescription('Sent to cannot be used here.');
  expect(sheet.getByText('A rule after a wait matches every condition.')).toBeInTheDocument();
  expect(sheet.getByText('Fix the 4 problems marked below, then save.')).toBeInTheDocument();
  // A change to the hours takes away what the server said about them.
  fireEvent.change(sheet.getByLabelText('For more than, hours'), { target: { value: '6' } });
  expect(sheet.getByLabelText('For more than, hours')).not.toHaveAttribute('aria-invalid');
});

// Put in group (#442): before Assign to, offered where the workspace has groups.
const billing = { id: '00000000-0000-4000-8000-000000000101', name: 'Billing', archived_at: null };
const region = { id: '00000000-0000-4000-8000-000000000102', name: 'Old region', archived_at: '2026-12-01T00:00:00Z' };

test('a rule puts a conversation in a group, listed before Assign to, and no group asks nothing', async () => {
  const { sheet, onSave } = editor({ groups: [billing, region], preset: true });
  const form = within(sheet);
  const group = form.getByRole('combobox', { name: 'Put in group' });
  expect(within(group).getAllByRole('option').map((option) => option.textContent)).toEqual(['Don’t change', 'Billing']);
  expect(group.compareDocumentPosition(form.getByRole('combobox', { name: 'Assign to' })) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy();
  expect(form.getByRole('button', { name: 'About Put in group' })).toHaveAccessibleDescription('An open or pending conversation whose assignee is not in the group becomes unassigned, unless this rule also assigns it.');
  fireEvent.change(form.getByLabelText('Name'), { target: { value: 'Invoices' } });
  fireEvent.change(form.getByLabelText('Condition 1: value'), { target: { value: 'invoice' } });
  fireEvent.change(group, { target: { value: billing.id } });
  await act(async () => { fireEvent.click(form.getByRole('button', { name: 'Add rule' })); });
  expect(inputOf(onSave.mock.calls[0]![0]).actions).toEqual({ assignee_id: null, tag_ids: [], priority: null, status: null, group_id: billing.id });
});

test('a rule keeps an archived group chosen, says it is skipped, and can drop it', async () => {
  const rule = { ...waiting, actions: { ...waiting.actions, group: { id: region.id, name: 'Old region', archived: true } } };
  const { sheet, onSave } = editor({ rule, groups: [billing, region] });
  const form = within(sheet);
  const group = form.getByRole('combobox', { name: 'Put in group' });
  expect(group).toHaveValue(region.id);
  expect(within(group).getByRole('option', { name: 'Old region (archived)' })).toBeInTheDocument();
  expect(sheet).toHaveTextContent('Old region is archived. Pick another group, or Don’t change.');
  fireEvent.change(group, { target: { value: '' } });
  await act(async () => { fireEvent.click(form.getByRole('button', { name: 'Save rule' })); });
  expect(inputOf(onSave.mock.calls[0]![0]).actions).toMatchObject({ group_id: null });
});

test('a workspace with no group has no Put in group', () => {
  const { sheet } = editor({ groups: [] });
  expect(within(sheet).queryByRole('combobox', { name: 'Put in group' })).toBeNull();
});

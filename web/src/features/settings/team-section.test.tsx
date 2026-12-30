import { fireEvent, render as renderPlain, screen, waitFor, within } from '@testing-library/react';
import { useState } from 'react';
import type { ReactElement } from 'react';
import { expect, test, vi } from 'vitest';
import { InvalidRequestError } from '../../api/client';
import type { Role, TeamMember } from '../../api/schemas';
import { permissionsOf, roleOf, rolesOf } from '../../test-roles';
import { settingsMessages } from './settings-messages';
import { SettingsEditsProvider } from './settings-edits';
import { TeamSection } from './team-section';

// A rename is saved by the page's Save, which the provider draws.
const render = (ui: ReactElement) => renderPlain(ui, { wrapper: SettingsEditsProvider });

const member = (overrides: Partial<TeamMember> & Pick<TeamMember, 'id' | 'email'>): TeamMember => ({
  first_name: '', last_name: '', display_name: '', roles: rolesOf('agent'), manageable: true, timezone_override: null, public_name: null, deactivated_at: null, last_active_at: null, open_conversations: 0, ...overrides,
});
const admin = member({ id: '11111111-1111-4111-8111-111111111111', email: 'admin@example.com', display_name: 'Ada Admin', roles: rolesOf('admin'), last_active_at: '2026-10-15T09:30:00Z' });
const ann = member({ id: '22222222-2222-4222-8222-222222222222', email: 'ann@example.com', open_conversations: 2 });
const bob = member({ id: '33333333-3333-4333-8333-333333333333', email: 'bob@example.com', display_name: 'Bob Builder' });
const cy = member({ id: '44444444-4444-4444-8444-444444444444', email: 'cy@example.com', deactivated_at: '2026-10-10T00:00:00Z', last_active_at: '2026-10-09T08:00:00Z' });

const row = (text: string) => screen.getByText(text).closest('article') as HTMLElement;
// A member's actions are in the row's "⋯" menu: open it, then choose.
const openMenu = (who: string) => fireEvent.click(screen.getByRole('button', { name: `Actions for ${who}` }));

// A help tip is an ⓘ button that explains; it is not a control, so only the buttons that act are counted.
const actions = (buttons: HTMLElement[]) => buttons.filter((button) => !button.classList.contains('help-tip-button'));
test('lists every member with role, state and last activity', () => {
  render(<TeamSection members={[admin, ann, bob, cy]} currentAgentId={admin.id} canManage={false} timezone="UTC" />);
  const team = screen.getByRole('region', { name: 'Team' });
  expect(within(team).getAllByRole('article')).toHaveLength(4);
  expect(row('Ada Admin')).toHaveTextContent('admin@example.com');
  expect(row('Ada Admin')).toHaveTextContent('Admin');
  expect(row('Ada Admin')).toHaveTextContent('Active');
  expect(row('Ada Admin')).toHaveTextContent('Oct 15');
  expect(row('ann@example.com')).toHaveTextContent('Never signed in');
  expect(row('cy@example.com')).toHaveTextContent('Deactivated');
});

test('an agent sees the team read-only', () => {
  render(<TeamSection members={[admin, ann, cy]} currentAgentId={ann.id} canManage={false} timezone="UTC" />);
  expect(screen.queryByRole('combobox')).not.toBeInTheDocument();
  expect(actions(screen.queryAllByRole('button'))).toEqual([]);
});

const adminRole = roleOf(rolesOf('admin')[0], permissionsOf('admin'));
const agentRole = roleOf(rolesOf('agent')[0], permissionsOf('agent'));
const editor = roleOf({ id: '99999999-9999-4999-8999-999999999999', name: 'Editor', system: null }, ['kb_articles:read', 'workspace:export'], { tokens: [{ id: 't1', label: 'Claude on laptop', owner: 'ann@example.com', owner_id: '22222222-2222-4222-8222-222222222222' }] });

// A token may follow a role its person does not hold, while their roles cover it: an admin's token that
// follows Agent keeps working when Admin becomes Agent, and stops when the new roles leave part of it out.
test('a token following a role its person covers stops only when the new roles no longer cover it', () => {
  const agentWithToken = { ...agentRole, tokens: [{ id: 't2', label: 'Ops bot', owner: 'admin@example.com', owner_id: admin.id }] };
  const other = member({ id: '55555555-5555-4555-8555-555555555555', email: 'eve@example.com', roles: rolesOf('admin') });
  render(<TeamSection members={[admin, other]} currentAgentId={other.id} canManage roles={[adminRole, agentWithToken, editor]} myPermissions={permissionsOf('admin')} timezone="UTC" onSetRoles={vi.fn()} />);
  openMenu('Ada Admin'); fireEvent.click(screen.getByRole('menuitem', { name: 'Change roles: Ada Admin' }));
  const group = screen.getByRole('group', { name: 'Roles of Ada Admin' });
  fireEvent.click(within(group).getByRole('checkbox', { name: /Agent/ }));
  fireEvent.click(within(group).getByRole('checkbox', { name: /Admin/ }));
  expect(group).not.toHaveTextContent('Ops bot');
  expect(within(group).getByRole('button', { name: 'Apply' })).toBeEnabled();
  fireEvent.click(within(group).getByRole('checkbox', { name: /Editor/ }));
  fireEvent.click(within(group).getByRole('checkbox', { name: /Agent/ }));
  expect(group).toHaveTextContent('Ops bot');
  expect(within(group).getByRole('button', { name: 'Remove and stop 1 token' })).toBeEnabled();
});

test('changing roles changes nothing until Apply is pressed, then sets the whole list', async () => {
  const onSetRoles = vi.fn().mockResolvedValue(undefined);
  render(<TeamSection members={[admin, ann]} currentAgentId={admin.id} canManage roles={[adminRole, agentRole, editor]} myPermissions={permissionsOf('admin')} timezone="UTC" onSetRoles={onSetRoles} />);
  openMenu('ann@example.com'); fireEvent.click(screen.getByRole('menuitem', { name: 'Change roles: ann@example.com' }));
  const group = screen.getByRole('group', { name: 'Roles of ann@example.com' });
  fireEvent.click(within(group).getByRole('checkbox', { name: /Editor/ }));
  expect(onSetRoles).not.toHaveBeenCalled();
  fireEvent.click(within(group).getByRole('button', { name: 'Apply' }));
  await vi.waitFor(() => expect(onSetRoles).toHaveBeenCalledWith(ann.id, [agentRole.id, editor.id]));
});

test('taking a role a token follows says which tokens stop, and nobody is left without a role', () => {
  // The token is matched by its owner's id, not the name, which a rename or a namesake changes.
  const holder = { ...ann, display_name: 'Ann', roles: [...rolesOf('agent'), { id: editor.id, name: 'Editor', system: null }] };
  render(<TeamSection members={[admin, holder]} currentAgentId={admin.id} canManage roles={[adminRole, agentRole, editor]} myPermissions={permissionsOf('admin')} timezone="UTC" onSetRoles={vi.fn()} />);
  openMenu('Ann'); fireEvent.click(screen.getByRole('menuitem', { name: 'Change roles: Ann' }));
  const group = screen.getByRole('group', { name: 'Roles of Ann' });
  fireEvent.click(within(group).getByRole('checkbox', { name: /Editor/ }));
  expect(group).toHaveTextContent('Claude on laptop');
  expect(within(group).getByRole('button', { name: 'Remove and stop 1 token' })).toBeEnabled();
  fireEvent.click(within(group).getByRole('checkbox', { name: /Agent/ }));
  expect(within(group).getByRole('button', { name: 'Remove and stop 1 token' })).toBeDisabled();
  expect(group).toHaveTextContent('Everyone needs at least one role.');
});

test('a member who holds more than you has no actions menu', () => {
  render(<TeamSection members={[{ ...admin, manageable: false }, ann]} currentAgentId={ann.id} canManage roles={[agentRole]} myPermissions={permissionsOf('agent')} timezone="UTC" />);
  expect(screen.queryByRole('button', { name: 'Actions for Ada Admin' })).not.toBeInTheDocument();
  openMenu('ann@example.com');
  expect(screen.getByRole('menuitem', { name: 'Change roles: ann@example.com' })).toBeInTheDocument();
});

test('deactivating asks first, shows the open work and moves it to Unassigned by default', () => {
  const onDeactivate = vi.fn();
  render(<TeamSection members={[admin, ann, bob, cy]} currentAgentId={admin.id} canManage timezone="UTC" onDeactivate={onDeactivate} />);
  openMenu('ann@example.com'); fireEvent.click(screen.getByRole('menuitem', { name: 'Deactivate ann@example.com' }));
  expect(onDeactivate).not.toHaveBeenCalled();

  const confirm = screen.getByRole('group', { name: 'Deactivate ann@example.com?' });
  expect(confirm).toHaveTextContent('2 open or pending conversations are assigned to them');
  expect(confirm).toHaveTextContent('Invites they sent that nobody has used yet stop working.');
  expect(within(confirm).getByRole('radio', { name: 'Move them to Unassigned' })).toBeChecked();
  fireEvent.click(within(confirm).getByRole('button', { name: 'Yes, deactivate' }));
  expect(onDeactivate).toHaveBeenCalledWith(ann.id, null);
});

test('open work can go to another active agent, never to a deactivated one or to the same person', () => {
  const onDeactivate = vi.fn();
  render(<TeamSection members={[admin, ann, bob, cy]} currentAgentId={admin.id} canManage timezone="UTC" onDeactivate={onDeactivate} />);
  openMenu('ann@example.com'); fireEvent.click(screen.getByRole('menuitem', { name: 'Deactivate ann@example.com' }));
  const confirm = screen.getByRole('group', { name: 'Deactivate ann@example.com?' });
  fireEvent.click(within(confirm).getByRole('radio', { name: 'Assign them to another agent' }));
  const target = within(confirm).getByRole('combobox', { name: 'Assign to' });
  expect(within(target).getAllByRole('option').map((option) => option.textContent)).toEqual(['Ada Admin', 'Bob Builder']);
  fireEvent.change(target, { target: { value: bob.id } });
  fireEvent.click(within(confirm).getByRole('button', { name: 'Yes, deactivate' }));
  expect(onDeactivate).toHaveBeenCalledWith(ann.id, bob.id);
});

test('cancel closes the question without changing anything', () => {
  const onDeactivate = vi.fn();
  render(<TeamSection members={[admin, ann]} currentAgentId={admin.id} canManage timezone="UTC" onDeactivate={onDeactivate} />);
  openMenu('ann@example.com'); fireEvent.click(screen.getByRole('menuitem', { name: 'Deactivate ann@example.com' }));
  fireEvent.click(screen.getByRole('button', { name: 'Cancel' }));
  expect(screen.queryByRole('group')).not.toBeInTheDocument();
  expect(onDeactivate).not.toHaveBeenCalled();
});

test('someone with no open work gets a plain confirmation and nothing to move', () => {
  const onDeactivate = vi.fn();
  render(<TeamSection members={[admin, bob]} currentAgentId={admin.id} canManage timezone="UTC" onDeactivate={onDeactivate} />);
  openMenu('Bob Builder'); fireEvent.click(screen.getByRole('menuitem', { name: 'Deactivate Bob Builder' }));
  const confirm = screen.getByRole('group', { name: 'Deactivate Bob Builder?' });
  expect(confirm).toHaveTextContent('No open or pending conversations are assigned to them');
  expect(within(confirm).queryByRole('radio')).not.toBeInTheDocument();
  fireEvent.click(within(confirm).getByRole('button', { name: 'Yes, deactivate' }));
  expect(onDeactivate).toHaveBeenCalledWith(bob.id, null);
});

test('deactivating yourself warns that you will be signed out', () => {
  // A second admin exists: the last active admin is never offered Deactivate.
  render(<TeamSection members={[admin, { ...ann, roles: rolesOf('admin') }]} currentAgentId={admin.id} canManage timezone="UTC" />);
  openMenu('Ada Admin'); fireEvent.click(screen.getByRole('menuitem', { name: 'Deactivate Ada Admin' }));
  expect(screen.getByRole('group', { name: 'Deactivate Ada Admin?' })).toHaveTextContent('You will be signed out');
});

test('a deactivated agent can be reactivated or renamed, and cannot be deactivated again', () => {
  const onReactivate = vi.fn();
  render(<TeamSection members={[admin, cy]} currentAgentId={admin.id} canManage timezone="UTC" onReactivate={onReactivate} />);
  const line = row('cy@example.com');
  fireEvent.click(within(line).getByRole('button', { name: 'Actions for cy@example.com' }));
  expect(screen.getAllByRole('menuitem').map((item) => item.textContent)).toEqual(['Rename', 'Reactivate']);
  fireEvent.click(within(line).getByRole('menuitem', { name: 'Reactivate cy@example.com' }));
  expect(onReactivate).toHaveBeenCalledWith(cy.id);
});

test('shows why a change was refused', () => {
  render(<TeamSection members={[admin]} currentAgentId={admin.id} canManage timezone="UTC" error="A workspace needs at least one active admin." />);
  expect(screen.getByRole('alert')).toHaveTextContent('at least one active admin');
});

test('the question is visible text and keyboard focus moves into it', () => {
  render(<TeamSection members={[admin, ann]} currentAgentId={admin.id} canManage timezone="UTC" />);
  openMenu('ann@example.com'); fireEvent.click(screen.getByRole('menuitem', { name: 'Deactivate ann@example.com' }));
  expect(screen.getByText('Deactivate ann@example.com?')).toBeVisible();
  expect(screen.getByRole('group', { name: 'Deactivate ann@example.com?' })).toHaveFocus();
});

test('cancel gives focus back to the actions menu button of the same row', () => {
  render(<TeamSection members={[admin, ann]} currentAgentId={admin.id} canManage timezone="UTC" />);
  openMenu('ann@example.com'); fireEvent.click(screen.getByRole('menuitem', { name: 'Deactivate ann@example.com' }));
  fireEvent.click(screen.getByRole('button', { name: 'Cancel' }));
  expect(screen.getByRole('button', { name: 'Actions for ann@example.com' })).toHaveFocus();
});

test('confirming leaves focus on the row, not on the page body', () => {
  render(<TeamSection members={[admin, ann]} currentAgentId={admin.id} canManage timezone="UTC" onDeactivate={vi.fn()} />);
  openMenu('ann@example.com'); fireEvent.click(screen.getByRole('menuitem', { name: 'Deactivate ann@example.com' }));
  fireEvent.click(screen.getByRole('button', { name: 'Yes, deactivate' }));
  expect(row('ann@example.com')).toHaveFocus();
});

test('the only active admin cannot deactivate or demote themself; with a second admin they can', () => {
  const props = { currentAgentId: admin.id, canManage: true, roles: [adminRole, agentRole], myPermissions: permissionsOf('admin'), timezone: 'UTC' };
  const { rerender } = render(<TeamSection members={[admin, ann]} {...props} />);
  openMenu('Ada Admin');
  expect(screen.queryByRole('menuitem', { name: 'Deactivate Ada Admin' })).not.toBeInTheDocument();
  fireEvent.keyDown(screen.getByRole('menu'), { key: 'Escape' });
  openMenu('ann@example.com');
  expect(screen.getByRole('menuitem', { name: 'Deactivate ann@example.com' })).toBeInTheDocument();
  fireEvent.keyDown(screen.getByRole('menu'), { key: 'Escape' });
  openMenu('Ada Admin'); fireEvent.click(screen.getByRole('menuitem', { name: 'Change roles: Ada Admin' }));
  const adminBox = screen.getByRole('checkbox', { name: /Admin/ });
  expect(adminBox).toHaveAttribute('aria-disabled', 'true');
  expect(adminBox).toHaveAccessibleDescription(settingsMessages.teamLastAdmin);
  fireEvent.click(adminBox);
  expect(adminBox).toBeChecked();
  fireEvent.click(screen.getByRole('button', { name: 'Cancel' }));
  rerender(<TeamSection members={[admin, { ...ann, roles: rolesOf('admin') }]} {...props} />);
  openMenu('Ada Admin');
  expect(screen.getByRole('menuitem', { name: 'Deactivate Ada Admin' })).toBeInTheDocument();
  fireEvent.click(screen.getByRole('menuitem', { name: 'Change roles: Ada Admin' }));
  expect(screen.getByRole('checkbox', { name: /Admin/ })).not.toHaveAttribute('aria-disabled');
});

test('why the last admin keeps Admin sits in the tip of its lock, not in a visible line', () => {
  render(<TeamSection members={[admin, ann]} currentAgentId={admin.id} canManage roles={[adminRole, agentRole]} myPermissions={permissionsOf('admin')} timezone="UTC" />);
  openMenu('Ada Admin'); fireEvent.click(screen.getByRole('menuitem', { name: 'Change roles: Ada Admin' }));
  expect(screen.queryByText(settingsMessages.teamLastAdmin)).not.toBeVisible();
  const lock = screen.getByRole('button', { name: 'Why Admin is locked' });
  expect(lock).toHaveAccessibleDescription(settingsMessages.teamLastAdmin);
  fireEvent.click(lock);
  expect(screen.getByRole('tooltip')).toHaveTextContent(settingsMessages.teamLastAdmin);
});

test('Escape on the lock tip closes the tip only: Change roles stays open with its picks', () => {
  render(<TeamSection members={[admin, ann]} currentAgentId={admin.id} canManage roles={[adminRole, agentRole]} myPermissions={permissionsOf('admin')} timezone="UTC" />);
  openMenu('Ada Admin'); fireEvent.click(screen.getByRole('menuitem', { name: 'Change roles: Ada Admin' }));
  const agent = screen.getByRole('checkbox', { name: /Agent/ });
  fireEvent.click(agent);
  expect(agent).toBeChecked();
  fireEvent.pointerEnter(screen.getByRole('button', { name: 'Why Admin is locked' }), { pointerType: 'mouse' });
  expect(screen.getByRole('tooltip')).toHaveTextContent(settingsMessages.teamLastAdmin);
  fireEvent.keyDown(agent, { key: 'Escape' });
  expect(screen.queryByRole('tooltip')).not.toBeInTheDocument();
  expect(screen.getByRole('group', { name: /Roles of/ })).toBeInTheDocument();
  expect(screen.getByRole('checkbox', { name: /Agent/ })).toBeChecked();
});

test('an admin renames a member from their row, and saving an empty name clears it', async () => {
  const onRename = vi.fn();
  render(<TeamSection members={[admin, ann, bob]} currentAgentId={admin.id} canManage timezone="UTC" onRename={onRename} />);
  openMenu('Bob Builder'); fireEvent.click(within(row('Bob Builder')).getByRole('menuitem', { name: 'Rename Bob Builder' }));
  const input = screen.getByRole('textbox', { name: 'Display name of Bob Builder' });
  expect(input).toHaveValue('Bob Builder');
  expect(screen.getByRole('textbox', { name: 'First name of Bob Builder' })).toHaveFocus();
  fireEvent.change(input, { target: { value: '  Robert  ' } });
  fireEvent.click(screen.getByRole('button', { name: 'Save' }));
  expect(onRename).toHaveBeenLastCalledWith(bob.id, { display_name: 'Robert' });
  // The form closes once the server has taken the name.
  await waitFor(() => expect(screen.queryByRole('textbox', { name: 'Display name of Bob Builder' })).not.toBeInTheDocument());

  openMenu('Bob Builder'); fireEvent.click(screen.getByRole('menuitem', { name: 'Rename Bob Builder' }));
  fireEvent.change(screen.getByRole('textbox', { name: 'Display name of Bob Builder' }), { target: { value: '' } });
  // The bar says Saving… until the first save is answered.
  fireEvent.click(await screen.findByRole('button', { name: 'Save' }));
  expect(onRename).toHaveBeenLastCalledWith(bob.id, { display_name: '' });
});

test('a member without a name is renamed from an empty field that shows the email, and cancel changes nothing', () => {
  const onRename = vi.fn();
  render(<TeamSection members={[admin, ann]} currentAgentId={admin.id} canManage timezone="UTC" onRename={onRename} />);
  openMenu('ann@example.com'); fireEvent.click(screen.getByRole('menuitem', { name: 'Rename ann@example.com' }));
  const input = screen.getByRole('textbox', { name: 'Display name of ann@example.com' });
  expect(input).toHaveValue('');
  expect(input).toHaveAttribute('placeholder', 'ann@example.com');
  expect(input).toHaveAttribute('maxLength', '80');
  fireEvent.click(screen.getByRole('button', { name: 'Cancel' }));
  expect(screen.queryByRole('textbox')).not.toBeInTheDocument();
  expect(screen.getByRole('button', { name: 'Actions for ann@example.com' })).toHaveFocus();
  expect(onRename).not.toHaveBeenCalled();
});


test('the rename form holds the display name and the public name, each with a visible label, and Save sends what changed', async () => {
  const onRename = vi.fn();
  const jane = member({ id: '55555555-5555-4555-8555-555555555555', email: 'jane@example.com', display_name: 'Jane Doe', public_name: 'Jane from Acme' });
  render(<TeamSection members={[admin, jane]} currentAgentId={admin.id} canManage timezone="UTC" onRename={onRename} />);
  openMenu('Jane Doe'); fireEvent.click(screen.getByRole('menuitem', { name: 'Rename Jane Doe' }));
  const form = screen.getByRole('group', { name: 'Rename Jane Doe' });
  const display = within(form).getByLabelText('Display name', { exact: false, selector: 'input' });
  expect(display).toBe(within(form).getByRole('textbox', { name: 'Display name of Jane Doe' }));
  const publicName = within(form).getByRole('textbox', { name: 'Public name of Jane Doe' });
  expect(within(form).getByText('Public name', { selector: 'label' })).toHaveAttribute('for', publicName.id);
  expect(within(form).getByText('Display name', { selector: 'label' })).toHaveAttribute('for', display.id);
  expect(publicName).toHaveValue('Jane from Acme');
  expect(publicName).toHaveAttribute('placeholder', 'Jane Doe');
  expect(publicName).toHaveAttribute('maxLength', '80');
  expect(publicName).toHaveAccessibleDescription('Customers see this on articles they wrote.');
  fireEvent.change(publicName, { target: { value: '  Jane D. ' } });
  // The bar names one change for both fields: they are one draft.
  expect(screen.getByRole('region', { name: 'Unsaved changes' })).toHaveTextContent('Rename Jane Doe');
  fireEvent.click(screen.getByRole('button', { name: 'Save' }));
  expect(onRename).toHaveBeenLastCalledWith(jane.id, { public_name: 'Jane D.' });
  expect(onRename).toHaveBeenCalledTimes(1);
  await waitFor(() => expect(screen.queryByRole('group', { name: 'Rename Jane Doe' })).not.toBeInTheDocument());
});

const sma = member({ id: '66666666-6666-4666-8666-666666666666', email: 'sam@example.com', first_name: 'Sma', last_name: 'Okafor', display_name: 'Sma Okafor' });
const renameSma = (person: TeamMember, onRename = vi.fn()) => {
  render(<TeamSection members={[admin, person]} currentAgentId={admin.id} canManage timezone="UTC" onRename={onRename} />);
  const shown = person.display_name || person.email;
  openMenu(shown); fireEvent.click(screen.getByRole('menuitem', { name: `Rename ${shown}` }));
  const box = (label: string) => screen.getByRole('textbox', { name: `${label} of ${shown}` });
  return { onRename, box, type: (label: string, value: string) => fireEvent.change(box(label), { target: { value } }), save: () => fireEvent.click(screen.getByRole('button', { name: 'Save' })) };
};

test('an admin corrects a first name once: the display name that reads as first and last name follows it', async () => {
  const { onRename, box, type, save } = renameSma(sma);
  expect(box('First name')).toHaveFocus();
  expect(box('First name')).toHaveValue('Sma');
  expect(box('First name')).toHaveAccessibleDescription('Your team sees this in lists');
  expect(box('Last name')).toHaveValue('Okafor');
  expect(box('Last name')).toHaveAccessibleDescription('Optional');
  expect(box('Display name')).toHaveAccessibleDescription('Their full name, as customers see it');
  type('First name', 'Sam');
  expect(box('Display name')).toHaveValue('Sam Okafor');
  expect(box('Public name')).toHaveAttribute('placeholder', 'Sam Okafor');
  type('Last name', ' ');
  expect(box('Display name')).toHaveValue('Sam');
  type('Last name', 'Okafor ');
  save();
  expect(onRename).toHaveBeenLastCalledWith(sma.id, { first_name: 'Sam', last_name: 'Okafor', display_name: 'Sam Okafor' });
  await waitFor(() => expect(screen.queryByRole('group', { name: 'Rename Sma Okafor' })).not.toBeInTheDocument());
});

test('a display name written another way stays when the first name changes, and one typed by hand is not overwritten', () => {
  const { box, type } = renameSma({ ...sma, first_name: 'Logn', last_name: 'Phạm', display_name: 'Phạm Long' });
  type('First name', 'Long');
  expect(box('Display name')).toHaveValue('Phạm Long');
  type('Display name', 'Long P.');
  type('Last name', 'Pham');
  expect(box('Display name')).toHaveValue('Long P.');
});

test('a member without any name gets a display name from the first name typed, and the first name may stay empty', () => {
  const { box, type } = renameSma({ ...sma, first_name: '', last_name: '', display_name: '' });
  type('First name', 'Sam');
  expect(box('Display name')).toHaveValue('Sam');
  type('First name', '');
  expect(box('Display name')).toHaveValue('');
  expect(box('Display name')).toHaveAttribute('placeholder', 'sam@example.com');
});

test('Enter in any name saves them all, but not the Enter that ends a word of an input method', () => {
  const { onRename, box, type } = renameSma(sma);
  type('First name', 'Sam');
  fireEvent.keyDown(box('First name'), { key: 'Enter', isComposing: true });
  // Safari ends the word first: the key arrives with isComposing false and key code 229.
  fireEvent.keyDown(box('First name'), { key: 'Enter', keyCode: 229 });
  expect(onRename).not.toHaveBeenCalled();
  fireEvent.keyDown(box('First name'), { key: 'Enter' });
  expect(onRename).toHaveBeenLastCalledWith(sma.id, { first_name: 'Sam', display_name: 'Sam Okafor' });
});

test('saving one name leaves the names the teammate set meanwhile, and the form shows them', () => {
  const onRename = vi.fn();
  const team = (person: TeamMember) => <TeamSection members={[admin, person]} currentAgentId={admin.id} canManage timezone="UTC" onRename={onRename} />;
  const nameless = { ...sma, first_name: '', last_name: '', display_name: '' };
  const { rerender } = render(team(nameless));
  openMenu('sam@example.com'); fireEvent.click(screen.getByRole('menuitem', { name: 'Rename sam@example.com' }));
  fireEvent.change(screen.getByRole('textbox', { name: 'Public name of sam@example.com' }), { target: { value: 'Sam O.' } });
  // Sam answers "What is your name?" before the admin saves, and the team list loads again.
  rerender(team({ ...nameless, first_name: 'Sam', last_name: 'Okafor', display_name: 'Sam Okafor' }));
  expect(screen.getByRole('textbox', { name: 'First name of Sam Okafor' })).toHaveValue('Sam');
  fireEvent.click(screen.getByRole('button', { name: 'Save' }));
  expect(onRename).toHaveBeenLastCalledWith(sma.id, { public_name: 'Sam O.' });
});

test.each([
  ['gives themself a full name', { first_name: '', last_name: '', display_name: '' }, { first_name: 'Samuel', last_name: 'Okafor', display_name: 'Samuel Okafor' }, 'Sam Okafor', { first_name: 'Sam', display_name: 'Sam Okafor' }],
  ['picks another display name', {}, { display_name: 'Sammy O.' }, 'Sammy O.', { first_name: 'Sam' }],
])('a first name typed while the teammate %s keeps what the teammate set', (_, before, meanwhile, shown, sent) => {
  const onRename = vi.fn();
  const team = (person: TeamMember) => <TeamSection members={[admin, person]} currentAgentId={admin.id} canManage timezone="UTC" onRename={onRename} />;
  const person = { ...sma, ...before };
  const { rerender } = render(team(person));
  openMenu(person.display_name || person.email); fireEvent.click(screen.getByRole('menuitem', { name: /^Rename / }));
  fireEvent.change(screen.getByRole('textbox', { name: /^First name of / }), { target: { value: 'Sam' } });
  rerender(team({ ...person, ...meanwhile }));
  expect(screen.getByRole('textbox', { name: /^Display name of / })).toHaveValue(shown);
  fireEvent.click(screen.getByRole('button', { name: 'Save' }));
  expect(onRename).toHaveBeenLastCalledWith(sma.id, sent);
});

test('a display name that follows can be cleared by hand and stays cleared', () => {
  const { onRename, box, type, save } = renameSma({ ...sma, first_name: '', last_name: '', display_name: '' });
  type('First name', 'Sam');
  type('Display name', '');
  expect(box('Display name')).toHaveValue('');
  save();
  expect(onRename).toHaveBeenLastCalledWith(sma.id, { first_name: 'Sam', display_name: '' });
});

test('a name typed back to what it was is no change', () => {
  const { box, type } = renameSma(sma);
  type('First name', 'Sam');
  type('First name', 'Sam ');
  expect(box('First name')).toHaveValue('Sam ');
  expect(screen.getByRole('region', { name: 'Unsaved changes' })).toBeInTheDocument();
  type('First name', 'Sma');
  expect(box('Display name')).toHaveValue('Sma Okafor');
  expect(screen.queryByRole('region', { name: 'Unsaved changes' })).not.toBeInTheDocument();
});

test('a cleared display name says it becomes the first and last name again', () => {
  const { box, type } = renameSma({ ...sma, display_name: 'Sammy' });
  type('Display name', '');
  expect(box('Display name')).toHaveAttribute('placeholder', 'Sma Okafor');
});

test('the public name placeholder follows the display name being typed, never an email, and says when no name would show', () => {
  render(<TeamSection members={[admin, ann]} currentAgentId={admin.id} canManage timezone="UTC" onRename={vi.fn()} />);
  openMenu('ann@example.com'); fireEvent.click(screen.getByRole('menuitem', { name: 'Rename ann@example.com' }));
  const publicName = screen.getByRole('textbox', { name: 'Public name of ann@example.com' });
  expect(publicName).toHaveAttribute('placeholder', '');
  expect(publicName).toHaveAccessibleDescription('No name shows on their articles until one is set.');
  fireEvent.change(screen.getByRole('textbox', { name: 'Display name of ann@example.com' }), { target: { value: 'ann@example.com' } });
  expect(publicName).toHaveAttribute('placeholder', '');
  fireEvent.change(screen.getByRole('textbox', { name: 'Display name of ann@example.com' }), { target: { value: 'Ann' } });
  expect(publicName).toHaveAttribute('placeholder', 'Ann');
  expect(publicName).toHaveAccessibleDescription('Customers see this on articles they wrote.');
  fireEvent.change(publicName, { target: { value: 'ann@example.com' } });
  expect(publicName).toHaveAttribute('aria-invalid', 'true');
  expect(publicName).toHaveAccessibleDescription('A public name is shown to customers; write a name, not an email address.');
});

test('Escape in the public name cancels both fields and gives focus back to the menu button', () => {
  const onRename = vi.fn();
  render(<TeamSection members={[admin, bob]} currentAgentId={admin.id} canManage timezone="UTC" onRename={onRename} />);
  openMenu('Bob Builder'); fireEvent.click(screen.getByRole('menuitem', { name: 'Rename Bob Builder' }));
  fireEvent.change(screen.getByRole('textbox', { name: 'Display name of Bob Builder' }), { target: { value: 'Robert' } });
  const publicName = screen.getByRole('textbox', { name: 'Public name of Bob Builder' });
  fireEvent.change(publicName, { target: { value: 'Rob' } });
  fireEvent.keyDown(publicName, { key: 'Escape' });
  expect(screen.queryByRole('textbox')).not.toBeInTheDocument();
  expect(screen.queryByRole('region', { name: 'Unsaved changes' })).not.toBeInTheDocument();
  expect(screen.getByRole('button', { name: 'Actions for Bob Builder' })).toHaveFocus();
  expect(onRename).not.toHaveBeenCalled();
});

test('a rename the server refuses keeps the form open with what was typed and the server\'s words', async () => {
  const onRename = vi.fn().mockRejectedValue(new InvalidRequestError('That name is taken.'));
  render(<TeamSection members={[admin, ann, bob]} currentAgentId={admin.id} canManage timezone="UTC" onRename={onRename} />);
  openMenu('Bob Builder'); fireEvent.click(within(row('Bob Builder')).getByRole('menuitem', { name: 'Rename Bob Builder' }));
  fireEvent.change(screen.getByRole('textbox', { name: 'Display name of Bob Builder' }), { target: { value: 'Robert' } });
  fireEvent.click(screen.getByRole('button', { name: 'Save' }));
  expect(await screen.findByText('That name is taken.')).toBeInTheDocument();
  expect(screen.getByRole('textbox', { name: 'Display name of Bob Builder' })).toHaveValue('Robert');
  expect(screen.getByRole('region', { name: 'Unsaved changes' })).toHaveTextContent('Rename Bob Builder');
});

test('a rename being typed survives the team list leaving the page (another tab) and coming back open', () => {
  function Tabs() {
    const [shown, setShown] = useState(true);
    return <><button type="button" onClick={() => setShown(!shown)}>Toggle</button>{shown && <TeamSection members={[admin, ann, bob]} currentAgentId={admin.id} canManage timezone="UTC" onRename={vi.fn()} />}</>;
  }
  render(<Tabs />);
  openMenu('Bob Builder'); fireEvent.click(within(row('Bob Builder')).getByRole('menuitem', { name: 'Rename Bob Builder' }));
  fireEvent.change(screen.getByRole('textbox', { name: 'Display name of Bob Builder' }), { target: { value: 'Robert' } });
  fireEvent.click(screen.getByRole('button', { name: 'Toggle' }));
  expect(screen.getByRole('region', { name: 'Unsaved changes' })).toHaveTextContent('Rename Bob Builder');
  fireEvent.click(screen.getByRole('button', { name: 'Toggle' }));
  expect(screen.getByRole('textbox', { name: 'Display name of Bob Builder' })).toHaveValue('Robert');
});

test('opening another row\'s rename or a deactivation while a name is typed asks first; declining keeps the typed name', () => {
  const confirm = vi.spyOn(window, 'confirm').mockReturnValueOnce(false).mockReturnValueOnce(false).mockReturnValueOnce(true);
  render(<TeamSection members={[admin, ann, bob]} currentAgentId={admin.id} canManage timezone="UTC" onRename={vi.fn()} onDeactivate={vi.fn()} />);
  openMenu('Bob Builder'); fireEvent.click(within(row('Bob Builder')).getByRole('menuitem', { name: 'Rename Bob Builder' }));
  fireEvent.change(screen.getByRole('textbox', { name: 'Display name of Bob Builder' }), { target: { value: 'Robert' } });
  openMenu('ann@example.com'); fireEvent.click(screen.getByRole('menuitem', { name: 'Rename ann@example.com' }));
  openMenu('ann@example.com'); fireEvent.click(screen.getByRole('menuitem', { name: 'Deactivate ann@example.com' }));
  expect(confirm).toHaveBeenCalledTimes(2);
  expect(screen.getByRole('textbox', { name: 'Display name of Bob Builder' })).toHaveValue('Robert');
  openMenu('ann@example.com'); fireEvent.click(screen.getByRole('menuitem', { name: 'Rename ann@example.com' }));
  expect(confirm).toHaveBeenCalledTimes(3);
  expect(screen.queryByRole('textbox', { name: 'Display name of Bob Builder' })).not.toBeInTheDocument();
  expect(screen.getByRole('textbox', { name: 'Display name of ann@example.com' })).toBeInTheDocument();
  expect(screen.queryByRole('region', { name: 'Unsaved changes' })).not.toBeInTheDocument();
});


test('a rename the server refuses says why on the bar while the team list is not shown', async () => {
  const onRename = vi.fn().mockRejectedValue(new InvalidRequestError('That name is taken.'));
  function Tabs() {
    const [shown, setShown] = useState(true);
    return <><button type="button" onClick={() => setShown(!shown)}>Toggle</button>{shown && <TeamSection members={[admin, ann, bob]} currentAgentId={admin.id} canManage timezone="UTC" onRename={onRename} />}</>;
  }
  render(<Tabs />);
  openMenu('Bob Builder'); fireEvent.click(within(row('Bob Builder')).getByRole('menuitem', { name: 'Rename Bob Builder' }));
  fireEvent.change(screen.getByRole('textbox', { name: 'Display name of Bob Builder' }), { target: { value: 'Robert' } });
  fireEvent.click(screen.getByRole('button', { name: 'Toggle' }));
  fireEvent.click(screen.getByRole('button', { name: 'Save' }));
  expect(await within(screen.getByRole('region', { name: 'Unsaved changes' })).findByText('Rename Bob Builder: That name is taken.')).toBeInTheDocument();
});

test('a rename typed for a member the person can no longer manage does not open a form, and its draft goes', async () => {
  function Page({ members }: { members: TeamMember[] }) {
    return <TeamSection members={members} currentAgentId={admin.id} canManage timezone="UTC" onRename={vi.fn()} />;
  }
  const view = render(<Page members={[admin, ann, bob]} />);
  openMenu('Bob Builder'); fireEvent.click(within(row('Bob Builder')).getByRole('menuitem', { name: 'Rename Bob Builder' }));
  fireEvent.change(screen.getByRole('textbox', { name: 'Display name of Bob Builder' }), { target: { value: 'Robert' } });
  view.rerender(<Page members={[admin, ann, { ...bob, manageable: false }]} />);
  await waitFor(() => expect(screen.queryByRole('region', { name: 'Unsaved changes' })).not.toBeInTheDocument());
  expect(screen.queryByRole('textbox', { name: 'Display name of Bob Builder' })).not.toBeInTheDocument();
});

test('a member row has one actions button and no inline Change roles, Rename or Deactivate buttons', () => {
  render(<TeamSection members={[admin, ann, cy]} currentAgentId={admin.id} canManage roles={[adminRole, agentRole]} myPermissions={permissionsOf('admin')} timezone="UTC" />);
  expect(screen.getAllByRole('button', { name: /^Actions for / })).toHaveLength(3);
  expect(screen.queryByRole('button', { name: /^(Change roles|Rename|Deactivate|Reactivate)/ })).not.toBeInTheDocument();
  openMenu('ann@example.com');
  expect(screen.getAllByRole('menuitem').map((item) => item.textContent)).toEqual(['Change roles', 'Rename', 'Deactivate']);
});

test('Escape in the actions menu closes it and the focus returns to its button', () => {
  render(<TeamSection members={[admin, ann]} currentAgentId={admin.id} canManage roles={[adminRole, agentRole]} myPermissions={permissionsOf('admin')} timezone="UTC" />);
  openMenu('ann@example.com');
  fireEvent.keyDown(screen.getByRole('menu'), { key: 'Escape' });
  expect(screen.queryByRole('menu')).not.toBeInTheDocument();
  expect(screen.getByRole('button', { name: 'Actions for ann@example.com' })).toHaveFocus();
});

test('reactivating says so and leaves the focus on the row\'s actions button', () => {
  const onReactivate = vi.fn();
  render(<TeamSection members={[admin, cy]} currentAgentId={admin.id} canManage timezone="UTC" onReactivate={onReactivate} />);
  openMenu('cy@example.com');
  fireEvent.click(screen.getByRole('menuitem', { name: 'Reactivate cy@example.com' }));
  expect(onReactivate).toHaveBeenCalledWith(cy.id);
  expect(screen.getByRole('button', { name: 'Actions for cy@example.com' })).toHaveFocus();
  expect(screen.getByRole('status')).toHaveTextContent('cy@example.com is active again.');
});

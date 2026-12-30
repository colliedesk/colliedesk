import { act, fireEvent, render, screen, within } from '@testing-library/react';
import { expect, test, vi } from 'vitest';
import type { Conversation } from '../../api/schemas';
import { permissionsOf, rolesOf } from '../../test-roles';
import { DetailsPanel } from './details-panel';
import { PermissionsContext } from '../../lib/permissions-context';

const active = { id: '22222222-2222-4222-8222-222222222222', email: 'ann@example.com', first_name: '', last_name: '', display_name: 'Ann', roles: rolesOf('agent'), manageable: true, timezone_override: null, public_name: null, deactivated_at: null, last_active_at: null, open_conversations: 0 };
const gone = { ...active, id: '33333333-3333-4333-8333-333333333333', email: 'cy@example.com', display_name: 'Cy', deactivated_at: '2026-10-10T00:00:00Z' };
// The signed-in agent.
const tom = { ...active, id: '66666666-6666-4666-8666-666666666666', email: 'tom@example.com', display_name: 'Tom' };
const conversation = (assignee_id: string | null) => ({ latest_reply_number: 0, help_center: null,
  id: '44444444-4444-4444-8444-444444444444', contact_id: '55555555-5555-4555-8555-555555555555', contact_name: 'Mai Linh', subject: 'Help', status: 'resolved', priority: 'normal',
  assignee_id, channel: 'email', origin: null, created_at: '2026-10-14T00:00:00Z', updated_at: '2026-10-14T00:00:00Z', tags: [],
}) as Conversation;

const options = (name: string) => within(screen.getByRole('combobox', { name })).getAllByRole('option').map((option) => option.textContent);

test('the assignee picker offers active agents only', () => {
  render(<DetailsPanel conversation={conversation(null)} agents={[active, gone]} tags={[]} />);
  expect(options('Assignee')).toEqual(['Ann', 'Unassigned']);
});

test('the assignee picker lists Me first, then teammates, then Unassigned', () => {
  const onUpdate = vi.fn();
  render(<DetailsPanel conversation={conversation(null)} agents={[active, tom]} currentAgentId={tom.id} tags={[]} onUpdate={onUpdate} />);
  expect(options('Assignee')).toEqual(['Me', 'Ann', 'Unassigned']);
  fireEvent.change(screen.getByRole('combobox', { name: 'Assignee' }), { target: { value: tom.id } });
  expect(onUpdate).toHaveBeenCalledWith('44444444-4444-4444-8444-444444444444', { assignee_id: tom.id });
});

test('priority runs from Urgent to Low, in the order of the Filter menu', () => {
  render(<DetailsPanel conversation={conversation(null)} agents={[active]} tags={[]} />);
  expect(options('Priority')).toEqual(['Urgent', 'High', 'Normal', 'Low']);
});

test('a conversation kept by a deactivated agent still names them', () => {
  render(<DetailsPanel conversation={conversation(gone.id)} agents={[active, gone]} tags={[]} />);
  const picker = screen.getByRole('combobox', { name: 'Assignee' });
  expect(picker).toHaveValue(gone.id);
  expect(within(picker).getByRole('option', { name: 'Cy (deactivated)' })).toBeInTheDocument();
});

test('the details narrow the list to the conversation\'s customer', () => {
  const onShow = vi.fn();
  render(<DetailsPanel conversation={conversation(null)} agents={[active]} tags={[]} onShowContactConversations={onShow} />);
  fireEvent.click(screen.getByRole('button', { name: 'All conversations of Mai Linh' }));
  expect(onShow).toHaveBeenCalledWith('55555555-5555-4555-8555-555555555555');
});

test('the details name the customer\'s organization and narrow the list to it; a customer without one shows none', () => {
  const onShow = vi.fn();
  const { rerender } = render(<DetailsPanel conversation={{ ...conversation(null), contact_organization: 'Cửa hàng B' }} agents={[active]} tags={[]} onShowOrganizationConversations={onShow} />);
  expect(screen.getByText('Company')).toBeInTheDocument();
  fireEvent.click(screen.getByRole('button', { name: 'Cửa hàng B' }));
  expect(onShow).toHaveBeenCalledWith('Cửa hàng B');
  rerender(<DetailsPanel conversation={conversation(null)} agents={[active]} tags={[]} onShowOrganizationConversations={onShow} />);
  expect(screen.queryByText('Company')).not.toBeInTheDocument();
});

test('targets list each clock in full, read only, with the business time left or late; an admin can edit them', () => {
  vi.useFakeTimers({ shouldAdvanceTime: true });
  vi.setSystemTime(new Date('2026-11-02T05:30:00Z'));
  try {
    const clock = { state: 'running', due_at: null, warn_at: null, met_at: null, breached_at: null, due_soon: false, overdue: false, business_minutes_left: null };
    const sla = { state: 'overdue', first_response: { ...clock, due_at: '2026-11-02T04:10:00Z', breached_at: '2026-11-02T04:10:00Z', overdue: true, business_minutes_left: -80 }, resolution: null };
    const withTargets = { ...conversation(null), sla } as unknown as Conversation;
    render(<DetailsPanel conversation={withTargets} agents={[]} tags={[]} timezone="UTC" canManage />);
    const targets = screen.getByRole('region', { name: 'Targets' });
    expect(targets).toHaveTextContent('First reply');
    expect(targets).toHaveTextContent('Overdue since 4:10 AM');
    expect(targets).toHaveTextContent('1 h 20 min of business time late');
    expect(targets).toHaveTextContent('No target');
    expect(within(targets).getByRole('link', { name: 'Edit targets' })).toHaveAttribute('href', '/settings/targets');
  } finally {
    vi.useRealTimers();
  }
});

test('a conversation without targets shows no Targets section', () => {
  render(<DetailsPanel conversation={{ ...conversation(null), sla: null } as unknown as Conversation} agents={[]} tags={[]} timezone="UTC" />);
  expect(screen.queryByRole('region', { name: 'Targets' })).toBeNull();
});

const zaloRef = { id: '12121212-1212-4212-8212-121212121212', type: 'zalo', name: 'Bếp Mây OA', enabled: true, deleted: false, replies_via: null };
test('on a chat that tells, Status is a menu: Tell the customer first, ticked, and unticked the status is set quietly', () => {
  const onUpdate = vi.fn();
  const chat = { ...conversation(null), channel_ref: zaloRef, status_notices: ['resolved', 'closed', 'open'] } as Conversation;
  render(<DetailsPanel conversation={{ ...chat, status: 'pending' }} agents={[]} tags={[]} onUpdate={onUpdate} />);
  expect(screen.queryByRole('combobox', { name: 'Status' })).not.toBeInTheDocument();
  const summary = screen.getByText('Pending', { selector: '.status-pick summary *' }).closest('summary') as HTMLElement;
  expect(summary).toHaveAccessibleName('Status Pending');
  const menu = within(screen.getByRole('group', { name: 'Status' }));
  const tell = menu.getByRole('checkbox', { name: 'Tell the customer' });
  expect(tell).toBeChecked();
  expect(menu.getByText('Bếp Mây OA tells Resolved, Closed and Reopened.')).toBeInTheDocument();
  expect(tell.compareDocumentPosition(menu.getByRole('button', { name: 'Resolved' })) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy();
  expect(menu.queryByRole('button', { name: 'Pending' })).not.toBeInTheDocument();
  fireEvent.click(menu.getByRole('button', { name: 'Resolved' }));
  expect(onUpdate).toHaveBeenLastCalledWith(chat.id, { status: 'resolved' });
  fireEvent.click(tell);
  expect(menu.getByText('Unticked: the status you pick now is set quietly.')).toBeInTheDocument();
  fireEvent.click(menu.getByRole('button', { name: 'Closed' }));
  expect(onUpdate).toHaveBeenLastCalledWith(chat.id, { status: 'closed', notify: false });
});

test('the menu says which statuses stay quiet, and ticks Tell the customer again each time it opens', () => {
  const chat = { ...conversation(null), status: 'open', channel_ref: zaloRef, status_notices: ['resolved'] } as Conversation;
  render(<DetailsPanel conversation={chat} agents={[]} tags={[]} onUpdate={vi.fn()} />);
  const menu = within(screen.getByRole('group', { name: 'Status' }));
  expect(menu.getByText('Bếp Mây OA tells Resolved; Pending and Closed stay quiet.')).toBeInTheDocument();
  fireEvent.click(menu.getByRole('checkbox', { name: 'Tell the customer' }));
  const details = document.querySelector('.status-pick') as HTMLDetailsElement;
  details.open = true;
  fireEvent(details, new Event('toggle'));
  expect(menu.getByRole('checkbox', { name: 'Tell the customer' })).toBeChecked();
});

test('Status is a menu for email too: arrow keys change nothing, a chosen status sends one change, and asks nothing about telling', () => {
  const onUpdate = vi.fn();
  render(<DetailsPanel conversation={{ ...conversation(null), status: 'open' }} agents={[]} tags={[]} onUpdate={onUpdate} />);
  expect(screen.queryByRole('combobox', { name: 'Status' })).not.toBeInTheDocument();
  const summary = screen.getByText('Open', { selector: '.status-pick summary *' }).closest('summary') as HTMLElement;
  expect(summary).toHaveAccessibleName('Status Open');
  for (const key of ['ArrowDown', 'ArrowDown', 'ArrowUp', 'ArrowDown']) fireEvent.keyDown(summary, { key });
  expect(onUpdate).not.toHaveBeenCalled();
  const menu = within(screen.getByRole('group', { name: 'Status' }));
  expect(menu.queryByRole('checkbox', { name: 'Tell the customer' })).not.toBeInTheDocument();
  fireEvent.click(menu.getByRole('button', { name: 'Resolved' }));
  expect(onUpdate).toHaveBeenCalledTimes(1);
  expect(onUpdate).toHaveBeenCalledWith(conversation(null).id, { status: 'resolved' });
});

test('every chat conversation has the Status menu: notices unknown, none for the other statuses, or no channel known', () => {
  const cases: [Partial<Conversation>, string][] = [
    [{ channel_ref: zaloRef }, 'Bếp Mây OA may tell the customer the status you pick.'],
    [{ channel_ref: zaloRef, status_notices: [] }, 'Bếp Mây OA has no words for these statuses: they are set quietly.'],
    [{ status_notices: ['open'] }, 'The channel tells Reopened; Pending and Closed stay quiet.'],
  ];
  for (const [change, words] of cases) {
    const { unmount } = render(<DetailsPanel conversation={{ ...conversation(null), ...change }} agents={[]} tags={[]} onUpdate={vi.fn()} />);
    expect(screen.queryByRole('combobox', { name: 'Status' })).not.toBeInTheDocument();
    expect(within(screen.getByRole('group', { name: 'Status' })).getByText(words)).toBeInTheDocument();
    unmount();
  }
});

test('a chat the server says tells nothing (its channel off, or no words) asks nothing about telling', () => {
  render(<DetailsPanel conversation={{ ...conversation(null), channel_ref: { ...zaloRef, enabled: false }, may_tell_customer: false }} agents={[]} tags={[]} onUpdate={vi.fn()} />);
  expect(within(screen.getByRole('group', { name: 'Status' })).queryByRole('checkbox', { name: 'Tell the customer' })).not.toBeInTheDocument();
});

// A role that reads neither the team nor the tag list still sees the conversation's own tags and can assign
// it to itself; it is offered no list it could not load and no tag it could not create.
test('without the team and the tag list, the details show the conversation\'s tags and offer Me and Unassigned', () => {
  const held = ['conversations:read', 'conversations:update', 'messages:read'];
  const tagged = { ...conversation(active.id), tags: [{ id: '77777777-7777-4777-8777-777777777777', name: 'Billing' }] } as Conversation;
  render(<PermissionsContext.Provider value={held}><DetailsPanel conversation={tagged} agents={[]} tags={[]} currentAgentId={tom.id} /></PermissionsContext.Provider>);
  expect(screen.getByText('Billing')).toBeInTheDocument();
  expect(screen.queryByRole('checkbox', { name: 'Billing' })).not.toBeInTheDocument();
  expect(screen.queryByRole('textbox', { name: 'New tag name' })).not.toBeInTheDocument();
  expect(screen.queryByText('No tags yet.')).not.toBeInTheDocument();
  expect(options('Assignee')).toEqual(['Me', 'Another teammate', 'Unassigned']);
});

const billing = { id: '88888888-8888-4888-8888-888888888888', name: 'billing', color: '#64748b' };
const refund = { id: '99999999-9999-4999-8999-999999999999', name: 'refund', color: '#64748b' };

test('Tags is one row that names the tags; its menu ticks, unticks and creates one, and stays open meanwhile', () => {
  const onAddTag = vi.fn();
  const onRemoveTag = vi.fn();
  const onCreateTag = vi.fn();
  const tagged = { ...conversation(null), tags: [billing] } as Conversation;
  render(<DetailsPanel conversation={tagged} agents={[]} tags={[billing, refund]} onAddTag={onAddTag} onRemoveTag={onRemoveTag} onCreateTag={onCreateTag} />);
  const summary = screen.getByText('billing', { selector: '.tags-pick summary *' });
  const menu = summary.closest('details')!;
  expect(menu.closest('.property-row')).toHaveTextContent(/^Tags/);
  menu.open = true;
  const group = within(menu).getByRole('group', { name: 'Tags' });
  fireEvent.click(within(group).getByRole('checkbox', { name: 'refund' }));
  expect(onAddTag).toHaveBeenCalledWith(tagged.id, refund.id);
  fireEvent.click(within(group).getByRole('checkbox', { name: 'billing' }));
  expect(onRemoveTag).toHaveBeenCalledWith(tagged.id, billing.id);
  fireEvent.change(within(group).getByRole('textbox', { name: 'New tag name' }), { target: { value: 'bank-delay' } });
  fireEvent.click(within(group).getByRole('button', { name: 'Create tag' }));
  expect(onCreateTag).toHaveBeenCalledWith(tagged.id, 'bank-delay');
  expect(menu.open).toBe(true);
});

// Firefox blurs a focused button the moment it becomes disabled (cross-browser run 43626779907): Create tag
// clears the name, its button turns disabled, and the menu closed under the person creating tags.
test('Tags stays open when Create tag turns disabled under focus, as Firefox blurs it; leaving still closes it', () => {
  const tagged = { ...conversation(null), tags: [billing] } as Conversation;
  render(<><DetailsPanel conversation={tagged} agents={[]} tags={[billing]} onCreateTag={vi.fn()} /><button type="button">Outside</button></>);
  const menu = screen.getByText('billing', { selector: '.tags-pick summary *' }).closest('details')!;
  menu.open = true;
  const group = within(menu).getByRole('group', { name: 'Tags' });
  fireEvent.change(within(group).getByRole('textbox', { name: 'New tag name' }), { target: { value: 'bank-delay' } });
  const create = within(group).getByRole('button', { name: 'Create tag' });
  create.focus();
  fireEvent.click(create);
  expect(create).toBeDisabled();
  fireEvent.blur(create, { relatedTarget: null });
  expect(menu.open).toBe(true);
  expect(menu.querySelector('summary')).toHaveFocus();
  fireEvent.blur(menu.querySelector('summary')!, { relatedTarget: screen.getByRole('button', { name: 'Outside' }) });
  expect(menu.open).toBe(false);
});

test('a conversation without tags says None on the Tags row', () => {
  render(<DetailsPanel conversation={conversation(null)} agents={[]} tags={[billing]} />);
  expect(screen.getByText('None', { selector: '.tags-pick summary *' })).toBeInTheDocument();
});

// A value too long for the column is cut on screen; its full text is one hover away.
test('each details value carries its full text in a tooltip, so a long name or tag list cut short can still be read', () => {
  const long = { ...active, display_name: 'Nguyễn Thị Ngọc Anh Phạm' };
  const tags = [billing, { ...billing, id: '99999999-9999-4999-8999-999999999998', name: 'refund-request' }];
  render(<DetailsPanel conversation={{ ...conversation(long.id), priority: 'urgent', tags }} agents={[long]} tags={tags} onUpdate={vi.fn()}
    onShowContactConversations={vi.fn()} />);
  expect(screen.getByRole('combobox', { name: 'Assignee' })).toHaveAttribute('title', 'Nguyễn Thị Ngọc Anh Phạm');
  expect(screen.getByRole('combobox', { name: 'Priority' })).toHaveAttribute('title', 'Urgent');
  expect(screen.getByText('billing · refund-request', { selector: '.tags-pick summary *' })).toHaveAttribute('title', 'billing · refund-request');
  expect(screen.getByRole('button', { name: 'All conversations of Mai Linh' })).toHaveAttribute('title', 'All conversations of Mai Linh');
});

test('the Due row keeps counting how late the reply is while the conversation stays open', () => {
  vi.useFakeTimers();
  vi.setSystemTime(new Date('2026-11-02T05:30:00Z'));
  try {
    const clock = { state: 'running', due_at: null, warn_at: null, met_at: null, breached_at: null, due_soon: false, overdue: false, business_minutes_left: null };
    const sla = { state: 'overdue', first_response: { ...clock, due_at: '2026-11-02T04:10:00Z', breached_at: '2026-11-02T04:10:00Z', overdue: true, business_minutes_left: -80 }, resolution: null };
    render(<DetailsPanel conversation={{ ...conversation(null), sla } as unknown as Conversation} agents={[]} tags={[]} timezone="UTC" />);
    expect(screen.getByText('1 h 20 min late', { selector: '.due-pick summary *' })).toBeInTheDocument();
    act(() => { vi.advanceTimersByTime(10 * 60_000); });
    expect(screen.getByText('1 h 30 min late', { selector: '.due-pick summary *' })).toBeInTheDocument();
  } finally {
    vi.useRealTimers();
  }
});

test('Due is one row that says how late the reply is, in red; its menu holds every clock in full', () => {
  vi.useFakeTimers({ shouldAdvanceTime: true });
  vi.setSystemTime(new Date('2026-11-02T05:30:00Z'));
  try {
    const clock = { state: 'running', due_at: null, warn_at: null, met_at: null, breached_at: null, due_soon: false, overdue: false, business_minutes_left: null };
    const sla = { state: 'overdue', first_response: { ...clock, due_at: '2026-11-02T04:10:00Z', breached_at: '2026-11-02T04:10:00Z', overdue: true, business_minutes_left: -80 }, resolution: null };
    render(<DetailsPanel conversation={{ ...conversation(null), sla } as unknown as Conversation} agents={[]} tags={[]} timezone="UTC" canManage />);
    const due = screen.getByText('1 h 20 min late', { selector: '.due-pick summary *' });
    expect(due).toHaveClass('target-late');
    expect(due.closest('.property-row')).toHaveTextContent(/^Due/);
    expect(due.closest('details')).toContainElement(screen.getByRole('region', { name: 'Targets' }));
  } finally {
    vi.useRealTimers();
  }
});

test('the customer section names the customer above the link to all their conversations', () => {
  render(<DetailsPanel conversation={conversation(null)} agents={[]} tags={[]} onShowContactConversations={vi.fn()} />);
  const section = screen.getByRole('region', { name: 'Customer' });
  expect(within(section).getByText('Mai Linh', { selector: 'strong' })).toBeInTheDocument();
  expect(within(section).getByRole('button', { name: 'All conversations of Mai Linh' })).toBeInTheDocument();
});

// Two quick picks of one field: the earlier one failing must not say "not saved" once the later one saved.
test('an earlier pick that fails says nothing once a later pick of the same field saved', async () => {
  const answers: { resolve: () => void; reject: (error: Error) => void }[] = [];
  const onUpdate = vi.fn(() => new Promise<void>((resolve, reject) => { answers.push({ resolve, reject }); }));
  render(<DetailsPanel conversation={conversation(null)} agents={[]} tags={[]} onUpdate={onUpdate} />);
  const priority = screen.getByRole('combobox', { name: 'Priority' });
  fireEvent.change(priority, { target: { value: 'urgent' } });
  fireEvent.change(priority, { target: { value: 'high' } });
  await act(async () => { answers[0].reject(new Error('refused')); });
  await act(async () => { answers[1].resolve(); });
  expect(screen.queryByRole('alert')).toBeNull();
});

// "Status not saved" is about the value the conversation still has. Once that value changes from elsewhere (Resolve
// in the header, a teammate), the message no longer describes the row and goes.
test('a "not saved" message goes once the field changes from elsewhere', async () => {
  const onUpdate = vi.fn(() => Promise.reject(new Error('refused')));
  const open = { ...conversation(null), status: 'open' } as Conversation;
  const { rerender } = render(<DetailsPanel conversation={open} agents={[]} tags={[]} onUpdate={onUpdate} />);
  fireEvent.click(within(screen.getByRole('group', { name: 'Status' })).getByRole('button', { name: 'Pending' }));
  expect(await screen.findByRole('alert')).toHaveTextContent('Status not saved. Try again.');
  rerender(<DetailsPanel conversation={{ ...open, priority: 'high' }} agents={[]} tags={[]} onUpdate={onUpdate} />);
  expect(screen.getByRole('alert')).toHaveTextContent('Status not saved. Try again.');
  rerender(<DetailsPanel conversation={{ ...open, priority: 'high', status: 'resolved' }} agents={[]} tags={[]} onUpdate={onUpdate} />);
  expect(screen.queryByRole('alert')).toBeNull();
});

// The alert is read once when it appears; a person who tabs back to the control later hears why from the control.
test('a "not saved" message is the description of its control', async () => {
  const tag = { id: '99999999-9999-4999-8999-999999999999', name: 'billing', color: '#64748b' };
  const refuse = vi.fn(() => Promise.reject(new Error('refused')));
  render(<DetailsPanel conversation={{ ...conversation(null), status: 'open' }} agents={[active]} tags={[tag]} onUpdate={refuse} onAddTag={refuse} />);
  const priority = screen.getByRole('combobox', { name: 'Priority' });
  expect(priority).not.toHaveAccessibleDescription(/not saved/);
  fireEvent.change(priority, { target: { value: 'urgent' } });
  await screen.findByRole('alert');
  expect(priority).toHaveAccessibleDescription('Priority not saved. Try again.');
  const assignee = screen.getByRole('combobox', { name: 'Assignee' });
  fireEvent.change(assignee, { target: { value: active.id } });
  await screen.findByText('Assignee not saved. Try again.');
  expect(assignee).toHaveAccessibleDescription('Assignee not saved. Try again.');
  expect(priority).not.toHaveAccessibleDescription(/not saved/);
  const status = screen.getByText('Open', { selector: '.status-pick summary *' }).closest('summary') as HTMLElement;
  fireEvent.click(within(screen.getByRole('group', { name: 'Status' })).getByRole('button', { name: 'Pending' }));
  await screen.findByText('Status not saved. Try again.');
  expect(status).toHaveAccessibleDescription('Status not saved. Try again.');
  fireEvent.click(within(screen.getByRole('group', { name: 'Tags' })).getByRole('checkbox', { name: 'billing' }));
  await screen.findByText('Tags not saved. Try again.');
  expect(screen.getByText('None', { selector: '.tags-pick summary *' }).closest('summary')).toHaveAccessibleDescription('Tags not saved. Try again.');
});

test('on an email conversation that asks for a rating, Status says Resolved and Closed ask for one, and unticked asks nothing', () => {
  const onUpdate = vi.fn();
  const email = { ...conversation(null), status: 'open', may_tell_customer: true, status_notices: ['resolved', 'closed'], rating_on: ['resolved', 'closed'], chat_notices: [] } as Conversation;
  render(<DetailsPanel conversation={email} agents={[]} tags={[]} onUpdate={onUpdate} />);
  const menu = within(screen.getByRole('group', { name: 'Status' }));
  expect(menu.getByText('Resolved and Closed ask for a rating by email.')).toBeInTheDocument();
  fireEvent.click(menu.getByRole('checkbox', { name: 'Tell the customer' }));
  fireEvent.click(menu.getByRole('button', { name: 'Resolved' }));
  expect(onUpdate).toHaveBeenLastCalledWith(email.id, { status: 'resolved', notify: false });
});

test('a chat that tells and an email that asks say both', () => {
  const both = { ...conversation(null), status: 'open', channel_ref: zaloRef, status_notices: ['resolved', 'closed'], rating_on: ['resolved', 'closed'], chat_notices: ['resolved'] } as Conversation;
  render(<DetailsPanel conversation={both} agents={[]} tags={[]} onUpdate={vi.fn()} />);
  expect(within(screen.getByRole('group', { name: 'Status' })).getByText('Bếp Mây OA tells Resolved; Pending and Closed stay quiet. Resolved and Closed also ask for a rating by email.')).toBeInTheDocument();
});

test('the assignee picker names teammates by first name, and by display name the two who share one', () => {
  const long = { ...active, id: '77777777-7777-4777-8777-777777777771', email: 'lp@example.com', first_name: 'Long', display_name: 'Phạm Long' };
  const other = { ...active, id: '77777777-7777-4777-8777-777777777772', email: 'lt@example.com', first_name: 'long', display_name: 'Trần Long' };
  const mai = { ...active, first_name: 'Mai', display_name: 'Mai Tran' };
  const unnamed = { ...active, id: '77777777-7777-4777-8777-777777777773', email: 'new@example.com', display_name: '' };
  const { rerender } = render(<DetailsPanel conversation={conversation(mai.id)} agents={[long, mai, unnamed]} tags={[]} />);
  expect(options('Assignee')).toEqual(['Long', 'Mai', 'new@example.com', 'Unassigned']);
  expect(screen.getByRole('combobox', { name: 'Assignee' })).toHaveAttribute('title', 'Mai');
  rerender(<DetailsPanel conversation={conversation(mai.id)} agents={[long, other, mai]} tags={[]} />);
  expect(options('Assignee')).toEqual(['Phạm Long', 'Trần Long', 'Mai', 'Unassigned']);
});

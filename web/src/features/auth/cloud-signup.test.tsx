import { fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import { expect, test, vi } from 'vitest';
import { SignupError } from '../../api/cloud-signup';
import { CloudSignup } from './cloud-signup';
import { answerSignupQuestions, chooseSignupAnswer, giveFirstName } from './test-signup-answers';

function fill(name: string) {
  giveFirstName();
  fireEvent.change(screen.getByLabelText(/workspace name/i), { target: { value: name } });
  answerSignupQuestions();
  fireEvent.click(screen.getByRole('button', { name: 'Start free trial' }));
}

test('submits the trimmed name and the three answers', async () => {
  const onCreate = vi.fn().mockResolvedValue(undefined);
  render(<CloudSignup onCreate={onCreate} onSignIn={vi.fn()} onUseAnotherAccount={vi.fn()} />);
  fill('  Acme Support ');
  await waitFor(() => expect(onCreate).toHaveBeenCalledWith('Acme Support', { first_name: 'Paul', goal: 'leave_helpdesk', role: 'founder', source: 'x' }));
});

// Every question can be skipped (#242): a first name and the workspace name are asked for, and what was answered goes along.
test('the form is sent with only the names, or with the answers given, never asking for the rest', async () => {
  const onCreate = vi.fn().mockResolvedValue(undefined);
  render(<CloudSignup onCreate={onCreate} onSignIn={vi.fn()} onUseAnotherAccount={vi.fn()} />);
  giveFirstName();
  fireEvent.change(screen.getByLabelText(/workspace name/i), { target: { value: 'Acme Support' } });
  chooseSignupAnswer('What is your role?', 'Developer or IT');
  fireEvent.click(screen.getByRole('button', { name: 'Start free trial' }));
  expect(screen.queryByRole('alert')).not.toBeInTheDocument();
  await waitFor(() => expect(onCreate).toHaveBeenCalledWith('Acme Support', { first_name: 'Paul', role: 'developer' }));
  expect(screen.getByRole('combobox', { name: 'Where did you hear about Colliedesk?' })).not.toBeRequired();
});

test('each question offers exactly its listed answers', () => {
  render(<CloudSignup onCreate={vi.fn()} onSignIn={vi.fn()} onUseAnotherAccount={vi.fn()} />);
  const radios = (legend: string) => within(screen.getByRole('group', { name: legend })).getAllByRole('radio').map((radio) => (radio as HTMLInputElement).labels?.[0]?.textContent);
  // A drop-down starts on an empty prompt, so nobody is counted as an answer they did not pick.
  const options = (label: string) => within(screen.getByRole('combobox', { name: label })).getAllByRole('option').map((option) => option.textContent);
  expect(radios('What do you want Colliedesk to do for you first?')).toEqual(['Move off Freshdesk or another helpdesk', 'Answer support email together as a team', 'Pay less per agent', 'Let AI agents draft or send replies', 'Something else']);
  expect(options('What is your role?')).toEqual(['Choose one', 'Founder or owner', 'Support lead or manager', 'Support agent', 'Developer or IT', 'Other']);
  expect(options('Where did you hear about Colliedesk?')).toEqual(['Choose one', 'X (Twitter)', 'An email from us', 'Search engine', 'ChatGPT', 'Claude', 'Gemini', 'Perplexity', 'Another AI assistant', 'TikTok', 'YouTube', 'Reddit', 'GitHub', 'A friend or colleague', 'Other']);
});

test('a name outside 2 to 60 characters is stopped before any request', () => {
  const onCreate = vi.fn();
  render(<CloudSignup onCreate={onCreate} onSignIn={vi.fn()} onUseAnotherAccount={vi.fn()} />);
  fill('A');
  expect(screen.getByRole('alert')).toHaveTextContent('The workspace name must be 2 to 60 characters.');
  expect(onCreate).not.toHaveBeenCalled();
});

test('a mailbox that already had a trial is sent to sign in', async () => {
  const onSignIn = vi.fn();
  render(<CloudSignup onCreate={vi.fn().mockRejectedValue(new SignupError('trial_already_used'))} onSignIn={onSignIn} onUseAnotherAccount={vi.fn()} />);
  fill('Acme');
  expect(await screen.findByRole('alert')).toHaveTextContent(/already started a colliedesk trial/i);
  fireEvent.click(screen.getByRole('button', { name: 'Sign in to your workspace' }));
  expect(onSignIn).toHaveBeenCalled();
});

test.each([
  ['rate_limited', /too many workspaces were created from this network/i],
  ['name_not_allowed', /name is not available/i],
  ['slug_unavailable', /no address was free/i],
  ['invalid', /2 to 60 characters/i],
  ['signup_unavailable', /temporarily unavailable/i],
  ['unavailable', /could not be created/i],
] as const)('%s is explained in words', async (reason, words) => {
  render(<CloudSignup onCreate={vi.fn().mockRejectedValue(new SignupError(reason))} onSignIn={vi.fn()} onUseAnotherAccount={vi.fn()} />);
  fill('Acme');
  expect(await screen.findByRole('alert')).toHaveTextContent(words);
  expect(screen.queryByRole('button', { name: 'Sign in to your workspace' })).not.toBeInTheDocument();
});

test('the person can leave with another account', () => {
  const other = vi.fn();
  render(<CloudSignup onCreate={vi.fn()} onSignIn={vi.fn()} onUseAnotherAccount={other} />);
  fireEvent.click(screen.getByRole('button', { name: 'Use another account' }));
  expect(other).toHaveBeenCalled();
});

test('a visitor who came to buy is told payment comes next, not a free trial', async () => {
  const onCreate = vi.fn().mockResolvedValue(undefined);
  render(<CloudSignup buying onCreate={onCreate} onSignIn={vi.fn()} onUseAnotherAccount={vi.fn()} />);
  expect(screen.queryByText(/free trial/i)).not.toBeInTheDocument();
  expect(screen.queryByRole('button', { name: 'Start free trial' })).not.toBeInTheDocument();
  giveFirstName();
  fireEvent.change(screen.getByLabelText(/workspace name/i), { target: { value: 'Acme Support' } });
  answerSignupQuestions();
  fireEvent.click(screen.getByRole('button', { name: 'Create workspace and continue to payment' }));
  await waitFor(() => expect(onCreate).toHaveBeenCalledWith('Acme Support', { first_name: 'Paul', goal: 'leave_helpdesk', role: 'founder', source: 'x' }));
});

test('records Claude as the single selected acquisition source', async () => {
  const onCreate = vi.fn().mockResolvedValue(undefined);
  render(<CloudSignup onCreate={onCreate} onSignIn={vi.fn()} onUseAnotherAccount={vi.fn()} />);
  giveFirstName();
  fireEvent.change(screen.getByLabelText(/workspace name/i), { target: { value: 'Claude Team' } });
  answerSignupQuestions();
  const source = screen.getByRole('combobox', { name: 'Where did you hear about Colliedesk?' });
  const claude = within(source).getByRole('option', { name: 'Claude' });
  fireEvent.change(source, { target: { value: (claude as HTMLOptionElement).value } });
  expect(source).toHaveValue('ai_claude');
  expect(within(source).getAllByRole('option', { selected: true })).toHaveLength(1);
  fireEvent.click(screen.getByRole('button', { name: 'Start free trial' }));
  await waitFor(() => expect(onCreate).toHaveBeenCalledWith('Claude Team', { first_name: 'Paul', goal: 'leave_helpdesk', role: 'founder', source: 'ai_claude' }));
});

// A visitor who came to buy, or for a plan, has decided: their first name and the workspace name are the only required answers.
test('a buyer is asked for the names only, and the three questions wait collapsed under an optional heading', async () => {
  const onCreate = vi.fn().mockResolvedValue(undefined);
  render(<CloudSignup buying optionalQuestions onCreate={onCreate} onSignIn={vi.fn()} onUseAnotherAccount={vi.fn()} />);
  const section = screen.getByText('Tell us about your team (optional)').closest('details');
  expect(section).not.toHaveAttribute('open');
  for (const question of ['What do you want Colliedesk to do for you first?', 'What is your role?', 'Where did you hear about Colliedesk?']) {
    expect(within(section as HTMLElement).getByText(question)).toBeInTheDocument();
  }
  giveFirstName();
  fireEvent.change(screen.getByLabelText(/workspace name/i), { target: { value: ' Acme Support ' } });
  fireEvent.click(screen.getByRole('button', { name: 'Create workspace and continue to payment' }));
  await waitFor(() => expect(onCreate).toHaveBeenCalledWith('Acme Support', { first_name: 'Paul' }));
  expect(screen.queryByRole('alert')).not.toBeInTheDocument();
});

test('a buyer who answers some of the optional questions sends those answers and no others', async () => {
  const onCreate = vi.fn().mockResolvedValue(undefined);
  render(<CloudSignup buying optionalQuestions onCreate={onCreate} onSignIn={vi.fn()} onUseAnotherAccount={vi.fn()} />);
  giveFirstName();
  fireEvent.change(screen.getByLabelText(/workspace name/i), { target: { value: 'Acme Support' } });
  chooseSignupAnswer('Where did you hear about Colliedesk?', 'TikTok');
  fireEvent.click(screen.getByRole('button', { name: 'Create workspace and continue to payment' }));
  await waitFor(() => expect(onCreate).toHaveBeenCalledWith('Acme Support', { first_name: 'Paul', source: 'tiktok' }));
});

test('a visitor who came for a plan keeps the trial wording and gets the same optional questions', async () => {
  const onCreate = vi.fn().mockResolvedValue(undefined);
  render(<CloudSignup optionalQuestions onCreate={onCreate} onSignIn={vi.fn()} onUseAnotherAccount={vi.fn()} />);
  expect(screen.getByText('Tell us about your team (optional)')).toBeInTheDocument();
  giveFirstName();
  fireEvent.change(screen.getByLabelText(/workspace name/i), { target: { value: 'Acme Support' } });
  fireEvent.click(screen.getByRole('button', { name: 'Start free trial' }));
  await waitFor(() => expect(onCreate).toHaveBeenCalledWith('Acme Support', { first_name: 'Paul' }));
});

test('a trial sign-up without an intent keeps the questions on the page, outside any optional section', () => {
  render(<CloudSignup onCreate={vi.fn()} onSignIn={vi.fn()} onUseAnotherAccount={vi.fn()} />);
  expect(screen.queryByText(/\(optional\)/i)).not.toBeInTheDocument();
  expect(screen.getByRole('group', { name: 'What do you want Colliedesk to do for you first?' }).closest('details')).toBeNull();
});

test('the sign-up page explains itself in one short line, trial or payment', () => {
  const { unmount } = render(<CloudSignup onCreate={vi.fn()} onSignIn={vi.fn()} onUseAnotherAccount={vi.fn()} />);
  expect(screen.getByText('No workspace uses this email. 14-day free trial, no card.')).toBeInTheDocument();
  unmount();
  render(<CloudSignup onCreate={vi.fn()} onSignIn={vi.fn()} onUseAnotherAccount={vi.fn()} buying />);
  expect(screen.getByText('No workspace uses this email. Name the workspace, then pay.')).toBeInTheDocument();
});

test('after a used trial the form keeps only the refusal, a main Sign in, and another account', async () => {
  const onSignIn = vi.fn();
  render(<CloudSignup onCreate={vi.fn().mockRejectedValue(new SignupError('trial_already_used'))} onSignIn={onSignIn} onUseAnotherAccount={vi.fn()} />);
  fill('Acme');
  const alert = await screen.findByRole('alert');
  await waitFor(() => expect(alert).toHaveFocus());
  expect(screen.queryByLabelText(/workspace name/i)).not.toBeInTheDocument();
  expect(screen.queryByRole('group')).not.toBeInTheDocument();
  expect(screen.queryByRole('combobox')).not.toBeInTheDocument();
  expect(screen.queryByText(/no workspace uses this email/i)).not.toBeInTheDocument();
  expect(screen.queryByRole('button', { name: 'Start free trial' })).not.toBeInTheDocument();
  const signIn = screen.getByRole('button', { name: 'Sign in to your workspace' });
  expect(signIn).toHaveClass('primary-action');
  expect(screen.getByRole('button', { name: 'Use another account' })).toBeInTheDocument();
  fireEvent.click(signIn);
  expect(onSignIn).toHaveBeenCalled();
});

test('a refusal from the server takes the focus, and the same refusal twice takes it twice', async () => {
  const onCreate = vi.fn().mockRejectedValue(new SignupError('unavailable'));
  render(<CloudSignup onCreate={onCreate} onSignIn={vi.fn()} onUseAnotherAccount={vi.fn()} />);
  fill('Acme');
  const alert = await screen.findByRole('alert');
  await waitFor(() => expect(alert).toHaveFocus());
  const name = screen.getByLabelText(/workspace name/i);
  expect(name).toHaveValue('Acme');
  name.focus();
  fireEvent.click(screen.getByRole('button', { name: 'Start free trial' }));
  await waitFor(() => expect(onCreate).toHaveBeenCalledTimes(2));
  await waitFor(() => expect(screen.getByRole('alert')).toHaveFocus());
});

test('the form has no title of its own: the page around it carries it', () => {
  render(<CloudSignup onCreate={vi.fn()} onSignIn={vi.fn()} onUseAnotherAccount={vi.fn()} />);
  expect(screen.queryByRole('heading')).not.toBeInTheDocument();
});

test('the person is asked for their name first, and it is sent trimmed with the workspace', async () => {
  const onCreate = vi.fn().mockResolvedValue(undefined);
  render(<CloudSignup onCreate={onCreate} onSignIn={vi.fn()} onUseAnotherAccount={vi.fn()} />);
  expect(screen.getAllByRole('textbox').map((box) => (box as HTMLInputElement).labels?.[0]?.textContent)).toEqual(['First name', 'Last name', 'Workspace name']);
  const [first, last] = [screen.getByRole('textbox', { name: 'First name' }), screen.getByRole('textbox', { name: 'Last name' })];
  expect(first).toBeRequired();
  expect(last).not.toBeRequired();
  expect(first).toHaveAccessibleDescription('Your team sees your first name when they assign work.');
  expect([first, last].map((box) => box.getAttribute('autocomplete'))).toEqual(['given-name', 'family-name']);
  giveFirstName('  Paul ');
  fireEvent.change(last, { target: { value: ' Loeb ' } });
  fireEvent.change(screen.getByLabelText(/workspace name/i), { target: { value: 'Northwind Support' } });
  fireEvent.click(screen.getByRole('button', { name: 'Start free trial' }));
  await waitFor(() => expect(onCreate).toHaveBeenCalledWith('Northwind Support', { first_name: 'Paul', last_name: 'Loeb' }));
});

test('without a first name nothing is sent, and the field that is missing says so and takes the focus', async () => {
  const onCreate = vi.fn().mockResolvedValue(undefined);
  render(<CloudSignup onCreate={onCreate} onSignIn={vi.fn()} onUseAnotherAccount={vi.fn()} />);
  giveFirstName('   ');
  fireEvent.change(screen.getByLabelText(/workspace name/i), { target: { value: 'Northwind Support' } });
  fireEvent.click(screen.getByRole('button', { name: 'Start free trial' }));
  const first = screen.getByRole('textbox', { name: 'First name' });
  expect(onCreate).not.toHaveBeenCalled();
  expect(first).toHaveFocus();
  expect(first).toBeInvalid();
  expect(first).toHaveAccessibleDescription('Enter your first name.');
  giveFirstName('Paul');
  expect(first).toBeValid();
  fireEvent.click(screen.getByRole('button', { name: 'Start free trial' }));
  await waitFor(() => expect(onCreate).toHaveBeenCalledOnce());
});

test('names the sign-in provider knows are filled in and can be changed', async () => {
  const onCreate = vi.fn().mockResolvedValue(undefined);
  render(<CloudSignup known={{ first: 'Paul', last: 'Loeb' }} onCreate={onCreate} onSignIn={vi.fn()} onUseAnotherAccount={vi.fn()} />);
  expect(screen.getByRole('textbox', { name: 'First name' })).toHaveValue('Paul');
  fireEvent.change(screen.getByRole('textbox', { name: 'Last name' }), { target: { value: '' } });
  fireEvent.change(screen.getByLabelText(/workspace name/i), { target: { value: 'Northwind Support' } });
  fireEvent.click(screen.getByRole('button', { name: 'Start free trial' }));
  await waitFor(() => expect(onCreate).toHaveBeenCalledWith('Northwind Support', { first_name: 'Paul' }));
});

test('a name the server refuses is said as a name, not as the workspace name', async () => {
  render(<CloudSignup onCreate={vi.fn().mockRejectedValue(new SignupError('invalid_person_name'))} onSignIn={vi.fn()} onUseAnotherAccount={vi.fn()} />);
  fill('Acme');
  expect(await screen.findByRole('alert')).toHaveTextContent('Your first and last name can each be up to 80 characters, with no special control characters.');
});

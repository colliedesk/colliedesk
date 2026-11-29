import { fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import { expect, test, vi } from 'vitest';
import { SignupError } from '../../api/cloud-signup';
import { CloudSignup } from './cloud-signup';
import { answerSignupQuestions, chooseSignupAnswer } from './test-signup-answers';

function fill(name: string) {
  fireEvent.change(screen.getByLabelText(/workspace name/i), { target: { value: name } });
  answerSignupQuestions();
  fireEvent.click(screen.getByRole('button', { name: 'Start free trial' }));
}

test('submits the trimmed name and the three answers', async () => {
  const onCreate = vi.fn().mockResolvedValue(undefined);
  render(<CloudSignup onCreate={onCreate} onSignIn={vi.fn()} onUseAnotherAccount={vi.fn()} />);
  fill('  Acme Support ');
  await waitFor(() => expect(onCreate).toHaveBeenCalledWith('Acme Support', { goal: 'leave_helpdesk', role: 'founder', source: 'x' }));
});

test('the form is not sent until each of the three questions has an answer', async () => {
  const onCreate = vi.fn().mockResolvedValue(undefined);
  render(<CloudSignup onCreate={onCreate} onSignIn={vi.fn()} onUseAnotherAccount={vi.fn()} />);
  fireEvent.change(screen.getByLabelText(/workspace name/i), { target: { value: 'Acme Support' } });
  const submit = screen.getByRole('button', { name: 'Start free trial' });
  fireEvent.click(submit);
  expect(screen.getByRole('alert')).toHaveTextContent('Answer each question to continue.');
  fireEvent.click(within(screen.getByRole('group', { name: 'What do you want Colliedesk to do for you first?' })).getByRole('radio', { name: 'Let AI agents draft or send replies' }));
  chooseSignupAnswer('What is your role?', 'Developer or IT');
  fireEvent.click(submit);
  expect(screen.getByRole('alert')).toHaveTextContent('Answer each question to continue.');
  expect(onCreate).not.toHaveBeenCalled();
  chooseSignupAnswer('Where did you hear about Colliedesk?', 'A friend or colleague');
  fireEvent.click(submit);
  await waitFor(() => expect(onCreate).toHaveBeenCalledWith('Acme Support', { goal: 'ai_agents', role: 'developer', source: 'referral' }));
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
  fireEvent.change(screen.getByLabelText(/workspace name/i), { target: { value: 'Acme Support' } });
  answerSignupQuestions();
  fireEvent.click(screen.getByRole('button', { name: 'Create workspace and continue to payment' }));
  await waitFor(() => expect(onCreate).toHaveBeenCalledWith('Acme Support', { goal: 'leave_helpdesk', role: 'founder', source: 'x' }));
});

test('records Claude as the single selected acquisition source', async () => {
  const onCreate = vi.fn().mockResolvedValue(undefined);
  render(<CloudSignup onCreate={onCreate} onSignIn={vi.fn()} onUseAnotherAccount={vi.fn()} />);
  fireEvent.change(screen.getByLabelText(/workspace name/i), { target: { value: 'Claude Team' } });
  answerSignupQuestions();
  const source = screen.getByRole('combobox', { name: 'Where did you hear about Colliedesk?' });
  const claude = within(source).getByRole('option', { name: 'Claude' });
  fireEvent.change(source, { target: { value: (claude as HTMLOptionElement).value } });
  expect(source).toHaveValue('ai_claude');
  expect(within(source).getAllByRole('option', { selected: true })).toHaveLength(1);
  fireEvent.click(screen.getByRole('button', { name: 'Start free trial' }));
  await waitFor(() => expect(onCreate).toHaveBeenCalledWith('Claude Team', { goal: 'leave_helpdesk', role: 'founder', source: 'ai_claude' }));
});

// A visitor who came to buy, or for a plan, has decided: the workspace name is the only required answer.
test('a buyer is asked for the workspace name only, and the three questions wait collapsed under an optional heading', async () => {
  const onCreate = vi.fn().mockResolvedValue(undefined);
  render(<CloudSignup buying optionalQuestions onCreate={onCreate} onSignIn={vi.fn()} onUseAnotherAccount={vi.fn()} />);
  const section = screen.getByText('Tell us about your team (optional)').closest('details');
  expect(section).not.toHaveAttribute('open');
  for (const question of ['What do you want Colliedesk to do for you first?', 'What is your role?', 'Where did you hear about Colliedesk?']) {
    expect(within(section as HTMLElement).getByText(question)).toBeInTheDocument();
  }
  fireEvent.change(screen.getByLabelText(/workspace name/i), { target: { value: ' Acme Support ' } });
  fireEvent.click(screen.getByRole('button', { name: 'Create workspace and continue to payment' }));
  await waitFor(() => expect(onCreate).toHaveBeenCalledWith('Acme Support', {}));
  expect(screen.queryByRole('alert')).not.toBeInTheDocument();
});

test('a buyer who answers some of the optional questions sends those answers and no others', async () => {
  const onCreate = vi.fn().mockResolvedValue(undefined);
  render(<CloudSignup buying optionalQuestions onCreate={onCreate} onSignIn={vi.fn()} onUseAnotherAccount={vi.fn()} />);
  fireEvent.change(screen.getByLabelText(/workspace name/i), { target: { value: 'Acme Support' } });
  chooseSignupAnswer('Where did you hear about Colliedesk?', 'TikTok');
  fireEvent.click(screen.getByRole('button', { name: 'Create workspace and continue to payment' }));
  await waitFor(() => expect(onCreate).toHaveBeenCalledWith('Acme Support', { source: 'tiktok' }));
});

test('a visitor who came for a plan keeps the trial wording and gets the same optional questions', async () => {
  const onCreate = vi.fn().mockResolvedValue(undefined);
  render(<CloudSignup optionalQuestions onCreate={onCreate} onSignIn={vi.fn()} onUseAnotherAccount={vi.fn()} />);
  expect(screen.getByText('Tell us about your team (optional)')).toBeInTheDocument();
  fireEvent.change(screen.getByLabelText(/workspace name/i), { target: { value: 'Acme Support' } });
  fireEvent.click(screen.getByRole('button', { name: 'Start free trial' }));
  await waitFor(() => expect(onCreate).toHaveBeenCalledWith('Acme Support', {}));
});

test('a trial sign-up without an intent keeps the questions required and outside any optional section', () => {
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

// Unanswered questions are named, marked and reached at once (#267): the alert says which, each missing control is
// invalid and points at the alert, the focus goes to the first, and the words stay put while the person answers.
test('the questions left unanswered are named, marked and focused, and each mark clears once answered', () => {
  const onCreate = vi.fn();
  render(<CloudSignup onCreate={onCreate} onSignIn={vi.fn()} onUseAnotherAccount={vi.fn()} />);
  fireEvent.change(screen.getByLabelText(/workspace name/i), { target: { value: 'Acme Support' } });
  chooseSignupAnswer('What is your role?', 'Founder or owner');
  fireEvent.click(screen.getByRole('button', { name: 'Start free trial' }));
  const alert = screen.getByRole('alert');
  const said = 'Answer each question to continue. Still to answer: what you want first, where you heard about Colliedesk.';
  expect(alert).toHaveTextContent(said);
  const goal = within(screen.getByRole('group', { name: 'What do you want Colliedesk to do for you first?' })).getAllByRole('radio');
  const source = screen.getByRole('combobox', { name: 'Where did you hear about Colliedesk?' });
  const role = screen.getByRole('combobox', { name: 'What is your role?' });
  expect(goal[0]).toHaveFocus();
  for (const control of [...goal, source]) {
    expect(control).toHaveAttribute('aria-invalid', 'true');
    expect(control).toHaveAttribute('aria-describedby', alert.id);
  }
  expect(role).not.toHaveAttribute('aria-invalid');
  chooseSignupAnswer('Where did you hear about Colliedesk?', 'GitHub');
  expect(source).not.toHaveAttribute('aria-invalid');
  expect(goal[0]).toHaveAttribute('aria-invalid', 'true');
  expect(screen.getByRole('alert')).toHaveTextContent(said);
  fireEvent.click(goal[1]);
  expect(screen.queryByRole('alert')).not.toBeInTheDocument();
  expect(onCreate).not.toHaveBeenCalled();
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

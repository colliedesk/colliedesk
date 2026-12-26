import { fireEvent, render, screen } from '@testing-library/react';
import { expect, test, vi } from 'vitest';
import { RedeemPage } from './redeem-page';

test('explains passwordless access without rendering a login form', () => {
	render(<RedeemPage token="" cloudEnabled={false} />);
	expect(screen.getByRole('heading', { name: /open your secure link/i })).toBeInTheDocument();
	expect(screen.getByText(/ask your workspace admin/i)).toBeInTheDocument();
	expect(screen.queryByLabelText(/password/i)).not.toBeInTheDocument();
	expect(screen.queryByText(/^sign in$/i)).not.toBeInTheDocument();
});

test('shows cloud sign-in only when public config enables it', () => {
	render(<RedeemPage token="" cloudEnabled cloudSignIn={<button type="button">Sign in</button>} />);
	expect(screen.getByRole('button', { name: /^sign in$/i })).toBeInTheDocument();
	expect(screen.getByText(/one-time link from an admin/i)).toBeInTheDocument();
});

test('cloud sign-in is titled as a sign-in with an emailed code, not as a link to open', () => {
	render(<RedeemPage token="" cloudEnabled cloudSignIn={<div>form</div>} />);
	expect(screen.getByRole('heading', { level: 1, name: 'Sign in to Colliedesk' })).toBeInTheDocument();
	expect(screen.getByText('Enter your work email and we will send you a one-time code.')).toBeInTheDocument();
	expect(screen.getByText('Got a one-time link from an admin? Open it in this browser.')).toBeInTheDocument();
	expect(screen.queryByText(/open your secure link/i)).not.toBeInTheDocument();
	expect(screen.queryByText(/one-time links instead of passwords/i)).not.toBeInTheDocument();
});

test('opening a link keeps the link wording even when cloud sign-in is on', () => {
	render(<RedeemPage token="abc" cloudEnabled cloudSignIn={<div>form</div>} />);
	expect(screen.getByRole('heading', { level: 1, name: /open your secure link/i })).toBeInTheDocument();
});

test('uses a cloud-specific failure message', () => {
	render(<RedeemPage token="" cloudEnabled failed cloudSignIn={<div>Sign in</div>} />);
	expect(screen.getByRole('alert')).toHaveTextContent(/cloud sign-in failed/i);
});

test('lets a cloud identity choose one of its workspaces', async () => {
	const onSelectWorkspace = vi.fn();
	render(<RedeemPage token="" cloudEnabled failed workspaces={[
		{ slug: 'alpha', name: 'Alpha Support', host: null, roles: ['Admin'], sandbox: false },
		{ slug: 'beta', name: 'Beta Support', host: null, roles: ['Agent'], sandbox: false },
	]} onSelectWorkspace={onSelectWorkspace} />);

	fireEvent.click(await screen.findByRole('button', { name: /beta support/i }));
	expect(onSelectWorkspace).toHaveBeenCalledWith('beta');
	expect(screen.queryByRole('alert')).not.toBeInTheDocument();
});

const lotus = { slug: 'lotus-spa', name: 'Lotus Spa Care', host: 'lotus-spa.colliedesk.com', roles: ['Admin'], sandbox: false };
const kumo = { slug: 'kumo-travel', name: 'Kumo Travel Support', host: 'kumo-travel.colliedesk.com', roles: ['Agent'], sandbox: false };

test('the workspace chooser says who is signed in, tells each workspace apart, and asks for no email', async () => {
	const onUseAnotherEmail = vi.fn();
	render(<RedeemPage token="" cloudEnabled signedInEmail="linh@northwind.help" workspaces={[lotus, kumo]} onUseAnotherEmail={onUseAnotherEmail}
		cloudSignIn={<input aria-label="Email address" />} />);
	expect(screen.getByRole('heading', { level: 1, name: 'Choose a workspace' })).toBeInTheDocument();
	expect(screen.getByText(/Signed in as linh@northwind\.help\./)).toBeInTheDocument();
	// Sorted by name, each with its address and the person's role there.
	await screen.findByRole('button', { name: 'Lotus Spa Care' });
	const rows = screen.getAllByRole('button').filter((button) => button.classList.contains('workspace-row'));
	expect(rows.map((row) => document.getElementById(row.getAttribute('aria-labelledby') ?? '')?.textContent)).toEqual(['Kumo Travel Support', 'Lotus Spa Care']);
	expect(screen.getByRole('button', { name: 'Kumo Travel Support' })).toHaveAccessibleDescription('kumo-travel.colliedesk.com, Agent');
	// The person is already identified: no email field, no code wording, no Continue.
	expect(screen.queryByRole('textbox', { name: 'Email address' })).not.toBeInTheDocument();
	expect(screen.queryByText(/Enter your work email/)).not.toBeInTheDocument();
	expect(screen.queryByRole('button', { name: 'Continue' })).not.toBeInTheDocument();
	fireEvent.click(screen.getByRole('button', { name: 'Use another email' }));
	expect(onUseAnotherEmail).toHaveBeenCalled();
});

test('the workspace being opened says so and holds the others', async () => {
	render(<RedeemPage token="" cloudEnabled signedInEmail="linh@northwind.help" workspaces={[lotus, kumo]} openingWorkspace="kumo-travel" />);
	const opening = await screen.findByRole('button', { name: 'Kumo Travel Support' });
	expect(opening).toHaveAttribute('aria-busy', 'true');
	expect(opening).toHaveTextContent('Opening…');
	expect(screen.getByRole('button', { name: 'Lotus Spa Care' })).toBeDisabled();
});

test('a refused link says what happened and what to do next', () => {
	render(<RedeemPage token="" refused />);
	expect(screen.getByRole('alert')).toHaveTextContent('This link is invalid, expired, or already used. Ask your workspace admin for a new link.');
	expect(screen.queryByRole('button')).not.toBeInTheDocument();
});

test('a link refused by the plan says the link is fine and the workspace is full', () => {
	render(<RedeemPage token="valid" failed planLimited />);
	expect(screen.getByRole('alert')).toHaveTextContent(/agent limit/i);
	expect(screen.getByRole('alert')).toHaveTextContent(/ask a workspace admin to upgrade/i);
	expect(screen.getByRole('alert')).toHaveTextContent(/use this link again/i);
	expect(screen.getByRole('alert')).not.toHaveTextContent(/invalid/i);
});

test('a visitor who came to buy Founding is greeted as a buyer, not sent to an admin', () => {
	render(<RedeemPage token="" cloudEnabled signupEnabled buying="founding" cloudSignIn={<div>form</div>} />);
	expect(screen.getByRole('heading', { level: 1, name: 'Join Founding' })).toBeInTheDocument();
	expect(screen.getByText('Enter your work email and we will send you a one-time code. Then you name your workspace and pay.')).toBeInTheDocument();
	expect(screen.queryByText(/next screen/i)).not.toBeInTheDocument();
	expect(screen.queryByText(/admin/i)).not.toBeInTheDocument();
	expect(screen.queryByText(/free trial/i)).not.toBeInTheDocument();
});

test('the Founding page states its price and promises right under the title, and tells an existing customer the form signs them in', () => {
	render(<RedeemPage token="" cloudEnabled signupEnabled buying="founding" cloudSignIn={<div>form</div>} />);
	const title = screen.getByRole('heading', { level: 1, name: 'Join Founding' });
	const offer = screen.getByText('$99 every 3 months · up to 10 agents · 30-day money-back guarantee');
	expect(title.nextElementSibling).toBe(offer);
	expect(screen.getByText('Already have a workspace? The same form signs you in.')).toBeInTheDocument();
});

test('a buy link for another plan names no Founding price but still tells an existing customer to sign in', () => {
	render(<RedeemPage token="" cloudEnabled signupEnabled buying="team_monthly" cloudSignIn={<div>form</div>} />);
	expect(screen.queryByText(/\$99/)).not.toBeInTheDocument();
	expect(screen.queryByText(/money-back/i)).not.toBeInTheDocument();
	expect(screen.getByText('Already have a workspace? The same form signs you in.')).toBeInTheDocument();
});

test('a buyer who already has a workspace and must pick one is not shown the sign-in hint', async () => {
	render(<RedeemPage token="" cloudEnabled signupEnabled buying="founding" workspaces={[{ slug: 'alpha', name: 'Alpha Support', host: null, roles: ['Admin'], sandbox: false }]} />);
	expect(screen.queryByText('Already have a workspace? The same form signs you in.')).not.toBeInTheDocument();
	expect(await screen.findByRole('button', { name: 'Alpha Support' })).toBeInTheDocument();
});

test('the sign-in brand side shows the Colliedesk wordmark as one named image', () => {
	render(<RedeemPage token="" cloudEnabled cloudSignIn={<div>form</div>} />);
	expect(screen.getByRole('img', { name: 'Colliedesk' })).toBeInTheDocument();
});

test('a visitor from the trial link is greeted as a new team, with what happens next', () => {
	render(<RedeemPage token="" cloudEnabled signupEnabled trial cloudSignIn={<div>form</div>} />);
	expect(screen.getByRole('heading', { level: 1, name: 'Start your free trial' })).toBeInTheDocument();
	expect(screen.getByText('14 days, no card needed. Enter your work email and we will send you a one-time code. Then you name your workspace and the trial starts.')).toBeInTheDocument();
	expect(screen.getByText('Already have a workspace? The same form signs you in.')).toBeInTheDocument();
	expect(screen.queryByText(/one-time link from an admin/i)).not.toBeInTheDocument();
});

test('the trial title needs sign-up; without it the page stays a sign-in', () => {
	render(<RedeemPage token="" cloudEnabled trial cloudSignIn={<div>form</div>} />);
	expect(screen.getByRole('heading', { level: 1, name: 'Sign in to Colliedesk' })).toBeInTheDocument();
});

test('a buy link wins over the trial link: the buyer pays, no trial wording', () => {
	render(<RedeemPage token="" cloudEnabled signupEnabled trial buying="founding" cloudSignIn={<div>form</div>} />);
	expect(screen.getByRole('heading', { level: 1, name: 'Join Founding' })).toBeInTheDocument();
	expect(screen.queryByText(/free trial/i)).not.toBeInTheDocument();
});

// The identity methods are switched on in the identity provider, not in this code, so the page
// cannot know which buttons the form shows and names none.
test('the sign-up hint under the form names no sign-in provider', () => {
	render(<RedeemPage token="" cloudEnabled signupEnabled cloudSignIn={<div>form</div>} />);
	expect(screen.getByText('New? Use this form to start a 14-day trial. No card needed.')).toBeInTheDocument();
	expect(screen.queryByText(/google|microsoft/i)).not.toBeInTheDocument();
});

test('on Colliedesk Cloud the brand side links what general availability guarantees and the status page', () => {
	render(<RedeemPage token="" cloudEnabled hostedCloud cloudSignIn={<div>form</div>} />);
	expect(screen.getByRole('link', { name: 'What general availability guarantees' }))
		.toHaveAttribute('href', 'https://github.com/colliedesk/colliedesk/blob/main/docs/general-availability.md');
	expect(screen.getByRole('link', { name: 'Service status' })).toHaveAttribute('href', 'https://status.colliedesk.com');
	expect(screen.queryByText(/alpha|beta/i)).not.toBeInTheDocument();
});

test('a self-hosted server links the guarantees but not the status page of Colliedesk Cloud', () => {
	render(<RedeemPage token="abc" />);
	expect(screen.getByRole('link', { name: 'What general availability guarantees' })).toBeInTheDocument();
	expect(screen.queryByRole('link', { name: 'Service status' })).not.toBeInTheDocument();
	expect(screen.queryByText(/alpha|beta/i)).not.toBeInTheDocument();
});

test('where sign-up is on, the page links the terms, the privacy policy and the pricing with a short consent line', () => {
	render(<RedeemPage token="" cloudEnabled signupEnabled trial cloudSignIn={<div>form</div>} />);
	expect(screen.getByText(/By continuing you agree to the/)).toHaveTextContent(/^By continuing you agree to the Terms and Privacy Policy\.$/);
	expect(screen.getByRole('link', { name: 'Terms' })).toHaveAttribute('href', 'https://colliedesk.com/terms');
	expect(screen.getByRole('link', { name: 'Privacy Policy' })).toHaveAttribute('href', 'https://colliedesk.com/privacy');
	expect(screen.getByRole('link', { name: 'Pricing' })).toHaveAttribute('href', 'https://colliedesk.com/pricing');
});

test('a self-hosted server without sign-up shows no consent line', () => {
	render(<RedeemPage token="" cloudEnabled={false} />);
	expect(screen.queryByText(/By continuing you agree/)).not.toBeInTheDocument();
});

test('the trial page says in one line what a workspace is', () => {
	render(<RedeemPage token="" cloudEnabled signupEnabled trial cloudSignIn={<div>form</div>} />);
	expect(screen.getByText('A workspace is one shared name, such as Acme Support.')).toBeInTheDocument();
});

test('a new team is told in one line what a workspace is and what to name it', () => {
	render(<RedeemPage token="" cloudEnabled signupEnabled trial cloudSignIn={<div>form</div>} />);
	expect(screen.getByText('Your workspace is your team\'s inbox. Use your company name.')).toBeInTheDocument();
});

// Once the code is entered and the email has no workspace, the page names the step the person is on and drops the
// email step's words (#267): one title, no "one-time code", no "same form signs you in", no "one-time link".
test.each([
	['the trial link', { trial: true }],
	['a plain sign-in', {}],
	['a Founding buy link', { buying: 'founding' }],
] as const)('after the code, %s shows one title, Create your workspace, and no words of the email step', (_way, props) => {
	render(<RedeemPage token="" cloudEnabled signupEnabled signingUp {...props} cloudSignIn={<form aria-label="Sign-up form" />} />);
	const titles = screen.getAllByRole('heading');
	expect(titles).toHaveLength(1);
	expect(titles[0]).toHaveAccessibleName('Create your workspace');
	expect(titles[0]).toHaveFocus();
	const page = document.body.textContent ?? '';
	expect(page).not.toMatch(/one-time code|same form signs you in|one-time link|start your free trial|join founding/i);
	expect(screen.getByText("Your workspace is your team's inbox. Use your company name.")).toBeInTheDocument();
	expect(screen.getByRole('form', { name: 'Sign-up form' })).toBeInTheDocument();
	// The consent line stays: naming the workspace is what starts it.
	expect(screen.getByRole('link', { name: 'Terms' })).toBeInTheDocument();
});

test('a Founding buyer naming the workspace still reads the offer under the title', () => {
	render(<RedeemPage token="" cloudEnabled signupEnabled signingUp buying="founding" cloudSignIn={<div />} />);
	expect(screen.getByText(/\$99 every 3 months/)).toBeInTheDocument();
});

test('back on the email step (another account), the page has its own title and the code line again', () => {
	const { rerender } = render(<RedeemPage token="" cloudEnabled signupEnabled trial signingUp cloudSignIn={<div />} />);
	rerender(<RedeemPage token="" cloudEnabled signupEnabled trial cloudSignIn={<div />} />);
	expect(screen.getByRole('heading', { level: 1, name: 'Start your free trial' })).toBeInTheDocument();
	expect(screen.getByText(/we will send you a one-time code/)).toBeInTheDocument();
	expect(screen.getByText('Already have a workspace? The same form signs you in.')).toBeInTheDocument();
});

test('a workspace chooser is not a naming step, whatever the sign-up form said before', () => {
	render(<RedeemPage token="" cloudEnabled signupEnabled signingUp workspaces={[lotus, kumo]} cloudSignIn={<div />} />);
	expect(screen.queryByRole('heading', { name: 'Create your workspace' })).not.toBeInTheDocument();
});

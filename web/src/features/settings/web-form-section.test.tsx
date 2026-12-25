import { fireEvent, render as renderPlain, screen, waitFor, within } from '@testing-library/react';
import type { ReactElement } from 'react';
import { expect, test, vi } from 'vitest';
import type { WebFormSettings } from '../../api/schemas';
import { SettingsEditsProvider } from './settings-edits';
import { WebFormSection } from './web-form-section';

// A form that exists is saved by the page's Save, which the provider draws.
const render = (ui: ReactElement) => renderPlain(ui, { wrapper: SettingsEditsProvider });

const off: WebFormSettings = { enabled: false, allowed_origins: [], submit_path: '/api/v1/public/forms/acme', request_suggestions: true };
const on: WebFormSettings = { ...off, enabled: true, allowed_origins: ['https://colliedesk.com', 'http://localhost:3000'] };

test('is off by default, shows the state and the address a site posts to', () => {
  render(<WebFormSection settings={off} canManage onSave={vi.fn()} />);
  expect(screen.getByRole('checkbox', { name: /accept web form submissions/i })).not.toBeChecked();
  expect(screen.getByText(/the web form is off/i)).toBeInTheDocument();
  expect(screen.getByRole('textbox', { name: /submit url/i })).toHaveValue(`${window.location.origin}/api/v1/public/forms/acme`);
});

test('turning the form on is one choice and saves at once with Saved and Undo; the sites typed after it wait for Save, one per line', async () => {
  const onSave = vi.fn().mockResolvedValue(undefined);
  const { rerender } = render(<WebFormSection settings={off} canManage onSave={onSave} />);
  fireEvent.click(screen.getByRole('checkbox', { name: /accept web form submissions/i }));
  expect(onSave).toHaveBeenLastCalledWith(true, []);
  expect(screen.queryByRole('region', { name: 'Unsaved changes' })).not.toBeInTheDocument();
  expect(await screen.findByText('Saved')).toBeInTheDocument();
  rerender(<WebFormSection settings={{ ...off, enabled: true }} canManage onSave={onSave} />);
  fireEvent.change(screen.getByRole('textbox', { name: /allowed origins/i }), { target: { value: ' https://colliedesk.com \n\nhttp://localhost:3000\n' } });
  fireEvent.click(screen.getByRole('button', { name: 'Save' }));
  expect(onSave).toHaveBeenLastCalledWith(true, ['https://colliedesk.com', 'http://localhost:3000']);
});

test('turning the form off again keeps the origins, and its Undo turns it back on', async () => {
  const onSave = vi.fn().mockResolvedValue(undefined);
  render(<WebFormSection settings={on} canManage onSave={onSave} />);
  expect(screen.getByRole('checkbox', { name: /accept web form submissions/i })).toBeChecked();
  expect(screen.getByText(/the web form is on/i)).toBeInTheDocument();
  expect(screen.getByRole('textbox', { name: /allowed origins/i })).toHaveValue('https://colliedesk.com\nhttp://localhost:3000');
  fireEvent.click(screen.getByRole('checkbox', { name: /accept web form submissions/i }));
  expect(onSave).toHaveBeenLastCalledWith(false, ['https://colliedesk.com', 'http://localhost:3000']);
  fireEvent.click(await screen.findByRole('button', { name: 'Undo' }));
  await waitFor(() => expect(onSave).toHaveBeenLastCalledWith(true, ['https://colliedesk.com', 'http://localhost:3000']));
});

test('agents see the state read-only', () => {
  render(<WebFormSection settings={on} canManage={false} />);
  expect(screen.getByText(/the web form is on/i)).toBeInTheDocument();
  expect(screen.getByText('https://colliedesk.com')).toBeInTheDocument();
  expect(screen.queryByRole('checkbox')).not.toBeInTheDocument();
  expect(screen.queryByRole('button', { name: 'Save' })).not.toBeInTheDocument();
});

test('the save shows Saving…, refuses a second submit, then Saved until edited', () => {
  const onSave = vi.fn();
  const { rerender } = render(<WebFormSection settings={off} canManage onSave={onSave} save={{ pending: true }} />);
  expect(screen.getByText('Saving…')).toBeInTheDocument();
  fireEvent.submit(screen.getByRole('textbox', { name: /allowed origins/i }));
  expect(onSave).not.toHaveBeenCalled();
  rerender(<WebFormSection settings={off} canManage onSave={onSave} save={{ saved: true }} />);
  expect(screen.getByText('Saved')).toHaveAttribute('role', 'status');
  fireEvent.change(screen.getByRole('textbox', { name: /allowed origins/i }), { target: { value: 'https://new.example.com' } });
  expect(screen.queryByText('Saved')).not.toBeInTheDocument();
});

test('a refused save shows the message', () => {
  render(<WebFormSection settings={off} canManage save={{ error: 'Invalid origin.' }} />);
  expect(screen.getByRole('alert')).toHaveTextContent('Invalid origin.');
});

test('the Embed tab copies the submit URL and shows the code a page posts with, ready to copy', async () => {
  const writeText = vi.fn(() => Promise.resolve());
  Object.defineProperty(navigator, 'clipboard', { configurable: true, value: { writeText } });
  render(<WebFormSection part="embed" settings={on} canManage onSave={vi.fn()} />);
  const url = `${window.location.origin}/api/v1/public/forms/acme`;
  fireEvent.click(screen.getByRole('button', { name: 'Copy submit URL' }));
  expect(writeText).toHaveBeenLastCalledWith(url);
  expect(await screen.findByText('URL copied')).toHaveAttribute('role', 'status');
  const code = screen.getByRole('region', { name: 'Code for your page' });
  expect(code).toHaveTextContent(`fetch('${url}'`);
  expect(code).toHaveTextContent("website: ''");
  expect(code).toHaveTextContent("'Idempotency-Key': key");
  fireEvent.click(screen.getByRole('button', { name: 'Copy code' }));
  expect(writeText).toHaveBeenLastCalledWith(expect.stringContaining(`fetch('${url}'`));
});

test('without the clipboard, the Embed copy buttons say the copy failed', async () => {
  Object.defineProperty(navigator, 'clipboard', { configurable: true, value: undefined });
  render(<WebFormSection part="embed" settings={on} canManage onSave={vi.fn()} />);
  fireEvent.click(screen.getByRole('button', { name: 'Copy submit URL' }));
  expect(await screen.findByText('Could not copy. Select the text and copy it yourself.')).toBeInTheDocument();
  fireEvent.click(screen.getByRole('button', { name: 'Copy code' }));
  // One message at a time: the second failure replaces the first.
  await waitFor(() => {
    const failures = screen.getAllByText('Could not copy. Select the text and copy it yourself.');
    expect(failures).toHaveLength(1);
    expect(failures[0].previousElementSibling).toHaveTextContent('Copy code');
  });
});

test('one copy message at a time: copying the code replaces what copying the URL said', async () => {
  const writeText = vi.fn(() => Promise.resolve());
  Object.defineProperty(navigator, 'clipboard', { configurable: true, value: { writeText } });
  render(<WebFormSection part="embed" settings={on} canManage onSave={vi.fn()} />);
  fireEvent.click(screen.getByRole('button', { name: 'Copy submit URL' }));
  expect(await screen.findByText('URL copied')).toBeInTheDocument();
  fireEvent.click(screen.getByRole('button', { name: 'Copy code' }));
  expect(await screen.findByText('Code copied')).toBeInTheDocument();
  expect(screen.queryByText('URL copied')).toBeNull();
});

test('a form that also answers the workspace\'s older address shows one Submit URL, its own, and keeps the older one under a detail', () => {
  render(<WebFormSection settings={{ ...on, channel_id: '55555555-5555-4555-8555-555555555555', legacy_slug: true }} canManage onSave={vi.fn()} part="embed" />);
  const own = `${window.location.origin}/api/v1/public/web-forms/55555555-5555-4555-8555-555555555555`;
  expect(screen.getByRole('textbox', { name: /^Submit URL/ })).toHaveValue(own);
  expect(screen.getByRole('region', { name: 'Code for your page' })).toHaveTextContent(own);
  const older = screen.getByText('Older address').closest('details') as HTMLElement;
  expect(older).not.toHaveAttribute('open');
  expect(older).toHaveTextContent(`${window.location.origin}${on.submit_path}`);
  expect(within(older).getByRole('button', { name: 'About Older address' })).toHaveAccessibleDescription(/only if your website already sends to it/);
  expect(screen.queryByText(/older one, which this form keeps/)).toBeNull();
});

test('Allowed origins says in plain words which websites it means, with an example', () => {
  render(<WebFormSection settings={off} canManage onSave={vi.fn()} />);
  expect(screen.getByRole('textbox', { name: /Allowed origins/i })).toHaveAccessibleDescription(/^One website per line, like https:\/\/www\.example\.com\. These websites may send this form\. Write only the start of the address/i);
});

test('the form explains itself in plain words first and lets the team try it without a developer', async () => {
  const fetchMock = vi.fn().mockResolvedValue(new Response(JSON.stringify({ ok: true }), { status: 202, headers: { 'Content-Type': 'application/json' } }));
  vi.stubGlobal('fetch', fetchMock);
  render(<WebFormSection settings={on} canManage part="embed" />);
  expect(screen.getByText(/Your website's contact form sends each visitor's email and message here/)).toBeInTheDocument();
  expect(screen.queryByText(/Post JSON/)).not.toBeInTheDocument();
  fireEvent.change(screen.getByRole('textbox', { name: 'Your email' }), { target: { value: 'me@acme.test' } });
  fireEvent.change(screen.getByRole('textbox', { name: 'Message' }), { target: { value: 'Testing the form' } });
  fireEvent.click(screen.getByRole('button', { name: 'Try the form' }));
  expect(await screen.findByRole('status', { name: '' })).toHaveTextContent('It arrived: a conversation from me@acme.test is in your inbox.');
  const [url, init] = fetchMock.mock.calls[0] as [string, RequestInit];
  expect(url).toBe('/api/v1/public/forms/acme');
  expect(JSON.parse(init.body as string)).toEqual({ email: 'me@acme.test', message: 'Testing the form', source: 'Test from Colliedesk', website: '' });
  vi.unstubAllGlobals();
});

test('a tried form that is refused says why', async () => {
  vi.stubGlobal('fetch', vi.fn().mockResolvedValue(new Response(JSON.stringify({ error: { code: 'validation_failed', message: 'Check the highlighted fields.' } }), { status: 422, headers: { 'Content-Type': 'application/json' } })));
  render(<WebFormSection settings={on} canManage part="embed" />);
  fireEvent.change(screen.getByRole('textbox', { name: 'Your email' }), { target: { value: 'nope' } });
  fireEvent.click(screen.getByRole('button', { name: 'Try the form' }));
  expect(await screen.findByRole('alert')).toHaveTextContent('Check the highlighted fields.');
  vi.unstubAllGlobals();
});

test('the code help explains the hidden website field in plain words', () => {
  render(<WebFormSection part="embed" settings={on} canManage onSave={vi.fn()} />);
  const code = screen.getByRole('region', { name: 'Code for your page' });
  expect(within(code).getByText('Send it from a page on an allowed origin.')).toBeInTheDocument();
  expect(within(code).getByRole('button', { name: 'About Code for your page' }))
    .toHaveAccessibleDescription(/Keep the field named website empty: it is a trap for spam bots, and a message with it filled in is thrown away\./);
  expect(code).not.toHaveTextContent('as if stored');
});

const form = '55555555-5555-4555-8555-555555555555';
const channelForm: WebFormSettings = { ...on, channel_id: form, submit_path: `/api/v1/public/web-forms/${form}` };

test('the Embed tab offers article suggestions: on by default, with the code that asks for them and counts the ones that answered', async () => {
  const writeText = vi.fn(() => Promise.resolve());
  Object.defineProperty(navigator, 'clipboard', { configurable: true, value: { writeText } });
  const onSuggestions = vi.fn(() => Promise.resolve());
  render(<WebFormSection part="embed" settings={channelForm} canManage onSave={vi.fn()} onSuggestions={onSuggestions} />);
  const section = screen.getByRole('region', { name: 'Article suggestions' });
  const box = within(section).getByRole('checkbox', { name: 'Suggest articles before a message is sent' });
  expect(box).toBeChecked();
  const base = `${window.location.origin}/api/v1/public/web-forms/${form}`;
  const code = within(section).getByText(/Suggest articles while the visitor writes/);
  expect(code).toHaveTextContent(`fetch('${base}/suggestions'`);
  expect(code).toHaveTextContent(`fetch('${base}/avoided'`);
  expect(code).toHaveTextContent('suggestion_token');
  expect(within(section).getByText('Counted in Results as requests avoided.')).toBeVisible();
  expect(within(section).getByRole('button', { name: 'About Article suggestions' })).toBeInTheDocument();
  fireEvent.click(within(section).getByRole('button', { name: 'Copy code' }));
  expect(writeText).toHaveBeenLastCalledWith(expect.stringContaining(`${base}/suggestions`));
  expect(await within(section).findByText('Code copied')).toBeInTheDocument();

  fireEvent.click(box);
  expect(onSuggestions).toHaveBeenCalledWith(false);
});

test('suggestions turned off hide their code; a role that cannot change the form reads the state', () => {
  const { unmount } = render(<WebFormSection part="embed" settings={{ ...channelForm, request_suggestions: false }} canManage onSave={vi.fn()} onSuggestions={vi.fn()} />);
  const section = screen.getByRole('region', { name: 'Article suggestions' });
  expect(within(section).getByRole('checkbox', { name: 'Suggest articles before a message is sent' })).not.toBeChecked();
  expect(within(section).queryByText(/Suggest articles while the visitor writes/)).toBeNull();
  expect(within(section).queryByRole('button', { name: 'Copy code' })).toBeNull();
  unmount();
  render(<WebFormSection part="embed" settings={channelForm} canManage={false} />);
  expect(screen.getByRole('checkbox', { name: 'Suggest articles before a message is sent' })).toBeDisabled();
});

test('a refused suggestions switch says why', async () => {
  const { InvalidRequestError } = await import('../../api/client');
  render(<WebFormSection part="embed" settings={channelForm} canManage onSave={vi.fn()} onSuggestions={() => Promise.reject(new InvalidRequestError('The form could not be changed.'))} />);
  fireEvent.click(screen.getByRole('checkbox', { name: 'Suggest articles before a message is sent' }));
  expect(await screen.findByRole('alert')).toHaveTextContent('The form could not be changed.');
});

test('the Settings page form and a form without its own address have no suggestions section', () => {
  const { unmount } = render(<WebFormSection settings={channelForm} canManage onSave={vi.fn()} />);
  expect(screen.queryByRole('region', { name: 'Article suggestions' })).toBeNull();
  unmount();
  render(<WebFormSection part="embed" settings={on} canManage onSave={vi.fn()} />);
  expect(screen.queryByRole('region', { name: 'Article suggestions' })).toBeNull();
});

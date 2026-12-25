import { act, fireEvent, screen, waitFor, within } from '@testing-library/react';
import { afterEach, expect, test, vi } from 'vitest';
import { at, desk, pid, procedure, refused, renderPanel, suggestionEstimate, suggestionRun } from './procedures-fixtures';

vi.mock('@tanstack/react-router', async (original) => ({ ...await original<typeof import('@tanstack/react-router')>(), useNavigate: () => vi.fn() }));

afterEach(() => { vi.unstubAllGlobals(); vi.useRealTimers(); window.location.hash = ''; });

const press = (name: string | RegExp) => fireEvent.click(screen.getByRole('button', { name }));
const suggestions = () => screen.getByRole('region', { name: 'Suggestions' });
const posts = (api: ReturnType<typeof desk>) => api.sent.filter((s) => s.method === 'POST');
const written = procedure({ name: 'Refund request', origin: 'history', needs_confirmation: true,
  source_conversations: [{ conversation_id: pid(60), number: 1041, subject: 'Money back for a lamp', resolved_at: at }, { conversation_id: pid(61), number: 1042, subject: null, resolved_at: at }],
  warnings: [{ kind: 'email', value: 'refunds@pay-desk.example' }, { kind: 'link', value: 'https://pay-desk.example/claim' }, { kind: 'number', value: '555 010 4477' }] });

test('the offer stands below an empty page, and says nothing goes live by itself', async () => {
  desk();
  renderPanel();
  expect(await screen.findByRole('heading', { name: 'Or let AI suggest some from your history' })).toBeInTheDocument();
  expect(within(suggestions()).getByText(/AI reads your 200 newest resolved conversations.*Customers' names and contact details are hidden first\.$/)).toBeInTheDocument();
  expect(within(suggestions()).getByText('Nothing goes live by itself.')).toBeInTheDocument();
});

test('with procedures and no run yet, the offer stands under the list without "Or"', async () => {
  desk({ items: [procedure()] });
  renderPanel();
  expect(await screen.findByRole('heading', { name: 'Let AI suggest some from your history' })).toBeInTheDocument();
});

test('a reader is offered nothing', async () => {
  desk();
  renderPanel({ permissions: ['ai_assist:read', 'ai_settings:read'] });
  await screen.findByText('No procedure yet. An admin can write one here.');
  expect(screen.queryByRole('region', { name: 'Suggestions' })).toBeNull();
});

test('after a run the offer is gone and Suggest again waits in the menu', async () => {
  desk({ items: [procedure()], suggestion: suggestionRun({ state: 'finished', written: 1, minutes_left: null }) });
  renderPanel();
  await screen.findByRole('button', { name: 'Open Refund request' });
  expect(screen.queryByRole('region', { name: 'Suggestions' })).toBeNull();
  press('Actions for Procedures');
  fireEvent.click(screen.getByRole('menuitem', { name: 'Suggest again' }));
  expect(await screen.findByRole('dialog', { name: 'Suggest procedures from your history' })).toBeInTheDocument();
});

test('the dialog says what is read, what it costs and where it goes before anything is sent', async () => {
  const api = desk();
  renderPanel();
  await screen.findByRole('region', { name: 'Suggestions' });
  press('Suggest procedures');
  const dialog = await screen.findByRole('dialog', { name: 'Suggest procedures from your history' });
  expect(await within(dialog).findByText('200 conversations')).toBeInTheDocument();
  expect(within(dialog).getByText('About $0.60')).toBeInTheDocument();
  expect(within(dialog).getByText('About 3 min')).toBeInTheDocument();
  expect(within(dialog).getByText('You get up to 8 procedures to read. None is live until you make it so.')).toBeInTheDocument();
  expect(within(dialog).getByText('Sent to Anthropic, with customers\' names and contact details hidden.')).toBeInTheDocument();
  expect(api.sent).toEqual([]);
  fireEvent.click(within(dialog).getByRole('button', { name: 'Suggest for about $0.60' }));
  await waitFor(() => expect(posts(api)).toHaveLength(1));
  expect(posts(api)[0]!.body).toEqual({ confirm: true, estimate_micro_usd: 600_000 });
  expect(posts(api)[0]!.key).toBeTruthy();
  expect(await screen.findByRole('heading', { name: 'Reading your last 200 conversations' })).toBeInTheDocument();
  expect(screen.queryByRole('dialog')).toBeNull();
});

test('on the workspace\'s own key nothing is priced and the button asks to suggest', async () => {
  const api = desk({ estimate: suggestionEstimate({ estimate_micro_usd: null, billed_to: 'workspace', provider_label: 'Office model' }) });
  renderPanel();
  await screen.findByRole('region', { name: 'Suggestions' });
  press('Suggest procedures');
  const dialog = await screen.findByRole('dialog');
  expect(await within(dialog).findByText('Billed by your provider')).toBeInTheDocument();
  expect(within(dialog).queryByText(/\$/)).toBeNull();
  fireEvent.click(within(dialog).getByRole('button', { name: 'Suggest procedures' }));
  await waitFor(() => expect(posts(api)[0]?.body).toEqual({ confirm: true, estimate_micro_usd: null }));
});

test('with included AI the button does not name a price', async () => {
  desk({ estimate: suggestionEstimate({ allowance_left_micro_usd: 5_000_000 }) });
  renderPanel();
  await screen.findByRole('region', { name: 'Suggestions' });
  press('Suggest procedures');
  const dialog = await screen.findByRole('dialog');
  await within(dialog).findByText('About $0.60');
  expect(within(dialog).getByRole('button', { name: 'Suggest procedures' })).toBeEnabled();
});

test.each([
  ['not enough history', { enough: false, available: 12 }, /12 resolved conversations have a reply from your team\. Suggestions need 20\./],
  ['allowance short', { allowance_short: true, allowance_left_micro_usd: 100_000 }, /This month's included AI cannot pay for it\./],
])('%s blocks the start and says why', async (_name, change, words) => {
  desk({ estimate: suggestionEstimate(change) });
  renderPanel();
  await screen.findByRole('region', { name: 'Suggestions' });
  press('Suggest procedures');
  const dialog = await screen.findByRole('dialog');
  expect(await within(dialog).findByText(words)).toBeInTheDocument();
  expect(within(dialog).getByRole('button', { name: /^Suggest/ })).toBeDisabled();
});

test('an estimate that changed is read again and said', async () => {
  let reads = 0;
  desk({ answer: (sent) => {
    if (sent.path === '/api/v1/ai/procedures/suggestions/estimate') reads += 1;
    if (sent.method === 'POST') return refused('estimate_changed', 'The estimate changed.');
    return undefined;
  } });
  renderPanel();
  await screen.findByRole('region', { name: 'Suggestions' });
  press('Suggest procedures');
  const dialog = await screen.findByRole('dialog');
  fireEvent.click(await within(dialog).findByRole('button', { name: 'Suggest for about $0.60' }));
  expect(await within(dialog).findByRole('alert')).toHaveTextContent('The estimate changed. Check it and start again.');
  await waitFor(() => expect(reads).toBeGreaterThan(1));
});

test('a run already going closes the dialog and shows it', async () => {
  const api = desk({ answer: (sent) => {
    if (sent.method === 'POST') { api.state.suggestion = suggestionRun(); return refused('already_running', 'A run is live.'); }
    return undefined;
  } });
  renderPanel();
  await screen.findByRole('region', { name: 'Suggestions' });
  press('Suggest procedures');
  fireEvent.click(await within(await screen.findByRole('dialog')).findByRole('button', { name: 'Suggest for about $0.60' }));
  expect(await screen.findByRole('heading', { name: 'Reading your last 200 conversations' })).toBeInTheDocument();
  expect(screen.queryByRole('dialog')).toBeNull();
});

test('a refused start stays in the dialog with the server\'s reason', async () => {
  desk({ answer: (sent) => (sent.method === 'POST' ? refused('ai_allowance_reached', 'This month\'s included AI is used up.', 402) : undefined) });
  renderPanel();
  await screen.findByRole('region', { name: 'Suggestions' });
  press('Suggest procedures');
  const dialog = await screen.findByRole('dialog');
  fireEvent.click(await within(dialog).findByRole('button', { name: 'Suggest for about $0.60' }));
  expect(await within(dialog).findByRole('alert')).toHaveTextContent('included AI is used up');
});

test('reading has no count to show, so it says what it reads and shows no bar', async () => {
  desk({ suggestion: suggestionRun({ conversations: 180 }) });
  renderPanel();
  expect(await screen.findByRole('heading', { name: 'Reading your last 180 conversations' })).toBeInTheDocument();
  expect(within(suggestions()).getByText('About 2 min left. You can leave this page.')).toBeInTheDocument();
  expect(within(suggestions()).queryByRole('progressbar')).toBeNull();
});

test('writing counts the procedure being written out of the kinds found', async () => {
  desk({ suggestion: suggestionRun({ conversations_read: 200, kinds: 5, written: 1 }) });
  renderPanel();
  expect(await screen.findByRole('heading', { name: 'Writing procedure 2 of 5' })).toBeInTheDocument();
  const bar = within(suggestions()).getByRole('progressbar', { name: 'Procedures written' });
  expect(bar).toHaveAttribute('aria-valuenow', '1');
  expect(bar).toHaveAttribute('aria-valuemax', '5');
});

test('the list reads itself again while a run goes, and stops once it ended', async () => {
  vi.useFakeTimers({ shouldAdvanceTime: true });
  const api = desk({ suggestion: suggestionRun() });
  renderPanel();
  await screen.findByRole('heading', { name: 'Reading your last 200 conversations' });
  api.state.suggestion = suggestionRun({ state: 'finished', written: 1, minutes_left: null });
  api.state.items = [written];
  await act(() => vi.advanceTimersByTimeAsync(3_500));
  expect(await screen.findByRole('button', { name: 'Open Refund request' })).toBeInTheDocument();
  expect(screen.getByText('1 suggestion from your history. Read it before you make it live.')).toBeInTheDocument();
  const reads = vi.mocked(fetch).mock.calls.length;
  await act(() => vi.advanceTimersByTimeAsync(20_000));
  expect(vi.mocked(fetch).mock.calls.length).toBe(reads);
});

test('Stop ends the run and keeps what was written', async () => {
  const api = desk({ items: [written], suggestion: suggestionRun({ conversations_read: 200, kinds: 3, written: 1 }) });
  renderPanel();
  await screen.findByRole('region', { name: 'Suggestions' });
  press('Stop');
  await waitFor(() => expect(api.sent).toEqual([expect.objectContaining({ method: 'PATCH', path: `/api/v1/ai/procedures/suggestions/${pid(70)}`, body: { state: 'cancelled' } })]));
  expect(await screen.findByRole('heading', { name: 'Stopped. 1 suggestion is below.' })).toBeInTheDocument();
  // "Below" is the list: the card stays above it.
  const card = screen.getByRole('region', { name: 'Suggestions' });
  expect(card.compareDocumentPosition(screen.getByRole('list', { name: 'Procedures' })) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy();
});

test('a run stopped before anything was written says nothing was added', async () => {
  desk({ suggestion: suggestionRun({ state: 'cancelled', minutes_left: null }) });
  renderPanel();
  expect(await screen.findByRole('heading', { name: 'Stopped. Nothing was added.' })).toBeInTheDocument();
});

test('too little history says how much there is and how much is needed', async () => {
  desk({ suggestion: suggestionRun({ state: 'too_few', conversations: 12, minutes_left: null }) });
  renderPanel();
  expect(await screen.findByRole('heading', { name: 'Not enough history yet' })).toBeInTheDocument();
  expect(screen.getByText('12 resolved conversations have a reply from your team. Suggestions need 20. Until then, write the first one yourself.')).toBeInTheDocument();
});

test.each([
  ['ai_failed', 'The AI provider\'s answer could not be used. Nothing was added.'],
  ['workspace_locked', 'The workspace is locked. Nothing was added.'],
  ['interrupted', 'Colliedesk could not finish. Nothing was added.'],
  ['ai_allowance_reached', 'This month\'s included AI is used up. Nothing was added.'],
  ['ai_feature_off', 'Reply drafts have no model now. Nothing was added.'],
  ['procedure_limit', 'There is no room for more procedures. Nothing was added.'],
  ['internal', 'Colliedesk could not finish. Nothing was added.'],
  ['auth', 'The AI provider refused the key. Check it in Providers. Nothing was added.'],
  ['permission', 'The AI provider refused the key. Check it in Providers. Nothing was added.'],
  ['quota_exhausted', 'The AI provider account is out of credit. Nothing was added.'],
  ['unavailable', 'The AI provider did not answer. Nothing was added.'],
])('a run that failed (%s) says why and offers another try', async (code, words) => {
  desk({ suggestion: suggestionRun({ state: 'failed', error_code: code, minutes_left: null }) });
  renderPanel();
  expect(await screen.findByRole('heading', { name: 'Suggestions stopped' })).toBeInTheDocument();
  expect(within(suggestions()).getByRole('alert')).toHaveTextContent(words);
  press('Try again');
  expect(await screen.findByRole('dialog', { name: 'Suggest procedures from your history' })).toBeInTheDocument();
});

test('a run that failed after writing some does not say nothing was added', async () => {
  desk({ items: [written], suggestion: suggestionRun({ state: 'failed', error_code: 'ai_failed', written: 1, minutes_left: null }) });
  renderPanel();
  await screen.findByRole('heading', { name: 'Suggestions stopped' });
  expect(within(suggestions()).getByRole('alert')).toHaveTextContent('The AI provider\'s answer could not be used. 1 suggestion is below.');
});

test('a run that found no kind of request says so', async () => {
  desk({ suggestion: suggestionRun({ state: 'finished', conversations_read: 200, minutes_left: null }) });
  renderPanel();
  expect(await screen.findByRole('heading', { name: 'Nothing to suggest' })).toBeInTheDocument();
});

test('asking again when the procedures cover every kind says there is nothing new', async () => {
  desk({ items: [procedure()], suggestion: suggestionRun({ state: 'finished', conversations_read: 200, minutes_left: null }) });
  renderPanel();
  expect(await screen.findByRole('heading', { name: 'Nothing new to suggest' })).toBeInTheDocument();
  expect(within(suggestions()).getByText('AI found no new kind of request to write a procedure for.')).toBeInTheDocument();
});

test('kinds that could not be written are not said to be covered', async () => {
  desk({ items: [procedure()], suggestion: suggestionRun({ state: 'finished', conversations_read: 200, kinds: 2, minutes_left: null }) });
  renderPanel();
  expect(await screen.findByRole('heading', { name: 'Nothing to suggest' })).toBeInTheDocument();
});

test('a suggestion is marked, is read before it is made live, and the page says how many wait', async () => {
  desk({ items: [written, procedure({ id: pid(2), name: 'Late delivery', origin: 'history', needs_confirmation: true }), procedure({ id: pid(3), name: 'Old one', origin: 'history' })] });
  renderPanel();
  await screen.findByRole('button', { name: 'Open Refund request' });
  expect(screen.getByText('2 suggestions from your history. Read each one before you make it live.')).toBeInTheDocument();
  const row = screen.getByRole('button', { name: 'Open Refund request' }).closest('li') as HTMLElement;
  expect(within(row).getByText('Suggested from your history')).toBeInTheDocument();
  expect(within(row).queryByRole('button', { name: 'Make Refund request live' })).toBeNull();
  fireEvent.click(within(row).getByRole('button', { name: 'Read Refund request' }));
  expect(await screen.findByRole('heading', { name: 'Refund request' })).toBeInTheDocument();
});

test('an edited suggestion offers Make live like any other', async () => {
  desk({ items: [procedure({ ...written, version: 2 })] });
  renderPanel();
  expect(await screen.findByRole('button', { name: 'Make Refund request live' })).toBeInTheDocument();
});

test('the editor of a suggestion shows where it came from and what to check', async () => {
  desk({ items: [written] });
  renderPanel();
  fireEvent.click(await screen.findByRole('button', { name: 'Read Refund request' }));
  expect(await screen.findByText('Suggested from 2 of your conversations.')).toBeInTheDocument();
  expect(screen.getByText(/Read every step before you make it live/)).toBeInTheDocument();
  const check = screen.getByRole('group', { name: 'Check these before you make it live.' });
  expect(within(check).getByText('refunds@pay-desk.example')).toBeInTheDocument();
  expect(within(check).getByText('(email address)')).toBeInTheDocument();
  expect(within(check).getByText('(link)')).toBeInTheDocument();
  expect(within(check).getByText('(number)')).toBeInTheDocument();
  press('Show the 2');
  const sheet = await screen.findByRole('dialog', { name: 'Refund request: written from 2 conversations' });
  expect(within(sheet).getByRole('link', { name: 'Money back for a lamp' })).toHaveAttribute('href', `/conversations/${pid(60)}`);
  expect(within(sheet).getByText(/#1041/)).toBeInTheDocument();
  // A subject the person may not read is not shown: its number still is.
  expect(within(sheet).getByText(/#1042/)).toBeInTheDocument();
});

test('a person who has confirmed it sees no more checks', async () => {
  desk({ items: [procedure({ ...written, needs_confirmation: false, live_version: 1 })] });
  renderPanel();
  fireEvent.click(await screen.findByRole('button', { name: 'Open Refund request' }));
  await screen.findByRole('heading', { name: 'Refund request' });
  expect(screen.queryByText(/Suggested from/)).toBeNull();
  expect(screen.queryByText('Check these before you make it live.')).toBeNull();
});

test('the first time live needs the person to tick that they read it', async () => {
  const api = desk({ items: [written] });
  renderPanel();
  fireEvent.click(await screen.findByRole('button', { name: 'Read Refund request' }));
  await screen.findByRole('heading', { name: 'Refund request' });
  press('Make live');
  const dialog = await screen.findByRole('alertdialog', { name: 'Make “Refund request” live?' });
  const confirm = within(dialog).getByRole('button', { name: 'Make live' });
  expect(confirm).toBeDisabled();
  fireEvent.click(within(dialog).getByRole('checkbox', { name: 'I read every step, and this is how we work.' }));
  fireEvent.click(confirm);
  await waitFor(() => expect(api.sent[0]?.body).toEqual({ updated_at: at, live: true, confirm_live: true }));
});

test('an edited suggestion confirms in the same dialog from its row', async () => {
  const api = desk({ items: [procedure({ ...written, version: 2 })] });
  renderPanel();
  fireEvent.click(await screen.findByRole('button', { name: 'Make Refund request live' }));
  const dialog = await screen.findByRole('alertdialog');
  fireEvent.click(within(dialog).getByRole('checkbox', { name: 'I read every step, and this is how we work.' }));
  fireEvent.click(within(dialog).getByRole('button', { name: 'Make live' }));
  await waitFor(() => expect(api.sent[0]?.body).toEqual({ updated_at: at, live: true, confirm_live: true }));
});

test('a procedure a person wrote asks for no tick', async () => {
  desk({ items: [procedure()] });
  renderPanel();
  fireEvent.click(await screen.findByRole('button', { name: 'Make Refund request live' }));
  const dialog = await screen.findByRole('alertdialog');
  expect(within(dialog).queryByRole('checkbox')).toBeNull();
});

// Suggest again is at the top of the page: what came of it stands there too, above a list of any length.
test.each([
  ['nothing new', { state: 'finished', kinds: 0 }, 'Nothing new to suggest'],
  ['a failure', { state: 'failed', error_code: 'ai_failed' }, 'Suggestions stopped'],
  ['a stop', { state: 'cancelled' }, 'Stopped. Nothing was added.'],
  ['too little history', { state: 'too_few', conversations: 12 }, 'Not enough history yet'],
] as const)('the card of a run that ended with %s is above the list', async (_, run, heading) => {
  desk({ items: [procedure()], suggestion: suggestionRun({ ...run, minutes_left: null }) });
  renderPanel();
  await screen.findByRole('heading', { name: heading });
  expect(suggestions().compareDocumentPosition(screen.getByRole('list', { name: 'Procedures' })) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy();
});

test('with reply drafts off the dialog says so and opens where they are turned on', async () => {
  desk({ answer: (sent) => (sent.path === '/api/v1/ai/procedures/suggestions/estimate' ? refused('ai_feature_off', 'This AI feature is off in this workspace, or its provider is gone.') : undefined) });
  const { onOpenFeatures } = renderPanel();
  await screen.findByRole('region', { name: 'Suggestions' });
  press('Suggest procedures');
  const dialog = await screen.findByRole('dialog');
  expect(await within(dialog).findByRole('alert')).toHaveTextContent('Reply drafts are off. Turn them on first, then suggest.');
  expect(within(dialog).queryByRole('button', { name: 'Try again' })).toBeNull();
  fireEvent.click(within(dialog).getByRole('button', { name: 'Open Features' }));
  expect(onOpenFeatures).toHaveBeenCalled();
  expect(screen.queryByRole('dialog')).toBeNull();
});

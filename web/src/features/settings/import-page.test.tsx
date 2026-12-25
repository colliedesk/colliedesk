import { cleanup, fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import { expect, test, vi } from 'vitest';
import { undoReportSchema } from '../../api/imports';
import type { ImportJob, ImportPreview, ImportReport, PortalHelpCenter } from '../../api/imports';
import { ImportPage } from './import-page';
import type { ImportPageProps } from './import-page';
import { currentJob } from './import-route';

const preview: ImportPreview = {
  domain: 'acme.freshdesk.com', account_id: 777, source: 'freshdesk:account:777',
  agents: [{ id: 101, name: 'Alice', email: 'alice@acme.example', active: true }], companies: 2, contacts: 3,
  tickets_outside_archive: 4800, highest_listed_ticket_id: 5000, archive: 'readable', canned_responses: 'readable', knowledge_base: 'none',
  rate_limit_per_minute: 100, api_calls: 9, checked_at: '2026-10-22T08:00:00Z',
};

function job(change: Partial<ImportJob> = {}): ImportJob {
  return {
    id: '11111111-1111-4111-8111-111111111111', kind: 'import', source: 'freshdesk', domain: 'acme.freshdesk.com', account_source: 'freshdesk:account:777',
    undo_of: null, state: 'previewed', phase: 'preview', options: {}, preview, progress: null, status: null, error_code: null, error_message: null, imported_conversations: null,
    has_key: true, has_interim_report: false, has_report: false, cancel_requested: false, next_run_at: null, created_by: null,
    created_at: '2026-10-22T08:00:00Z', started_at: null, finished_at: null, updated_at: '2026-10-22T08:00:00Z', sync: null, ...change,
  };
}

function page(props: Partial<ImportPageProps> = {}) {
  const handlers = { onPreview: vi.fn(), onStart: vi.fn(), onCancel: vi.fn(), onSetKey: vi.fn(), onUndo: vi.fn(), onNewImport: vi.fn(),
    onSyncNow: vi.fn(), onPauseSync: vi.fn(), onSwitch: vi.fn() };
  render(<ImportPage isAdmin history={[]} timezone="UTC" {...handlers} {...props} />);
  return handlers;
}

test('an agent is told to ask an admin and sees no form', () => {
  page({ isAdmin: false });
  expect(screen.getByText(/Only a workspace admin can import/)).toBeInTheDocument();
  expect(screen.queryByLabelText('Freshdesk address')).not.toBeInTheDocument();
});

test('the account is read only from a Freshdesk address and a key, and the key is never shown', () => {
  const { onPreview } = page();
  expect(screen.getByLabelText('API key of a Freshdesk admin')).toHaveAttribute('type', 'password');
  // The Free plan has no API, but only a Free account needs to hear it: Read account says so when it happens.
  expect(screen.queryByText(/Free plan has no API/)).not.toBeInTheDocument();
  fireEvent.change(screen.getByLabelText('Freshdesk address'), { target: { value: 'acme.zendesk.com' } });
  fireEvent.change(screen.getByLabelText('API key of a Freshdesk admin'), { target: { value: 'secret' } });
  fireEvent.click(screen.getByRole('button', { name: 'Read account' }));
  expect(screen.getByRole('alert')).toHaveTextContent('<account>.freshdesk.com');
  expect(onPreview).not.toHaveBeenCalled();
    fireEvent.change(screen.getByLabelText('Freshdesk address'), { target: { value: 'https://Acme.freshdesk.com/' } });
  fireEvent.click(screen.getByRole('button', { name: 'Read account' }));
  expect(onPreview).toHaveBeenCalledWith('acme.freshdesk.com', 'secret', undefined, true);
});

test('the old help center address is optional and goes with the preview as a host', () => {
  const { onPreview } = page();
  fireEvent.change(screen.getByLabelText('Freshdesk address'), { target: { value: 'acme.freshdesk.com' } });
  fireEvent.change(screen.getByLabelText('API key of a Freshdesk admin'), { target: { value: 'secret' } });
  fireEvent.change(screen.getByLabelText('Old help center address (optional)'), { target: { value: ' https://Support.Acme.com/ ' } });
  fireEvent.click(screen.getByRole('button', { name: 'Read account' }));
  expect(onPreview).toHaveBeenCalledWith('acme.freshdesk.com', 'secret', 'support.acme.com', true);
});

test('the preview shows what Freshdesk holds before anything is written', () => {
  const { onStart } = page({ job: job() });
  const ledger = screen.getByRole('table');
  expect(within(ledger).getByRole('row', { name: /Tickets/ })).toHaveTextContent('at least 4,800');
  expect(within(ledger).getByRole('row', { name: /Contacts/ })).toHaveTextContent('3');
  expect(within(ledger).queryByRole('columnheader', { name: 'In Colliedesk' })).not.toBeInTheDocument();
  expect(screen.getByText(/Tickets updated in the last 90 days come first/)).toBeInTheDocument();
  fireEvent.click(screen.getByRole('button', { name: 'Start import' }));
  expect(onStart).toHaveBeenCalledWith(job().id);
});

test('a plan that does not allow the archive API gets a calm note, not a warning about the key', () => {
  page({ job: job({ preview: { ...preview, archive: 'refused', canned_responses: 'refused' } }) });
  const note = screen.getByText(/Freshdesk doesn’t let this plan read archived tickets/);
  expect(note.closest('.warning-note')).toBeNull();
  expect(note).toHaveTextContent('listed in the report so you can check them');
  expect(note).toHaveTextContent('Everything else imports normally');
  expect(screen.queryByText(/This key cannot read archived tickets/)).not.toBeInTheDocument();
  // A key that cannot read something else still warns.
  expect(screen.getByText(/cannot read canned responses/).closest('.warning-note')).not.toBeNull();
});

test('the preview gives an honest time range before Start import, and says the page can be closed', () => {
  // 388 tickets x 2.4 requests = 931.2 requests, at 45 to 80 requests a minute on a 100-a-minute plan: 11.6 to 20.7 minutes.
  page({ job: job({ preview: { ...preview, tickets_outside_archive: 388, highest_listed_ticket_id: 388, rate_limit_per_minute: 100 } }) });
  expect(screen.getByText(/about 12 to 21 minutes/)).toBeInTheDocument();
  expect(screen.getByText(/newest tickets arrive within the first minute/i)).toBeInTheDocument();
  expect(screen.getByText(/use the inbox while it runs/)).toBeInTheDocument();
  expect(screen.getByText(/You can close this page/)).toBeInTheDocument();
});

test('without a known rate limit the estimate assumes 50 to 100 requests a minute', () => {
  // 931.2 requests at 22.5 to 80 a minute: 11.6 to 41.4 minutes.
  page({ job: job({ preview: { ...preview, tickets_outside_archive: 388, highest_listed_ticket_id: 388, rate_limit_per_minute: 0 } }) });
  expect(screen.getByText(/about 12 to 42 minutes/)).toBeInTheDocument();
});

test('a running import lists its steps with their state, offers the inbox and says the page can be closed', () => {
  const { onCancel } = page({ report: { status: 'INTERIM', interim: true, tickets: { source: 5, imported: 5, failed: 0 } }, job: job({ state: 'running', phase: 'full', has_interim_report: true,
    progress: { step: 'importing tickets', done: 25, total: 100, api_calls: 75, eta_seconds: 600, updated_at: '2026-10-22T08:05:00Z' } }) });
  const steps = screen.getByRole('list', { name: 'Import steps' });
  const items = within(steps).getAllByRole('listitem');
  expect(items.map((item) => item.querySelector('[data-step-name]')?.textContent)).toEqual([
    'Tickets from the last 90 days', 'Contacts and companies', 'Saved replies', 'Finding older tickets', 'Help center', 'Older tickets']);
  expect(items.map((item) => item.getAttribute('data-state'))).toEqual(['done', 'done', 'done', 'done', 'done', 'current']);
  expect(items[0]).toHaveTextContent('Done');
  expect(items[0]).toHaveTextContent('5 tickets');
  expect(items[5]).toHaveAttribute('aria-current', 'step');
  expect(items[5]).toHaveTextContent('25 of 100');
  expect(screen.getByRole('progressbar', { name: 'Older tickets' })).toHaveAttribute('aria-valuenow', '25');
  expect(screen.getByRole('status')).toHaveTextContent('The recent tickets are in');
  expect(screen.getByRole('link', { name: 'Open the inbox' })).toHaveAttribute('href', '/');
  expect(screen.getByText(/About 10 minutes left/)).toBeInTheDocument();
  expect(screen.getByText(/You can close this page/)).toBeInTheDocument();
  expect(screen.getByText('75 requests to Freshdesk so far.')).toBeInTheDocument();
  fireEvent.click(screen.getByRole('button', { name: 'Stop import' }));
  expect(onCancel).toHaveBeenCalledWith(job().id);
});

test('the first pass shows the recent tickets as the current step and the rest as waiting', () => {
  page({ job: job({ state: 'running', phase: 'recent', progress: { step: 'importing tickets', done: 3, total: 40, api_calls: 12, updated_at: '2026-10-22T08:05:00Z' } }) });
  const items = within(screen.getByRole('list', { name: 'Import steps' })).getAllByRole('listitem');
  expect(items.map((item) => item.getAttribute('data-state'))).toEqual(['current', 'waiting', 'waiting', 'waiting', 'waiting', 'waiting']);
  expect(items[0]).toHaveTextContent('3 of 40');
  expect(screen.getByRole('link', { name: 'Open the inbox' })).toHaveAttribute('href', '/');
});

test('a pause for Freshdesk’s rate limit is a quiet line that calls it normal', () => {
  page({ job: job({ state: 'running', phase: 'full', progress: { step: 'importing tickets', done: 25, total: 100, api_calls: 75, rate_limit_until: '2999-01-01T00:00:00Z', updated_at: '2026-10-22T08:05:00Z' } }) });
  expect(screen.getByText(/^Freshdesk paused the import until .+; it resumes by itself\.$/)).toBeVisible();
  expect(screen.getByRole('button', { name: 'About Paused import' })).toHaveAccessibleDescription(/This is normal and automatic; the import continues by itself and the page can be closed\./);
});

test('a wait for Freshdesk says when the import tries again', () => {
  page({ job: job({ state: 'retry_wait', phase: 'full', error_code: 'freshdesk_unavailable', next_run_at: '2026-10-22T09:30:00Z' }) });
  expect(screen.getByText(/Freshdesk did not answer. The import tries again at/)).toBeInTheDocument();
});

test('an end the server could not record waits to try again and does not blame Freshdesk', () => {
  page({ job: job({ state: 'retry_wait', phase: 'full', error_code: 'end_failed', next_run_at: '2026-10-22T09:30:00Z' }) });
  expect(screen.getByText(/The server could not record the end of the import. It tries again at/)).toBeInTheDocument();
  expect(screen.queryByText(/Freshdesk did not answer/)).not.toBeInTheDocument();
});

test('an import whose end kept failing says so once, shows its report and offers a new import', () => {
  const report: ImportReport = { status: 'OK', tickets: { source: 10, imported: 10, failed: 0 }, messages: { source: 30, imported: 30, failed: 0 } };
  page({ job: job({ state: 'failed', phase: 'full', has_report: true, imported_conversations: 10, error_code: 'end_failed', error_message: 'end import job: refused' }), report });
  expect(screen.getByRole('alert')).toHaveTextContent('The server could not record the end of the import.');
  expect(screen.getAllByText(/nothing is copied twice/)).toHaveLength(1);
  expect(within(screen.getByRole('row', { name: /Tickets/ })).getAllByRole('cell').map((cell) => cell.textContent)).toEqual(['10', '10', '—']);
  expect(screen.getByRole('button', { name: 'New import' })).toBeInTheDocument();
});

test('a preview the server could not save says Freshdesk was read and offers to try again', () => {
  page({ job: job({ state: 'failed', phase: 'preview', error_code: 'end_failed', error_message: 'save the preview: refused' }) });
  expect(screen.getByRole('alert')).toHaveTextContent('Freshdesk was read, but the server could not record what it found.');
  expect(screen.queryByText(/Freshdesk could not be read/)).not.toBeInTheDocument();
  expect(screen.getByRole('button', { name: 'Try again' })).toBeInTheDocument();
});

test('an import that lost its key asks for it again and goes on', () => {
  const { onSetKey } = page({ job: job({ state: 'waiting_key', phase: 'full', has_key: false }) });
  fireEvent.change(screen.getByLabelText('API key of a Freshdesk admin'), { target: { value: 'again' } });
  fireEvent.click(screen.getByRole('button', { name: 'Continue import' }));
  expect(onSetKey).toHaveBeenCalledWith(job().id, 'again');
});

test('a finished import compares Freshdesk with Colliedesk, downloads its report and is undone only after a confirmation', () => {
  const report: ImportReport = { status: 'FAILED', tickets: { source: 10, imported: 9, failed: 1 }, messages: { source: 30, imported: 30, failed: 0 } };
  const { onUndo } = page({ job: job({ state: 'finished', phase: 'full', status: 'FAILED', has_report: true }), report });
  expect(screen.getByRole('heading', { name: 'Import incomplete' })).toBeInTheDocument();
  const tickets = screen.getByRole('row', { name: /Tickets/ });
  expect(within(tickets).getAllByRole('cell').map((cell) => cell.textContent)).toEqual(['10', '9', '1']);
  expect(screen.getByRole('link', { name: 'Download report' })).toHaveAttribute('href', `/api/v1/imports/${job().id}/report?format=markdown`);
  fireEvent.click(screen.getByRole('button', { name: 'Undo import' }));
  expect(onUndo).not.toHaveBeenCalled();
  expect(screen.getByText(/Suggested procedures from it that nobody edited or made live move to the trash/)).toBeInTheDocument();
  fireEvent.click(screen.getByRole('button', { name: 'Remove imported data' }));
  expect(onUndo).toHaveBeenCalledWith(job().id);
});

test('a plan without API calls says to start a Freshdesk trial, and the imported data can be undone', () => {
  const { onNewImport } = page({ job: job({ state: 'failed', phase: 'full', has_interim_report: true, imported_conversations: 120, error_code: 'freshdesk_plan_no_api', error_message: 'this Freshdesk plan has no API calls' }) });
  expect(screen.getByText(/120 conversations from this account are in your inbox/)).toBeInTheDocument();
  expect(screen.getByRole('alert')).toHaveTextContent('Start a 14-day trial of a higher Freshdesk plan');
  expect(screen.getByRole('heading', { name: 'Your Freshdesk plan has no API access' })).toBeInTheDocument();
  expect(screen.getByRole('button', { name: 'Undo import' })).toBeInTheDocument();
  fireEvent.click(screen.getByRole('button', { name: 'New import' }));
  expect(onNewImport).toHaveBeenCalled();
});

test('a preview that ended without starting does not hide the import before it, unless it was just asked for', () => {
  const done = job({ id: '22222222-2222-4222-8222-222222222222', state: 'finished', phase: 'full', status: 'OK' });
  const refused = job({ state: 'failed', phase: 'preview' });
  expect(currentJob([refused, done])?.id).toBe(done.id);
  expect(currentJob([refused, done], refused.id)?.id).toBe(refused.id);
  expect(currentJob([refused])?.id).toBe(refused.id);
  // The preview asked for became the import, and its undo is newer: the undo leads.
  const undo = job({ id: '33333333-3333-4333-8333-333333333333', kind: 'undo', phase: 'undo', state: 'finished', undo_of: done.id });
  expect(currentJob([undo, done], done.id)?.id).toBe(undo.id);
});

test('the page is about the import still open, else the newest', () => {
  const finished = job({ id: '22222222-2222-4222-8222-222222222222', state: 'finished' });
  const waiting = job({ state: 'waiting_key' });
  expect(currentJob([finished, waiting])?.id).toBe(waiting.id);
  expect(currentJob([finished])?.id).toBe(finished.id);
  expect(currentJob([])).toBeUndefined();
});

test('a finished step never shows a full bar, and a step of unknown size shows no bar', () => {
  page({ job: job({ state: 'running', phase: 'full', progress: { step: 'checking ticket ids', done: 1, total: 1, api_calls: 3, updated_at: '2026-10-22T08:05:00Z' } }) });
  expect(screen.queryByRole('progressbar')).not.toBeInTheDocument();
  expect(screen.getByRole('listitem', { current: 'step' })).toHaveTextContent('Finding older tickets');
  expect(screen.getByRole('listitem', { current: 'step' })).toHaveTextContent('1 of 1');
});

test('a key Freshdesk refused while reading the account is a preview to try again, not a stopped import', () => {
  const { onNewImport } = page({ job: job({ state: 'failed', phase: 'preview', error_code: 'freshdesk_key_rejected', account_source: null }),
    history: [job({ id: '22222222-2222-4222-8222-222222222222', state: 'failed', phase: 'preview' })] });
  expect(screen.getByRole('heading', { name: 'Could not read your Freshdesk account' })).toBeInTheDocument();
  fireEvent.click(screen.getByRole('button', { name: 'Try again' }));
  expect(onNewImport).toHaveBeenCalled();
  expect(screen.queryByRole('heading', { name: 'Earlier imports' })).not.toBeInTheDocument();
});

test('trying again keeps the address that was typed', () => {
  page({ job: job({ state: 'failed', phase: 'preview', domain: 'beta.freshdesk.com' }), connecting: true });
  expect(screen.getByLabelText('Freshdesk address')).toHaveValue('beta.freshdesk.com');
});

test('a finished import says where the old help center addresses and links lead now', () => {
  const links = {
    status: 'UNVERIFIED', detail: ['1 link(s) were left as written; a Freshdesk one stops working when the Freshdesk account closes.'],
    help_center: 'https://acme.help.example.net',
    old_addresses: { found: 36, redirected: 36, languages: ['en', 'es'], unmapped: [] },
    rewritten: { articles: 2, saved_replies: 1, links: 5 },
    left: [{ entity: 'kb_article', freshdesk_id: '101', url: 'https://acme.freshdesk.com/support/solutions/articles/999-gone', reason: 'not_imported' }],
  };
  page({ job: job({ state: 'finished', phase: 'full', status: 'OK', has_report: true }), report: { status: 'OK', links } });
  const section = screen.getByRole('region', { name: 'Old help center links' });
  expect(section).toHaveTextContent('36 of 36 old addresses lead to their new page on https://acme.help.example.net.');
  expect(section).toHaveTextContent('5 Freshdesk links in 2 articles and 1 saved reply now point at the help center.');
  expect(section).toHaveTextContent('1 link(s) were left as written');
  expect(within(section).getByText('Needs a look')).toBeInTheDocument();
});

test('a finished import says which Search Console tokens it carried over from the old help center', async () => {
  const searchConsole = { status: 'OK', source: 'acme.freshdesk.com', google: 'carried', bing: 'not_found', detail: [] };
  page({ job: job({ state: 'finished', phase: 'full', status: 'OK', has_report: true }), report: { status: 'OK', search_console: searchConsole } });
  const section = await screen.findByRole('region', { name: 'Search Console' });
  expect(section).toHaveTextContent('Google: carried over to Settings → Help center → Search Console.');
  expect(section).toHaveTextContent('Bing: no verification tag in the old help center.');
  cleanup();
  page({ job: job({ state: 'finished', phase: 'full', status: 'OK', has_report: true }), report: { status: 'OK', search_console: { ...searchConsole, status: 'UNVERIFIED', google: 'not_found',
    detail: ['The old help center\'s home page answered HTTP 404, so its Search Console tokens were not read.'] } } });
  expect(await screen.findByRole('region', { name: 'Search Console' })).toHaveTextContent('answered HTTP 404');
});

test('a finished import says which tabs of the old help center it carried over to Brand and lists the links it had no place for', async () => {
  const notCopied = Array.from({ length: 7 }, (_, at) => ({ label: at ? `Link ${at}` : 'Tickets', url: at ? `http://acme.example/${at}` : '/support/tickets', reason: at ? 'not https' : 'Colliedesk has no such page' }));
  const portalHome = { status: 'OK', source: 'acme.freshdesk.com', tabs: { home: 'carried', solutions: 'same_as_default', home_label: 'Start' }, not_copied: notCopied, detail: [] };
  page({ job: job({ state: 'finished', phase: 'full', status: 'OK', has_report: true }), report: { status: 'OK', portal_home: portalHome } });
  const section = await screen.findByRole('region', { name: 'Old help center home page' });
  expect(section).toHaveTextContent('All good');
  expect(section).toHaveTextContent('Home tab: "Start" carried over to Brand.');
  expect(section).toHaveTextContent('Solutions tab: same as the default, nothing to change.');
  expect(section).toHaveTextContent('Not copied (7)');
  expect(within(section).getByText('/support/tickets').closest('li')).toHaveTextContent('Tickets /support/tickets — Colliedesk has no such page');
  // Five are listed; the rest wait behind Show 2 more.
  expect(within(section).getByText('Show 2 more')).toBeInTheDocument();
  expect(within(section).getByRole('link', { name: 'Open Brand settings' })).toHaveAttribute('href', '/knowledge/settings');
  cleanup();
  page({ job: job({ state: 'finished', phase: 'full', status: 'OK', has_report: true }), report: { status: 'OK', portal_home: { status: 'UNVERIFIED', source: 'acme.freshdesk.com', not_copied: [],
    detail: ['The old help center\'s home page answered HTTP 404, so nothing of its look was carried over.'] } } });
  const unread = await screen.findByRole('region', { name: 'Old help center home page' });
  expect(unread).toHaveTextContent('Needs a look');
  expect(unread).toHaveTextContent('The old home page could not be read, so nothing here was copied.');
  expect(unread).toHaveTextContent('answered HTTP 404');
  expect(unread).not.toHaveTextContent('Home tab');
  cleanup();
  // Nothing to change and nothing left behind: no way on is offered.
  page({ job: job({ state: 'finished', phase: 'full', status: 'OK', has_report: true }), report: { status: 'OK', portal_home: { status: 'OK', source: 'acme.freshdesk.com',
    tabs: { home: 'same_as_default', solutions: 'already_set' }, not_copied: [], detail: [] } } });
  const quiet = await screen.findByRole('region', { name: 'Old help center home page' });
  expect(quiet).toHaveTextContent('Solutions tab: Brand already had a label, so it was kept.');
  expect(within(quiet).queryByRole('link')).not.toBeInTheDocument();
});

test('a finished import says what became of the old help center\'s contact link, and where to check it', async () => {
  const home = (contact: object | undefined, more: object = {}) => ({ status: 'OK', source: 'acme.freshdesk.com', ...(contact ? { contact } : {}), not_copied: [], detail: [], ...more });
  const said = async (section: object) => {
    page({ job: job({ state: 'finished', phase: 'full', status: 'OK', has_report: true }), report: { status: 'OK', portal_home: section } });
    const region = await screen.findByRole('region', { name: 'Old help center home page' });
    const text = region.textContent;
    const brand = within(region).queryByRole('link', { name: 'Open Brand settings' })?.getAttribute('href');
    cleanup();
    return { text, brand };
  };
  const mailto = await said(home({ state: 'carried', kind: 'mailto' }));
  expect(mailto.text).toContain('All good');
  expect(mailto.text).toContain('Contact link: the old email address carried over to Brand.');
  expect(mailto.brand).toBe('/knowledge/settings');
  expect((await said(home({ state: 'carried', kind: 'https' }))).text).toContain('Contact link: the old contact page carried over to Brand.');
  expect((await said(home({ state: 'already_set', kind: 'mailto' }))).text).toContain('Contact link: Brand already had one, so it was kept.');
  const none = await said(home({ state: 'not_found' }));
  expect(none.text).toContain('Contact link: none on the old help center.');
  expect(none.brand).toBeUndefined();
  const refused = await said(home({ state: 'invalid' }, {
    not_copied: [{ label: 'Submit a ticket', url: 'https://acme.freshdesk.com/support/tickets/new', reason: "the help center's request form is off: turn on Customer requests in Knowledge base -> Settings -> Help center (Customer requests)" }],
  }));
  expect(refused.text).toContain('Contact link: found, but not carried over (see Not copied).');
  expect(refused.text).toContain('Not copied (1)');
  expect(refused.text).toContain('Submit a ticket https://acme.freshdesk.com/support/tickets/new — the help center\'s request form is off');
  expect(refused.brand).toBe('/knowledge/settings');
});

test('an old home page that could not be read says so, with why, and nothing about the contact link', async () => {
  page({ job: job({ state: 'finished', phase: 'full', status: 'OK', has_report: true }), report: { status: 'OK', portal_home: {
    status: 'UNVERIFIED', source: 'acme.freshdesk.com', contact: { state: 'not_found' }, not_copied: [], detail: ['The old help center\'s home page answered HTTP 404.'] } } });
  const region = await screen.findByRole('region', { name: 'Old help center home page' });
  expect(region).toHaveTextContent('Needs a look');
  expect(region).toHaveTextContent('The old home page could not be read, so nothing here was copied.');
  expect(region).toHaveTextContent('answered HTTP 404');
  expect(region).not.toHaveTextContent('Contact link');
  expect(within(region).getByRole('link', { name: 'Open Brand settings' })).toHaveAttribute('href', '/knowledge/settings');
});

test('links rewritten in translations are counted where they were', () => {
  const links = {
    status: 'OK', detail: [], help_center: 'https://acme.help.example.net',
    old_addresses: { found: 4, redirected: 4, languages: ['es'], unmapped: [] },
    rewritten: { articles: 2, translations: 1, saved_replies: 0, links: 4 }, left: [],
  };
  page({ job: job({ state: 'finished', phase: 'full', status: 'OK', has_report: true }), report: { status: 'OK', links } });
  expect(screen.getByRole('region', { name: 'Old help center links' })).toHaveTextContent('4 Freshdesk links in 2 articles, 1 translation and 0 saved replies now point at the help center.');
});

test('old addresses that lead to more than one help center are counted by help center, not named by the primary address', () => {
  const links = {
    status: 'OK', detail: [], help_center: 'https://acme.help.example.net',
    old_addresses: { found: 36, redirected: 36, languages: ['en'], unmapped: [] },
    rewritten: { articles: 2, saved_replies: 1, links: 5 }, left: [],
    help_centers: [
      { help_center_id: '11111111-1111-4111-8111-111111111111', name: 'Acme support', address: 'https://acme.help.example.net', open: true, redirected: 30 },
      { help_center_id: '33333333-3333-4333-8333-333333333333', name: 'Partners', address: 'https://acme.help.example.net/partners', open: true, redirected: 6 },
    ],
  };
  page({ job: job({ state: 'finished', phase: 'full', status: 'OK', has_report: true }), report: { status: 'OK', links } });
  const section = screen.getByRole('region', { name: 'Old help center links' });
  expect(section).toHaveTextContent('36 of 36 old addresses lead to their new page on 2 help centers.');
  expect(section).not.toHaveTextContent('on https://acme.help.example.net');
  cleanup();
  page({ job: job({ state: 'finished', phase: 'full', status: 'OK', has_report: true }), report: { status: 'OK', links: { ...links, help_centers: links.help_centers.slice(0, 1) } } });
  expect(screen.getByRole('region', { name: 'Old help center links' })).toHaveTextContent('36 of 36 old addresses lead to their new page on https://acme.help.example.net.');
  cleanup();
  page({ job: job({ state: 'finished', phase: 'full', status: 'OK', has_report: true }), report: { status: 'OK', links: { ...links, help_centers: null } } });
  expect(screen.getByRole('region', { name: 'Old help center links' })).toHaveTextContent('36 of 36 old addresses lead to their new page on https://acme.help.example.net.');
  // A help center that is off, or that only links lead to, takes no old address, so it is not counted.
  cleanup();
  const off = { help_center_id: '44444444-4444-4444-8444-444444444444', name: 'Hardware store', address: 'https://acme.help.example.net/hardware', open: false, redirected: 0 };
  const linksOnly = { ...links.help_centers[1], redirected: 0 };
  page({ job: job({ state: 'finished', phase: 'full', status: 'OK', has_report: true }), report: { status: 'OK', links: { ...links, help_centers: [{ ...links.help_centers[0], redirected: 36 }, off, linksOnly] } } });
  expect(screen.getByRole('region', { name: 'Old help center links' })).toHaveTextContent('36 of 36 old addresses lead to their new page on https://acme.help.example.net.');
  // When every old address leads to one help center that is not the primary, the sentence names that one.
  cleanup();
  page({ job: job({ state: 'finished', phase: 'full', status: 'OK', has_report: true }), report: { status: 'OK', links: { ...links, help_centers: [{ ...links.help_centers[0], redirected: 0 }, { ...links.help_centers[1], redirected: 36 }] } } });
  expect(screen.getByRole('region', { name: 'Old help center links' })).toHaveTextContent('36 of 36 old addresses lead to their new page on https://acme.help.example.net/partners.');
});

test('without a help center address the links section names none', () => {
  const links = {
    status: 'UNVERIFIED', detail: [], help_center: '',
    old_addresses: { found: 4, redirected: 0, languages: [], unmapped: [] },
    rewritten: { articles: 0, saved_replies: 0, links: 0 }, left: [],
  };
  page({ job: job({ state: 'finished', phase: 'full', status: 'OK', has_report: true }), report: { status: 'OK', links } });
  const section = screen.getByRole('region', { name: 'Old help center links' });
  expect(section).toHaveTextContent('0 of 4 old addresses lead to their new page.');
  expect(section).not.toHaveTextContent(' on .');
});

test('a finished import names the help center each Freshdesk portal became', () => {
  const helpCenters: PortalHelpCenter[] = [
    { portal_id: 6, portal_name: 'Help desk', name_from_freshdesk: true, categories: 3, help_center_name: 'Acme support', primary: true, status: 'primary' },
    { portal_id: 5, portal_name: 'Hardware store', name_from_freshdesk: true, categories: 2, help_center_name: 'Hardware store', handle: 'hardware-store', primary: false, status: 'created' },
    { portal_id: 9, portal_name: 'Portal 9', name_from_freshdesk: false, categories: 1, primary: false, status: 'over_limit' },
  ];
  page({ job: job({ state: 'finished', phase: 'full', status: 'OK', has_report: true }), report: { status: 'OK', knowledge_base: { help_centers: helpCenters } } });
  const section = screen.getByRole('region', { name: 'Help centers from Freshdesk portals' });
  const lines = within(section).getAllByRole('listitem').map((item) => item.textContent);
  expect(lines).toEqual([
    'Help desk (Freshdesk portal 6, 3 categories): on the primary help center, Acme support',
    'Hardware store (Freshdesk portal 5, 2 categories): made the help center Hardware store at /hardware-store',
    'Portal 9 (Freshdesk portal 9, 1 category): on the primary help center: a workspace has at most 20 help centers',
  ]);
  expect(section).toHaveTextContent('Freshdesk gave no name for portal 9');
  expect(section).toHaveTextContent('A help center the import makes starts off: turn it on in Knowledge base → Settings → Help centers.');
});

test('the preview says which Freshdesk portals get a help center of their own', () => {
  page({ job: job({ preview: { ...preview, knowledge_base: 'readable', help_centers: [
    { portal_id: 6, portal_name: 'Help desk', name_from_freshdesk: true, categories: 3, primary: true, status: 'primary' },
    { portal_id: 5, portal_name: 'Hardware store', name_from_freshdesk: true, categories: 2, primary: false, status: 'planned' },
  ] } }) });
  const section = screen.getByRole('region', { name: 'Help centers from Freshdesk portals' });
  expect(section).toHaveTextContent('Hardware store (Freshdesk portal 5, 2 categories): gets a help center of its own');
});

test('an import run again, with no portal left on the primary, still says how to turn on its help centers', () => {
  page({ job: job({ state: 'finished', phase: 'full', status: 'OK', has_report: true }), report: { status: 'OK', knowledge_base: { help_centers: [
    { portal_id: 5, portal_name: 'Hardware store', name_from_freshdesk: true, categories: 2, help_center_name: 'Hardware store', handle: 'hardware-store', primary: false, status: 'existing' },
    { portal_id: 7, portal_name: 'Partners', name_from_freshdesk: true, categories: 1, help_center_name: 'Partners', handle: 'partners', primary: false, status: 'existing' },
  ] } } });
  const section = screen.getByRole('region', { name: 'Help centers from Freshdesk portals' });
  expect(within(section).getAllByRole('listitem')).toHaveLength(2);
  expect(section).toHaveTextContent('A help center the import makes starts off: turn it on in Knowledge base → Settings → Help centers.');
});

test('an account with one Freshdesk portal shows no help center section', () => {
  page({ job: job({ state: 'finished', phase: 'full', status: 'OK', has_report: true }), report: { status: 'OK', knowledge_base: { help_centers: [
    { portal_id: 6, portal_name: 'Help desk', name_from_freshdesk: true, categories: 3, help_center_name: 'Acme support', primary: true, status: 'primary' },
  ] } } });
  expect(screen.queryByRole('region', { name: 'Help centers from Freshdesk portals' })).not.toBeInTheDocument();
});

test('an import without a knowledge base shows no links section', () => {
  page({ job: job({ state: 'finished', phase: 'full', status: 'OK', has_report: true }), report: { status: 'OK' } });
  expect(screen.queryByRole('region', { name: 'Old help center links' })).not.toBeInTheDocument();
});

test('the undo question is brought into view with the safe answer focused', () => {
  page({ job: job({ state: 'finished', phase: 'full', status: 'OK', has_report: true }) });
  fireEvent.click(screen.getByRole('button', { name: 'Undo import' }));
  expect(screen.getByRole('button', { name: 'Keep' })).toHaveFocus();
});

test('after an undo the page offers a new import, and a failed undo can be tried again', () => {
  const undone = job({ id: '33333333-3333-4333-8333-333333333333', kind: 'undo', undo_of: job().id, state: 'finished', phase: 'undo', has_report: true });
  const { onNewImport } = page({ job: undone, undoReport: { conversations: 300, contacts: 120 }, history: [undone, job({ state: 'finished', status: 'OK', phase: 'full' })] });
  expect(screen.getByRole('status')).toHaveTextContent('300 conversations and 120 contacts');
  fireEvent.click(screen.getByRole('button', { name: 'New import' }));
  expect(onNewImport).toHaveBeenCalled();
  expect(within(screen.getByRole('region', { name: 'Earlier imports' })).getByRole('list')).toHaveTextContent('Removed');
});

test('an undo says which suggested procedures went and which were kept', () => {
  const undone = job({ id: '33333333-3333-4333-8333-333333333333', kind: 'undo', undo_of: job().id, state: 'finished', phase: 'undo', has_report: true });
  const report = undoReportSchema.parse({ conversations: 3, contacts: 1, suggested_procedures: 2, kept_suggested_procedures: [{ name: 'Refund request', live: true }, { name: 'Late delivery', live: false }] });
  page({ job: undone, undoReport: report });
  expect(screen.getByRole('status')).toHaveTextContent('2 suggested procedures moved to the trash. Kept: Refund request (live), Late delivery.');
});

test('an undo with only kept suggestions says they were kept', () => {
  const undone = job({ id: '33333333-3333-4333-8333-333333333333', kind: 'undo', undo_of: job().id, state: 'finished', phase: 'undo', has_report: true });
  page({ job: undone, undoReport: undoReportSchema.parse({ conversations: 3, contacts: 1, suggested_procedures: 0, kept_suggested_procedures: [{ name: 'Refund request', live: true }] }) });
  expect(screen.getByRole('status')).toHaveTextContent('Kept the suggested procedures your team changed or made live: Refund request (live).');
});

test('a failed undo can be tried again', () => {
  const { onUndo } = page({ job: job({ id: '33333333-3333-4333-8333-333333333333', kind: 'undo', undo_of: job().id, state: 'failed', phase: 'undo' }) });
  fireEvent.click(screen.getByRole('button', { name: 'Try undo again' }));
  expect(onUndo).toHaveBeenCalledWith(job().id);
});

const undoJob = (over: Partial<ImportJob>) => job({ id: '33333333-3333-4333-8333-333333333333', kind: 'undo', undo_of: job().id, phase: 'undo', ...over });

test('a stopped undo says so and can be tried again', () => {
  const { onUndo } = page({ job: undoJob({ state: 'cancelled', error_code: 'end_failed' }) });
  expect(screen.queryByText('Removing the imported data…')).not.toBeInTheDocument();
  expect(screen.getByText('The undo stopped before it finished. Try it again; what it already removed stays removed.')).toBeInTheDocument();
  expect(screen.queryByRole('alert')).not.toBeInTheDocument();
  fireEvent.click(screen.getByRole('button', { name: 'Try undo again' }));
  expect(onUndo).toHaveBeenCalledWith(job().id);
});

test('an undo that finished without a report says the import is removed', () => {
  const { onNewImport } = page({ job: undoJob({ state: 'finished', has_report: false }) });
  expect(screen.getByRole('status')).toHaveTextContent('Import removed. What your team changed since stays.');
  fireEvent.click(screen.getByRole('button', { name: 'New import' }));
  expect(onNewImport).toHaveBeenCalled();
});

test('an undo that waits says why and when it tries again', () => {
  page({ job: undoJob({ state: 'retry_wait', error_code: 'end_failed', next_run_at: '2026-10-22T09:05:00Z' }) });
  expect(screen.getByText(/^The server could not record the end of the undo\. It tries again at .*9:05/)).toBeInTheDocument();
  cleanup();
  page({ job: undoJob({ state: 'retry_wait', error_code: 'import_running_elsewhere', next_run_at: '2026-10-22T09:05:00Z' }) });
  expect(screen.getByText(/^Another import or undo is running in this workspace\. This one starts at .*9:05/)).toBeInTheDocument();
});

test('an import refused for storage says what to do and leads to the plan on the hosted cloud', () => {
  page({ showBilling: true, job: job({ state: 'failed', phase: 'full', error_code: 'storage_cap', has_interim_report: true }) });
  expect(screen.getByRole('alert')).toHaveTextContent('Move to a plan with more storage');
  expect(screen.getAllByRole('link', { name: 'Plan and billing' }).at(-1)).toHaveAttribute('href', '/settings/billing');
});

test('a recent pass that found nothing says so instead of sending the team to an empty inbox', () => {
  page({ report: { status: 'INTERIM', interim: true, tickets: { source: 0, imported: 0, failed: 0 } },
    job: job({ state: 'running', phase: 'full', has_interim_report: true, progress: { step: 'listing tickets', done: 0, total: 0, api_calls: 9, updated_at: '2026-10-22T08:05:00Z' } }) });
  expect(screen.getByRole('status')).toHaveTextContent('No ticket changed in the last 90 days');
  expect(screen.queryByRole('link', { name: 'Open the inbox' })).not.toBeInTheDocument();
});

test('an import stopped before any ticket still offers its undo: contacts and saved replies come first', () => {
  page({ job: job({ state: 'cancelled', phase: 'full', imported_conversations: 0 }) });
  expect(screen.getByRole('button', { name: 'Undo import' })).toBeInTheDocument();
  expect(screen.queryByText(/conversations from this account are in your inbox/)).not.toBeInTheDocument();
});

test('a wrong address is pointed at on its field', () => {
  page();
  fireEvent.change(screen.getByLabelText('Freshdesk address'), { target: { value: 'acme.zendesk.com' } });
  fireEvent.click(screen.getByRole('button', { name: 'Read account' }));
  const field = screen.getByLabelText('Freshdesk address');
  expect(field).toHaveAttribute('aria-invalid', 'true');
  expect(field).toHaveFocus();
  expect(field).toHaveAccessibleDescription(/<account>.freshdesk.com/);
  fireEvent.change(field, { target: { value: 'acme.freshdesk.com' } });
  fireEvent.click(screen.getByRole('button', { name: 'Read account' }));
  expect(screen.getByLabelText('API key of a Freshdesk admin')).toHaveAttribute('aria-invalid', 'true');
});

const archiveOnlyReport = (change: Partial<ImportReport> = {}): ImportReport => ({
  status: 'UNVERIFIED', tickets: { source: 388, imported: 388, failed: 0, unresolved_ids: ['32', '34', '44'] },
  verification: { tickets: { verified: false, cause: 'archive_refused' }, contacts: { verified: true }, saved_replies: { verified: true }, knowledge_base: { verified: true } }, ...change,
});

test('an import that only lacks the archive the plan refuses is done, with a short note on what to check', () => {
  page({ job: job({ state: 'finished', phase: 'full', status: 'UNVERIFIED', has_report: true }), report: archiveOnlyReport() });
  expect(screen.getByRole('heading', { name: 'Import done' })).toBeInTheDocument();
  expect(screen.queryByRole('heading', { name: /not verified/ })).not.toBeInTheDocument();
  const note = screen.getByText(/Freshdesk doesn’t let this plan read archived tickets/);
  expect(note).toHaveTextContent('3 ticket numbers');
  expect(within(note).getByRole('link', { name: 'report' })).toHaveAttribute('href', `/api/v1/imports/${job().id}/report?format=markdown`);
  expect(screen.getByRole('link', { name: 'Open the inbox' })).toHaveClass('primary-action');
});

test('an unverified import with any other cause keeps saying not verified', () => {
  const other = archiveOnlyReport({ verification: { tickets: { verified: false, cause: 'archive_refused' }, contacts: { verified: false }, saved_replies: { verified: true }, knowledge_base: { verified: true } } });
  page({ job: job({ state: 'finished', phase: 'full', status: 'UNVERIFIED', has_report: true }), report: other });
  expect(screen.getByRole('heading', { name: 'Import done, not verified' })).toBeInTheDocument();
  cleanup();
  page({ job: job({ state: 'finished', phase: 'full', status: 'UNVERIFIED', has_report: true }), report: archiveOnlyReport({ verification: undefined }) });
  expect(screen.getByRole('heading', { name: 'Import done, not verified' })).toBeInTheDocument();
});

test('undo is a quiet link below the report, not a button beside the downloads, and still asks first', () => {
  const { onUndo } = page({ job: job({ state: 'finished', phase: 'full', status: 'OK', has_report: true }), report: { status: 'OK' } });
  const undo = screen.getByRole('button', { name: 'Undo import' });
  expect(undo).not.toHaveClass('danger-action');
  expect(undo.closest('.import-actions')).toBeNull();
  fireEvent.click(undo);
  expect(onUndo).not.toHaveBeenCalled();
  fireEvent.click(screen.getByRole('button', { name: 'Remove imported data' }));
  expect(onUndo).toHaveBeenCalledWith(job().id);
});

// The page around the import (Settings → Data, settings-route.test.tsx, or a step of the setup flow) has the
// title and the frame; the import itself has neither.
test('the import has no title or settings menu of its own, and the import itself is there', () => {
  page();
  expect(screen.queryByRole('heading', { level: 1 })).not.toBeInTheDocument();
  expect(screen.queryByRole('navigation', { name: 'Settings sections' })).not.toBeInTheDocument();
  // The flow owns the page's one main landmark.
  expect(screen.queryByRole('main')).not.toBeInTheDocument();
  expect(screen.getByLabelText('Freshdesk address')).toBeInTheDocument();
  expect(screen.getByRole('button', { name: 'Read account' })).toBeInTheDocument();
});

test('a Free plan account hears that it has no API when Read account fails on it, with the way forward', () => {
  page({ job: job({ state: 'failed', phase: 'preview', error_code: 'freshdesk_plan_no_api', error_message: 'this Freshdesk plan has no API calls' }) });
  expect(screen.getByRole('heading', { name: 'Your Freshdesk plan has no API access' })).toBeInTheDocument();
  expect(screen.getByRole('alert')).toHaveTextContent('Start a 14-day trial of a higher Freshdesk plan, then try again during the trial.');
});

// Each row of the import keeps its label and one line of 60 characters or less; what it explained below that line is the
// accessible description of the control it is about, in a help tip.
test('connecting leads with one line, and what the server does first is the heading’s tip', () => {
  page();
  expect(screen.getByText('Nothing is written until you start the import.')).toBeVisible();
  expect(screen.getByRole('button', { name: 'About Connect your Freshdesk account' })).toHaveAccessibleDescription('First the server reads your account and shows what it found.');
});

test('the API key says where to find it in one line, and how it is kept in its tip', () => {
  page();
  expect(screen.getByText('Profile picture → Profile settings → Your API Key.')).toBeVisible();
  expect(screen.getByLabelText('API key of a Freshdesk admin')).toHaveAccessibleDescription(
    /Profile picture → Profile settings → Your API Key\..*The key is encrypted on the server and erased when the import ends\./);
});

test('the old help center address says when to fill it in one line, and what it changes in its tip', () => {
  page();
  expect(screen.getByText('Only if it had a domain of its own.')).toBeVisible();
  expect(screen.getByLabelText('Old help center address (optional)')).toHaveAccessibleDescription(
    /Only if it had a domain of its own\..*Its links in your articles and saved replies then point at the new help center too\./);
});

test('why the ticket count is "at least" is the tip of the Tickets note, which stays one line', () => {
  page({ job: job() });
  expect(screen.getByText('Archived tickets are counted in the report.')).toBeVisible();
  expect(screen.getByRole('button', { name: 'About Tickets' })).toHaveAccessibleDescription(
    'Freshdesk does not count archived tickets ahead of time; the import finds them and the report counts them.');
});

test('a lost key says so in one line, and that the import goes on where it stopped is the heading’s tip', () => {
  page({ job: job({ state: 'waiting_key', phase: 'full', has_key: false }) });
  expect(screen.getByText('The server restarted and no longer holds the key.')).toBeVisible();
  expect(screen.getByRole('button', { name: 'About Enter the API key again' })).toHaveAccessibleDescription('The import goes on where it stopped.');
});

test('the request count stays its own line while the import is paused for Freshdesk', () => {
  page({ job: job({ state: 'running', phase: 'full', progress: { step: 'importing tickets', done: 25, total: 100, api_calls: 75, rate_limit_until: '2999-01-01T00:00:00Z', updated_at: '2026-10-22T08:05:00Z' } }) });
  expect(screen.getByText('75 requests to Freshdesk so far.')).toBeVisible();
  expect(screen.getByText('You can close this page; the import keeps running.')).toBeVisible();
});

// Settings → Data and the setup flow's import step (#267): what the plan gives the import, the import, then the path
// off Freshdesk at the team's own pace, in the same order whatever state the job is in.
test.each([
  ['no import yet', undefined],
  ['a preview read', job()],
  ['an import running', job({ state: 'running', phase: 'full' })],
  ['an import finished', job({ state: 'finished', phase: 'full', has_report: true })],
  ['an import that failed', job({ state: 'failed', phase: 'full', error_code: 'unavailable', error_message: 'Freshdesk did not answer' })],
] as const)('with %s, the plan lines lead, the import follows, and the path off Freshdesk comes after', (_state, current) => {
  page({ job: current, planLines: <p className="plan-line">Plan line</p> });
  const move = screen.getByRole('region', { name: 'Move at your own pace' });
  expect(within(move).getAllByRole('listitem')).toHaveLength(3);
  const card = document.querySelector('.settings-card[aria-labelledby="import-current-heading"]')!;
  const plan = screen.getByText('Plan line');
  expect(plan.compareDocumentPosition(card) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy();
  expect(card.compareDocumentPosition(move) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy();
  cleanup();
});

test('someone who cannot import sees neither the plan lines nor the path off Freshdesk', () => {
  page({ isAdmin: false, planLines: <p>Plan line</p> });
  expect(screen.queryByText('Plan line')).not.toBeInTheDocument();
  expect(screen.queryByRole('region', { name: 'Move at your own pace' })).not.toBeInTheDocument();
});

// #98: an import kept in sync with Freshdesk until the team switches.
const sync = (change: Partial<NonNullable<ImportJob['sync']>> = {}): NonNullable<ImportJob['sync']> => ({
  state: 'on', last_synced_at: '2026-10-22T09:41:00Z', next_sync_at: '2026-10-22T09:46:00Z', changed_last_pass: 3, behind: 0,
  last_error_code: null, last_error_message: null, last_error_at: null, key_kept_since: '2026-10-22T08:00:00Z', switched_at: null, accepted_incomplete: false, ...change,
});
const syncing = (change: Partial<NonNullable<ImportJob['sync']>> = {}, jobChange: Partial<ImportJob> = {}) => job({
  state: 'syncing', phase: 'sync', options: { keep_in_sync: true }, status: 'OK', has_report: true, started_at: '2026-10-22T08:00:00Z', sync: sync(change), ...jobChange,
});
const okReport: ImportReport = { status: 'OK', tickets: { source: 10, imported: 10, failed: 0 } };

test('the form keeps Colliedesk in sync until the team switches, unless unticked', () => {
  const { onPreview } = page();
  const keep = screen.getByRole('checkbox', { name: 'Keep Colliedesk in sync with Freshdesk until you switch' });
  expect(keep).toBeChecked();
  expect(keep).toHaveAccessibleDescription(/Your team keeps replying in Freshdesk until then\./);
  fireEvent.change(screen.getByLabelText('Freshdesk address'), { target: { value: 'acme.freshdesk.com' } });
  fireEvent.change(screen.getByLabelText('API key of a Freshdesk admin'), { target: { value: 'secret' } });
  fireEvent.click(keep);
  fireEvent.click(screen.getByRole('button', { name: 'Read account' }));
  expect(onPreview).toHaveBeenCalledWith('acme.freshdesk.com', 'secret', undefined, false);
});

test('the preview and the first passes say the sync comes after the import', () => {
  page({ job: job({ options: { keep_in_sync: true } }) });
  expect(screen.getByText('Stays in sync with Freshdesk until you switch.')).toBeInTheDocument();
  cleanup();
  page({ job: job({ state: 'running', phase: 'full', options: { keep_in_sync: true }, sync: sync({ state: 'importing' }) }) });
  expect(screen.getByText('Sync with Freshdesk starts when the import ends.')).toBeInTheDocument();
  expect(screen.queryByRole('heading', { name: 'Sync with Freshdesk' })).toBeNull();
  cleanup();
  page({ job: job({ options: {} }) });
  expect(screen.queryByText('Stays in sync with Freshdesk until you switch.')).toBeNull();
});

test('in sync, the page says when it last synced and what comes next, with the first import below', () => {
  const { onSyncNow, onPauseSync } = page({ job: syncing(), report: okReport });
  expect(screen.getByRole('heading', { name: 'Sync with Freshdesk' })).toBeInTheDocument();
  expect(screen.getByRole('status')).toHaveTextContent('In sync');
  expect(screen.getByText(/last synced Oct 22, 9:41 AM/)).toBeInTheDocument();
  const facts = screen.getByRole('row', { name: /Next sync/ });
  expect(facts).toHaveTextContent('Oct 22, 9:46 AM');
  expect(screen.getByRole('row', { name: /Changed in the last sync/ })).toHaveTextContent('3 tickets');
  expect(screen.getByRole('row', { name: /Behind/ })).toHaveTextContent('None');
  expect(screen.getByRole('row', { name: /Freshdesk key/ })).toHaveTextContent('Kept since Oct 22, 8:00 AM');
  fireEvent.click(screen.getByRole('button', { name: 'Sync now' }));
  expect(onSyncNow).toHaveBeenCalledWith(job().id);
  fireEvent.click(screen.getByRole('button', { name: 'Pause sync' }));
  expect(onPauseSync).toHaveBeenCalledWith(job().id, true);
  // The first import's report stays below, with its undo, without a second way on.
  expect(screen.getByRole('heading', { name: /Import complete/ })).toBeInTheDocument();
  expect(screen.getByRole('button', { name: 'Undo import' })).toBeInTheDocument();
  expect(screen.queryByRole('link', { name: 'Open the inbox' })).toBeNull();
  expect(screen.queryByRole('button', { name: 'New import' })).toBeNull();
  // The steps off Freshdesk say the sync replaces importing again.
  expect(screen.getByText('Colliedesk stays in sync every 5 minutes')).toBeInTheDocument();
  // Undo while syncing stops the sync first, in the same step.
  fireEvent.click(screen.getByRole('button', { name: 'Undo import' }));
  expect(screen.getByRole('group', { name: 'Undo import' })).toHaveTextContent('Sync stops first.');
});

test('while a pass runs, I have switched is still there and Sync now waits', () => {
  page({ job: syncing({ state: 'running', behind: 2 }, { state: 'running', progress: { step: 'importing tickets', done: 12, total: 40, api_calls: 20, updated_at: '2026-10-22T09:41:00Z' } }) });
  expect(screen.getByRole('status')).toHaveTextContent('Syncing now');
  expect(screen.getByText(/12 of 40 changed tickets/)).toBeInTheDocument();
  expect(screen.getByRole('button', { name: 'Syncing…' })).toBeDisabled();
  expect(screen.getByRole('button', { name: 'I have switched' })).toBeEnabled();
  expect(screen.getByRole('row', { name: /Behind/ })).toHaveTextContent('2 tickets');
});

test('a paused sync resumes, and keeps replies in Freshdesk meanwhile', () => {
  const { onPauseSync } = page({ job: syncing({ state: 'paused' }, { state: 'sync_paused' }) });
  expect(screen.getByText('Replies stay in Freshdesk while sync is paused.')).toBeInTheDocument();
  expect(screen.getByRole('row', { name: /Behind/ })).toHaveTextContent('Not counted while paused');
  fireEvent.click(screen.getByRole('button', { name: 'Resume sync' }));
  expect(onPauseSync).toHaveBeenCalledWith(job().id, false);
});

test('a sync paused because the storage is full says how to go on', () => {
  page({ job: syncing({ state: 'paused', last_error_code: 'storage_cap' }, { state: 'sync_paused' }), showBilling: true });
  expect(screen.getByRole('alert')).toHaveTextContent('does not fit the attachment storage of your plan');
  expect(screen.getByRole('link', { name: 'Plan and billing' })).toHaveAttribute('href', '/settings/billing');
  expect(screen.getByRole('button', { name: 'Resume sync' })).toHaveClass('primary-action');
});

test('a key Freshdesk refused during the sync is asked for again', () => {
  const { onSetKey } = page({ job: syncing({ state: 'waiting_key', last_error_code: 'freshdesk_key_rejected' }, { state: 'waiting_key', has_key: false }) });
  expect(screen.getByRole('alert')).toHaveTextContent('Freshdesk refused the API key: it was changed or revoked.');
  const submit = screen.getByRole('button', { name: 'Continue sync' });
  expect(submit).toBeDisabled();
  fireEvent.change(screen.getByLabelText('API key of a Freshdesk admin'), { target: { value: 'new-key' } });
  fireEvent.click(submit);
  expect(onSetKey).toHaveBeenCalledWith(job().id, 'new-key');
  expect(screen.getByText('Replies stay in Freshdesk while sync waits.')).toBeInTheDocument();
});

test('a Freshdesk that does not answer is retried, and Try now runs a pass', () => {
  const { onSyncNow } = page({ job: syncing({ last_error_code: 'freshdesk_unavailable', last_error_message: 'GET /api/v2/tickets: 503 Service Unavailable', last_error_at: '2026-10-22T09:30:00Z', behind: null }) });
  expect(screen.getByRole('status')).toHaveTextContent('Can’t reach Freshdesk, retrying');
  expect(screen.getByText(/Freshdesk has not answered since Oct 22, 9:30 AM\. Colliedesk tries again at Oct 22, 9:46 AM; nothing is lost meanwhile\./)).toBeInTheDocument();
  expect(screen.getByText('GET /api/v2/tickets: 503 Service Unavailable')).toBeInTheDocument();
  expect(screen.getByRole('row', { name: /Behind/ })).toHaveTextContent('Not known until Freshdesk answers');
  fireEvent.click(screen.getByRole('button', { name: 'Try now' }));
  expect(onSyncNow).toHaveBeenCalled();
});

test('a sync the server could not record says so and does not blame Freshdesk', () => {
  page({ job: syncing({ last_error_code: 'end_failed', last_error_message: 'the server could not record the end of the sync pass', last_error_at: '2026-10-22T09:30:00Z' }) });
  expect(screen.getByRole('status')).toHaveTextContent('Could not record the last sync, retrying');
  expect(screen.getByText(/The server could not record the last sync\. Colliedesk tries again at Oct 22, 9:46 AM; nothing is lost meanwhile\./)).toBeInTheDocument();
  expect(screen.queryByText(/Freshdesk has not answered|Can’t reach Freshdesk/)).not.toBeInTheDocument();
  expect(screen.getByRole('button', { name: 'Try now' })).toBeInTheDocument();
});

test('Stop sync asks first and keeps the safe answer focused', () => {
  const { onCancel } = page({ job: syncing() });
  fireEvent.click(screen.getByRole('button', { name: 'Stop sync' }));
  const ask = screen.getByRole('group', { name: 'Stop sync' });
  expect(ask).toHaveTextContent('Stop syncing? What came over stays, the Freshdesk key is erased and your team can reply here.');
  expect(within(ask).getByRole('button', { name: 'Keep syncing' })).toHaveFocus();
  fireEvent.click(within(ask).getByRole('button', { name: 'Stop sync' }));
  expect(onCancel).toHaveBeenCalledWith(job().id);
});

test('I have switched asks in order, says whether mail reaches Colliedesk, and stays open on a failure', async () => {
  const onSwitch = vi.fn().mockRejectedValueOnce(new Error('network')).mockResolvedValueOnce(undefined);
  page({ job: syncing(), switchMail: { lastInboundAt: null, address: 'support@acme.example' }, onSwitch });
  fireEvent.click(screen.getByRole('button', { name: 'I have switched' }));
  const dialog = screen.getByRole('alertdialog', { name: 'Switch to Colliedesk?' });
  expect(within(dialog).getByRole('button', { name: 'Cancel' })).toHaveFocus();
  expect(dialog).toHaveTextContent('Forward your support email to Colliedesk.');
  expect(dialog).toHaveTextContent('No email has reached Colliedesk yet');
  expect(within(dialog).getByRole('link', { name: 'Email settings' })).toHaveAttribute('href', '/settings/channels/type/email');
  expect(dialog).toHaveTextContent('Mail sent to support@acme.example still arrives in Freshdesk.');
  expect(dialog).toHaveTextContent('Your team can reply here at once.');
  fireEvent.click(within(dialog).getByRole('button', { name: 'I have switched' }));
  expect(await within(dialog).findByRole('alert')).toHaveTextContent('That did not work. Try again.');
  expect(onSwitch).toHaveBeenCalledWith(job().id, false, true);
  fireEvent.click(within(dialog).getByRole('button', { name: 'I have switched' }));
  await waitFor(() => expect(screen.queryByRole('alertdialog')).toBeNull());
});

test('the question says when mail last reached Colliedesk, and warns of nothing then', () => {
  page({ job: syncing(), switchMail: { lastInboundAt: '2026-10-22T09:58:00Z', address: 'support@acme.example' } });
  fireEvent.click(screen.getByRole('button', { name: 'I have switched' }));
  const dialog = screen.getByRole('alertdialog');
  expect(dialog).toHaveTextContent('Email reaches Colliedesk · last at Oct 22, 9:58 AM');
  expect(dialog).not.toHaveTextContent('still arrives in Freshdesk');
});

test('while switching, the team replies here and the switch can still be stopped', () => {
  const { onCancel } = page({ job: syncing({ state: 'switching' }, { state: 'running', phase: 'switch', progress: { step: 'listing tickets', done: 820, total: 1248, api_calls: 9, updated_at: '2026-10-22T09:41:00Z' } }) });
  expect(screen.getByRole('heading', { name: 'Switching to Colliedesk' })).toBeInTheDocument();
  expect(screen.getByRole('status')).toHaveTextContent('Your team can reply here now');
  expect(screen.getByRole('list', { name: 'Import steps' })).toHaveTextContent('Finding older tickets');
  expect(screen.getByRole('link', { name: 'Open the inbox' })).toHaveAttribute('href', '/');
  fireEvent.click(screen.getByRole('button', { name: 'Stop sync' }));
  const ask = screen.getByRole('group', { name: 'Stop sync' });
  expect(ask).toHaveTextContent('Stop the switch?');
  fireEvent.click(within(ask).getByRole('button', { name: 'Stop sync' }));
  expect(onCancel).toHaveBeenCalled();
});

test('a switch that found items missing lists them, and tries again or ends with them', () => {
  const report: ImportReport = { status: 'FAILED', tickets: { source: 12, imported: 9, failed: 3, unresolved_ids: ['10482', '10519'] },
    failures: [1, 2, 3, 4, 5, 6, 7].map((n) => ({ entity: 'attachment', freshdesk_id: `a${n}`, ticket_id: `1100${n}`, error: 'download failed' })) };
  const { onSwitch } = page({ job: syncing({ state: 'switch_incomplete' }, { state: 'sync_paused', phase: 'switch', status: 'FAILED', error_code: 'switch_incomplete' }), report });
  expect(screen.getByRole('heading', { name: 'Switch not finished' })).toBeInTheDocument();
  const missing = screen.getByRole('list', { name: 'Freshdesk tickets with a missing item' });
  expect(within(missing).getAllByRole('listitem').map((item) => item.textContent)).toEqual(['#10482', '#10519', '#11001', '#11002', '#11003', '#11004', '#11005', 'and 2 more in the report']);
  fireEvent.click(screen.getByRole('button', { name: 'Try again' }));
  expect(onSwitch).toHaveBeenCalledWith(job().id);
  fireEvent.click(screen.getByRole('button', { name: 'Switch anyway' }));
  const ask = screen.getByRole('group', { name: 'Switch anyway' });
  expect(within(ask).getByRole('button', { name: 'Keep trying' })).toHaveFocus();
  fireEvent.click(within(ask).getByRole('button', { name: 'Switch anyway' }));
  expect(onSwitch).toHaveBeenLastCalledWith(job().id, true);
});

test('a report with failed items under a sync or a switch never sends the team to a new import', () => {
  const failed: ImportReport = { status: 'FAILED', tickets: { source: 41, imported: 40, failed: 1 } };
  page({ job: syncing({ state: 'switching' }, { state: 'running', phase: 'switch', status: 'FAILED' }), report: failed });
  const first = screen.getByRole('region', { name: 'Import incomplete' });
  expect(first).toHaveTextContent('The sync tries failed tickets again on every pass, and I have switched checks everything once more.');
  expect(first).not.toHaveTextContent(/Start a new import/);
});

test('a switch whose last catch-up stopped on an error says why and only tries again, never Switch anyway', () => {
  const { onSwitch, onCancel } = page({ job: syncing({ state: 'switch_paused', last_error_code: 'freshdesk_plan_no_api', last_error_message: 'plan has no API' },
    { state: 'sync_paused', phase: 'switch', status: 'OK', error_code: 'freshdesk_plan_no_api', error_message: 'plan has no API' }), report: okReport });
  expect(screen.getByRole('heading', { name: 'Switch not finished' })).toBeInTheDocument();
  expect(screen.getByText('Last catch-up stopped')).toBeInTheDocument();
  expect(screen.getByRole('alert')).toHaveTextContent(/Your Freshdesk plan has no API calls, so the last catch-up stopped before the check/);
  expect(screen.queryByRole('button', { name: 'Switch anyway' })).not.toBeInTheDocument();
  expect(screen.queryByRole('list', { name: 'Freshdesk tickets with a missing item' })).not.toBeInTheDocument();
  fireEvent.click(screen.getByRole('button', { name: 'Try again' }));
  expect(onSwitch).toHaveBeenCalledWith(job().id);
  fireEvent.click(screen.getByRole('button', { name: 'Stop sync' }));
  fireEvent.click(within(screen.getByRole('group', { name: 'Stop sync' })).getByRole('button', { name: 'Stop sync' }));
  expect(onCancel).toHaveBeenCalled();
});

test('a switch stopped by the knowledge base limit says what the server says', () => {
  page({ job: syncing({ state: 'switch_paused', last_error_code: 'knowledge_base_limit' },
    { state: 'sync_paused', phase: 'switch', status: 'OK', error_code: 'knowledge_base_limit', error_message: 'The knowledge base holds more articles than your plan allows.' }), report: okReport });
  expect(screen.getByRole('alert')).toHaveTextContent('The knowledge base holds more articles than your plan allows.');
  expect(screen.queryByRole('button', { name: 'Switch anyway' })).not.toBeInTheDocument();
});

test('a switch whose end the server could not record says so and tries again', () => {
  const { onSwitch } = page({ job: syncing({ state: 'switch_paused', last_error_code: 'end_failed' },
    { state: 'sync_paused', phase: 'switch', status: 'OK', error_code: 'end_failed', error_message: 'update import job: refused' }), report: okReport });
  expect(screen.getByRole('alert')).toHaveTextContent('The server could not record the end of the switch. The Freshdesk key is kept; try again. If it stops the same way, report the problem.');
  fireEvent.click(screen.getByRole('button', { name: 'Try again' }));
  expect(onSwitch).toHaveBeenCalledWith(job().id);
});

test('a switch whose end was not recorded never heads a report with missing items "Import complete"', () => {
  const report: ImportReport = { status: 'UNVERIFIED', tickets: { source: 10, imported: 9, failed: 0, unresolved_ids: ['1007'] } };
  page({ job: syncing({ state: 'switch_paused', last_error_code: 'end_failed' },
    { state: 'sync_paused', phase: 'switch', status: 'UNVERIFIED', error_code: 'end_failed', error_message: 'update import job: refused' }), report });
  expect(screen.getByRole('heading', { name: 'Switch not finished' })).toBeInTheDocument();
  const first = screen.getByRole('region', { name: 'Import done, not verified' });
  expect(within(first).getByRole('row', { name: /^Tickets/ })).toHaveTextContent('9');
  expect(screen.queryByText(/Import complete/)).not.toBeInTheDocument();
});

test('a switch whose storage is full on the last catch-up offers Plan and billing', () => {
  page({ job: syncing({ state: 'switch_paused', last_error_code: 'storage_cap' }, { state: 'sync_paused', phase: 'switch', status: 'OK', error_code: 'storage_cap' }),
    report: okReport, showBilling: true });
  expect(screen.getByRole('alert')).toHaveTextContent(/does not fit the attachment storage of your plan/);
  expect(screen.getByRole('link', { name: 'Plan and billing' })).toHaveAttribute('href', '/settings/billing');
  expect(screen.queryByRole('button', { name: 'Switch anyway' })).not.toBeInTheDocument();
});

test('a check that found items missing after a retried error still lists them with Switch anyway', () => {
  const report: ImportReport = { status: 'FAILED', tickets: { source: 12, imported: 11, failed: 1, unresolved_ids: ['10482'] } };
  page({ job: syncing({ state: 'switch_incomplete', last_error_code: 'freshdesk_unreachable' },
    { state: 'sync_paused', phase: 'switch', status: 'FAILED', error_code: 'switch_incomplete' }), report });
  expect(screen.getByRole('list', { name: 'Freshdesk tickets with a missing item' })).toHaveTextContent('#10482');
  expect(screen.getByRole('button', { name: 'Switch anyway' })).toBeInTheDocument();
});

test('a switch held back only by archived tickets the plan refuses ends calmly', () => {
  const report: ImportReport = { status: 'UNVERIFIED', tickets: { source: 12, imported: 12, failed: 0, unresolved_ids: ['1', '2'] },
    verification: { tickets: { verified: false, cause: 'archive_refused' }, contacts: { verified: true }, saved_replies: { verified: true }, knowledge_base: { verified: true } } };
  const { onSwitch } = page({ job: syncing({ state: 'switch_incomplete' }, { state: 'sync_paused', phase: 'switch', status: 'UNVERIFIED' }), report });
  expect(screen.getByText(/Everything else came over and was checked\./)).toBeInTheDocument();
  expect(screen.getByText('Switch anyway stops sync and erases the Freshdesk key.')).toBeInTheDocument();
  fireEvent.click(screen.getByRole('button', { name: 'Switch anyway' }));
  expect(onSwitch).toHaveBeenCalledWith(job().id, true);
});

test('a switch that ended says so, with the report and its undo', () => {
  page({ job: syncing({ state: 'switched', switched_at: '2026-10-22T10:04:00Z' }, { state: 'finished', phase: 'switch' }), report: okReport });
  expect(screen.getByRole('heading', { name: /Switched to Colliedesk/ })).toBeInTheDocument();
  expect(screen.getByText(/Sync stopped and the Freshdesk key was erased\./)).toBeInTheDocument();
  expect(screen.getByRole('row', { name: /Switched/ })).toHaveTextContent('Oct 22, 10:04 AM');
  expect(screen.getByRole('button', { name: 'Undo import' })).toBeInTheDocument();
  expect(screen.queryByRole('heading', { name: /Import complete/ })).toBeNull();
  // The steps off Freshdesk are back to what they say without a sync.
  expect(screen.queryByText('Colliedesk stays in sync every 5 minutes')).toBeNull();
  cleanup();
  page({ job: syncing({ state: 'switched', accepted_incomplete: true }, { state: 'finished', phase: 'switch' }),
    report: { status: 'FAILED', failures: [{ entity: 'attachment', freshdesk_id: '9', error: 'x' }], tickets: { unresolved_ids: ['3'] } } });
  expect(screen.getByRole('heading', { name: 'Switched, items missing' })).toBeInTheDocument();
  expect(screen.getByText(/Switched with 2 items missing\./)).toBeInTheDocument();
});

test('a stopped sync offers to sync again with the same account', () => {
  const { onNewImport } = page({ job: syncing({ state: 'stopped' }, { state: 'finished', finished_at: '2026-10-22T10:10:00Z' }) });
  expect(screen.getByRole('heading', { name: 'Sync stopped' })).toBeInTheDocument();
  expect(screen.getByText('Stopped Oct 22, 10:10 AM')).toBeInTheDocument();
  fireEvent.click(screen.getByRole('button', { name: 'Sync again' }));
  expect(onNewImport).toHaveBeenCalledWith('acme.freshdesk.com');
  cleanup();
  // The form opens with that address.
  page({ job: syncing({ state: 'stopped' }, { state: 'finished' }), connecting: true, connectDomain: 'acme.freshdesk.com' });
  expect(screen.getByLabelText('Freshdesk address')).toHaveValue('acme.freshdesk.com');
  expect(screen.getByRole('checkbox', { name: /Keep Colliedesk in sync/ })).toBeChecked();
});

test('earlier imports name where their sync stands', () => {
  const older = (id: string, state: NonNullable<ImportJob['sync']>['state']) => syncing({ state }, { id, state: 'finished' });
  page({ job: job({ state: 'discarded' }), history: [older('22222222-2222-4222-8222-222222222222', 'switched'), older('33333333-3333-4333-8333-333333333333', 'stopped')] });
  const rows = within(screen.getByRole('region', { name: 'Earlier imports' })).getAllByRole('listitem');
  expect(rows[0]).toHaveTextContent('Switched');
  expect(rows[1]).toHaveTextContent('Sync stopped');
});

test('a time of today reads as the time only', () => {
  vi.useFakeTimers({ toFake: ['Date'] });
  vi.setSystemTime(new Date('2026-10-22T12:00:00Z'));
  try {
    page({ job: syncing() });
    expect(screen.getByText(/last synced 9:41 AM/)).toBeInTheDocument();
    expect(screen.getByRole('row', { name: /Next sync/ })).toHaveTextContent('9:46 AM');
  } finally {
    vi.useRealTimers();
  }
});

test('a finished import from before ticket fields came across says to import again; one with them does not', () => {
  const finished = job({ state: 'finished', phase: 'full', status: 'OK', preview: null });
  const groups = { groups: [], missing_at_source: [] };
  page({ job: finished, report: { status: 'OK', ticket_groups: groups } });
  expect(screen.getByText(/This import ran before ticket fields came across/)).toBeInTheDocument();
  cleanup();
  page({ job: finished, report: { status: 'OK', ticket_fields: { fields: [], not_mapped: [] }, ticket_groups: groups } });
  expect(screen.queryByText(/ran before/)).not.toBeInTheDocument();
  cleanup();
  // Groups came later (#442): their own sentence, and one sentence where a report lacks both.
  page({ job: finished, report: { status: 'OK', ticket_fields: { fields: [], not_mapped: [] } } });
  expect(screen.getByText('This import ran before groups came across. Import again to fill them in: nothing is copied twice.')).toBeInTheDocument();
  cleanup();
  page({ job: finished, report: { status: 'OK' } });
  expect(screen.getByText('This import ran before groups and ticket fields came across. Import again to fill them in: nothing is copied twice.')).toBeInTheDocument();
});

// A team that was syncing before ticket fields came across gets them in the switch pass: that screen says so (#443).
test('the switched screen lists the ticket fields and what stayed on the conversation', () => {
  const report: ImportReport = { ...okReport, ticket_fields: {
    fields: [{ name: 'cf_order', label: 'Order number', group: '', type: 'custom_text', field_id: null, becomes: 'text', created: true, required_on_close: false, source: 12, imported: 12, kept_changed_here: 0, note: '' }],
    not_mapped: [{ name: 'cf_asset', label: 'Related asset', type: 'custom_lookup', tickets: 4, reason: 'not a single value' }] } };
  page({ job: syncing({ state: 'switched', switched_at: '2026-10-22T10:04:00Z' }, { state: 'finished', phase: 'switch' }), report });
  expect(screen.getByRole('heading', { name: 'Ticket fields' })).toBeInTheDocument();
  expect(screen.getByRole('row', { name: /Order number/ })).toHaveTextContent('12');
  expect(screen.getByText('Related asset: 4 tickets, not a single value')).toBeInTheDocument();
});

test('a finished undo names the groups it kept, and how many more', () => {
  const undo = job({ kind: 'undo', phase: 'undo', state: 'finished', has_report: true });
  const report = (names: string[], total: number) => undoReportSchema.parse({ conversations: 55, contacts: 115, kept_groups: names, kept_groups_total: total });
  page({ job: undo, undoReport: report(['Billing', 'Technical'], 2) });
  expect(screen.getByRole('status')).toHaveTextContent('Import removed: 55 conversations and 115 contacts. What your team changed since stays. Kept 2 groups your team uses or changed: Billing, Technical.');
  cleanup();
  page({ job: undo, undoReport: report(['Billing'], 1) });
  expect(screen.getByRole('status')).toHaveTextContent('Kept 1 group your team uses or changed: Billing.');
  cleanup();
  page({ job: undo, undoReport: report(Array.from({ length: 20 }, (_, index) => `Region ${index + 1}`), 25) });
  expect(screen.getByRole('status')).toHaveTextContent('Kept 25 groups your team uses or changed: Region 1, Region 2,');
  expect(screen.getByRole('status')).toHaveTextContent('Region 20 and 5 more.');
});

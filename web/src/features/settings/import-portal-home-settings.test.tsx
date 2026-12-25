import { render, screen, within } from '@testing-library/react';
import { expect, test } from 'vitest';
import ImportPortalHomeSummary from './import-portal-home';

const section = (more: object) => ({ status: 'OK', source: 'acme.freshdesk.com', not_copied: [], detail: [], ...more });
const counts = (state: string, seen: number, withCount: number) => ({ article_counts: { state, detail: 'the server sentence, with a path.', folders_seen: seen, folders_with_count: withCount } });

function card(more: object) {
  const { unmount } = render(<ImportPortalHomeSummary section={section(more)} />);
  return { card: screen.getByRole('region', { name: 'Old help center home page' }), unmount };
}

test('article counts turned on say so with the folders that showed a number, and the way on to Brand', () => {
  const { card: shown } = card(counts('turned_on', 6, 5));
  expect(within(shown).getByText('Article counts: turned on, as on the old home page (5 of 6 folders).')).toBeInTheDocument();
  expect(within(shown).getByRole('link', { name: 'Open Brand settings' })).toHaveAttribute('href', '/knowledge/settings');
});

test('article counts left off say how many folders showed a number, or that the old home page lists none, with the way on to Brand', () => {
  const some = card(counts('not_shown_on_old_portal', 4, 1));
  expect(within(some.card).getByText('Article counts: left off; the old home page showed a number beside 1 of 4 folders.')).toBeInTheDocument();
  expect(within(some.card).getByRole('link', { name: 'Open Brand settings' })).toBeInTheDocument();
  some.unmount();
  const none = card(counts('not_shown_on_old_portal', 0, 0));
  expect(within(none.card).getByText('Article counts: left off; the old home page lists no folder.')).toBeInTheDocument();
  expect(within(none.card).getByRole('link', { name: 'Open Brand settings' })).toBeInTheDocument();
});

test('article counts Brand already had are kept, and alone they need no way on to Brand', () => {
  const { card: shown } = card(counts('already_set', 6, 5));
  expect(within(shown).getByText('Article counts: Brand already had this set, so it was kept.')).toBeInTheDocument();
  expect(within(shown).queryByRole('link')).not.toBeInTheDocument();
});

test('an old home page that could not be read has no article counts line: the card already says it was not read', () => {
  const { card: shown } = card({ status: 'UNVERIFIED', ...counts('unverified', 0, 0) });
  expect(within(shown).getByText('The old home page could not be read, so nothing here was copied.')).toBeInTheDocument();
  expect(within(shown).queryByText(/^Article counts/)).not.toBeInTheDocument();
});

test('the article counts line comes after what the card says of links, and before the links not copied', () => {
  const { card: shown } = card({
    ...counts('turned_on', 2, 2), links: { header: 1, footer: 0, social: 0, already_set: ['footer_links'] },
    not_copied: [{ label: 'Tickets', url: 'https://acme.freshdesk.com/support/tickets', reason: 'no such page here' }],
  });
  const order = ['Links: 1 header link carried over.', 'Brand already had footer links, so they were kept.', 'Article counts: turned on, as on the old home page (2 of 2 folders).', 'Not copied (1)']
    .map((line) => within(shown).getByText(line));
  order.slice(1).forEach((line, i) => expect(order[i]!.compareDocumentPosition(line) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy());
});

const requestForm = (state: string, detail = 'the server sentence.') => ({ request_form: { state, detail } });

test('a request form the import turned on says so, before the article counts, with the way on to the help center settings', () => {
  const { card: shown } = card({ ...requestForm('turned_on'), ...counts('already_set', 1, 1) });
  const line = within(shown).getByText('Request form: turned on, as the old help center had a ticket form; your help center now links Submit a request and My requests.');
  expect(line.compareDocumentPosition(within(shown).getByText(/^Article counts/)) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy();
  expect(within(shown).getByRole('link', { name: 'Open help center settings' })).toHaveAttribute('href', '/knowledge/settings#help-center-heading');
});

test('a request form already on needs nothing; one kept off, or one the server cannot send email for, leads to the help center settings', () => {
  const on = card(requestForm('already_set', 'already on; the header links Submit a request.'));
  expect(within(on.card).getByText('Request form: already on, so it was kept.')).toBeInTheDocument();
  expect(within(on.card).queryByRole('link')).not.toBeInTheDocument();
  on.unmount();
  const off = card(requestForm('already_set', 'kept off, as set in Colliedesk before.'));
  expect(within(off.card).getByText('Request form: kept off, as set before, though the old help center had a ticket form.')).toBeInTheDocument();
  expect(within(off.card).getByRole('link', { name: 'Open help center settings' })).toBeInTheDocument();
  off.unmount();
  const mail = card(requestForm('needs_email'));
  expect(within(mail.card).getByText('Request form: not turned on: this server cannot send email yet. Set up email, then turn it on.')).toBeInTheDocument();
  expect(within(mail.card).getByRole('link', { name: 'Open help center settings' })).toBeInTheDocument();
});

test('an old help center without a ticket form leaves the request form off; one not read has no request form line', () => {
  const none = card(requestForm('not_shown_on_old_portal'));
  expect(within(none.card).getByText('Request form: left off; the old help center had no ticket form.')).toBeInTheDocument();
  expect(within(none.card).queryByRole('link')).not.toBeInTheDocument();
  none.unmount();
  const unread = card({ status: 'UNVERIFIED', ...requestForm('unverified') });
  expect(within(unread.card).queryByText(/^Request form/)).not.toBeInTheDocument();
});

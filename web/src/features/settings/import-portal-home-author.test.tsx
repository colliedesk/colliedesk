import { render, screen, within } from '@testing-library/react';
import { expect, test } from 'vitest';
import ImportPortalHomeSummary from './import-portal-home';

const section = (more: object) => ({ status: 'OK', source: 'acme.freshdesk.com', not_copied: [], detail: [], ...more });
const author = (state: string, more: object = {}) => ({ author: { state, detail: '', folders_seen: 0, folders_with_count: 0, unlinked: 0, ...more } });
const card = () => screen.getByRole('region', { name: 'Old help center home page' });

test('an author shown on the old article page turns the setting on, says so and leads to the help center settings', () => {
  render(<ImportPortalHomeSummary section={section(author('turned_on', { detail: 'Read /support/solutions/articles/123: the old portal showed the author\'s name.' }))} />);
  expect(within(card()).getByText('Article author: turned on, as on the old article page.')).toBeInTheDocument();
  expect(within(card()).getByText('All good')).toBeInTheDocument();
  expect(within(card()).getByRole('link', { name: 'Open help center settings' })).toHaveAttribute('href', '/knowledge/settings#help-center-heading');
  expect(within(card()).queryByRole('link', { name: 'Open Brand settings' })).not.toBeInTheDocument();
});

test('a setting the help center already had is kept, with no link', () => {
  render(<ImportPortalHomeSummary section={section(author('already_set'))} />);
  expect(within(card()).getByText('Article author: help center settings already had this set, so it was kept.')).toBeInTheDocument();
  expect(within(card()).queryByRole('link')).not.toBeInTheDocument();
});

test('an old article page with no author leaves the setting off and leads to where it can be turned on', () => {
  render(<ImportPortalHomeSummary section={section(author('not_shown_on_old_portal'))} />);
  expect(within(card()).getByText('Article author: left off; the old article page showed no author.')).toBeInTheDocument();
  expect(within(card()).getByRole('link', { name: 'Open help center settings' })).toBeInTheDocument();
});

test('an author it could not check says why without changing the section\'s state', () => {
  // The server sends the whole sentence after the label (freshdesk/portal-author.go); it is said once.
  render(<ImportPortalHomeSummary section={section(author('unverified', { detail: 'not checked; the article page could not be read (answered 404).' }))} />);
  expect(within(card()).getByText('Article author: not checked; the article page could not be read (answered 404).')).toBeInTheDocument();
  expect(within(card()).getAllByText(/not checked;/)).toHaveLength(1);
  expect(within(card()).queryByText(/not checked; not checked/)).not.toBeInTheDocument();
  expect(within(card()).getByText('All good')).toBeInTheDocument();
  expect(within(card()).getByRole('link', { name: 'Open help center settings' })).toBeInTheDocument();
});

test('articles whose Freshdesk author has no account say how to show their names', () => {
  const { rerender } = render(<ImportPortalHomeSummary section={section(author('turned_on', { unlinked: 3 }))} />);
  expect(within(card()).getByText('3 articles have no author here: their Freshdesk authors have no account. Invite them, then run the import again.')).toBeInTheDocument();
  rerender(<ImportPortalHomeSummary section={section(author('already_set', { unlinked: 1 }))} />);
  expect(within(card()).getByText('1 article has no author here: its Freshdesk author has no account. Invite them, then run the import again.')).toBeInTheDocument();
  rerender(<ImportPortalHomeSummary section={section(author('already_set'))} />);
  expect(within(card()).queryByText(/have no author here|has no author here/)).not.toBeInTheDocument();
});

test('the author lines come after what was carried and before what was not copied, and each link is on its own', () => {
  render(<ImportPortalHomeSummary section={section({ contact: { state: 'carried', kind: 'mailto' }, ...author('turned_on', { unlinked: 2 }),
    not_copied: [{ label: 'Tickets', url: 'https://acme.freshdesk.com/support/tickets', reason: 'no such page' }] })} />);
  const lines = within(card()).getAllByText(/^(Contact link|Article author|2 articles|Not copied)/).map((line) => line.textContent?.split(':')[0]);
  expect(lines).toEqual(['Contact link', 'Article author', '2 articles have no author here', 'Not copied (1)']);
  expect(within(card()).getAllByRole('link').map((link) => link.textContent)).toEqual(['Open Brand settings', 'Open help center settings']);
});

test('a report from before the author check has no author line', () => {
  render(<ImportPortalHomeSummary section={section({})} />);
  expect(within(card()).queryByText(/^Article author/)).not.toBeInTheDocument();
  expect(within(card()).queryByRole('link', { name: 'Open help center settings' })).not.toBeInTheDocument();
});

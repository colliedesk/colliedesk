import { render, screen, within } from '@testing-library/react';
import { expect, test } from 'vitest';
import ImportPortalHomeSummary from './import-portal-home';

const section = (more: object) => ({ status: 'OK', source: 'acme.freshdesk.com', not_copied: [], detail: [], ...more });

test('the card says how many header, footer and social links Brand took, and the website from the old logo', () => {
  render(<ImportPortalHomeSummary section={section({ links: { header: 1, footer: 3, social: 2, linkback: 'https://acme.example', already_set: [] } })} />);
  const card = screen.getByRole('region', { name: 'Old help center home page' });
  expect(within(card).getByText('All good')).toBeInTheDocument();
  expect(within(card).getByText('Links: 1 header link, 3 footer links and 2 social accounts carried over.')).toBeInTheDocument();
  expect(within(card).getByText('Your website: carried over from the old logo link.')).toBeInTheDocument();
  expect(within(card).getByRole('link', { name: 'Open Brand settings' })).toHaveAttribute('href', '/knowledge/settings');
});

test('the card lists each link not copied with its reason, folds past five, and names the groups Brand kept', () => {
  const notCopied = Array.from({ length: 7 }, (_, index) => ({ label: index ? `Link ${index}` : '', url: `http://acme.example/${index}`, reason: 'not https' }));
  render(<ImportPortalHomeSummary section={section({ links: { header: 0, footer: 0, social: 0, already_set: ['footer_links', 'social_links'] }, not_copied: notCopied })} />);
  const card = screen.getByRole('region', { name: 'Old help center home page' });
  expect(within(card).getByText('Links: none carried over.')).toBeInTheDocument();
  expect(within(card).getByText('Brand already had footer links and social accounts, so they were kept.')).toBeInTheDocument();
  expect(within(card).getByText('Not copied (7)')).toBeInTheDocument();
  expect(within(card).getAllByRole('listitem')[0]).toHaveTextContent('No label http://acme.example/0 — not https');
  expect(within(card).getByText('Show 2 more')).toBeInTheDocument();
});

test('an old home page that could not be read says so, with the reason, and nothing about links', () => {
  render(<ImportPortalHomeSummary section={section({ status: 'UNVERIFIED', detail: ['The page answered 404, so nothing of its look was carried over.'] })} />);
  const card = screen.getByRole('region', { name: 'Old help center home page' });
  expect(within(card).getByText('Needs a look')).toBeInTheDocument();
  expect(within(card).getByText('The old home page could not be read, so nothing here was copied.')).toBeInTheDocument();
  expect(within(card).getByText(/answered 404/)).toBeInTheDocument();
  expect(within(card).queryByText(/^Links:/)).not.toBeInTheDocument();
});

test('a section the card does not understand shows nothing', () => {
  const { container } = render(<ImportPortalHomeSummary section={{ status: 1 }} />);
  expect(container).toBeEmptyDOMElement();
});

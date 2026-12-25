import { expect, test } from 'vitest';
import { teamLink, teamRel } from './team-link';

test('a link to a help center on its own host carries the team mark, keeping its query and its place on the page', () => {
  expect(teamLink('https://help.acme.com/a/7-reset-your-password')).toBe('https://help.acme.com/a/7-reset-your-password?colliedesk_team=1');
  expect(teamLink('https://acme.help.example.com/search?q=wifi#results')).toBe('https://acme.help.example.com/search?q=wifi&colliedesk_team=1#results');
  expect(teamLink('https://help.acme.com/?colliedesk_team=1')).toBe('https://help.acme.com/?colliedesk_team=1');
});

test('a page on the app\'s own host, a relative path or what is not a web address is left as it is', () => {
  const own = `${window.location.origin}/help/acme/a/7-reset-your-password`;
  expect(teamLink(own)).toBe(own);
  expect(teamLink('/help/acme')).toBe('/help/acme');
  expect(teamLink('mailto:help@acme.com')).toBe('mailto:help@acme.com');
  expect(teamLink('')).toBe('');
});

test('the mark goes with rel noopener, never noreferrer, so the browser still says it comes from the app', () => {
  expect(teamRel).toBe('noopener');
});

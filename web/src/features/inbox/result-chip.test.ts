import { expect, test } from 'vitest';
import { reportLabel, resultLabel } from './filter-panel';
import type { Results } from '../../api/results';

const window = {
  created: { from: '2026-09-23T12:00:00Z', to: '2026-10-23T12:00:00Z' }, resolved_created: { from: '2026-09-16T12:00:00Z', to: '2026-10-16T12:00:00Z' },
};
const results = {
  current: { id: 'live', windows: { '30d': window, '7d': window } },
  baseline: { id: 'before', source: 'freshdesk:account:1', windows: { '30d': { ...window, created: { from: '2026-08-02T12:00:00Z', to: '2026-09-01T12:00:00Z' } }, '7d': window } },
} as unknown as Results;

test('a results chip names the side and the days its number counts', () => {
  expect(resultLabel('live:30d.first_response', results, 'Europe/Berlin')).toBe('Counted in: First response, Colliedesk, Sep 23, 2026 – Oct 23, 2026');
  expect(resultLabel('before:30d.first_response', results, 'Europe/Berlin')).toBe('Counted in: First response, Freshdesk, Aug 2, 2026 – Sep 1, 2026');
  expect(resultLabel('live:30d.resolution', results, 'Europe/Berlin')).toBe('Counted in: Time to resolve, Colliedesk, Sep 16, 2026 – Oct 16, 2026');
  // Without the numbers (or for a refreshed snapshot) it still says what it counts.
  expect(resultLabel('gone:7d.volume', results, 'UTC')).toBe('Counted in: Conversations per week, last 7 days');
  expect(resultLabel('live:7d.volume', undefined, 'UTC')).toBe('Counted in: Conversations per week, last 7 days');
});

test('a rating number of one team member names them, and the unassigned one says so', () => {
  const agent = '99999999-9999-4999-8999-999999999999';
  const rated = { current: { id: 'live', windows: { '30d': { ...window, satisfaction: { by_agent: [{ agent: { id: agent, name: 'Linh Nguyễn' } }] } }, '7d': window } }, baseline: null } as unknown as Results;
  expect(resultLabel(`live:30d.satisfaction_bad.${agent}`, rated, 'UTC')).toBe('Counted in: Bad ratings · Linh Nguyễn, Colliedesk, Sep 23, 2026 – Oct 23, 2026');
  expect(resultLabel('live:30d.satisfaction_good.unassigned', rated, 'UTC')).toBe('Counted in: Good ratings · Unassigned, Colliedesk, Sep 23, 2026 – Oct 23, 2026');
  expect(resultLabel(`gone:7d.satisfaction_rated.${agent}`, undefined, 'UTC', () => 'Bo')).toBe('Counted in: Ratings · Bo, last 7 days');
});

test('a team report count names its column, its row and its days, as the workspace counts them', () => {
  const agent = '99999999-9999-4999-8999-999999999999';
  const tag = '88888888-8888-4888-8888-888888888888';
  const agentName = (id: string) => (id === agent ? 'Linh Trần' : 'Former teammate');
  const tagName = (id: string) => (id === tag ? 'billing' : 'Deleted tag');
  expect(reportLabel('created:2026-11-07:2026-12-06', agentName, tagName)).toBe('Counted in: Team report, created, Nov 7 – Dec 6, 2026');
  expect(reportLabel(`resolved:2026-11-01:2026-11-30:agent:${agent}`, agentName, tagName)).toBe('Counted in: Team report, resolved · Linh Trần, Nov 1 – Nov 30, 2026');
  expect(reportLabel('waiting:2026-12-06:2026-12-06:unassigned', agentName, tagName)).toBe('Counted in: Team report, waiting · Unassigned, Dec 6, 2026');
  expect(reportLabel(`answered:2025-12-20:2026-01-05:tag:${tag}`, agentName, tagName)).toBe('Counted in: Team report, answered · #billing, Dec 20, 2025 – Jan 5, 2026');
  expect(reportLabel('created:2026-11-07:2026-12-06:untagged', agentName, tagName)).toBe('Counted in: Team report, created · No tag, Nov 7 – Dec 6, 2026');
});

test('a number of the imported history says what it counts, and a question is not a teammate', () => {
  expect(resultLabel('live:history.repeat', results, 'UTC')).toBe('Counted in: Tickets that repeat a question, your history');
  expect(resultLabel('live:history.question.22222222-2222-4222-8222-222222222222', undefined, 'UTC')).toBe('Counted in: One repeat question, your history');
});

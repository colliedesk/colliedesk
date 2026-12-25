import { expect, test } from 'vitest';
import { apiQuery, inboxQueryFromSearch, isDefaultQuery } from './inbox-query';
import { activeFilterCount } from './inbox-scope';
import { filtersOf, queryOf, withoutValue } from './inbox-query-edit';

test('the address keeps only the filters the inbox knows, in the types it uses', () => {
  expect(inboxQueryFromSearch({ status: 'pending', priority: 'high,urgent', has_pending_draft: true, delivery_failed: 'false', page: 3, junk: 'x', sort: 'priority', search: 42 }))
    .toEqual({ status: 'pending', priority: 'high,urgent', has_pending_draft: true, delivery_failed: false, sort: 'priority', search: '42' });
  expect(inboxQueryFromSearch({ has_pending_draft: 'maybe', status: '', tag: { x: 1 } })).toEqual({});
});

test('a value the inbox does not know is dropped from the address, so an old or mistyped link still opens a list', () => {
  const tag = '33333333-3333-4333-8333-333333333333';
  expect(inboxQueryFromSearch({
    priority: 'bogus,urgent', status: 'open,nope', sort: 'nope', awaiting: 'zzz', source: 'native', channel: 'fax',
    created_after: 'junk', updated_before: '2026-10-01T00:00:00.000Z', tag: `${tag},x`, tag_match: 'some', assignee: 'me,bob', contact: '42',
  })).toEqual({ priority: 'urgent', status: 'open', source: 'native', updated_before: '2026-10-01T00:00:00.000Z', tag, assignee: 'me' });
  expect(inboxQueryFromSearch({ status: 'all' })).toEqual({ status: 'all' });
  expect(inboxQueryFromSearch({ status: 'all,open' })).toEqual({ status: 'open' });
});

test('no status in the address is the Open view; All is said out loud', () => {
  // The inbox starts on Due first (the design's list order); the address leaves it out.
  expect(apiQuery({}, 1)).toBe('sort=due&status=open&page=1&page_size=50');
  expect(apiQuery({ status: 'all', search: 'refund' }, 2)).toBe('sort=due&search=refund&page=2&page_size=50');
  expect(apiQuery({ priority: 'high,urgent', has_pending_draft: true, sort: 'waiting_longest', tag: 'a,b', tag_match: 'all' }, 1))
    .toBe('priority=high%2Curgent&tag=a%2Cb&tag_match=all&sort=waiting_longest&has_pending_draft=true&status=open&page=1&page_size=50');
});

test('a saved view stores the filters as lists and reads back as the same address', () => {
  const query = { status: 'open,pending', priority: 'urgent', assignee: 'me,unassigned', delivery_failed: true, created_after: '2026-10-01T00:00:00.000Z', sort: 'created_asc' };
  const filters = filtersOf(query);
  expect(filters).toEqual({ status: ['open', 'pending'], priority: ['urgent'], assignee: ['me', 'unassigned'], delivery_failed: true, created_after: '2026-10-01T00:00:00.000Z', sort: 'created_asc' });
  expect(queryOf(filters)).toEqual(query);
  // The Open view saves its status, so the view opens on Open; All saves none, which the API reads as every status.
  expect(filtersOf({})).toEqual({ status: ['open'] });
  expect(filtersOf({ status: 'all' })).toEqual({});
  expect(queryOf({})).toEqual({ status: 'all' });
});

test('a chip removes one value of a list and the whole filter when it was the last', () => {
  expect(withoutValue({ priority: 'high,urgent', tag: 'a' }, 'priority', 'high')).toEqual({ priority: 'urgent', tag: 'a' });
  expect(withoutValue({ priority: 'urgent', tag: 'a' }, 'priority', 'urgent')).toEqual({ tag: 'a' });
  expect(withoutValue({ tag: 'a,b', tag_match: 'all' }, 'tag', 'b')).toEqual({ tag: 'a', tag_match: 'all' });
  // Without tags, matching all of them means nothing.
  expect(withoutValue({ tag: 'a', tag_match: 'all' }, 'tag', 'a')).toEqual({});
  expect(withoutValue({ has_pending_draft: true }, 'has_pending_draft')).toEqual({});
});

test('the default view is Open, due first, nothing else', () => {
  expect(isDefaultQuery({})).toBe(true);
  expect(isDefaultQuery({ status: 'open' })).toBe(true);
  expect(isDefaultQuery({ sort: 'due' })).toBe(true);
  expect(isDefaultQuery({ sort: 'updated_desc' })).toBe(false);
  expect(isDefaultQuery({ status: 'all' })).toBe(false);
  expect(isDefaultQuery({ awaiting: 'team' })).toBe(false);
});

test('a results number opens its conversations in any status, and is never saved in a view', () => {
  const result = '11111111-1111-4111-8111-111111111111:30d.first_response';
  const query = inboxQueryFromSearch({ status: 'all', result });
  expect(query).toEqual({ status: 'all', result });
  expect(apiQuery(query, 1)).toBe(`sort=due&result=${encodeURIComponent(result)}&page=1&page_size=50`);
  expect(inboxQueryFromSearch({ result: 'not-a-number' })).toEqual({});
  expect(filtersOf(query)).toEqual({});
  expect(queryOf({ result } as never)).toEqual({ status: 'all' });
});

test('a channel filter keeps channel ids only, goes to the API, and is saved in a view as a list', () => {
  const id = '55555555-5555-4555-8555-555555555555';
  expect(inboxQueryFromSearch({ channel_id: `${id},nope` })).toEqual({ channel_id: id });
  expect(apiQuery({ channel_id: id }, 1)).toBe(`channel_id=${id}&sort=due&status=open&page=1&page_size=50`);
  expect(filtersOf({ status: 'all', channel_id: id })).toEqual({ channel_id: [id] });
  expect(queryOf({ channel_id: [id] })).toEqual({ status: 'all', channel_id: id });
});

test('a code in the address finds its conversation in every status', () => {
  expect(inboxQueryFromSearch({ ref: ' CHD-2026-0142 ' })).toEqual({ ref: 'CHD-2026-0142', status: 'all' });
  expect(apiQuery(inboxQueryFromSearch({ ref: 'CHD-2026-0142' }), 1)).toBe('ref=CHD-2026-0142&sort=due&page=1&page_size=50');
  expect(inboxQueryFromSearch({ ref: 'CHD-2026-0142', status: 'pending' })).toEqual({ ref: 'CHD-2026-0142', status: 'pending' });
});

test('a view saves the Targets filter and the Due first sort, and opens on them again', async () => {
  const { conversationFiltersSchema } = await import('../api/saved-views');
  const filters = filtersOf(inboxQueryFromSearch({ sla: 'overdue,due_soon', sort: 'due' }));
  expect(filters).toMatchObject({ sla: ['overdue', 'due_soon'], sort: 'due' });
  // As the server sends it back: the filter is kept, not dropped by the schema.
  const read = conversationFiltersSchema.parse(JSON.parse(JSON.stringify(filters)));
  expect(queryOf(read)).toMatchObject({ sla: 'overdue,due_soon', sort: 'due' });
});

test('a rating filter and a number of one team member are read from a link; an unknown rating is dropped', () => {
  const result = '11111111-1111-4111-8111-111111111111:30d.satisfaction_bad.22222222-2222-4222-8222-222222222222';
  expect(inboxQueryFromSearch({ status: 'all', result })).toEqual({ status: 'all', result });
  expect(inboxQueryFromSearch({ result: '11111111-1111-4111-8111-111111111111:30d.satisfaction_bad.unassigned' }).result).toBe('11111111-1111-4111-8111-111111111111:30d.satisfaction_bad.unassigned');
  expect(inboxQueryFromSearch({ result: '11111111-1111-4111-8111-111111111111:30d.satisfaction_bad.someone' }).result).toBeUndefined();
  const query = inboxQueryFromSearch({ satisfaction: 'bad,meh,none', rated_after: '2026-11-22T00:00:00Z' });
  expect(query).toEqual({ satisfaction: 'bad,none', rated_after: '2026-11-22T00:00:00Z' });
  expect(apiQuery(query, 1)).toContain('satisfaction=bad%2Cnone');
});

test('a saved view keeps the rating filter and the rated range', () => {
  const query = { status: 'all', satisfaction: 'bad,unrated', rated_after: '2026-11-22T00:00:00Z', rated_before: '2026-11-29T00:00:00Z' };
  const filters = filtersOf(query);
  expect(filters).toEqual({ satisfaction: ['bad', 'unrated'], rated_after: '2026-11-22T00:00:00Z', rated_before: '2026-11-29T00:00:00Z' });
  expect(queryOf(filters)).toEqual(query);
});

test('a team report count opens its conversations in any status, and is never saved in a view', () => {
  const report = 'resolved:2026-11-01:2026-11-30:agent:11111111-1111-4111-8111-111111111111';
  const query = inboxQueryFromSearch({ status: 'all', report });
  expect(query).toEqual({ status: 'all', report });
  expect(apiQuery(query, 1)).toBe(`sort=due&report=${encodeURIComponent(report)}&page=1&page_size=50`);
  expect(inboxQueryFromSearch({ report: 'created:2026-11-01:2026-11-30:untagged' }).report).toBe('created:2026-11-01:2026-11-30:untagged');
  expect(inboxQueryFromSearch({ report: 'opened:2026-11-01:2026-11-30' })).toEqual({});
  expect(inboxQueryFromSearch({ report: 'created:2026-11-01:2026-11-30:agent:someone' })).toEqual({});
  expect(filtersOf(query)).toEqual({});
  expect(queryOf({ report } as never)).toEqual({ status: 'all' });
});

test('a number of the imported history opens its conversations, one question too', () => {
  for (const metric of ['history.repeat', 'history.question.22222222-2222-4222-8222-222222222222']) {
    const result = `11111111-1111-4111-8111-111111111111:${metric}`;
    expect(inboxQueryFromSearch({ status: 'all', result })).toEqual({ status: 'all', result });
  }
});

test('a condition on a team field is kept in the address, one without its field id is dropped', () => {
  const id = '2f0c1c9e-6a3b-4a0d-9e1b-0d6b2a9c7b11';
  expect(inboxQueryFromSearch({ field: `${id}.none,${id}.min.50,nonsense` }).field).toBe(`${id}.none,${id}.min.50`);
});

test('a group filter keeps ids, mine and none, is saved in a view and counted on Filter', () => {
  const group = '44444444-4444-4444-8444-444444444444';
  expect(inboxQueryFromSearch({ group: `${group},mine,none,theirs` })).toEqual({ group: `${group},mine,none` });
  expect(apiQuery({ group: 'mine' }, 1)).toBe('group=mine&sort=due&status=open&page=1&page_size=50');
  expect(queryOf(filtersOf({ group, status: 'all' }))).toEqual({ group, status: 'all' });
  expect(activeFilterCount({ group })).toBe(1);
});

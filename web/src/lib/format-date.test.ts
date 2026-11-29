import { dayGroup, formatDate, formatDateTime, formatListTime, formatMonthDay, formatShortDate, stampTitle, zoneSuffix } from './format-date';
import { expect, test } from 'vitest';

test('formats UTC timestamps in the agent effective IANA timezone', () => {
  expect(formatDate('2026-10-14T00:30:00Z', 'America/New_York')).toContain('Oct 13');
  expect(formatDate('2026-10-14T00:30:00Z', 'UTC')).toContain('Oct 14');
});

test('falls back to UTC when Intl rejects a timezone', () => {
  expect(formatDate('2026-10-14T00:30:00Z', 'Invalid/Timezone')).toBe(formatDate('2026-10-14T00:30:00Z', 'UTC'));
});

test('shows the year for dates outside the current year, such as imported history', () => {
  const now = new Date('2026-10-14T12:00:00Z');
  expect(formatDate('2024-01-02T18:30:00Z', 'UTC', now)).toBe('Jan 2, 2024, 6:30 PM');
  expect(formatDate('2026-10-14T00:30:00Z', 'UTC', now)).toBe('Oct 14, 12:30 AM');
  // The year is judged in the agent's timezone: this instant is still 2025 in New York.
  expect(formatDate('2026-01-01T02:00:00Z', 'America/New_York', now)).toBe('Dec 31, 2025, 9:00 PM');
});

test('short list date shows the time today and the day otherwise, in the agent timezone', () => {
  const now = new Date('2026-10-14T15:00:00Z');
  expect(formatShortDate('2026-10-14T13:05:00Z', 'UTC', now)).toBe('1:05 PM');
  expect(formatShortDate('2026-10-13T23:00:00Z', 'UTC', now)).toBe('Oct 13');
  // 00:30 UTC on the 14th is still the 13th in New York, while "now" is the 14th there too.
  expect(formatShortDate('2026-10-14T00:30:00Z', 'America/New_York', now)).toBe('Oct 13');
  expect(formatShortDate('2025-12-30T12:00:00Z', 'UTC', now)).toBe('Dec 30, 2025');
});

test('groups list dates as Today or Earlier by the calendar day in the agent timezone', () => {
  const now = new Date('2026-10-14T15:00:00Z');
  expect(dayGroup('2026-10-14T01:00:00Z', 'UTC', now)).toBe('today');
  expect(dayGroup('2026-10-13T23:59:00Z', 'UTC', now)).toBe('earlier');
  // 02:00 UTC on the 14th is still the 13th in New York, where "now" is the 14th.
  expect(dayGroup('2026-10-14T02:00:00Z', 'America/New_York', now)).toBe('earlier');
  expect(dayGroup('2026-10-14T13:00:00Z', 'America/New_York', now)).toBe('today');
});

test('groups by the Vietnamese calendar day, +07 with no daylight saving', () => {
  const now = new Date('2026-10-14T03:00:00Z'); // 10:00 on the 14th in Ho Chi Minh City
  expect(dayGroup('2026-10-13T17:30:00Z', 'Asia/Ho_Chi_Minh', now)).toBe('today'); // 00:30 on the 14th
  expect(dayGroup('2026-10-13T16:59:00Z', 'Asia/Ho_Chi_Minh', now)).toBe('earlier'); // 23:59 on the 13th
});

test('groups correctly on the day New York leaves daylight saving', () => {
  // 2026-11-01 is the 25-hour day: 04:30Z is 00:30 EDT, the next day at 04:30Z is 23:30 EST on the 1st.
  expect(dayGroup('2026-11-01T04:30:00Z', 'America/New_York', new Date('2026-11-02T04:30:00Z'))).toBe('today');
  expect(dayGroup('2026-11-01T04:30:00Z', 'America/New_York', new Date('2026-11-02T05:30:00Z'))).toBe('earlier');
});

test('a list row from today shows only its time; an earlier one keeps its date, by the agent timezone', () => {
  const now = new Date('2026-10-23T03:00:00Z'); // 10:00 on the 23rd in Ho Chi Minh City
  expect(formatListTime('2026-10-22T23:30:00Z', 'Asia/Ho_Chi_Minh', now)).toBe('6:30 AM'); // 06:30 on the 23rd there
  expect(formatListTime('2026-10-22T17:00:00Z', 'Asia/Ho_Chi_Minh', now)).toBe('12:00 AM'); // midnight starts the 23rd
  expect(formatListTime('2026-10-22T16:59:00Z', 'Asia/Ho_Chi_Minh', now)).toBe('Oct 22, 11:59 PM'); // still the 22nd
  // The same 06:30 instant is 23:30 on the 22nd in UTC, so there it keeps its date.
  expect(formatListTime('2026-10-22T23:30:00Z', 'UTC', now)).toBe('Oct 22, 11:30 PM');
  expect(formatListTime('2025-12-30T12:00:00Z', 'UTC', now)).toBe('Dec 30, 2025, 12:00 PM');
});

test('a stamp names its timezone when the agent reads times in another zone than the browser, and always in its title', () => {
  const at = '2026-10-28T05:42:00Z';
  expect(zoneSuffix(at, 'UTC', 'Asia/Ho_Chi_Minh')).toBe(' UTC');
  expect(zoneSuffix(at, 'Asia/Ho_Chi_Minh', 'UTC')).toBe(' GMT+7');
  expect(zoneSuffix(at, 'Asia/Ho_Chi_Minh', 'Asia/Ho_Chi_Minh')).toBe('');
  // Two names for the same offset at that moment read the same: no label.
  expect(zoneSuffix(at, 'Asia/Saigon', 'Asia/Ho_Chi_Minh')).toBe('');
  expect(stampTitle(at, 'UTC')).toBe('Oct 28, 2026, 5:42 AM UTC');
  expect(stampTitle(at, 'Asia/Ho_Chi_Minh')).toBe('Oct 28, 2026, 12:42 PM GMT+7');
  expect(stampTitle(at, 'America/New_York')).toBe('Oct 28, 2026, 1:42 AM EDT');
});

test('a month and day of a near date follow the timezone and carry the year only when it is not this one', () => {
  const now = new Date('2026-10-31T10:00:00Z');
  expect(formatMonthDay('2026-11-13T00:30:00Z', 'America/New_York', now)).toBe('Nov 12');
  expect(formatMonthDay('2026-11-13T00:30:00Z', 'Asia/Ho_Chi_Minh', now)).toBe('Nov 13');
  expect(formatMonthDay('2027-01-02T12:00:00Z', 'UTC', now)).toBe('Jan 2, 2027');
});

test('formatDateTime keeps the time, adds the year when asked, and the seconds that tell two runs of one minute apart', () => {
  const now = new Date('2026-11-29T12:00:00Z');
  expect(formatDateTime('2026-11-29T02:12:40Z', 'Asia/Ho_Chi_Minh', {}, now)).toMatch(/^Nov 29, 9:12\sAM$/);
  expect(formatDateTime('2026-11-29T02:12:40Z', 'Asia/Ho_Chi_Minh', { year: true }, now)).toMatch(/^Nov 29, 2026, 9:12\sAM$/);
  expect(formatDateTime('2026-11-29T02:12:40Z', 'Asia/Ho_Chi_Minh', { seconds: true }, now)).toMatch(/^Nov 29, 9:12:40\sAM$/);
  // The viewer's zone, never the workspace's: the same moment in New York is the evening before.
  expect(formatDateTime('2026-11-29T02:12:40Z', 'America/New_York', {}, now)).toMatch(/^Nov 28, 9:12\sPM$/);
});

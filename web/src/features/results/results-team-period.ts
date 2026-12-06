import { formatDay } from './results-help-center';

// The days of the team report: whole calendar days (YYYY-MM-DD) in the workspace's timezone, both ends included, as
// GET /api/v1/results/report takes them. A preset is worked out from today there; Custom carries its own days.

export type TeamPreset = '7d' | '30d' | 'month' | 'last';
export const teamPresets: TeamPreset[] = ['7d', '30d', 'month', 'last'];
export const defaultPreset: TeamPreset = '30d';
// The longest period the server takes (results.ReportMaxDays), counted with both ends.
export const maxDays = 366;

export interface TeamDays { from: string; to: string }
// TeamSearch is what the address holds: ?days=7d|month|last, or ?from=&to= for other days; nothing is the last 30 days.
export interface TeamSearch { days?: Exclude<TeamPreset, '30d'>; from?: string; to?: string }

const dayMs = 86_400_000;
const utc = (value: string) => Date.parse(`${value}T00:00:00Z`);
const iso = (ms: number) => new Date(ms).toISOString().slice(0, 10);
export const isDay = (value: string) => /^\d{4}-\d{2}-\d{2}$/.test(value) && !Number.isNaN(utc(value)) && iso(utc(value)) === value;
export const addDays = (value: string, days: number) => iso(utc(value) + days * dayMs);
// daysIn counts the days of a period, both ends included.
export const daysIn = (from: string, to: string) => Math.round((utc(to) - utc(from)) / dayMs) + 1;

export function presetDays(preset: TeamPreset, today: string): TeamDays {
  const month = today.slice(0, 8);
  if (preset === '7d') return { from: addDays(today, -6), to: today };
  if (preset === 'month') return { from: `${month}01`, to: today };
  if (preset === 'last') {
    const last = addDays(`${month}01`, -1);
    return { from: `${last.slice(0, 8)}01`, to: last };
  }
  return { from: addDays(today, -29), to: today };
}

// presetOf names the preset that covers exactly these days, so a link back from the inbox (?from=&to=) opens on "7 days"
// and not on Custom.
export function presetOf(days: TeamDays, today: string): TeamPreset | undefined {
  return teamPresets.find((preset) => {
    const span = presetDays(preset, today);
    return span.from === days.from && span.to === days.to;
  });
}

// daysOf reads the address: a preset, or from and to when both are days; anything else is the last 30 days.
export function daysOf(search: TeamSearch, today: string): TeamDays {
  if (search.from && search.to && isDay(search.from) && isDay(search.to)) return { from: search.from, to: search.to };
  return presetDays(search.days ?? defaultPreset, today);
}

// searchOf is the address of a period: a preset by its name (none for 30 days), other days by from and to.
export function searchOf(days: TeamDays, today: string): TeamSearch {
  const preset = presetOf(days, today);
  if (preset === defaultPreset) return {};
  return preset && preset !== '30d' ? { days: preset } : { from: days.from, to: days.to };
}

// teamRange writes a period's days: one month once ("Dec 1 – 6"), the year only when the two ends differ in it.
export function teamRange(from: string, to: string): string {
  if (from === to) return formatDay(from);
  if (from.slice(0, 4) !== to.slice(0, 4)) return `${formatDay(from)}, ${from.slice(0, 4)} – ${formatDay(to)}, ${to.slice(0, 4)}`;
  if (from.slice(0, 7) === to.slice(0, 7)) return `${formatDay(from)} – ${Number(to.slice(8))}`;
  return `${formatDay(from)} – ${formatDay(to)}`;
}

export type DaysError = { field: 'from' | 'to'; kind: 'empty' } | { field: 'to'; kind: 'order' | 'future' } | { field: 'to'; kind: 'long'; days: number };

// checkDays finds the first thing wrong with a custom period, in the order a person fixes them; the server checks again.
export function checkDays(from: string, to: string, today: string): DaysError | undefined {
  if (!isDay(from)) return { field: 'from', kind: 'empty' };
  if (!isDay(to)) return { field: 'to', kind: 'empty' };
  if (to < from) return { field: 'to', kind: 'order' };
  if (to > today) return { field: 'to', kind: 'future' };
  const days = daysIn(from, to);
  if (days > maxDays) return { field: 'to', kind: 'long', days };
  return undefined;
}

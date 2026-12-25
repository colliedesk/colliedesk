import { Fragment } from 'react';

// Numbers and names as the backtest's pages show them. No React state: a part of the report, the Results card
// and the email's tests all read the same rules.

export interface Tally { close: number; partly: number; off: number }
export const scoreKeys = ['close', 'partly', 'off'] as const;
export type Score = (typeof scoreKeys)[number];

// sharesOf turns counts into whole percentages that add up to exactly 100 (largest remainder, ties in the order
// of keys), so the parts never read 101%. All zeros stay zeros.
export function sharesOf<K extends string>(counts: Record<K, number>, keys: readonly K[]): Record<K, number> {
  const total = keys.reduce((sum, key) => sum + counts[key], 0);
  const result = Object.fromEntries(keys.map((key) => [key, 0])) as Record<K, number>;
  if (total === 0) return result;
  const exact = keys.map((key) => (counts[key] * 100) / total);
  const floor = exact.map(Math.floor);
  let left = 100 - floor.reduce((sum, value) => sum + value, 0);
  const order = exact.map((value, index) => ({ index, rest: value - floor[index] })).sort((a, b) => b.rest - a.rest || a.index - b.index);
  for (const { index } of order) {
    if (left <= 0) break;
    floor[index] += 1;
    left -= 1;
  }
  keys.forEach((key, index) => { result[key] = floor[index]; });
  return result;
}

// shares is sharesOf for a score tally: close, partly and off.
export const shares = (tally: Tally): Record<Score, number> => sharesOf(tally, scoreKeys);

// percent is a whole share of part in total; 0 when total is 0.
export const percent = (part: number, total: number) => (total > 0 ? Math.round((part * 100) / total) : 0);

// modelName lets a long model name ("openrouter/anthropic/claude-…-preview") break only after "/" and "-", never
// inside a word; the element around it carries .bt-model-name (overflow-wrap: break-word).
export function modelName(name: string) {
  const parts = name.split(/(?<=[/-])/);
  return <span className="bt-model-name">{parts.map((part, index) => <Fragment key={index}>{part}{index < parts.length - 1 && <wbr />}</Fragment>)}</span>;
}

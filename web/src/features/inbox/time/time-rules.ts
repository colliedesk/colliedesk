import { InvalidRequestError, NotFoundError, PlanLimitError, UnauthorizedError } from '../../../api/client';
import { zonedDayStart } from '../../../lib/zoned-day';
import { parseDuration } from './parse-duration';
import { timeMessages as m } from './time-messages';

// What one time entry holds, in whole minutes.
const maxMinutes = 24 * 60;

// checkDuration is the minutes a typed duration says, or what to say when an entry cannot hold it.
export function checkDuration(text: string): { minutes: number; problem?: undefined } | { minutes?: undefined; problem: string } {
  const minutes = parseDuration(text);
  if (minutes === null) return { problem: m.unreadable };
  if (minutes < 1) return { problem: m.tooShort };
  return minutes > maxMinutes ? { problem: m.tooLong } : { minutes };
}

// The first day the date fields take: a year typed with two digits must not become one long past.
export const firstDay = '1970-01-01';

// dayProblem is what to say about a picked day, if it cannot be the day work was done. A half-typed date reads ''.
export function dayProblem(day: string, today: string): string | undefined {
  if (day < firstDay) return m.noDay;
  return day > today ? m.futureDay : undefined;
}

// noonOf is the instant sent for a day other than today: its noon, so a reader a few zones away sees the same day.
export const noonOf = (day: string, timezone: string) => new Date(Date.parse(zonedDayStart(day, timezone) ?? `${day}T00:00:00Z`) + 12 * 3_600_000).toISOString();

// isRefusal says the server answered that it changed nothing (4xx, or a reason of its own). After any other failure,
// a broken connection or a 5xx, the change may have been made all the same.
export const isRefusal = (error: unknown) => error instanceof InvalidRequestError || error instanceof PlanLimitError || error instanceof NotFoundError
  || error instanceof UnauthorizedError || (error instanceof Error && error.message.startsWith('API 4'));

// refusalOf is the server's sentence for a refused change, else what to say when the request did not get through.
export function refusalOf(error: unknown, otherwise: string): string {
  if (error instanceof InvalidRequestError || error instanceof PlanLimitError) return error.message;
  return error instanceof NotFoundError ? m.gone : otherwise;
}

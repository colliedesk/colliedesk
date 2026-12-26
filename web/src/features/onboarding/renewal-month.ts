// renewalMonth is the next time a month (1 to 12) comes round, from this month in the person's timezone: "YYYY-MM".
export function renewalMonth(month: number, timezone: string, now = new Date()): string {
  const [year, current] = new Intl.DateTimeFormat('en-CA', { timeZone: timezone, year: 'numeric', month: '2-digit' }).format(now).split('-').map(Number);
  return `${month < current ? year + 1 : year}-${String(month).padStart(2, '0')}`;
}

export const months = Array.from({ length: 12 }, (_, index) => new Date(Date.UTC(2026, index, 1)).toLocaleString('en-US', { month: 'long', timeZone: 'UTC' }));

const dayMs = 24 * 60 * 60 * 1000;
// Browser clocks drift: a few minutes of slack keeps a brand new trial at "14 days", not "15".
const clockSlackMs = 5 * 60 * 1000;

// trialDaysLeft is the whole days a trial still has, at least 1: the plan banner and "In your history" say the same.
export const trialDaysLeft = (endsAt: string, now: Date) => Math.max(1, Math.ceil((Date.parse(endsAt) - now.getTime() - clockSlackMs) / dayMs));

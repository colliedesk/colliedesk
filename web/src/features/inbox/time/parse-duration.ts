// parseDuration reads a logged duration the way people type it: minutes ("30", "45 min"), hours ("1.5h",
// "1,5 h"), both ("1h30", "1 h 45 min") or a clock ("1:30"). It answers whole minutes, or null when the text
// is none of these. The range a time entry accepts is the caller's to check.
export function parseDuration(text: string): number | null {
  const value = text.trim().toLowerCase();
  const minutes = /^(\d+)\s*(?:m|min)?$/.exec(value);
  if (minutes) return Number(minutes[1]);
  const hours = /^(\d*[.,]?\d+)\s*(?:h|hr|hrs)$/.exec(value);
  if (hours) return Math.round(Number(hours[1].replace(',', '.')) * 60);
  const both = /^(\d+)\s*(?:h|hr|hrs)\s*([0-5]?\d)\s*(?:m|min)?$/.exec(value) ?? /^(\d+):([0-5]\d)$/.exec(value);
  return both ? Number(both[1]) * 60 + Number(both[2]) : null;
}

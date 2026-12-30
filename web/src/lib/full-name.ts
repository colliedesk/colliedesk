import { displayNameMaxLength } from './name-limits';

// fullName is the display name the server starts from a first and last name (FullName in server/internal/domain): both
// together, the first name alone when they do not fit, and none without a first name.
export function fullName(first: string, last: string): string {
  const name = first.trim();
  if (!name) return '';
  const both = `${name} ${last.trim()}`.trim();
  return [...both].length > displayNameMaxLength ? name : both;
}

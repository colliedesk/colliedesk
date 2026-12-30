import type { TeamMember } from '../../api/schemas';
import { fullName } from '../../lib/full-name';

export interface Names { first_name: string; last_name: string; display_name: string; public_name: string }
export type RenameNames = Partial<Pick<TeamMember, 'first_name' | 'last_name' | 'display_name' | 'public_name'>>;
type Named = Pick<TeamMember, 'first_name' | 'last_name' | 'display_name' | 'public_name'>;

// shownNames are a member's names with those typed over them. A display name that reads as the first and last name
// follows them, so a typo is corrected once; one written another way (family name first) stays.
export function shownNames(member: Named, typed: Partial<Names>): Names {
  const { first_name, last_name, display_name, public_name } = member;
  const names = { first_name, last_name, display_name, public_name: public_name ?? '', ...typed };
  if (typed.display_name === undefined && display_name.trim() === fullName(first_name, last_name)) names.display_name = fullName(names.first_name, names.last_name);
  return names;
}

// changedNames are the names to send: those typed, and the display name that followed them, trimmed. The others are
// left out, so a name the teammate set meanwhile stays.
export function changedNames(member: Named, typed: Partial<Names>): RenameNames {
  const { display_name } = shownNames(member, typed);
  const names = { ...typed, ...(display_name === member.display_name ? {} : { display_name }) };
  return Object.fromEntries(Object.entries(names).map(([key, value]) => [key, value.trim() || (key === 'public_name' ? null : '')]));
}

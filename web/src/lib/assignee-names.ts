interface Teammate { id: string; email: string; first_name: string; display_name: string; deactivated_at: string | null }

// assigneeNames names each teammate, by id, where a conversation is assigned or filtered by assignee: their first
// name, or their display name when another active teammate reads the same, or without a first name. Without either it
// is their email. "Me" and "Unassigned" are the list's own words. Everywhere else a person shows by display name.
export function assigneeNames(team: readonly Teammate[]): Map<string, string> {
  const people = team.map((person) => {
    const full = person.display_name.trim() || person.email;
    const short = person.first_name.trim() || full;
    // One name typed in another case, or as letter plus mark instead of one character, is the same name.
    return { ...person, full, short, key: short.normalize('NFC').toLowerCase() };
  });
  return new Map(people.map((person) =>
    [person.id, people.some((other) => other !== person && !other.deactivated_at && other.key === person.key) ? person.full : person.short]));
}

interface Teammate { id: string; email: string; first_name: string; display_name: string; deactivated_at: string | null }

// assigneeNames names each teammate, by id, where a conversation is assigned or filtered by assignee: their first
// name, or their display name when another active teammate reads the same, or without a first name. Without either, or
// when the display names match too, it is their email, which nobody shares. "Me" and "Unassigned" are the list's own
// words. Everywhere else a person shows by display name.
export function assigneeNames(team: readonly Teammate[]): Map<string, string> {
  let people = team.map((person) => {
    const full = person.display_name.trim() || person.email;
    return { ...person, names: [person.first_name.trim() || full, full, person.email] };
  });
  for (;;) {
    const alike = people.filter((person) => person.names.length > 1
      && people.some((other) => other.id !== person.id && !other.deactivated_at && key(other.names[0]) === key(person.names[0])));
    if (alike.length === 0) return new Map(people.map((person) => [person.id, person.names[0]]));
    people = people.map((person) => alike.includes(person) ? { ...person, names: person.names.slice(1) } : person);
  }
}

// One name typed in another case, or as letter plus mark instead of one character, is the same name.
const key = (name = '') => name.normalize('NFC').toLowerCase();

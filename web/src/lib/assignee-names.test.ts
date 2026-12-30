import { expect, test } from 'vitest';
import { assigneeNames } from './assignee-names';

const person = (id: string, first_name: string, display_name: string, deactivated_at: string | null = null) =>
  ({ id, email: `${id}@northwind.example`, first_name, display_name, deactivated_at });
const shown = (...people: ReturnType<typeof person>[]) => people.map((each) => assigneeNames(people).get(each.id));

test('each teammate shows by first name, else display name, else email', () => {
  expect(shown(person('long', 'Long', 'Phạm Long'), person('mai', '  Mai ', 'Mai Tran'), person('ola', '', 'Ola Berg'), person('new', ' ', '  ')))
    .toEqual(['Long', 'Mai', 'Ola Berg', 'new@northwind.example']);
});

test('two teammates who share a first name show by display name, whatever its case or spaces, and only those two', () => {
  expect(shown(person('pham', 'Long', 'Phạm Long'), person('tran', ' LONG', 'Trần Long'), person('mai', 'Mai', 'Mai Tran')))
    .toEqual(['Phạm Long', 'Trần Long', 'Mai']);
  // The same letters typed as base letter and mark, or as one character, are one name.
  expect(shown(person('a', 'Tú', 'Hoàng Tú'), person('b', 'Tu\u0301', 'Lê Tú'))).toEqual(['Hoàng Tú', 'Lê Tú']);
});

test('someone who left never makes a teammate lose their first name, and shows by display name beside one who has it', () => {
  expect(shown(person('here', 'Long', 'Phạm Long'), person('left', 'Long', 'Trần Long', '2026-10-10T00:00:00Z'))).toEqual(['Long', 'Trần Long']);
});

test('a first name that reads as another teammate\'s display name gives way too', () => {
  expect(shown(person('new', 'Long', 'Phạm Long'), person('old', '', 'Long'))).toEqual(['Phạm Long', 'Long']);
});

test('two teammates whose display names match too show by email, and never the same line twice', () => {
  expect(shown(person('pham', 'Long', 'Long'), person('tran', 'Long', ' long '), person('mai', 'Mai', 'Mai Tran')))
    .toEqual(['pham@northwind.example', 'tran@northwind.example', 'Mai']);
  expect(shown(person('a', '', 'Ola Berg'), person('b', '', 'Ola Berg'))).toEqual(['a@northwind.example', 'b@northwind.example']);
  // The display name that tells two people apart can itself be a third person's first name.
  expect(shown(person('x', 'Long', 'Mai'), person('y', 'Long', 'Phạm Long'), person('z', 'Mai', 'Mai Tran')))
    .toEqual(['x@northwind.example', 'Phạm Long', 'Mai Tran']);
});

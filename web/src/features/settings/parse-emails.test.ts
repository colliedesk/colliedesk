import { expect, test } from 'vitest';
import { parseEmails } from './parse-emails';

const read = (text: string) => parseEmails(text).map((entry) => [entry.input, entry.email]);

test('a pasted list splits at commas, semicolons, new lines and tabs', () => {
  expect(read('ann@acme.example, bob@acme.example;chi@acme.example\ndev@acme.example\r\nemi@acme.example\tfay@acme.example')).toEqual(
    ['ann', 'bob', 'chi', 'dev', 'emi', 'fay'].map((name) => [`${name}@acme.example`, `${name}@acme.example`]));
});

test('a name before the address is kept in what is sent, and a comma inside its quotes does not split it', () => {
  expect(read('"Lê, An" <An@Acme.example>, Bob Tran <bob@acme.example>')).toEqual([
    ['"Lê, An" <An@Acme.example>', 'an@acme.example'],
    ['Bob Tran <bob@acme.example>', 'bob@acme.example'],
  ]);
});

test('an unclosed quote ends with its line', () => {
  expect(read('"Ann <ann@acme.example>\nbob@acme.example').map(([, email]) => email)).toEqual(['ann@acme.example', 'bob@acme.example']);
});

test('mailto: is dropped, from a bare address and from a named one', () => {
  expect(read('mailto:ann@acme.example; Bob <mailto:bob@acme.example>')).toEqual([
    ['ann@acme.example', 'ann@acme.example'],
    ['Bob <bob@acme.example>', 'bob@acme.example'],
  ]);
});

test('the same address counts once, whatever its case or name', () => {
  expect(read('ann@acme.example\nANN@acme.example\nAnn <ann@acme.example>')).toEqual([['ann@acme.example', 'ann@acme.example']]);
});

test('what is not an address stays in the list, without one, for the server to say so', () => {
  expect(read('bob@acme\nnobody\nBOB@ACME\n ann@acme.example ')).toEqual([
    ['bob@acme', null],
    ['nobody', null],
    ['ann@acme.example', 'ann@acme.example'],
  ]);
});

test('empty lines and stray separators are nothing', () => {
  expect(read(' \n,;\t\n ')).toEqual([]);
});

test('spaces separate only when every piece is an address', () => {
  expect(read('a@x.example b@y.example  mailto:c@z.example bob@acme').map(([input]) => input)).toEqual(['a@x.example', 'b@y.example', 'c@z.example', 'bob@acme']);
  expect(read('Tên Họ <a@x.example>, ann@x.example nobody\na@x.example <b@y.example>').map(([input]) => input))
    .toEqual(['Tên Họ <a@x.example>', 'ann@x.example nobody', 'a@x.example <b@y.example>']);
});

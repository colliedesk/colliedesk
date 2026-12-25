// The words of the team's own fields in the inbox (#443). One name for the rule everywhere: Needed to resolve.

export const fieldMessages = {
  groupInFreshdesk: 'Group in Freshdesk',
  fields: 'Fields',
  none: 'None',
  needed: 'Needed',
  archived: (name: string) => `${name} (archived)`,
  optionArchived: (label: string) => `${label} (archived)`,
  filterFull: (most: number) => `Up to ${most} field choices. Untick one to add another.`,
  showEmpty: (count: number) => `Show ${count} empty ${count === 1 ? 'field' : 'fields'}`,
  hideEmpty: 'Hide empty fields',
  loadFailed: 'Fields could not be loaded.',
  tryAgain: 'Try again',
  // The filter and its chips
  findField: 'Find a field',
  noField: 'No field matches.',
  findOptionOf: (name: string) => `Find an option of ${name}`,
  on: (count: number) => `${count} on`,
  isExactly: 'Is exactly',
  from: 'From',
  to: 'To',
  fromAfter: 'From is after To. Swap them.',
  fromMore: 'From is more than To. Swap them.',
  anyValue: 'Any value',
  emptyValue: 'Empty',
  field: 'Field',
  deletedField: 'Deleted field',
  unknownValue: 'unknown value',
  chipEmpty: 'empty',
  chipAny: 'any value',
  between: (from: string, to: string) => `${from} to ${to}`,
  atLeast: (from: string) => `from ${from}`,
  atMost: (to: string) => `up to ${to}`,
  showAll: 'Show all',
  showMore: (count: number) => `Show ${count} more`,
  numberFormat: 'Use digits and a dot, like 1249.50.',
  notSaved: 'Not saved. Your text is still here.',
  notSavedPick: 'Not saved. Pick it again.',
  findOption: 'Find an option',
  noOption: 'No option matches.',
  clear: (name: string) => `Clear ${name}`,
  clearValue: 'Clear value',
  clearConfirm: 'Delete this value for good? This field is archived, so nobody can fill it in again.',
  deleteValue: 'Delete value',
  keep: 'Keep',
  fillToResolve: 'Fill this in to resolve.',
  fillToClose: 'Fill this in to close.',
  allFilled: 'Everything needed is filled in.',
  resolving: 'Resolving…',
  resolve: 'Resolve',
  resolveAndTell: 'Resolve and tell',
  close: 'Close',
  send: 'Send and resolve',
  sendReply: 'Send reply',
  applyActions: 'Apply actions',
  // "Fill in A and B, then resolve."
  fillIn: 'Fill in ',
  thenResolve: ', then resolve.',
  thenClose: ', then close.',
  thenSend: ', then send.',
  thenApply: ', then apply the actions.',
  notSentYet: 'Not sent yet.',
  nothingApplied: 'Nothing applied.',
  sentStillOpen: 'Reply sent, conversation still open.',
  toResolveFill: (names: string) => `To resolve, fill in ${names} first.`,
  macroNeeds: (title: string, names: string) => `“${title}” resolves the conversation, so fill in ${names} first.`,
  justNeeded: (one: boolean) => (one ? 'was just made a needed field.' : 'were just made needed fields.'),
  couldNotCheck: 'Could not check which fields this conversation still needs.',
  fillThemIn: 'Fill them in',
  fillItIn: 'Fill it in',
  sendWithout: 'Send without resolving',
  removeMacro: (title: string) => `Remove “${title}”`,
  // Bulk: the names go in bold between the two halves of a sentence.
  nothingChanged: 'Nothing changed.',
  someNeed: (count: number, total: number) => `${count} of ${total} ${count === 1 ? 'needs' : 'need'} `,
  beforeThem: (verb: 'resolve' | 'close') => ` before you ${verb} them.`,
  allNeed: (total: number) => (total === 1 ? 'It needs ' : `All ${total} need `),
  firstOpen: (count: number) => (count === 1 ? ' first. Open it to fill it in.' : ' first. Open each one to fill it in.'),
  theseNeed: (count: number) => (count === 1 ? 'This one needs ' : `These ${count} need `),
  openToFill: (count: number) => (count === 1 ? '. Open it to fill it in.' : '. Open each one to fill it in.'),
  doneCount: (done: number, verb: 'resolve' | 'close') => `${done} ${verb === 'close' ? 'closed' : 'resolved'}. `,
  stillOpen: (left: number) => `${left} still open`,
  andSelected: (left: number) => (left === 1 ? ' and selected: it needs ' : ' and selected: they need '),
  othersFailed: 'The others did not change either. Try again.',
  others: (verb: 'resolve' | 'close', count: number) => `${verb === 'close' ? 'Close' : 'Resolve'} the other ${count}`,
  showThe: (count: number) => (count === 1 ? 'Show it' : `Show the ${count}`),
  openFirst: 'Open the first',
};

// The names of fields as one sentence writes them: "A", "A and B", "A, B and C", "A, B, C and 2 more".
export function nameList(names: readonly string[], joiner: 'and' | 'or' = 'and'): string {
  if (names.length <= 1) return names[0] ?? '';
  if (names.length <= 3) return `${names.slice(0, -1).join(', ')} ${joiner} ${names[names.length - 1]}`;
  return `${names.slice(0, 3).join(', ')} and ${names.length - 3} more`;
}

// How a value is read and compared: in one module with the words, so lazy chunks share one file, not two.
// What a field's text must be to be saved, and how a saved value reads.

const decimal = /^-?\d+(\.\d+)?$/;

// numberOf returns the number as the server takes it, or undefined when the words are not one. Empty clears.
export function numberOf(text: string): string | undefined {
  const value = text.trim();
  return value === '' || decimal.test(value) ? value : undefined;
}

// A date field holds a day without a time: it is written in UTC so no time zone can move it.
export function dayText(value: string): string {
  const day = new Date(`${value}T00:00:00Z`);
  return Number.isNaN(day.getTime()) ? value : new Intl.DateTimeFormat('en', { month: 'short', day: 'numeric', year: 'numeric', timeZone: 'UTC' }).format(day);
}

// Search words without case or accents.
export const plain = (text: string) => text.normalize('NFD').replace(/\p{Diacritic}/gu, '').toLowerCase();

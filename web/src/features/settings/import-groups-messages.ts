// The words about groups in the Freshdesk import (#442).
export const groupImportMessages = {
  comeAcross: (count: number) => (count === 1 ? '1 group comes across, with its people' : `${count} groups come across, with their people`),
  group: 'Group',
  people: 'People',
  showAll: (count: number) => `Show all ${count}`,
  refused: 'This key cannot read groups. Each ticket keeps its group’s number, but no group is made here. To bring groups across, start again with the key of a Freshdesk admin.',
  groups: 'Groups',
  tickets: 'Tickets in Freshdesk',
  inColliedesk: 'In Colliedesk',
  shared: 'Added to your group with this name',
  membersIn: (count: number, total: number) => `${count.toLocaleString('en')} of ${total.toLocaleString('en')} ${total === 1 ? 'person' : 'people'} in it`,
  waiting: (count: number) => `${count.toLocaleString('en')} waiting to join`,
  removedHere: (count: number) => `${count.toLocaleString('en')} removed here, kept out`,
  keptHere: (count: number) => `${count.toLocaleString('en')} ${count === 1 ? 'ticket' : 'tickets'} changed here since, kept`,
  gone: 'Groups Freshdesk no longer has',
  goneGroup: (id: string, tickets: number) => `Group ${id}: ${tickets.toLocaleString('en')} ${tickets === 1 ? 'ticket' : 'tickets'}, kept on each conversation`,
  open: 'Open groups',
  // After an undo: names are the first of total groups that stay.
  keptGroups: (names: string[], total: number) => (total
    ? `Kept ${total === 1 ? '1 group' : `${total.toLocaleString('en')} groups`} your team uses or changed: ${names.join(', ')}${total > names.length ? ` and ${(total - names.length).toLocaleString('en')} more` : ''}.`
    : ''),
  oldImport: 'This import ran before groups came across. Import again to fill them in: nothing is copied twice.',
  oldImportBoth: 'This import ran before groups and ticket fields came across. Import again to fill them in: nothing is copied twice.',
};

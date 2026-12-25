// The words about ticket fields in the Freshdesk import (#443).
const kinds: Record<string, string> = { text: 'Text', number: 'Number', dropdown: 'Dropdown', date: 'Date' };
// Freshdesk's own names of its field types.
const sourceTypes: Record<string, string> = {
  custom_text: 'Text', custom_paragraph: 'Multi-line text', custom_number: 'Number', custom_decimal: 'Decimal', custom_date: 'Date',
  custom_dropdown: 'Dropdown', custom_checkbox: 'Checkbox', nested_field: 'Dependent field', custom_url: 'URL', custom_phone_number: 'Phone number',
  custom_date_time: 'Date and time',
};
// A type with no name above reads in words, not as Freshdesk's code for it.
const words = (type: string) => type.replace(/^custom_/, '').replace(/_/g, ' ').replace(/^./, (first) => first.toUpperCase());
export const fieldImportMessages = {
  kind: (kind: string) => kinds[kind] ?? kind,
  sourceType: (type: string) => sourceTypes[type] ?? words(type),
  yesNo: 'Dropdown with Yes and No',
  levels: (count: number) => `${count} dropdowns, each on its own`,
  required: 'needed to resolve, as in Freshdesk',
  comeAcross: (count: number) => (count === 1 ? '1 ticket field comes across, with its values' : `${count} ticket fields come across, with their values`),
  field: 'Field',
  inFreshdesk: 'In Freshdesk',
  inColliedesk: 'In Colliedesk',
  showAll: (count: number) => `Show all ${count}`,
  unmapped: (names: string[]) => `${names.length === 1 ? '1 fits' : `${names.length} fit`} no field here: ${names.join(', ')}. ${names.length === 1 ? 'Its' : 'Their'} values are kept on each conversation, under the ticket number.`,
  refused: 'This key cannot read ticket fields. Their values are kept on each conversation, under the ticket number, but not as fields. To bring them across as fields, start again with the key of a Freshdesk admin.',
  ticketFields: 'Ticket fields',
  keptHere: (count: number) => `${count.toLocaleString('en')} changed here since, kept`,
  keptOnConversation: 'Kept on the conversation, not as a field',
  keptTickets: (name: string, tickets: number) => `${name}: ${tickets.toLocaleString('en')} ${tickets === 1 ? 'ticket' : 'tickets'}`,
  open: 'Open conversation fields',
  oldImport: 'This import ran before ticket fields came across. Import again to fill them in: nothing is copied twice.',
  oldSync: 'Older tickets get their ticket fields when you select I have switched. Tickets that change before then get theirs in the next sync.',
};

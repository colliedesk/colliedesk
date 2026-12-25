import type { ConversationField } from '../../../api/conversation-fields';
import { conditionOf } from './field-conditions';
import { fieldMessages as m, dayText } from './field-messages';

// One chip per value of the `field` filter, a range as one: what it says and the conditions it takes off.
export interface FieldChip { name: string; text: string; raws: string[] }

export function fieldChips(value: string[], list: ConversationField[] | undefined): FieldChip[] {
  const conditions = value.map(conditionOf);
  return conditions.flatMap((item) => {
    const range = item.op === 'min' || item.op === 'max';
    const ends = range ? conditions.filter((other) => other.field === item.field && (other.op === 'min' || other.op === 'max')) : [item];
    // The range is said once, at its first end.
    if (ends[0] !== item) return [];
    const field = list?.find((each) => each.id === item.field);
    const name = !list ? m.field : !field ? m.deletedField : field.archived_at ? m.archived(field.name) : field.name;
    const shown = (text: string) => (field?.type === 'date' && /^\d{4}-\d\d-\d\d$/.test(text) ? dayText(text) : text);
    const option = item.op === 'option' ? field?.options.find((each) => each.id === item.value) : undefined;
    const from = ends.find((end) => end.op === 'min')?.value;
    const to = ends.find((end) => end.op === 'max')?.value;
    const text = !list ? '…' : !field ? m.unknownValue
      : item.op === 'none' ? m.chipEmpty : item.op === 'any' ? m.chipAny : item.op === 'is' ? item.value
      : item.op === 'option' ? (!option ? m.unknownValue : option.archived ? m.optionArchived(option.label) : option.label)
      : from && to ? m.between(shown(from), shown(to)) : from ? m.atLeast(shown(from)) : m.atMost(shown(to ?? ''));
    return [{ name, text, raws: ends.map((end) => end.raw) }];
  });
}

// The conditions of the `field` filter: `<field id>.<option id | none | any | is.… | min.… | max.…>`.
export interface Condition { field: string; op: 'option' | 'none' | 'any' | 'is' | 'min' | 'max'; value: string; raw: string }

export function conditionOf(raw: string): Condition {
  const [field, op = '', ...rest] = raw.split('.');
  const value = rest.join('.');
  if (op === 'none' || op === 'any') return { field, op, value: '', raw };
  if (op === 'is' || op === 'min' || op === 'max') {
    let text = value;
    try { text = decodeURIComponent(value); } catch { /* a link typed by hand: shown as written */ }
    return { field, op, value: text, raw };
  }
  return { field, op: 'option', value: op, raw };
}

// Commas, percent signs and dots of a typed text are percent-encoded, as the API asks.
export const conditionText = (field: string, op: 'is' | 'min' | 'max', value: string) => `${field}.${op}.${encodeURIComponent(value).replace(/\./g, '%2E')}`;

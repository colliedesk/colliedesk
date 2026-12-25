export interface TypedAddress {
  // input is what is sent to the server: the typed entry, without mailto:.
  input: string;
  // email is the address read from it, lower case; null when it is not one.
  email: string | null;
}

// A new line or a tab always ends an entry; a comma or a semicolon does not inside "a quoted name" or <an address>.
function split(text: string): string[] {
  const entries: string[] = [];
  let entry = '';
  let quoted = false;
  let angled = false;
  for (const char of text) {
    const line = char === '\n' || char === '\r' || char === '\t';
    if (line || ((char === ',' || char === ';') && !quoted && !angled)) {
      entries.push(entry);
      entry = '';
      quoted = false;
      angled = false;
      continue;
    }
    if (char === '"') quoted = !quoted;
    else if (char === '<' && !quoted) angled = true;
    else if (char === '>' && !quoted) angled = false;
    entry += char;
  }
  entries.push(entry);
  return entries;
}

// An address with a dot in its domain: half-typed `ann@ac` is not counted yet. The server is what refuses an address.
const address = /^[^\s@<>"]+@[^\s@<>"]+\.[^\s@<>".]+$/;

// Spaces separate too, only when every piece is an address by itself: a name with its address stays one entry.
const bare = /^(mailto:)?[^\s@<>"]+@[^\s@<>"]+$/i;
function spaced(entry: string): string[] {
  const pieces = entry.trim().split(/\s+/);
  return pieces.length > 1 && pieces.every((piece) => bare.test(piece)) ? pieces : [entry];
}

export function parseEmails(text: string): TypedAddress[] {
  const found = new Map<string, TypedAddress>();
  for (const raw of split(text).flatMap(spaced)) {
    const input = raw.replace(/mailto:/gi, '').trim();
    if (!input) continue;
    const named = /<\s*([^<>]*?)\s*>$/.exec(input)?.[1] ?? input;
    const email = address.test(named) ? named.toLowerCase() : null;
    const name = email ?? input.toLowerCase();
    if (!found.has(name)) found.set(name, { input, email });
  }
  return [...found.values()];
}

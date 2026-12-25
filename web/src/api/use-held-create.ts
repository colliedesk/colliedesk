import { newSubmitKey } from './submit-key';

// The keyed create of a form that can be closed and opened again while its save runs (time logging). The caller
// holds the keys outside the component and lets one save run at a time, so the same input sent again, from that form
// or the next, is still the same press. A file of its own, loaded with that form: the first bundle carries none of it.
export async function createHeld<Input, Made>(keys: Map<string, string>, input: Input, create: (input: Input, key: string) => Promise<Made>): Promise<Made> {
  const name = JSON.stringify(input);
  const key = keys.get(name) ?? newSubmitKey();
  keys.set(name, key);
  const made = await create(input, key);
  keys.delete(name);
  return made;
}

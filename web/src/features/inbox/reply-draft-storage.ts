// An unsent reply is kept in this browser per workspace, agent and conversation, so a reload, Back or a
// trip to Settings does not lose it. Only the text, whether it is a reply or a note, the Cc as the agent left it
// and when it was last written are kept; never files. A draft older than a week is dropped when read, and signing out forgets
// every draft, so a shared browser does not hand one agent's private notes to the next.
// This module is in the first bundle, which has a size budget: keep it small.
import type { PickedMacro } from './on-send';

export const draftPrefix = 'colliedesk.reply-draft:';
const prefix = draftPrefix;
const maxAgeMs = 7 * 24 * 60 * 60 * 1000;

// sendKey is the Idempotency-Key of a send of this text that is in flight, failed or was cut off (a reload):
// the page that reads it asks the server whether that send stored its message before offering the text again.
// sendInput names the files and copies that send carried; the key goes with them too.
// cc is the Cc list once the agent changed it (an address removed stays removed); without it the suggestion shows.
// macro is the saved reply whose actions run on send (#117), as the box picked it.
export interface StoredDraft { kind: 'outgoing' | 'note'; body: string; sendKey?: string; sendInput?: string; cc?: string[]; macro?: PickedMacro }

// parseDraft reads one stored value (a storage event's old or new value, or the item itself).
export function parseDraft(raw: string | null | undefined): StoredDraft | undefined {
  try {
    // JSON.parse reads a missing item (null) as null.
    const value = JSON.parse(raw as string) as Partial<StoredDraft & { saved_at: number }> | null;
    // A missing or non-numeric saved_at gives NaN, which is never fresh. A stale draft is not shown, and
    // the composer that reads it then writes its empty box, which removes it.
    if (value && Date.now() - (value.saved_at as number) <= maxAgeMs && typeof value.body === 'string') {
      return { kind: value.kind === 'note' ? 'note' : 'outgoing', body: value.body, ...(typeof value.sendKey === 'string' ? { sendKey: value.sendKey } : {}),
        ...(typeof value.sendInput === 'string' ? { sendInput: value.sendInput } : {}),
        ...(Array.isArray(value.cc) && value.cc.every((address) => typeof address === 'string') ? { cc: value.cc } : {}),
        ...(value.macro?.actions ? { macro: value.macro } : {}) };
    }
  } catch {
    // A value written by something else: start empty.
  }
  return undefined;
}

export function readDraft(key: string | undefined): StoredDraft | undefined {
  try {
    return key ? parseDraft(localStorage.getItem(prefix + key)) : undefined;
  } catch {
    // Storage off (a private window): start empty.
    return undefined;
  }
}

// writeDraft keeps the draft, or forgets it when the box is empty (sent or cleared).
export function writeDraft(key: string | undefined, draft: StoredDraft): void {
  try {
    if (!key) return;
    if (draft.body.trim()) localStorage.setItem(prefix + key, JSON.stringify({ ...draft, saved_at: Date.now() }));
    else localStorage.removeItem(prefix + key);
  } catch {
    // A full or disabled storage only means the draft is not kept past this page.
  }
}

// forgetAllDrafts removes every draft this browser keeps, whoever wrote it; called on sign-out.
export function forgetAllDrafts(): void {
  try {
    for (const key of Object.keys(localStorage)) if (key.startsWith(prefix)) localStorage.removeItem(key);
  } catch {
    // Storage off: nothing was kept.
  }
}

import { useEffect, useState } from 'react';
import { HelpTip } from '../../ui/help-tip';
import { displayNameMaxLength } from '../../lib/name-limits';
import { settingsMessages } from './settings-messages';
import { useSaveFeedback } from './save-feedback';
import type { SaveState } from './save-feedback';
import { useSaveChanges, useSettingsEdit } from './settings-edits';

// publicNameShown is the name a help center shows for an empty public name: the display name, unless it is empty or
// looks like an email address. The server applies the same rule; an email address is never shown.
export const publicNameShown = (displayName: string) => {
  const name = displayName.trim();
  return name.includes('@') ? '' : name;
};

// The line under a public name field: the server's refusal, then a typed address (the server's own words: it refuses
// it, and the bar still sends it so there is one rule), then that no name shows yet, else the helper.
export function publicNameLine({ error, draft, fallback, hint, none }: { error?: string; draft: string; fallback: string; hint: string; none: string }) {
  if (error) return { text: error, kind: 'error' as const };
  if (draft.includes('@')) return { text: settingsMessages.publicNameNotEmail, kind: 'email' as const };
  if (draft.trim() === '' && fallback === '') return { text: none, kind: 'none' as const };
  return { text: hint, kind: 'hint' as const };
}

interface PublicNameFieldProps {
  value: string | null;
  // displayName is what shows while the field is empty (publicNameShown): its placeholder.
  displayName: string;
  save?: SaveState;
  // onSave gets the trimmed name, or null to clear it.
  onSave?: (name: string | null) => Promise<unknown> | void;
}

// PublicNameField sets the name customers see on the help center articles of the person signed in, once a help center
// shows authors. Saving an empty field clears it (the display name shows). A typed change waits for the page's Save.
export function PublicNameField({ value, displayName, save, onSave }: PublicNameFieldProps) {
  const saved = value ?? '';
  const [draft, setDraft] = useState(saved);
  useEffect(() => setDraft(saved), [saved]);
  const feedback = useSaveFeedback(save, undefined, undefined, draft);
  const saveChanges = useSaveChanges();
  useSettingsEdit('public-name', draft.trim() === saved.trim() ? undefined
    : { label: settingsMessages.publicName, save: () => onSave?.(draft.trim() || null), discard: () => setDraft(saved) });
  const fallback = publicNameShown(displayName);
  const line = publicNameLine({ error: feedback.invalid ? save?.error : undefined, draft, fallback, hint: settingsMessages.publicNameHint, none: settingsMessages.publicNameNone });
  return (
    <form className="form-row" onSubmit={(event) => { event.preventDefault(); if (!feedback.pending) void saveChanges(); }}>
      <div className="field">
        <span className="heading-with-tip"><label htmlFor="public-name">{settingsMessages.publicName}</label>
          <HelpTip label={settingsMessages.publicName} text={settingsMessages.publicNameWhy} /></span>
        <input id="public-name" value={draft} maxLength={displayNameMaxLength} placeholder={fallback} autoComplete="off" aria-describedby="public-name-hint"
          aria-invalid={line.kind === 'error' || line.kind === 'email' ? true : undefined} onChange={(event) => { feedback.touch(); setDraft(event.target.value); }} />
      </div>
      {line.kind === 'error' || line.kind === 'email'
        ? <p id="public-name-hint" className="error-copy" role={line.kind === 'error' ? 'alert' : undefined}>{line.text}</p>
        : <small id="public-name-hint" className="muted-copy" data-quiet={line.kind === 'none' ? 'state' : undefined}>{line.text}</small>}
      {feedback.pending ? <span className="save-status">{settingsMessages.saving}</span> : line.kind !== 'error' && feedback.status}
    </form>
  );
}

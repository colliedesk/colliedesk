import { useEffect, useId, useState } from 'react';
import type { Agent } from '../../api/schemas';
import { settingsMessages } from './settings-messages';
import { useSaveFeedback } from './save-feedback';
import type { SaveState } from './save-feedback';
import { useSaveChanges, useSettingsEdit } from './settings-edits';

// The server allows this many characters after trimming.
export const displayNameMaxLength = 80;

export type OwnNames = Pick<Agent, 'first_name' | 'last_name' | 'display_name'>;

interface NamesFieldProps {
  value: OwnNames;
  // email is shown while there is no name at all: it is what the team sees then.
  email?: string;
  save?: SaveState;
  // onSave gets the names that changed, trimmed, and answers the names the server holds now.
  onSave?: (names: Partial<OwnNames>) => Promise<OwnNames>;
}

const rows = [
  { key: 'first_name', label: settingsMessages.firstName, hint: settingsMessages.firstNameHint, autoComplete: 'given-name' },
  { key: 'last_name', label: settingsMessages.lastName, hint: settingsMessages.lastNameHint, autoComplete: 'family-name' },
  { key: 'display_name', label: settingsMessages.displayName, hint: settingsMessages.displayNameHint, autoComplete: 'name' },
] as const;

// NamesField sets the first, last and display name of the person signed in. A typed change waits for the page's Save
// (the bar names it), or Enter, and the names go in one request: the server starts an empty display name from the first
// and last name as they are then, and leaves one that is set.
export function NamesField({ value, email, save, onSave }: NamesFieldProps) {
  const feedback = useSaveFeedback(save);
  const id = useId();
  const [draft, setDraft] = useState(value);
  const { first_name, last_name, display_name } = value;
  useEffect(() => setDraft({ first_name, last_name, display_name }), [first_name, last_name, display_name]);
  const saveChanges = useSaveChanges();
  const changed = rows.filter(({ key }) => draft[key].trim() !== value[key].trim());
  useSettingsEdit('names', changed.length === 0 ? undefined : {
    label: changed.map((row) => row.label).join(', '),
    // The answer may be the display name the field had before it was cleared, so the drafts take it as it is.
    save: async () => { const saved = await onSave?.(Object.fromEntries(changed.map(({ key }) => [key, draft[key].trim()]))); if (saved) setDraft(saved); },
    discard: () => setDraft(value),
  });
  const starts = draft.first_name.trim() ? `${draft.first_name.trim()} ${draft.last_name.trim()}`.trim() : email;
  return rows.map(({ key, label, hint, autoComplete }) => (
    <form key={key} className="form-row" onSubmit={(event) => { event.preventDefault(); if (!feedback.pending) void saveChanges(); }}>
      <div className="field">
        <span className="row-label"><label htmlFor={`${id}-${key}`}>{label}</label><small id={`${id}-${key}-hint`}>{hint}</small></span>
        <input id={`${id}-${key}`} value={draft[key]} maxLength={displayNameMaxLength} autoComplete={autoComplete} aria-describedby={`${id}-${key}-hint`}
          placeholder={key === 'display_name' ? starts : undefined}
          onChange={(event) => { feedback.touch(); setDraft((now) => ({ ...now, [key]: event.target.value })); }} />
      </div>
      {key === 'display_name' && (feedback.pending ? <span className="save-status">{settingsMessages.saving}</span> : feedback.status)}
    </form>
  ));
}

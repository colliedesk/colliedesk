import { useId } from 'react';
import { HelpTip } from '../../ui/help-tip';
import { visibilitySchema } from './kb-api';
import type { KBVisibility } from './kb-api';
import { visibilityMessages as v } from './visibility-messages';
import { VisibilityWarning } from './visibility-warning';

interface CollectionVisibilityFieldProps {
  value: KBVisibility;
  onChange: (value: KBVisibility) => void;
  // The saved collection's warning (why nobody outside the team can read it yet) and the help center it names; it
  // shows while the choice is the saved one, since another choice is not saved yet.
  saved?: { visibility: KBVisibility; visibility_warning: string | null; visibility_warning_help_center_id: string | null };
}

// Who can see a collection's articles. An article inherits the most restrictive of it and its collections,
// so a collection only ever narrows; the server refuses an opening that would publish unreviewed text.
export function CollectionVisibilityField({ value, onChange, saved }: CollectionVisibilityFieldProps) {
  const id = useId();
  const warning = saved && saved.visibility === value ? saved.visibility_warning : null;
  return <div className="field"><label htmlFor={id}>{v.heading}</label>
    <select id={id} value={value} aria-describedby={`${id}-help`} onChange={(event) => onChange(visibilitySchema.parse(event.target.value))}>
      {visibilitySchema.options.map((option) => <option key={option} value={option}>{v.names[option]}</option>)}
    </select>
    <small id={`${id}-help`} className="muted-copy">{v.collectionHelp} <HelpTip label={v.heading} text={v.collectionTip} />
      {value === 'signed_in' && <HelpTip label={v.names.signed_in} text={v.signedInTip} link={v.signedInDocs} />}</small>
    <VisibilityWarning warning={warning} helpCenterId={warning ? (saved?.visibility_warning_help_center_id ?? null) : null} /></div>;
}

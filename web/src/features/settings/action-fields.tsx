import { useId, useRef, useState } from 'react';
import type { ReactNode } from 'react';
import { PlusIcon, XIcon } from '../../ui/icons';
import { ruleMessages as m } from './rules/rule-messages';
import './action-fields.css';

export interface TagChoice { id: string; name: string }

interface TagPickerProps {
  tags: TagChoice[];
  // Tags the thing already names that the list may lack (deleted since): their names still show on the chips.
  known: TagChoice[];
  chosen: string[];
  onChange: (ids: string[]) => void;
  // The row's label ("Add tags", "Remove tags"), the name of its list and the note once it is full.
  label?: string;
  menuLabel?: string;
  max: number;
  fullText: string;
  // A problem of this row, said under it and tied to its group.
  problem?: ReactNode;
}

// TagPicker is a row of tags: the tags chosen as chips, and Add tag opening a list to find and tick tags, up to max.
// Arrival rules (Add tags) and saved replies (Add tags, Remove tags) share it.
export function TagPicker({ tags, known, chosen, onChange, label = m.addTags, menuLabel = m.tagsToAdd, max, fullText, problem }: TagPickerProps) {
  const [open, setOpen] = useState(false);
  const [find, setFind] = useState('');
  const button = useRef<HTMLButtonElement>(null);
  const labelId = useId();
  const problemId = useId();
  const nameOf = (id: string) => tags.find((tag) => tag.id === id)?.name ?? known.find((tag) => tag.id === id)?.name ?? id;
  const full = chosen.length >= max;
  const shown = tags.filter((tag) => tag.name.toLowerCase().includes(find.trim().toLowerCase()));
  const closeMenu = () => { setOpen(false); setFind(''); button.current?.focus(); };
  return (
    <div className="rule-action">
      <span className="field-label" id={labelId}>{label}</span>
      <div className="rule-tags" role="group" aria-labelledby={labelId} aria-describedby={problem ? problemId : undefined}>
        {chosen.map((id) => <span key={id} className="rule-tag"><span>{nameOf(id)}</span>
          <button type="button" className="icon-button" aria-label={m.removeTag(nameOf(id))} onClick={() => onChange(chosen.filter((other) => other !== id))}><XIcon /></button></span>)}
        <button ref={button} type="button" aria-expanded={open} onClick={() => (open ? closeMenu() : setOpen(true))}><PlusIcon />{m.addTag}</button>
      </div>
      {open && <div className="rule-tag-menu" role="group" aria-label={menuLabel}
        onKeyDown={(event) => { if (event.key === 'Escape') { event.preventDefault(); event.stopPropagation(); closeMenu(); } }}>
        <input type="search" aria-label={m.findTag} placeholder={m.findTag} value={find} autoFocus onChange={(event) => setFind(event.target.value)} />
        {shown.length === 0 && <p className="field-note">{m.noTagsFound}</p>}
        {shown.map((tag) => {
          const on = chosen.includes(tag.id);
          return <label key={tag.id}><input type="checkbox" checked={on} disabled={!on && full}
            onChange={() => onChange(on ? chosen.filter((id) => id !== tag.id) : [...chosen, tag.id])} />{tag.name}</label>;
        })}
      </div>}
      {full && <p className="field-note" data-quiet="state">{fullText}</p>}
      {problem && <p id={problemId} className="field-note error-copy">{problem}</p>}
    </div>
  );
}

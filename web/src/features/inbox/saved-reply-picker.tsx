import { useEffect, useId, useMemo, useRef, useState } from 'react';
import type { KeyboardEvent as ReactKeyboardEvent, ReactNode } from 'react';
import type { SavedReply } from '../../api/schemas';
import { hasActions, onSendMessages, onSendText, useInactive } from '../../lib/on-send';
import { savedReplyMatches } from '../../lib/saved-reply-variables';
import { messages } from '../../messages';
import { savedReplyMessages } from '../settings/saved-reply-messages';
import { SearchIcon } from '../../ui/icons';

// The names the picker shows: what the list is, its search box, its four states and the way to add some.
export interface PickerTexts { label: string; search: string; loading: string; failed: string; none: string; noMatch: string; manage: string }

const savedReplyTexts: PickerTexts = {
  label: messages.savedReplies, search: savedReplyMessages.searchSavedReplies, loading: savedReplyMessages.loadingSavedReplies,
  failed: savedReplyMessages.savedRepliesFailed, none: savedReplyMessages.noSavedReplies, noMatch: savedReplyMessages.noSavedRepliesMatch, manage: savedReplyMessages.manageSavedReplies,
};

interface SavedReplyPickerProps<T extends { id: string; title: string }> {
  replies: T[];
  onPick: (reply: T) => void;
  // restoreFocus is true when the person dismissed it with Escape, false when focus moved elsewhere on its own.
  onClose: (restoreFocus: boolean) => void;
  // Leads to the place that adds saved replies (texts.manage); shown when there are none.
  onManage?: () => void;
  // The list comes from a query: while it loads or after it failed, "none yet" would be untrue.
  state?: 'loading' | 'failed' | 'ready';
  // Another source than saved replies names itself (articles); the default is saved replies.
  texts?: PickerTexts;
  // A source that searches by itself (the server) gets each search and hands back what matches, so the
  // picker shows its list as it is instead of matching titles in memory.
  onQueryChange?: (query: string) => void;
  // A second, quieter line under an item's title, for example the address an article link points to.
  detail?: (item: T) => string | undefined;
  // A mark beside an item's title, for example who can see an article; it is read with the detail line.
  badge?: (item: T) => ReactNode;
}

// A saved reply with actions (#117) says what sending it does under its title: the same line as everywhere else.
const onSendDetailOf = (inactive: (agentId: string) => boolean) => (item: { id: string; title: string }) => {
  const actions = (item as Partial<SavedReply>).actions;
  return hasActions(actions) ? `${onSendMessages.onSend} ${onSendText(actions, { most: 3, inactive })}` : undefined;
};

// SavedReplyPicker is a searchable list the keyboard drives end to end: type to filter by title,
// arrows to move, Enter to insert, Escape to close. The list is already in memory, so it opens at once.
export function SavedReplyPicker<T extends { id: string; title: string } = SavedReply>({ replies, onPick, onClose, onManage, state = 'ready', texts = savedReplyTexts, onQueryChange, detail: given, badge }: SavedReplyPickerProps<T>) {
  const inactive = useInactive();
  const detail = given ?? (texts === savedReplyTexts ? onSendDetailOf(inactive) : undefined);
  const [query, setQuery] = useState('');
  const [active, setActive] = useState(0);
  const search = useRef<HTMLInputElement>(null);
  const panel = useRef<HTMLDivElement>(null);
  const manage = useRef<HTMLButtonElement>(null);
  const prefix = useId();
  const matches = useMemo(() => (onQueryChange ? replies : replies.filter((reply) => savedReplyMatches(reply.title, query))), [replies, query, onQueryChange]);
  const current = Math.min(active, matches.length - 1);
  // Without a search, an empty list means there is nothing at all, not nothing that matches.
  const nothing = onQueryChange ? query.trim() === '' : replies.length === 0;
  // A search box with nothing to search is hidden; a source that searches by itself always has one.
  const searchable = Boolean(onQueryChange) || replies.length > 0;
  // Focus starts in the search box, or on the way to add some, or on the list itself.
  useEffect(() => { (search.current ?? manage.current ?? panel.current)?.focus(); }, [searchable]);
  // On a phone the list can open below the fold; it comes into view when it opens.
  useEffect(() => { panel.current?.scrollIntoView?.({ block: 'nearest' }); }, []);
  const onKey = (event: ReactKeyboardEvent<HTMLInputElement>) => {
    if (event.nativeEvent.isComposing || event.keyCode === 229) return;
    if (event.key === 'Escape') { event.preventDefault(); onClose(true); }
    else if (event.key === 'ArrowDown') { event.preventDefault(); setActive(Math.min(current + 1, matches.length - 1)); }
    else if (event.key === 'ArrowUp') { event.preventDefault(); setActive(Math.max(current - 1, 0)); }
    else if (event.key === 'Enter') { event.preventDefault(); if (matches[current]) onPick(matches[current]); }
  };
  const optionId = (index: number) => `${prefix}-option-${index}`;
  return (
    <div ref={panel} className="saved-reply-picker" role="dialog" aria-label={texts.label} tabIndex={-1}
      // Focus leaving the panel (a click elsewhere) closes it; a click inside keeps focus in the search box.
      onBlur={(event) => { if (!event.currentTarget.contains(event.relatedTarget as Node | null)) onClose(false); }}
      // Without a search box, Escape is the panel's.
      onKeyDown={searchable ? undefined : (event) => { if (event.key === 'Escape') { event.preventDefault(); onClose(true); } }}>
      {searchable && <div className="picker-search"><SearchIcon />
      <input ref={search} type="text" role="combobox" aria-expanded="true" aria-controls={`${prefix}-list`} aria-autocomplete="list"
        aria-activedescendant={matches.length > 0 ? optionId(current) : undefined} aria-label={texts.search}
        placeholder={texts.search} autoComplete="off" value={query} onKeyDown={onKey}
        onChange={(event) => { setQuery(event.target.value); setActive(0); onQueryChange?.(event.target.value); }} /></div>}
      <ul id={`${prefix}-list`} role="listbox" aria-label={texts.label} onMouseDown={(event) => event.preventDefault()}>
        {matches.map((reply, index) => {
          const mark = badge?.(reply);
          const described = [mark ? `${optionId(index)}-badge` : '', detail?.(reply) ? `${optionId(index)}-detail` : ''].filter(Boolean).join(' ');
          return (
            <li key={reply.id} id={optionId(index)} role="option" aria-selected={index === current} onClick={() => onPick(reply)}
              // The title names the option; the badge and the detail line describe it.
              aria-labelledby={`${optionId(index)}-title`} aria-describedby={described || undefined}
              onMouseMove={() => { if (index !== current) setActive(index); }}>
              <span id={`${optionId(index)}-title`} className="picker-option-title">{reply.title}</span>
              {mark && <span id={`${optionId(index)}-badge`} className="picker-option-badge">{mark}</span>}
              {detail?.(reply) && <span id={`${optionId(index)}-detail`} className="picker-option-detail">{detail(reply)}</span>}</li>
          );
        })}
      </ul>
      {state === 'loading' && replies.length === 0 && <p className="saved-reply-empty" role="status">{texts.loading}</p>}
      {state === 'failed' && replies.length === 0 && <p className="saved-reply-empty" role="alert">{texts.failed}</p>}
      {state === 'ready' && matches.length === 0 && <p className="saved-reply-empty" role="status">{nothing ? texts.none : texts.noMatch}</p>}
      {state === 'ready' && replies.length === 0 && nothing && onManage && <button ref={manage} type="button" onClick={onManage}>{texts.manage}</button>}
    </div>
  );
}

import { useLayoutEffect, useRef, useState } from 'react';
import { Icon } from './editor/icons';
import { OrderAnnouncement, OrderButtons } from './order-buttons';
import { Hint, controlId, webAddress } from './help-center-theme-fields';
import { themeMessages as text } from './help-center-theme-messages';
import { socialKeys } from './theme-api';
import type { SocialKey, ThemeLink } from './theme-api';

// The header's and footer's links and the footer's social accounts of the Brand form. A link is a row the
// admin adds, orders and removes; nothing is saved until Save brand.

export type LinkListField = 'header_links' | 'footer_links';
// LinkRow is a link as the form edits it; key stays with the row when it moves, so the focus and React follow it.
export type LinkRow = { key: string; label: string; url: string };
export type SocialDraft = Record<SocialKey, string>;

export const linkLimits: Record<LinkListField, number> = { header_links: 5, footer_links: 10 };
export const blankSocial = Object.fromEntries(socialKeys.map((key) => [key, ''])) as SocialDraft;

let lastKey = 0;
const newKey = () => `link-${(lastKey += 1)}`;
export const rowsOf = (links: ThemeLink[]): LinkRow[] => links.map((link) => ({ key: newKey(), ...link }));
export const socialOf = (social: Record<SocialKey, string | null>): SocialDraft =>
  Object.fromEntries(socialKeys.map((key) => [key, social[key] ?? ''])) as SocialDraft;

// The hosts each network's addresses are on (domain.SocialNetworks): a subdomain of one, such as www., counts.
const socialHosts: Record<SocialKey, string[]> = {
  x: ['x.com', 'twitter.com'], linkedin: ['linkedin.com'], facebook: ['facebook.com', 'fb.com'],
  youtube: ['youtube.com', 'youtu.be'], github: ['github.com'], instagram: ['instagram.com'],
};

// A link the preview can show: a label of 1 to 40 characters and an https address.
const linkReady = (row: LinkRow) => {
  const label = row.label.trim();
  return label !== '' && [...label].length <= 40 && webAddress(row.url.trim(), ['https:']);
};
// socialReady is true for an https address on the network's host, the shape the server accepts.
export function socialReady(key: SocialKey, value: string): boolean {
  if (!webAddress(value, ['https:'])) return false;
  const host = new URL(value).hostname.toLowerCase();
  return socialHosts[key].some((want) => host === want || host.endsWith(`.${want}`));
}

// linksInput is what Save sends: a row with neither label nor address is left out, a row with one of them
// goes so the server names what is missing. The preview takes only the rows it can show.
const sends = (row: LinkRow, forPreview: boolean) => (forPreview ? linkReady(row) : row.label.trim() !== '' || row.url.trim() !== '');
export const linksInput = (rows: LinkRow[], forPreview: boolean): ThemeLink[] => rows
  .filter((row) => sends(row, forPreview))
  .map((row) => ({ label: row.label.trim(), url: row.url.trim() }));
// sentPlaces are the places in the form of the rows Save (or the preview) sends, in order; refusedFields gives the server's
// messages, which count only the rows sent (header_links.0 is the first one sent), the places of the form.
const sentPlaces = (rows: LinkRow[], forPreview: boolean) => rows.flatMap((row, index) => (sends(row, forPreview) ? [index] : []));
export function refusedFields(fields: Record<string, string>, lists: Record<LinkListField, LinkRow[]>, forPreview = false): Record<string, string> {
  return Object.fromEntries(Object.entries(fields).map(([key, message]) => {
    const match = /^(header_links|footer_links)\.(\d+)\.(.+)$/.exec(key);
    const place = match ? sentPlaces(lists[match[1] as LinkListField], forPreview)[Number(match[2])] : undefined;
    return [match && place !== undefined ? `${match[1]}.${place}.${match[3]}` : key, message];
  }));
}
export const socialInput = (social: SocialDraft, forPreview: boolean) => Object.fromEntries(socialKeys.map((key) => {
  const value = social[key].trim();
  return [key, !value || (forPreview && !socialReady(key, value)) ? null : value];
})) as Record<SocialKey, string | null>;

// The fields of a refusal that an edit of the rows makes stale: one field for a typed value, every one of
// the list once rows are added, removed or moved (their numbers mean other rows now).
export function editedLinkFields(field: LinkListField, before: LinkRow[], after: LinkRow[]): string[] | 'all' {
  if (before.length !== after.length || before.some((row, index) => row.key !== after[index]!.key)) return 'all';
  return after.flatMap((row, index) => [
    ...(row.label !== before[index]!.label ? [`${field}.${index}.label`] : []),
    ...(row.url !== before[index]!.url ? [`${field}.${index}.url`] : []),
  ]);
}

// ThemeLinkList edits the header's or the footer's links: up to max rows of a label and an https address.
export function ThemeLinkList({ field, rows, errors, onChange }: {
  field: LinkListField; rows: LinkRow[]; errors: Record<string, string>; onChange: (rows: LinkRow[]) => void;
}) {
  const words = text.linkLists[field];
  const max = linkLimits[field];
  const id = controlId(field);
  const full = rows.length >= max;
  const [announcement, setAnnouncement] = useState('');
  // The control that takes the focus once the rows show the change (add, remove).
  const focusNext = useRef<string | null>(null);
  useLayoutEffect(() => {
    const target = focusNext.current;
    focusNext.current = null;
    if (target) document.getElementById(target)?.focus();
  }, [rows]);
  const keys = rows.map((row) => row.key);
  const edit = (index: number, next: Partial<LinkRow>) => onChange(rows.map((row, at) => (at === index ? { ...row, ...next } : row)));
  const add = () => {
    if (full) return;
    focusNext.current = controlId(`${field}.${rows.length}.label`);
    onChange([...rows, { key: newKey(), label: '', url: '' }]);
    setAnnouncement(text.linkAdded(rows.length + 1));
  };
  const remove = (index: number) => {
    const left = rows.filter((_, at) => at !== index);
    const place = index < left.length ? index : index - 1;
    focusNext.current = place >= 0 ? `${controlId(`${field}.${place}`)}-remove` : `${id}-add`;
    onChange(left);
    setAnnouncement(text.linkRemoved(rows[index]!.label.trim() || text.linkName(index + 1)));
  };
  const hint = errors[field] ?? (full ? words.limit : undefined);
  return (
    <div className="theme-list" role="group" id={id} tabIndex={-1} aria-labelledby={`${id}-title`} aria-describedby={`${id}-note`}>
      <div className="theme-list-head">
        <span id={`${id}-title`} className="field-label">{words.title}</span>
        <span className="muted-copy theme-hint">{rows.length ? text.linkCount(rows.length, max) : text.none}</span>
      </div>
      <small id={`${id}-note`} className={errors[field] ? 'error-copy theme-hint' : 'muted-copy theme-note'} data-quiet={hint && !errors[field] ? 'state' : undefined}>
        {hint ?? words.note}
      </small>
      {rows.length > 0 && <ol className="theme-links">
        {rows.map((row, index) => {
          const at = controlId(`${field}.${index}`);
          const name = text.linkName(index + 1);
          const labelError = errors[`${field}.${index}.label`];
          const urlError = errors[`${field}.${index}.url`];
          const typed = row.label.trim() !== '' || row.url.trim() !== '';
          // A label past 40 characters says so: its next step is to shorten it, not to write one.
          const warning = !typed || linkReady(row) || labelError || urlError ? undefined
            : [...row.label.trim()].length > 40 ? text.linkLabelTooLong : text.linkNotInPreview;
          return (
            <li key={row.key}>
              <div className="theme-link" role="group" aria-labelledby={`${at}-name`}>
                <div className="theme-link-head">
                  <span id={`${at}-name`} className="field-label">{name}</span>
                  <span className="theme-link-actions">
                    <OrderButtons ids={keys} id={row.key} name={name.toLowerCase()} onAnnounce={setAnnouncement}
                      onMove={(next) => { onChange(next.map((key) => rows.find((each) => each.key === key)!)); return Promise.resolve(next); }} />
                    <button id={`${at}-remove`} type="button" className="icon-button theme-link-remove" aria-label={text.removeLink(index + 1)} data-tip={text.removeTip}
                      onClick={() => remove(index)}><Icon name="trash" /></button>
                  </span>
                </div>
                <div className="theme-link-fields">
                  <div className="field"><label htmlFor={`${at}-label`}>{text.linkLabel}</label>
                    {/* maxLength counts UTF-16 units, so an emoji takes 2: 80 lets 40 characters of any kind in, and the
                        server names a longer label at this field. */}
                    <input id={`${at}-label`} type="text" value={row.label} maxLength={80} placeholder={words.placeholder}
                      aria-invalid={labelError ? true : undefined} aria-describedby={labelError ? `${at}-label-hint` : undefined}
                      onChange={(event) => edit(index, { label: event.target.value })} />
                    <Hint id={`${at}-label-hint`} error={labelError} /></div>
                  <div className="field"><label htmlFor={`${at}-url`}>{text.linkAddress}</label>
                    <input id={`${at}-url`} type="url" inputMode="url" value={row.url} maxLength={2000} spellCheck={false} placeholder="https://"
                      aria-invalid={urlError ? true : undefined} aria-describedby={urlError ? `${at}-url-hint` : undefined}
                      onChange={(event) => edit(index, { url: event.target.value })} />
                    <Hint id={`${at}-url-hint`} error={urlError} /></div>
                </div>
                {warning && <small className="theme-hint theme-hint-warn">{warning}</small>}
              </div>
            </li>
          );
        })}
      </ol>}
      <button id={`${id}-add`} type="button" className="theme-list-add" aria-disabled={full || undefined} aria-describedby={full ? `${id}-note` : undefined}
        onClick={add}><Icon name="plus" /> {words.add}</button>
      <OrderAnnouncement message={announcement} />
    </div>
  );
}

// SocialAccounts edits the footer's social accounts: one https address per network, in the footer's order.
export function SocialAccounts({ social, errors, onChange }: { social: SocialDraft; errors: Record<string, string>; onChange: (social: SocialDraft) => void }) {
  return (
    <div className="theme-list" role="group" aria-labelledby="theme-social-links-title" aria-describedby="theme-social-links-note">
      <span id="theme-social-links-title" className="field-label">{text.social}</span>
      <small id="theme-social-links-note" className="muted-copy theme-note">{text.socialHelp}</small>
      <div className="theme-social">
        {socialKeys.map((key) => {
          const id = controlId(`social_links.${key}`);
          const value = social[key].trim();
          const error = errors[`social_links.${key}`];
          const shown = error ?? (value && !socialReady(key, value) ? text.socialHosts[key] : undefined);
          return [
            <label key={`${key}-label`} htmlFor={id}>{text.socialNames[key]}</label>,
            <input key={`${key}-input`} id={id} type="url" inputMode="url" value={social[key]} maxLength={2000} spellCheck={false}
              placeholder={text.socialPlaceholders[key]} aria-invalid={error ? true : undefined} aria-describedby={shown ? `${id}-hint` : undefined}
              onChange={(event) => onChange({ ...social, [key]: event.target.value })} />,
            shown ? <Hint key={`${key}-hint`} id={`${id}-hint`} error={error} warning={error ? undefined : shown} /> : null,
          ];
        })}
      </div>
    </div>
  );
}

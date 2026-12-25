import { useEffect, useRef, useState } from 'react';
import type { FormEvent } from 'react';
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { HelpTip } from '../../ui/help-tip';
import type { HelpTipProps } from '../../ui/help-tip';
import { ColorRow, Hint, ImageField, controlId, linkShapes, normalize, validHex } from './help-center-theme-fields';
import { themeMessages as text } from './help-center-theme-messages';
import { HelpCenterPreview, useThemePreview } from './help-center-preview';
import { CustomCSSField, caretAt } from './help-center-custom-css-field';
import { ThemeInvalidError, colorFields, fontKeys, themeApi } from './theme-api';
import type { ColorField, HelpCenterTheme, PreviewPage, ThemeCheck, ThemeInput } from './theme-api';
import { keyOf, useHelpCenterTarget } from './help-center-target';
import { helpCentersApi, helpCentersKey } from './help-centers-api';
import { SocialAccounts, ThemeLinkList, blankSocial, editedLinkFields, linksInput, refusedFields, rowsOf, socialInput, socialOf } from './help-center-theme-links';
import type { LinkListField, LinkRow, SocialDraft } from './help-center-theme-links';
import { socialKeys } from './theme-api';
import './help-center-theme.css';

// The theme as the form edits it: text fields hold '' for the default.
type Draft = {
  logo_media_id: string | null; favicon_media_id: string | null; logo_alt: string; home_label: string; solutions_label: string; linkback_url: string; contact_url: string; contact_phone: string;
  colors: Record<ColorField, string>; body_font: string; heading_font: string; custom_css: string;
  contact_off: boolean;
  header_links: LinkRow[]; footer_links: LinkRow[]; social_links: SocialDraft;
  show_article_counts: boolean;
};
type TextField = 'logo_alt' | LinkField;
type LinkField = keyof typeof linkShapes;

const blankColors = Object.fromEntries(colorFields.map((field) => [field, ''])) as Record<ColorField, string>;
const defaultLook: Draft = { logo_media_id: null, favicon_media_id: null, logo_alt: '', home_label: '', solutions_label: '', linkback_url: '', contact_url: '', contact_phone: '', colors: blankColors, body_font: '', heading_font: '', custom_css: '', contact_off: false, header_links: [], footer_links: [], social_links: blankSocial, show_article_counts: false };

const draftOf = (theme: HelpCenterTheme): Draft => ({
  logo_media_id: theme.logo_media_id, favicon_media_id: theme.favicon_media_id, logo_alt: theme.logo_alt,
  home_label: theme.home_label ?? '', solutions_label: theme.solutions_label ?? '',
  linkback_url: theme.linkback_url ?? '', contact_url: theme.contact_url ?? '', contact_phone: theme.contact_phone ?? '',
  colors: Object.fromEntries(colorFields.map((field) => [field, theme.colors[field] ?? ''])) as Record<ColorField, string>,
  body_font: theme.body_font ?? '', heading_font: theme.heading_font ?? '', custom_css: theme.custom_css,
  contact_off: theme.contact_off,
  header_links: rowsOf(theme.header_links), footer_links: rowsOf(theme.footer_links), social_links: socialOf(theme.social_links),
  show_article_counts: theme.show_article_counts,
});

const orNull = (value: string) => value.trim() || null;
// incomplete is true for a link or phone number written but not yet of a shape the server accepts.
const incomplete = (draft: Draft, field: LinkField) => draft[field].trim() !== '' && !linkShapes[field](draft[field].trim());
// For the preview, a link or phone number still being typed counts as none.
const previewable = (draft: Draft, field: LinkField) => (incomplete(draft, field) ? null : orNull(draft[field]));
type TabField = 'home_label' | 'solutions_label';
// A tab label holds at most 40 characters, counted as the server counts them (code points, after trimming).
const maxTabLabel = 40;
const tabLabelTooLong = (draft: Draft, field: TabField) => [...draft[field].trim()].length > maxTabLabel;

// languageName is the English name of a help center's primary language, for the note on the tab labels.
function languageName(locale?: string): string | undefined {
  if (!locale) return undefined;
  try {
    return new Intl.DisplayNames(['en'], { type: 'language' }).of(locale);
  } catch {
    return undefined;
  }
}
type Font = (typeof fontKeys)[number];
const fontOrNull = (value: string) => (fontKeys as readonly string[]).includes(value) ? value as Font : null;
// Each font field offers its default first, then the other of sans and serif. The server takes more keys
// (theme-api.ts fontKeys); on many devices they fall back to the same font, so the form offers these two.
const fontChoices: Record<'body_font' | 'heading_font', [Font, Font]> = { body_font: ['system-sans', 'classic-serif'], heading_font: ['classic-serif', 'system-sans'] };

// inputOf is what Save sends. For the preview, a color, link or phone number still being typed counts as
// the default, so a half-written value does not stop the page from showing. Custom CSS goes as written
// to both: only the server can say whether it passes.
function inputOf(draft: Draft, forPreview = false): ThemeInput {
  const colors = Object.fromEntries(colorFields.map((field) => {
    const value = draft.colors[field].trim();
    return [field, !value ? null : validHex(value) ? normalize(value) : forPreview ? null : value];
  })) as Record<ColorField, string | null>;
  return {
    logo_media_id: draft.logo_media_id, favicon_media_id: draft.favicon_media_id, logo_alt: draft.logo_alt.trim(),
    // A tab label left empty, or only spaces, is the translated word: null clears what is saved.
    // A label still too long counts as none for the preview, so the page still shows; Save sends it and the server names the field.
    home_label: forPreview && tabLabelTooLong(draft, 'home_label') ? null : orNull(draft.home_label),
    solutions_label: forPreview && tabLabelTooLong(draft, 'solutions_label') ? null : orNull(draft.solutions_label),
    linkback_url: forPreview ? previewable(draft, 'linkback_url') : orNull(draft.linkback_url),
    contact_url: forPreview ? previewable(draft, 'contact_url') : orNull(draft.contact_url),
    contact_phone: forPreview ? previewable(draft, 'contact_phone') : orNull(draft.contact_phone),
    colors, body_font: fontOrNull(draft.body_font), heading_font: fontOrNull(draft.heading_font), custom_css: draft.custom_css,
    contact_off: draft.contact_off,
    header_links: linksInput(draft.header_links, forPreview), footer_links: linksInput(draft.footer_links, forPreview), social_links: socialInput(draft.social_links, forPreview),
    // Always sent, true or false: the server keeps a setting never chosen as it is while false is sent unchanged.
    show_article_counts: draft.show_article_counts,
  };
}

// The color in use for each field, read from the checks: a field left empty shows its default there.
function effectiveColors(checks: ThemeCheck[]): Partial<Record<ColorField, string>> {
  const pair = (name: string) => checks.find((check) => check.pair === name);
  return {
    primary: pair('primary_on_background')?.foreground, background: pair('text_on_background')?.background, text: pair('text_on_background')?.foreground,
    link: pair('link_on_background')?.foreground, header: pair('header_text_on_header')?.background, header_text: pair('header_text_on_header')?.foreground,
    footer: pair('footer_ink_on_footer')?.background,
  };
}

// The rows of a link list name their fields by place: header_links.0.label, header_links.0.url, …
const rows = (field: LinkListField, links: LinkRow[]) => links.flatMap((_, index) => [`${field}.${index}.label`, `${field}.${index}.url`]);
// The order of the controls on the page: a refused save puts the focus on the first one named.
const fieldOrder = (draft: Draft) => ['logo_media_id', 'favicon_media_id', 'logo_alt',
  'home_label', 'solutions_label', 'header_links', ...rows('header_links', draft.header_links),
  'linkback_url', 'contact_off', 'contact_url', 'contact_phone',
  'footer_links', ...rows('footer_links', draft.footer_links), ...socialKeys.map((key) => `social_links.${key}`),
  'show_article_counts', ...colorFields.map((field) => `colors.${field}`), 'body_font', 'heading_font', 'custom_css'];

// HelpCenterThemeForm is the brand part of the Help center card: an admin edits it beside a live preview;
// anyone else sees the saved values and the preview.
export function HelpCenterThemeForm({ canManage }: { canManage: boolean }) {
  const client = useQueryClient();
  const target = useHelpCenterTarget();
  const themeKey = keyOf(['help-center-theme'], target);
  const theme = useQuery({ queryKey: themeKey, queryFn: () => themeApi.get(target) });
  // The help centers list, which the settings page has read already, names the primary language the tab labels show on.
  const helpCenters = useQuery({ queryKey: helpCentersKey, queryFn: helpCentersApi.list, enabled: canManage });
  const edited = helpCenters.data?.help_centers.find((center) => (target ? center.id === target : center.primary));
  const [draft, setDraft] = useState<Draft>();
  const [page, setPage] = useState<PreviewPage>('home');
  const [errors, setErrors] = useState<Record<string, string>>({});
  // Set by a refused save: the next errors shown move the focus to the first control they name.
  const refused = useRef(false);
  // The form starts from the saved brand once; a refetch in the background never replaces what is being typed.
  useEffect(() => { if (theme.data) setDraft((editing) => editing ?? draftOf(theme.data)); }, [theme.data]);
  const save = useMutation({
    // The rows as they were when Save was pressed: a refusal names the links by their place among those sent.
    mutationFn: ({ input }: { input: ThemeInput; rows: Record<LinkListField, LinkRow[]> }) => themeApi.save(input, target),
    onMutate: () => setErrors({}),
    onSuccess: (saved) => {
      client.setQueryData(themeKey, saved);
      setDraft(draftOf(saved));
    },
    onError: (error, { rows }) => {
      if (!(error instanceof ThemeInvalidError)) return;
      refused.current = true;
      setErrors(refusedFields(error.fields, rows));
    },
  });
  const current = draft ?? (theme.data ? draftOf(theme.data) : defaultLook);
  // No preview of the default look while the saved brand loads: the first one shows the saved brand.
  const live = useThemePreview(page, inputOf(canManage ? current : (theme.data ? draftOf(theme.data) : defaultLook), true), theme.data !== undefined);
  // After a refused save, the first control it names takes the focus (opening Advanced when it is there,
  // with the caret where a custom CSS refusal points); an edit that clears one does not move it.
  useEffect(() => {
    if (!refused.current) return;
    refused.current = false;
    const first = fieldOrder(current).find((field) => errors[field]);
    const control = first ? document.getElementById(controlId(first)) : null;
    if (!first || !control) return;
    const fold = control.closest('details');
    if (fold) fold.open = true;
    control.focus();
    const caret = control instanceof HTMLTextAreaElement ? caretAt(control.value, errors[first]!) : undefined;
    if (caret !== undefined) (control as HTMLTextAreaElement).setSelectionRange(caret, caret);
  }, [errors, current]);
  if (theme.isError) return <p role="alert" className="error-copy">{text.loadFailed}</p>;
  if (!theme.data) return null;
  const checks = live.preview?.checks ?? theme.data.checks;
  const effective = effectiveColors(checks);
  // An edit clears the refusal of each field it changes, so the field shows its live hint again.
  const change = (next: Partial<Draft>) => {
    save.reset();
    // A list whose rows were added, removed or moved clears every refusal of it: their places changed.
    const lists = (['header_links', 'footer_links'] as const).flatMap((field) => {
      const rows = next[field];
      return rows ? [[field, editedLinkFields(field, current[field], rows)] as const] : [];
    });
    const cleared = lists.filter(([, edited]) => edited === 'all').map(([field]) => field);
    const edited = Object.keys(next).flatMap((key) => (key === 'colors'
      ? colorFields.filter((field) => next.colors?.[field] !== current.colors[field]).map((field) => `colors.${field}`)
      : key === 'social_links' ? socialKeys.filter((field) => next.social_links?.[field] !== current.social_links[field]).map((field) => `social_links.${field}`)
        : key === 'header_links' || key === 'footer_links' ? lists.flatMap(([field, fields]) => (field === key && fields !== 'all' ? fields : []))
          : [key]));
    const stale = (field: string) => edited.includes(field) || cleared.some((list) => field === list || field.startsWith(`${list}.`));
    setErrors((shown) => (Object.keys(shown).some(stale)
      ? Object.fromEntries(Object.entries(shown).filter(([field]) => !stale(field)))
      : shown));
    setDraft({ ...current, ...next });
  };
  // A field the preview refused says so beside it until a save names it; custom CSS says it in its own way.
  // A refusal counts the links sent, so its places become the places of the form's rows.
  const { custom_css: cssPending, ...unshown } = refusedFields(live.refused ?? {}, current, true);
  const shown: Record<string, string> = {
    ...Object.fromEntries(Object.entries(unshown).map(([field, reason]) => [field, text.notInPreview(reason)])),
    ...errors,
  };
  // Only someone with the form has a field to look at, and only a page already shown keeps its last CSS.
  const refusal = !canManage ? text.previewRefusedSaved : cssPending && live.preview && Object.keys(unshown).length === 0 ? text.previewCustomCSS : text.previewRefused;
  const preview = <HelpCenterPreview html={live.preview?.html} pending={live.pending} error={live.refused ? refusal : live.error} onRetry={live.retry}
    page={page} onPage={setPage} />;
  if (!canManage) return <div className="theme-layout"><ReadOnly theme={theme.data} />{preview}</div>;

  const textField = (field: TextField, label: string, help: string, type = 'text', maxLength = 2000, extra: { placeholder?: string; tip?: HelpTipProps } = {}) => {
    const id = controlId(field);
    return (
      <div className="field"><label htmlFor={id}>{label}</label>
        <input id={id} type={type} value={current[field]} maxLength={maxLength} placeholder={extra.placeholder} aria-invalid={shown[field] ? true : undefined} aria-describedby={`${id}-hint`}
          onChange={(event) => change({ [field]: event.target.value })} />
        <Hint id={`${id}-hint`} help={help} tip={extra.tip} error={shown[field]} warning={field !== 'logo_alt' && incomplete(current, field) ? text.shapeHints[field] : undefined} /></div>
    );
  };
  // A tab label shows the help center's own word as its placeholder; an empty one goes back to that word.
  // The server counts the 40 characters; maxLength counts UTF-16 units, so 80 lets 40 emoji in and the server names a longer label.
  const tabField = (field: TabField, label: string, placeholder: string) => {
    const id = controlId(field);
    const warning = tabLabelTooLong(current, field) ? text.tabLabelTooLong : undefined;
    return (
      <div className="field"><label htmlFor={id}>{label}</label>
        <input id={id} type="text" value={current[field]} maxLength={80} placeholder={placeholder} autoComplete="off" aria-invalid={shown[field] ? true : undefined}
          aria-describedby={shown[field] || warning ? `theme-header-note ${id}-hint` : 'theme-header-note'} onChange={(event) => change({ [field]: event.target.value })} />
        <Hint id={`${id}-hint`} error={shown[field]} warning={warning} /></div>
    );
  };
  // The contact link: with none written, the pages link the default email channel's support address; the
  // checkbox hides the link on every page. The hint says which of these the pages do now.
  const address = theme.data.contact_default?.replace(/^mailto:/i, '');
  const contactHelp = current.contact_off ? text.contactOff : current.contact_url.trim() ? text.contactHelp : address ? text.contactDefault(address) : text.contactNoDefault;
  const contactTip = !current.contact_off && !current.contact_url.trim() && !address
    ? { label: text.contact, text: text.contactNoDefaultTip, link: { href: '/settings/channels', label: text.openChannels } } : undefined;
  const offId = controlId('contact_off');
  const countsId = controlId('show_article_counts');
  // The default is stored as no font (''), as before. A font saved from another key stays listed, so the
  // form never changes it without the admin choosing.
  const fontField = (field: 'body_font' | 'heading_font', label: string) => {
    const [fallback] = fontChoices[field];
    const keys = [...new Set([...fontChoices[field], ...[theme.data?.[field], current[field]].filter((key): key is string => Boolean(key))])];
    return (
      <div className="field"><label htmlFor={controlId(field)}>{label}</label>
        <select id={controlId(field)} value={current[field] || fallback} aria-invalid={shown[field] ? true : undefined} aria-describedby={shown[field] ? `${controlId(field)}-hint` : undefined}
          onChange={(event) => change({ [field]: event.target.value === fallback ? '' : event.target.value })}>
          {keys.map((key) => <option key={key} value={key}>{text.fontNames[key] ?? key}</option>)}
        </select>
        <Hint id={`${controlId(field)}-hint`} error={shown[field]} /></div>
    );
  };
  const submit = (event: FormEvent) => { event.preventDefault(); if (!save.isPending) save.mutate({ input: inputOf(current), rows: { header_links: current.header_links, footer_links: current.footer_links } }); };
  const failure = save.isError ? (save.error instanceof ThemeInvalidError ? save.error.message : text.saveFailed) : undefined;
  return (
    <div className="theme-layout">
      <form className="stacked-form theme-form" onSubmit={submit} noValidate>
        <fieldset><legend>{text.brand}</legend>
          <ImageField field="logo_media_id" label={text.logo} id={current.logo_media_id} empty={text.noImage} error={shown.logo_media_id} onChange={(id) => change({ logo_media_id: id })} />
          {textField('logo_alt', text.logoAlt, text.logoAltHelp, 'text', 200)}
          <ImageField field="favicon_media_id" label={text.favicon} id={current.favicon_media_id} empty={text.noFavicon} error={shown.favicon_media_id} onChange={(id) => change({ favicon_media_id: id })} />
        </fieldset>
        <fieldset><legend>{text.header}</legend>
          <p id="theme-header-note" className="muted-copy theme-note">{text.headerNote(languageName(edited?.locale))}</p>
          {tabField('home_label', text.homeLabel, theme.data.tab_defaults.home)}
          {tabField('solutions_label', text.solutionsLabel, theme.data.tab_defaults.solutions)}
          <ThemeLinkList field="header_links" rows={current.header_links} errors={shown} onChange={(links) => change({ header_links: links })} />
        </fieldset>
        <fieldset><legend>{text.links}</legend>
          {textField('linkback_url', text.website, text.websiteHelp, 'url')}
          <div className="field">
            <label className="field-inline" htmlFor={offId}>
              <input id={offId} type="checkbox" checked={!current.contact_off} aria-invalid={shown.contact_off ? true : undefined}
                aria-describedby={shown.contact_off ? `${offId}-hint` : undefined} onChange={(event) => change({ contact_off: !event.target.checked })} />
              {text.showContact}
            </label>
            <Hint id={`${offId}-hint`} error={shown.contact_off} />
          </div>
          {textField('contact_url', text.contact, contactHelp, 'text', 2000, { placeholder: theme.data.contact_default ?? undefined, tip: contactTip })}
          {textField('contact_phone', text.phone, text.phoneHelp, 'tel', 40)}
        </fieldset>
        <fieldset><legend>{text.footer}</legend>
          <ThemeLinkList field="footer_links" rows={current.footer_links} errors={shown} onChange={(links) => change({ footer_links: links })} />
          <SocialAccounts social={current.social_links} errors={shown} onChange={(social) => change({ social_links: social })} />
        </fieldset>
        <fieldset><legend>{text.topics}</legend>
          <div className="field">
            <label className="field-inline" htmlFor={countsId}>
              <input id={countsId} type="checkbox" checked={current.show_article_counts} aria-invalid={shown.show_article_counts ? true : undefined}
                aria-describedby={`${countsId}-hint`} onChange={(event) => change({ show_article_counts: event.target.checked })} />
              {text.showCounts}
            </label>
            <Hint id={`${countsId}-hint`} help={text.countsHelp} error={shown.show_article_counts} />
          </div>
        </fieldset>
        <fieldset><legend>{text.colors}</legend>
          <p className="muted-copy theme-note">{text.colorsHelp} <HelpTip label={text.colors} text={text.colorsTip} /></p>
          {colorFields.map((field) => (
            <ColorRow key={field} field={field} label={text.colorNames[field]} value={current.colors[field]} effective={effective[field]}
              checks={checks.filter((check) => check.field === `colors.${field}`)} message={live.preview?.fields[`colors.${field}`]} error={shown[`colors.${field}`]}
              onChange={(value) => change({ colors: { ...current.colors, [field]: value } })} />
          ))}
        </fieldset>
        <fieldset><legend>{text.fonts}</legend>
          <p className="muted-copy theme-note">{text.fontsHelp}</p>
          {fontField('body_font', text.bodyFont)}
          {fontField('heading_font', text.headingFont)}
        </fieldset>
        <CustomCSSField value={current.custom_css} savedHasCSS={theme.data.custom_css !== ''} error={errors.custom_css} pending={cssPending}
          onChange={(value) => change({ custom_css: value })} />
        <span className="button-row">
          <button className="primary-action" type="submit" disabled={save.isPending}>{save.isPending ? text.saving : text.save}</button>
          <button type="button" aria-describedby="theme-reset-help" onClick={() => change(defaultLook)}>{text.resetAll}</button>
          {failure && <span role="alert" className="error-copy save-status">{failure}</span>}
          {save.isSuccess && <span role="status" className="save-status">{text.saved}</span>}
        </span>
        <small id="theme-reset-help" className="muted-copy">{text.resetAllHelp}</small>
      </form>
      {preview}
    </div>
  );
}

// HelpCenterThemeSection is the Brand section of the Help center card.
export function HelpCenterThemeSection({ canManage }: { canManage: boolean }) {
  return (
    <section className="theme-settings" aria-labelledby="help-center-brand-heading">
      <h3 id="help-center-brand-heading">{text.heading}</h3>
      <p className="muted-copy">{text.intro} <HelpTip label={text.heading} text={text.introTip} /></p>
      <HelpCenterThemeForm canManage={canManage} />
    </section>
  );
}

// ReadOnly lists the saved brand for someone who cannot change it.
function ReadOnly({ theme }: { theme: HelpCenterTheme }) {
  const font = (key: string | null, fallback: string) => text.fontNames[key ?? fallback]!;
  const rows: [string, string][] = [
    [text.logo, theme.logo_media_id ? text.isSet : text.none], [text.favicon, theme.favicon_media_id ? text.isSet : text.none],
    [text.homeLabel, theme.home_label ?? text.defaultLabel(theme.tab_defaults.home)],
    [text.solutionsLabel, theme.solutions_label ?? text.defaultLabel(theme.tab_defaults.solutions)],
    [text.linkLists.header_links.title, theme.header_links.map((link) => link.label).join(', ') || text.none],
    [text.website, theme.linkback_url ?? text.none], [text.contact, contactValue(theme)], [text.phone, theme.contact_phone ?? text.none],
    [text.linkLists.footer_links.title, theme.footer_links.map((link) => link.label).join(', ') || text.none],
    [text.social, socialKeys.filter((key) => theme.social_links[key]).map((key) => text.socialNames[key]).join(', ') || text.none],
    [text.countsValue, theme.show_article_counts ? text.on : text.off],
    ...colorFields.map((field): [string, string] => [text.colorNames[field], theme.colors[field] ?? text.byDefault]),
    [text.bodyFont, font(theme.body_font, 'system-sans')], [text.headingFont, font(theme.heading_font, 'classic-serif')],
    [text.customCSS, theme.custom_css ? text.isSet : text.none],
  ];
  return (
    <div className="theme-form">
      <p className="muted-copy">{text.adminsOnly}</p>
      <ul className="theme-values" aria-label={text.heading}>
        {rows.map(([label, value]) => <li key={label}><span className="field-label">{label}</span> <span>{value}</span></li>)}
      </ul>
    </div>
  );
}

// contactValue is what the pages link for contact: nothing when turned off, the link written, else the support address.
function contactValue(theme: HelpCenterTheme): string {
  if (theme.contact_off) return text.contactOffValue;
  if (theme.contact_url) return theme.contact_url;
  const address = theme.contact_default?.replace(/^mailto:/i, '');
  return address ? text.contactDefaultValue(address) : text.none;
}

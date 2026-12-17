import { useId } from 'react';
import { z } from 'zod';
import { importMessages as m } from './import-messages';
import { SettingLine, portalSettingSchema } from './import-portal-setting';
import type { PortalSetting } from './import-portal-setting';
import './import-portal-home.css';

// The import report's section on the old help center's home page (freshdesk/portal-home.go): what it
// carried of the old portal's header and footer into Brand, and the links it had no place for. It lives in
// its own chunk, loaded only for a report that has the section, so the first bundle stays within its budget.
const tabSchema = z.object({
  home: z.string(), solutions: z.string(), home_label: z.string().optional(), solutions_label: z.string().optional(),
});
const linksSchema = z.object({
  header: z.number(), footer: z.number(), social: z.number(), linkback: z.string().optional(), already_set: z.array(z.string()).nullable().optional(),
});
const notCopiedSchema = z.object({ label: z.string(), url: z.string(), reason: z.string() });
// The article author also counts the imported articles whose Freshdesk author has no account here.
const authorSchema = portalSettingSchema.extend({ unlinked: z.number().int().optional() });
const sectionSchema = z.object({
  status: z.string(), source: z.string(),
  tabs: tabSchema.optional(),
  contact: z.object({ state: z.string(), kind: z.string().optional() }).optional(),
  links: linksSchema.optional(),
  not_copied: z.array(notCopiedSchema).nullable().optional(), detail: z.array(z.string()).nullable().optional(),
  article_counts: portalSettingSchema.optional(),
  author: authorSchema.optional(),
  request_form: portalSettingSchema.optional(),
});

// The list shows this many links not copied; the rest open under "Show n more".
const shown = 5;

const count = (n: number, one: string, many: string) => `${n} ${n === 1 ? one : many}`;
// list joins words the English way: a, b and c.
const list = (words: string[]) => (words.length < 2 ? words.join('') : `${words.slice(0, -1).join(', ')} and ${words.at(-1)}`);
// The groups of Brand the import left as they were, by their field (links.already_set).
const groupNames: Record<string, string> = {
  header_links: 'header links', footer_links: 'footer links', social_links: 'social accounts', linkback_url: 'a website link',
};

const text = {
  heading: 'Old help center home page',
  unread: 'The old home page could not be read, so nothing here was copied.',
  tab: (name: string, state: string, label?: string) => `${name} tab: ${{
    carried: `"${label ?? ''}" carried over to Brand.`,
    already_set: 'Brand already had a label, so it was kept.',
    same_as_default: 'same as the default, nothing to change.',
    not_copied: 'not copied; see below.',
  }[state] ?? 'not on the old help center.'}`,
  contact: (state: string, kind?: string) => `Contact link: ${(state === 'carried' && kind === 'https' ? 'the old contact page carried over to Brand.' : {
    carried: 'the old email address carried over to Brand.',
    already_set: 'Brand already had one, so it was kept.',
    invalid: 'found, but not carried over (see Not copied).',
  }[state]) ?? 'none on the old help center.'}`,
  notCopied: (count: number) => `Not copied (${count})`,
  noLabel: 'No label',
  more: (count: number) => `Show ${count} more`,
  links: (carried: string[]) => (carried.length ? `Links: ${list(carried)} carried over.` : 'Links: none carried over.'),
  linkback: 'Your website: carried over from the old logo link.',
  kept: (groups: string[]) => `Brand already had ${list(groups)}, so they were kept.`,
  openBrand: 'Open Brand settings',
  articleCounts: 'Article counts',
  articleAuthor: 'Article author',
  author: {
    turned_on: () => 'turned on, as on the old article page.',
    already_set: () => 'help center settings already had this set, so it was kept.',
    not_shown_on_old_portal: () => 'left off; the old article page showed no author.',
    // The server's detail is the whole sentence after the label ("not checked; …", freshdesk/portal-author.go).
    unverified: (report: { detail?: string }) => (report.detail?.startsWith('not checked;') ? report.detail : `not checked; ${report.detail || 'the article page could not be read.'}`),
  },
  unlinked: (n: number) => (n === 1
    ? '1 article has no author here: its Freshdesk author has no account. Invite them, then run the import again.'
    : `${n} articles have no author here: their Freshdesk authors have no account. Invite them, then run the import again.`),
  openHelpCenter: 'Open help center settings',
  requestForm: 'Request form',
};

// What the request form line says for each state (freshdesk/portal-request-form.go). Already set is on or kept
// off, which the server's detail says first. An old home page not read has no line, as for the article counts.
const requestFormSentences = {
  turned_on: () => 'turned on, as the old help center had a ticket form; your help center now links Submit a request and My requests.',
  already_set: (r: PortalSetting) => (r.detail?.startsWith('kept off')
    ? 'kept off, as set before, though the old help center had a ticket form.'
    : 'already on, so it was kept.'),
  not_shown_on_old_portal: () => 'left off; the old help center had no ticket form.',
  needs_email: () => 'not turned on: this server cannot send email yet. Set up email, then turn it on.',
};

// A request form the import turned on, or could not turn on, is one the admin may want to check in the help center settings.
const requestFormToCheck = (report?: PortalSetting) => report?.state === 'turned_on' || report?.state === 'needs_email'
  || (report?.state === 'already_set' && report.detail?.startsWith('kept off') === true);

// What the article counts line says for each state. An old home page not read has no line: the card says
// it was not read already.
const countSentences = {
  turned_on: (r: PortalSetting) => `turned on, as on the old home page (${r.folders_with_count ?? 0} of ${r.folders_seen ?? 0} folders).`,
  already_set: () => 'Brand already had this set, so it was kept.',
  not_shown_on_old_portal: (r: PortalSetting) => (r.folders_seen
    ? `left off; the old home page showed a number beside ${r.folders_with_count ?? 0} of ${r.folders_seen} folders.`
    : 'left off; the old home page lists no folder.'),
};

// An author setting the import left for the person to decide (turned on, left off, or not checked) leads to where it is changed.
const authorToCheck = (state?: string) => state === 'turned_on' || state === 'not_shown_on_old_portal' || state === 'unverified';

type NotCopied = z.infer<typeof notCopiedSchema>;
type Links = z.infer<typeof linksSchema>;

// linksCarried names how many of the old header's, footer's and social links Brand took, leaving out none.
const linksCarried = (links: Links) => [
  ...(links.header ? [count(links.header, 'header link', 'header links')] : []),
  ...(links.footer ? [count(links.footer, 'footer link', 'footer links')] : []),
  ...(links.social ? [count(links.social, 'social account', 'social accounts')] : []),
];

function NotCopiedItem({ item }: { item: NotCopied }) {
  return <li>{item.label || text.noLabel} <code>{item.url}</code> — {item.reason}</li>;
}

export default function ImportPortalHomeSummary({ section }: { section: unknown }) {
  const heading = useId();
  const parsed = sectionSchema.safeParse(section);
  if (!parsed.success) return null;
  const { status, tabs, contact, links, detail, article_counts: counts, author, request_form: requestForm } = parsed.data;
  const notCopied = parsed.data.not_copied ?? [];
  const ok = status === 'OK';
  const carried = (tabs !== undefined && (tabs.home === 'carried' || tabs.solutions === 'carried')) || contact?.state === 'carried'
    || (links !== undefined && (linksCarried(links).length > 0 || links.linkback !== undefined));
  // Article counts turned on, or left off, are a setting the admin may want to change in Brand.
  const countsToCheck = counts?.state === 'turned_on' || counts?.state === 'not_shown_on_old_portal';
  const kept = (links?.already_set ?? []).map((field) => groupNames[field]).filter((name): name is string => name !== undefined);
  return <section className="import-links import-portal-home" aria-labelledby={heading}>
    <h3 id={heading} className="settings-group-label">{text.heading}</h3>
    <p className="import-status" data-status={status}>{ok ? m.linksOK : m.linksUnverified}</p>
    {!ok && <p>{text.unread}</p>}
    {ok && tabs && <>
      <p>{text.tab('Home', tabs.home, tabs.home_label)}</p>
      <p>{text.tab('Solutions', tabs.solutions, tabs.solutions_label)}</p>
    </>}
    {ok && contact && <p>{text.contact(contact.state, contact.kind)}</p>}
    {ok && links && <>
      <p>{text.links(linksCarried(links))}</p>
      {links.linkback && <p>{text.linkback}</p>}
      {kept.length > 0 && <p>{text.kept(kept)}</p>}
    </>}
    {ok && <SettingLine label={text.requestForm} report={requestForm} sentences={requestFormSentences} />}
    <SettingLine label={text.articleCounts} report={counts} sentences={countSentences} />
    <SettingLine label={text.articleAuthor} report={author} sentences={text.author} />
    {author?.unlinked ? <p>{text.unlinked(author.unlinked)}</p> : null}
    {ok && notCopied.length > 0 && <>
      <p><strong>{text.notCopied(notCopied.length)}</strong></p>
      <ul>{notCopied.slice(0, shown).map((item, at) => <NotCopiedItem key={`${at}:${item.url}`} item={item} />)}</ul>
      {notCopied.length > shown && <details>
        <summary>{text.more(notCopied.length - shown)}</summary>
        <ul>{notCopied.slice(shown).map((item, at) => <NotCopiedItem key={`${at + shown}:${item.url}`} item={item} />)}</ul>
      </details>}
    </>}
    {(detail ?? []).length > 0 && <ul>{(detail ?? []).map((line) => <li key={line}>{line}</li>)}</ul>}
    {(carried || countsToCheck || notCopied.length > 0 || !ok) && <a className="link-action" href="/knowledge/settings">{text.openBrand}</a>}
    {(authorToCheck(author?.state) || requestFormToCheck(requestForm)) && <a className="link-action" href="/knowledge/settings#help-center-heading">{text.openHelpCenter}</a>}
  </section>;
}

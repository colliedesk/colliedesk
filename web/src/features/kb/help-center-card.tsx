import { useEffect, useState } from 'react';
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { InvalidRequestError } from '../../api/client';
import { useScrollToHashWhenReady } from '../../lib/scroll-to-hash';
import { messages } from '../../messages';
import { useSaveFeedback } from '../settings/save-feedback';
import { kbApi } from './kb-api';
import { HelpCenterAddress } from './help-center-address';
import { HelpCenterAnalyticsSection } from './help-center-analytics';
import { HelpCenterApproval } from './help-center-approval';
import { HelpCenterShowTags } from './help-center-show-tags';
import { HelpCenterFeedbackConversations } from './help-center-feedback-conversations';
import { HelpCenterRequests } from './help-center-requests';
import { helpCentersApi, helpCentersKey } from './help-centers-api';
import { HelpCenterDomainSection } from './help-center-domain';
import { HelpCenterFreshdeskRedirectSection } from './help-center-freshdesk-redirect';
import { HelpCenterSearchConsoleSection } from './help-center-search-console';
import { kbMessages } from './kb-messages';
import './help-center-card.css';

// The brand settings are a chunk of their own (with their styles and the preview), asked for as soon as this
// card's chunk runs, so the card's switch and title never wait for them. A plain import rather than
// ui/lazy-part, which the first bundle would then have to export.
type ThemeSection = typeof import('./help-center-theme-form').HelpCenterThemeSection;
let themeSection: Promise<ThemeSection> | undefined;
const loadThemeSection = () => (themeSection ??= import('./help-center-theme-form').then((module) => module.HelpCenterThemeSection, (error: unknown) => {
  themeSection = undefined;
  throw error;
}));

export function Brand({ canManage }: { canManage: boolean }) {
  const [Section, setSection] = useState<ThemeSection>();
  const [failed, setFailed] = useState(false);
  useEffect(() => {
    let alive = true;
    loadThemeSection().then((loaded) => { if (alive) setSection(() => loaded); }, (error: unknown) => {
      console.warn('A part of the page could not be loaded', error);
      if (alive) setFailed(true);
    });
    return () => { alive = false; };
  }, []);
  if (failed) return <p role="alert" className="error-copy">{messages.partNotLoaded} <button type="button" className="link-action" onClick={() => window.location.reload()}>{messages.reloadPage}</button></p>;
  return Section ? <Section canManage={canManage} /> : null;
}

// HelpCenterSettings is the body of the Help center card in Settings: whether the public pages are on, their
// title, their custom domain and their brand. Every agent sees the state; only admins change it, as the server requires.
export function HelpCenterSettings({ canManage, workspaceName, timezone = 'UTC' }: { canManage: boolean; workspaceName?: string; timezone?: string }) {
  const client = useQueryClient();
  const settings = useQuery({ queryKey: ['help-center'], queryFn: kbApi.helpCenter });
  const save = useMutation({
    // The language is not edited here yet, so the one stored is sent back as it is.
    mutationFn: ({ enabled, title }: { enabled: boolean; title: string }) => kbApi.saveHelpCenter({ enabled, title, locale: settings.data?.locale || 'en' }),
    onSuccess: (saved) => {
      client.setQueryData(['help-center'], saved);
      // The list of help centers and Customer requests read whether it is on from there.
      void client.invalidateQueries({ queryKey: helpCentersKey });
    },
  });
  const [enabled, setEnabled] = useState(false);
  const [title, setTitle] = useState('');
  useEffect(() => setEnabled(settings.data?.enabled ?? false), [settings.data?.enabled]);
  useEffect(() => setTitle(settings.data?.title ?? ''), [settings.data?.title]);
  // The reply box's articles list opens Settings at #help-center-heading. This card is a chunk of its own,
  // so Settings may be drawn before the card is; once the card is, go to it.
  useScrollToHashWhenReady(settings.isSuccess, 'help-center-heading');
  const feedback = useSaveFeedback({ pending: save.isPending, saved: save.isSuccess,
    error: save.isError ? (save.error instanceof InvalidRequestError ? save.error.message : messages.settingsActionFailed) : undefined });
  if (settings.isError) return <p role="alert" className="error-copy">{kbMessages.helpCenterFailed}</p>;
  if (!settings.data) return <p role="status" className="muted-copy">{messages.loading}</p>;
  const on = settings.data.enabled;
  return <>
    <p role="status" className="saved-state" data-on={on ? 'true' : 'false'}>{on ? kbMessages.helpCenterOn : kbMessages.helpCenterOff}</p>
    <HelpCenterAddress url={settings.data.url} on={on} />
    {canManage
      ? <form className="stacked-form" onSubmit={(event) => { event.preventDefault(); if (!feedback.pending) save.mutate({ enabled, title: title.trim() }); }}>
          <label className="field-inline"><input type="checkbox" checked={enabled} onChange={(event) => { feedback.touch(); setEnabled(event.target.checked); }} /><span>{kbMessages.helpCenterEnable}</span></label>
          <div className="field"><label htmlFor="help-center-title">{kbMessages.helpCenterTitle}</label>
            <input id="help-center-title" value={title} maxLength={200} placeholder={workspaceName} aria-describedby="help-center-title-help" onChange={(event) => { feedback.touch(); setTitle(event.target.value); }} />
            <small id="help-center-title-help" className="muted-copy">{kbMessages.helpCenterTitleHelp}</small></div>
          <span className="button-row"><button className="primary-action" type="submit" disabled={feedback.pending}>{feedback.saveLabel(kbMessages.saveHelpCenter)}</button>
            {feedback.status}</span>
        </form>
      : <p className="muted-copy">{kbMessages.helpCenterAdminsOnly}</p>}
    <HelpCenterApproval settings={settings.data} canManage={canManage} />
    <HelpCenterShowTags settings={settings.data} canManage={canManage} />
    <HelpCenterShowTags field="show_author" settings={settings.data} canManage={canManage} />
    <HelpCenterFeedbackConversations settings={settings.data} canManage={canManage} />
    <PrimaryRequests canManage={canManage} timezone={timezone} />
    <HelpCenterDomainSection canManage={canManage} on={on} timezone={timezone} />
    <HelpCenterSearchConsoleSection canManage={canManage} />
    <HelpCenterAnalyticsSection canManage={canManage} timezone={timezone} />
    <HelpCenterFreshdeskRedirectSection />
    <Brand canManage={canManage} />
  </>;
}

// PrimaryRequests is the primary's Customer requests, changed on it by id like any help center's.
function PrimaryRequests({ canManage, timezone }: { canManage: boolean; timezone: string }) {
  const list = useQuery({ queryKey: helpCentersKey, queryFn: helpCentersApi.list });
  const primary = list.data?.help_centers.find((each) => each.primary);
  return primary ? <HelpCenterRequests center={primary} canManage={canManage} timezone={timezone} /> : null;
}

import { useMutation, useQueryClient } from '@tanstack/react-query';
import { InvalidRequestError } from '../../api/client';
import { messages } from '../../messages';
import { HelpTip } from '../../ui/help-tip';
import type { HelpTipProps } from '../../ui/help-tip';
import { kbApi } from './kb-api';
import type { HelpCenter } from './kb-api';

// HelpCenterShowTags is a switch of what each article's help center page shows readers: its published tags
// (show_tags; help center search finds articles by tag either way) or its author's public name (show_author). It
// saves on the click, sending the rest of the settings back as they are.

type Field = 'show_tags' | 'show_author';

const switchMessages: Record<Field, { label: string; help: string; link?: HelpTipProps['link']; on: string; off: string }> = {
  show_tags: {
    label: 'Show tags on article pages',
    help: 'Readers see an article\'s tags under its title. Search on the help center finds articles by their tags either way.',
    on: 'Article pages show their tags to readers.',
    off: 'Article pages do not show their tags to readers.',
  },
  show_author: {
    label: 'Show the author on articles',
    help: 'Article pages show who wrote each one, by their public name; never an email. Each person sets theirs in Settings → Account.',
    link: { href: '/settings/account', label: 'Open Account settings' },
    on: 'Article pages show their author to readers.',
    off: 'Article pages do not show their author to readers.',
  },
};

const helpIds: Record<Field, string> = { show_tags: 'help-center-show-tags-help', show_author: 'help-center-show-author-help' };

// The primary's switch saves its settings; another help center's passes saveOn, which saves that one's by id.
export function HelpCenterShowTags({ settings, canManage, saveOn, field = 'show_tags' }: {
  settings: Pick<HelpCenter, 'enabled' | 'title' | 'locale' | 'show_tags' | 'show_author'>; canManage: boolean; saveOn?: (on: boolean) => Promise<unknown>; field?: Field;
}) {
  const client = useQueryClient();
  const text = switchMessages[field];
  const save = useMutation({
    mutationFn: (on: boolean) => saveOn ? saveOn(on) : kbApi.saveHelpCenter({ enabled: settings.enabled, title: settings.title, locale: settings.locale || 'en', [field]: on }),
    onSuccess: (saved) => { if (!saveOn) client.setQueryData(['help-center'], saved); },
  });
  if (!canManage) return <p className="muted-copy">{settings[field] ? text.on : text.off}</p>;
  const on = save.isPending ? save.variables : settings[field];
  return <div className="field">
    <div className="heading-with-tip"><label className="field-inline"><input type="checkbox" checked={on} disabled={save.isPending} aria-describedby={helpIds[field]}
      onChange={(event) => save.mutate(event.target.checked)} /><span>{text.label}</span></label>
      <HelpTip id={helpIds[field]} label={text.label} text={text.help} link={text.link} /></div>
    {save.isError && <p role="alert" className="error-copy">{save.error instanceof InvalidRequestError ? save.error.message : messages.settingsActionFailed}</p>}
  </div>;
}

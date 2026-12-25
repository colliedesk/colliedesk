import { z } from 'zod';

// A help center setting the import turns on when the old portal showed the same thing (freshdesk/portal-setting.go,
// PortalSettingReport): the article counts beside its folders, an article's author, the request form its ticket links
// stood for. Each has one line on the card
// of the old help center's home page, written by SettingLine from the report's state.
export const portalSettingSchema = z.object({
  state: z.string(), detail: z.string().optional(), folders_seen: z.number().optional(), folders_with_count: z.number().optional(),
});
export type PortalSetting = z.infer<typeof portalSettingSchema>;
export type PortalSettingState = 'turned_on' | 'already_set' | 'not_shown_on_old_portal' | 'unverified' | 'needs_email';

// settingSentence is what the line says after "<label>: " for the report's state; a state with no sentence,
// or no report, has no line.
export function settingSentence(report: PortalSetting | undefined, sentences: Partial<Record<PortalSettingState, (report: PortalSetting) => string>>) {
  return report ? sentences[report.state as PortalSettingState]?.(report) : undefined;
}

// SettingLine is the card's line for one such setting: "<label>: <sentence>", or nothing.
export function SettingLine({ label, report, sentences }: {
  label: string; report: PortalSetting | undefined; sentences: Partial<Record<PortalSettingState, (report: PortalSetting) => string>>;
}) {
  const sentence = settingSentence(report, sentences);
  return sentence ? <p>{`${label}: ${sentence}`}</p> : null;
}

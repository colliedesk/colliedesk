import { useState } from 'react';
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { InvalidRequestError } from '../../../api/client';
import { aiApi } from '../../../api/ai';
import { intakeApi } from '../../../api/intake';
import type { AILevel, AISettings, AISlotName, ChannelAI, ChannelAIInput } from '../../../api/ai';
import type { ChannelDetail } from '../../../api/channels';
import { channelUI } from '../../../channels/registry';
import { formatDay } from '../../../lib/format-date';
import { HelpTip } from '../../../ui/help-tip';
import { AutoDraftDialog, AutoSendDialog, AutoTriageDialog } from '../ai-level-dialogs';
import { autoAnswerApi } from '../../../api/auto-answer';
import { autoLock, workspaceLock } from '../auto-send-state';
import { aiMessages } from '../ai-messages';
import { featureName, levelMeaning, levelName, levelsOf, scopeName } from '../ai-levels';
import { IntakeSettings } from './channel-intake-settings';
import { IntakeAutoDialog } from './intake-auto-dialog';
import { channelsMessages as m } from './channels-messages';
import { useInstantSave } from '../settings-edits';

// A channel's AI tab: what each AI feature does by itself on the channel and on each scope of its type,
// over the workspace's default (docs/user/ai.md "What AI does by itself, per channel"). The levels are
// the AI settings', not the channel's: raising one asks the same as on Settings → Built-in AI.

// The option and the line under the select for the first reason Auto is locked (the order an admin fixes them).
const lockOption = { sender_check: m.aiAutoSenderOff, feedback_link: m.aiAutoNoFeedback, workspace_not_ready: m.aiAutoNeedsCheck, gate_closed: m.aiAutoNoArticle };
const lockWhy = { sender_check: m.aiAutoSenderOffWhy, feedback_link: m.aiAutoNoFeedbackWhy, workspace_not_ready: m.aiAutoNeedsCheckWhy, gate_closed: m.aiAutoNoArticleWhy };

// The features this tab sets; intake shows only on a chat type's intake scopes, with its settings.
const allFeatures: AISlotName[] = ['triage', 'draft', 'intake'];

// confirm is the admin's yes in the dialog that lets AI send replies by itself (drafts at Auto).
type Change = { slot: AISlotName; scope: string; level: AILevel | null; options?: ChannelAIInput['options']; confirm?: boolean };

// configured is what a scope asks of a feature before the workspace's consent: its own level, the
// channel's, then the workspace's default.
function configured(levels: ChannelAI, settings: AISettings | undefined, scope: string, slot: AISlotName): AILevel {
  const own = (at: string) => levels.scopes.find((entry) => entry.scope === at)?.slots.find((item) => item.slot === slot)?.level ?? null;
  return own(scope) ?? (scope === '' ? null : own('')) ?? settings?.slots.find((item) => item.slot === slot)?.default_level ?? 'off';
}

export function ChannelAITab({ channel, isAdmin, timezone = 'UTC' }: { channel: ChannelDetail; isAdmin: boolean; timezone?: string }) {
  const client = useQueryClient();
  const levels = useQuery({ queryKey: ['channel-ai', channel.id], queryFn: () => aiApi.channel(channel.id) });
  const settings = useQuery({ queryKey: ['ai-settings'], queryFn: aiApi.settings });
  // Drafts reach Auto only on email, and only once the server checks senders and an article is ready.
  const email = channelUI(channel.type)?.autoSend === true;
  const readiness = useQuery({ queryKey: ['auto-answer-readiness'], queryFn: autoAnswerApi.readiness, enabled: email });
  const autoSend = { readiness: readiness.data, loading: readiness.isPending, failed: readiness.isError, retry: () => void readiness.refetch() };
  const [asking, setAsking] = useState<Change>();
  const [intakeProblem, setIntakeProblem] = useState<string>();
  const instant = useInstantSave();
  const save = useMutation({
    mutationFn: (change: Change) => aiApi.setChannel(channel.id, change.slot, { scope: change.scope, level: change.level, ...(change.options ? { options: change.options } : {}),
      ...(change.confirm ? { confirm_auto_send: true } : {}) }),
    onSuccess: (next) => {
      client.setQueryData(['channel-ai', channel.id], next);
      return client.invalidateQueries({ predicate: (query) => ['ai-settings', 'channel-events', 'auto-answer-readiness'].includes(String(query.queryKey[0])) });
    },
  });
  if (levels.isError) return <p role="alert" className="error-copy">{m.aiLoadFailed} <button type="button" className="link-action" onClick={() => void levels.refetch()}>{m.tryAgain}</button></p>;
  if (!levels.data) return <div className="ch-loading" aria-busy="true"><span className="sr-only">{m.loading}</span></div>;
  const data = levels.data;
  const slotOf = (slot: AISlotName) => settings.data?.slots.find((item) => item.slot === slot);
  // What a scope follows when its own level goes: the channel's, or for the channel the workspace's.
  const followed = (scope: string, slot: AISlotName): AILevel => (scope === '' ? slotOf(slot)?.default_level ?? 'off' : configured(data, settings.data, '', slot));
  // Raising triage to auto, drafts to written by themselves or intake to deciding alone asks first, as on
  // Built-in AI, also when the scope gets there by following a default that is there.
  const pick = (change: Change) => {
    const target = change.level ?? followed(change.scope, change.slot);
    const now = configured(data, settings.data, change.scope, change.slot);
    const raises = target !== now
      && ((change.slot === 'triage' && target === 'auto') || (change.slot === 'draft' && (target === 'suggest' || target === 'auto')) || (change.slot === 'intake' && target === 'auto'));
    if (raises && slotOf(change.slot)) setAsking(change);
    // Lowering drafts from Auto never asks; Undo puts Auto back with the confirmation given before.
    else if (change.slot === 'draft' && now === 'auto' && target !== 'auto') apply(change, aiMessages.autoLoweredOn(channel.name));
    else apply(change);
  };
  // A level saves when it is picked and says so. Undo sends what the scope had, in one request: its level and, for intake,
  // the settings that went with it (Follows deletes the scope's row and its settings, so a bare level would bring Auto back
  // with default ones). Where those settings are not known there is no Undo. A refusal shows under the table.
  const apply = (change: Change, said?: string) => {
    const item = levels.data?.scopes.find((entry) => entry.scope === change.scope)?.slots.find((candidate) => candidate.slot === change.slot);
    const before = item?.level ?? null;
    const settingsKept = change.slot !== 'intake' || before === null;
    const restore: Change = { slot: change.slot, scope: change.scope, level: before, ...(change.slot === 'intake' && before !== null && item?.options ? { options: item.options as ChannelAIInput['options'] } : {}),
      ...(change.slot === 'draft' && before === 'auto' ? { confirm: true } : {}) };
    const restorable = settingsKept || Boolean(item?.options);
    void instant((input: Change) => save.mutateAsync(input), change, restore, restorable ? undefined : null, said);
  };
  // Intake's level and settings go in one change: the server takes the settings whole. A refusal rejects:
  // the settings form says it under itself, the Auto dialog (gone by then) through the tab.
  const saveIntake = async (input: ChannelAIInput) => {
    const next = await aiApi.setChannel(channel.id, 'intake', input);
    client.setQueryData(['channel-ai', channel.id], next);
    await client.invalidateQueries({ predicate: (query) => ['ai-settings', 'channel-events', 'intake-readiness'].includes(String(query.queryKey[0])) });
  };
  const turnOnAuto = async (input: ChannelAIInput) => {
    setIntakeProblem(undefined);
    try {
      await saveIntake(input);
    } catch (error) {
      setIntakeProblem(error instanceof InvalidRequestError ? error.message : m.actionFailed);
    }
  };
  const scopes = data.scopes;
  const features = allFeatures.filter((slot) => scopes.some((entry) => entry.slots.some((item) => item.slot === slot)));
  // Intake's settings show where it does more than the channel's rules.
  const intakeScopes = scopes.flatMap((entry) => {
    const item = entry.slots.find((candidate) => candidate.slot === 'intake');
    return item && configured(data, settings.data, entry.scope, 'intake') !== 'off' ? [{ scope: entry.scope, item }] : [];
  });
  const askedSlot = asking ? slotOf(asking.slot) : undefined;
  const lock = email ? autoLock(autoSend) : undefined;
  return <div className="ch-ai">
    <p className="ch-ai-lead">{m.aiLead} <HelpTip label={m.aiLeadLabel} text={m.aiWhy} /></p>
    {!isAdmin && <p className="notice notice-plain" role="note"><span>{m.aiAdminsOnly}</span></p>}
    <table className="ch-ai-table">
      <thead><tr><th scope="col">{m.aiFeature}</th>{scopes.map((entry) => <th key={entry.scope} scope="col">{scopeName(entry.scope)}</th>)}</tr></thead>
      <tbody>{features.map((slot) => <tr key={slot}>
        <th scope="row"><span className="ch-ai-feature">{featureName[slot]}</span></th>
        {scopes.map((entry) => {
          const item = entry.slots.find((candidate) => candidate.slot === slot);
          if (!item) return <td key={entry.scope} data-scope={scopeName(entry.scope)} />;
          const inherited = followed(entry.scope, slot);
          const follow = entry.scope === '' ? m.aiFollowWorkspace(levelName[inherited]) : m.aiFollowChannel(levelName[inherited]);
          const label = `${featureName[slot]} · ${scopeName(entry.scope)}`;
          const asked = configured(data, settings.data, entry.scope, slot);
          return <td key={entry.scope} data-scope={scopeName(entry.scope)}>
            <select aria-label={label} value={item.level ?? ''} disabled={!isAdmin || save.isPending}
              onChange={(event) => pick({ slot, scope: entry.scope, level: event.target.value === '' ? null : event.target.value as AILevel })}>
              <option value="">{follow}</option>
              {levelsOf(slot, channel.type).map((level) => <option key={level} value={level} disabled={slot === 'draft' && level === 'auto' && asked !== 'auto' && lock !== undefined}>
                {slot === 'draft' && level === 'auto' && asked !== 'auto' && lock && lock !== 'unknown' ? lockOption[lock] : levelName[level]}</option>)}
            </select>
            {item.off_reason === 'workspace_off'
              ? <small className="ch-ai-why">{m.aiWorkspaceOff(featureName[slot])} {isAdmin && <a href="/settings/ai">{m.aiTurnOn}</a>}</small>
              : slot === 'draft' && !email && asked === 'auto' ? <small className="ch-ai-why muted-copy">{m.aiDraftsOnlyHere}</small>
                : <small className="ch-ai-why muted-copy">{levelMeaning[slot][asked]}</small>}
            {slot === 'draft' && email && asked !== 'auto' && lock && lock !== 'unknown' && isAdmin
              && <small className="ch-ai-why">{lock === 'workspace_not_ready' && workspaceLock(autoSend.readiness).kind === 'model'
                ? m.aiAutoNeedsCheckModelWhy(workspaceLock(autoSend.readiness).now) : lockWhy[lock]} <a href="/settings/ai">{m.aiSeeReadiness}</a></small>}
            {slot === 'draft' && email && asked === 'auto' && autoSend.readiness?.workspace.gate === 'closed' && workspaceLock(autoSend.readiness).kind === 'model'
              && <small className="ch-ai-why">{m.aiAutoNothingModel} <a href="/settings/ai">{m.aiSeeReadiness}</a></small>}
          </td>;
        })}
      </tr>)}</tbody>
    </table>
    {scopes.flatMap((entry) => {
      const lowered = entry.slots.find((item) => item.slot === 'intake')?.lowered;
      return lowered ? [<p key={entry.scope} className="notice ch-intake-lowered" role="status"><span>{m.intakeLowered(scopeName(entry.scope),
        formatDay(lowered.at, timezone), m.intakeLoweredWhy[lowered.reason]())}</span>
        {isAdmin && <span className="notice-actions"><button type="button" onClick={() => pick({ slot: 'intake', scope: entry.scope, level: 'auto' })}>{m.intakeTurnAutoBack}</button></span>}</p>] : [];
    })}
    {intakeScopes.length > 0 && <IntakeWeek channelID={channel.id} scope={intakeScopes[0].scope} />}
    {intakeScopes.map(({ scope, item }) => <IntakeSettings key={scope} scope={scope} level={item.level} options={item.options}
      settings={settings.data} isAdmin={isAdmin} onSave={saveIntake} />)}
    {intakeProblem && <p role="alert" className="error-copy">{intakeProblem}</p>}
    {save.isError && <p role="alert" className="error-copy">{save.error instanceof InvalidRequestError ? save.error.message : m.actionFailed}</p>}
    {asking && asking.slot === 'intake' && <IntakeAutoDialog channelID={channel.id} scope={asking.scope}
      options={data.scopes.find((entry) => entry.scope === asking.scope)?.slots.find((item) => item.slot === 'intake')?.options ?? null} settings={settings.data}
      onClose={() => setAsking(undefined)} onTurnOn={(input) => { setAsking(undefined); void turnOnAuto(input); }} />}
    {asking && askedSlot?.slot === 'triage' && <AutoTriageDialog slot={askedSlot} onClose={() => setAsking(undefined)}
      onTurnOn={() => { apply(asking); setAsking(undefined); }} />}
    {asking && askedSlot?.slot === 'draft' && (asking.level ?? followed(asking.scope, 'draft')) === 'auto' && <AutoSendDialog autoSend={autoSend} channel={channel.name} timezone={timezone}
      onClose={() => setAsking(undefined)} onConfirm={async () => { await save.mutateAsync({ ...asking, confirm: true }); }} />}
    {asking && askedSlot?.slot === 'draft' && (asking.level ?? followed(asking.scope, 'draft')) !== 'auto' && settings.data && <AutoDraftDialog slot={askedSlot} settings={settings.data} onClose={() => setAsking(undefined)}
      onTurnOn={() => { apply(asking); setAsking(undefined); }} />}
  </div>;
}

// IntakeWeek is how intake went on the channel in the last 7 days (the counts of Review), with the way to
// its cards.
function IntakeWeek({ channelID, scope }: { channelID: string; scope: string }) {
  const stats = useQuery({ queryKey: ['intake-stats', channelID], queryFn: () => intakeApi.stats(channelID) });
  const href = `/review?channel=${channelID}&scope=${scope}`;
  if (stats.isError) return null;
  const data = stats.data;
  return <section className="ch-intake-week" aria-label={m.intakeWeek}>
    <strong>{m.intakeWeek}</strong>
    <span>{!data ? m.loading : data.gatherings === 0 ? m.intakeWeekNone
      : m.intakeWeekLine(data.gatherings, data.decided_by.ai ?? 0, data.ai_corrected, data.ai_decisions, data.by_state.review ?? 0)}</span>
    <a href={href}>{m.intakeOpenReview}</a>
  </section>;
}

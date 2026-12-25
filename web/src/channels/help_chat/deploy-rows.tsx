import { useMutation } from '@tanstack/react-query';
import type { ReactNode, Ref } from 'react';
import type { HelpChatConfig } from '../../api/channels';
import type { HelpChatSetup } from '../../api/help-chat';
import { saveState } from '../../features/settings/save-feedback';
import { ChannelHelpCenterField } from '../../features/settings/channels/channel-help-center-field';
import { ChevronDownIcon, ChevronRightIcon } from '../../ui/icons';
import { helpChatMessages as m } from './help-chat-messages';
import { AnswerLive, Embed, SurfaceForm } from './panels';

// The rows of Settings → Help chat: each shows its value and opens in place (a disclosure), or goes where it is set
// (a link: the help center's audience, the articles, the AI provider are the workspace's, set on their own pages).

interface LinkRowProps { label: string; value: ReactNode; extra?: ReactNode; href: string; where: string; id?: string }
export function LinkRow({ label, value, extra, href, where, id }: LinkRowProps) {
  return <li className="hc-row" id={id}><h3><a className="hc-row-head" href={href}>
    {/* The spaces keep the words apart in the link's name; the grid lays the parts out. */}
    <span className="hc-row-label">{label}</span>{' '}
    <span className="hc-row-value"><span>{value}</span>{extra && <>{' '}{extra}</>}</span>
    <span className="hc-row-go"><span className="hc-row-go-text" aria-hidden="true">{where}</span><ChevronRightIcon /><span className="sr-only">{m.changeIn(where)}</span></span>
  </a></h3></li>;
}

interface OpenRowProps {
  label: string; value: ReactNode; extra?: ReactNode;
  // body: the id of what the row opens; children, when given, are it, under the row (else it opens elsewhere: controls).
  body: string; open: boolean; onToggle: () => void; children?: ReactNode;
  // lazy: what it opens is drawn only once open (a list it reads, so the page asks for nothing more as it loads).
  lazy?: boolean;
}
export function OpenRow({ label, value, extra, body, open, onToggle, children, lazy = false }: OpenRowProps) {
  return <li className="hc-row">
    <h3><button type="button" className="hc-row-head" aria-expanded={open} aria-controls={body} onClick={onToggle}>
      <span className="hc-row-label">{label}</span>{' '}
      <span className="hc-row-value"><span>{value}</span>{extra && <>{' '}{extra}</>}</span>
      <span className="hc-row-go"><ChevronDownIcon /></span>
    </button></h3>
    {children !== undefined && <div className="hc-row-body" id={body} hidden={!open}>{(open || !lazy) && children}</div>}
  </li>;
}

export type RowID = 'where' | 'follows' | 'hands' | 'surface';

interface SetupRowsProps {
  setup: HelpChatSetup;
  canManage: boolean;
  open: Record<RowID, boolean>;
  onToggle: (row: RowID) => void;
  saveConfig: (config: Partial<Omit<HelpChatConfig, 'channel_id' | 'enabled'>>) => Promise<unknown>;
  onDirty: (part: 'instructions', dirty: boolean) => void;
  answerLiveRef: Ref<HTMLInputElement>;
}

// A chat not added yet has no sites: one list, so a form that compares with it does not see a new one every render.
const noSites: string[] = [];

// configOf is the help chat's configuration, or what a chat not added yet would start with.
export function configOf(setup: HelpChatSetup): HelpChatConfig {
  const config = setup.channel?.config as HelpChatConfig | undefined;
  return config ?? { channel_id: '', enabled: false, greeting: setup.defaults.greeting, suggestions: setup.defaults.suggestions, instructions: '', widget_origins: noSites, live: false };
}

// aiValue is what the AI row says: the provider and model that answer, or what keeps any from answering.
export function aiValue(setup: HelpChatSetup): { text: string; missing: boolean } {
  const { ai } = setup;
  if (ai.source !== 'none' && ai.label && ai.model) return { text: m.aiValue(ai.label, ai.model), missing: false };
  const fix = setup.blockers.find((blocker) => blocker.code === 'no_ai_model')?.fix;
  return { text: fix === 'operator' || fix === 'server_off' ? m.aiNone[fix] : m.aiNone.provider, missing: true };
}

export function SetupRows({ setup, canManage, open, onToggle, saveConfig, onDirty, answerLiveRef }: SetupRowsProps) {
  const config = configOf(setup);
  const center = setup.help_center;
  const sites = setup.channel ? config.widget_origins.length : 0;
  const origins = useMutation({ mutationFn: (list: string[]) => saveConfig({ widget_origins: list }) });
  const instructions = useMutation({ mutationFn: (value: Partial<HelpChatConfig>) => saveConfig(value) });
  const live = useMutation({ mutationFn: (value: boolean) => saveConfig({ live: value }) });
  const ai = aiValue(setup);
  const channel = setup.channel;
  const noEmail = channel?.status.reason_code === 'live_no_email';
  return <section className="hc-setup" aria-labelledby="hc-setup-h">
    <div className="hc-rows-head"><h2 id="hc-setup-h">{m.setup}</h2></div>
    <ul className="hc-rows">
      <LinkRow label={m.who} value={m.whoValue(center.name)} href="/knowledge/settings#help-center-heading" where={m.knowledgeBase} />
      <OpenRow label={m.where} value={m.whereValue(sites)} body="hc-row-where" open={open.where} onToggle={() => onToggle('where')}>
        {channel && canManage && <ChannelHelpCenterField channel={channel} />}
        <Embed origins={config.widget_origins} canManage={canManage} save={saveState(origins)} onSave={(list) => origins.mutateAsync(list)}
          channelID={channel?.id} home={center.enabled ? center.url : undefined} without={<p className="muted-copy">{m.whereLater}</p>} />
      </OpenRow>
      <OpenRow label={m.introduces} value={m.introducesValue(config.greeting, config.suggestions.length)} body="hc-surface-body" open={open.surface} onToggle={() => onToggle('surface')} />
      <LinkRow label={m.uses} value={m.usesValue(setup.articles, center.name)} href="/knowledge" where={m.knowledgeBase}
        extra={setup.articles === 0 ? <span className="hc-pill">{m.moreContent}</span> : undefined} />
      <OpenRow label={m.follows} value={config.instructions ? m.quoted(config.instructions) : m.noInstructions} body="hc-row-follows" open={open.follows} onToggle={() => onToggle('follows')}>
        <SurfaceForm config={config} fields="instructions" canManage={canManage} save={saveState(instructions)} onSave={(value) => instructions.mutateAsync(value)}
          onDirty={(dirty) => onDirty('instructions', dirty)} />
      </OpenRow>
      <OpenRow label={m.handsOver} value={config.live ? m.handsOverLive : m.handsOverConversation} body="hc-row-hands" open={open.hands} onToggle={() => onToggle('hands')}>
        <AnswerLive name={channel?.name ?? m.title} live={config.live} canManage={canManage} onSave={(value) => live.mutateAsync(value)} inputRef={answerLiveRef}
          lines={<>
            {config.live && !setup.ai.active && <span className="live-row-line" data-quiet="state">{m.answersOff} <a href={setup.ai.settings_url}>{m.chooseAIProvider}</a></span>}
            {noEmail && <span className="live-row-line notice" role="status"><span>{m.liveNoEmail}</span>
              {canManage && <span className="notice-actions"><a href="/settings/channels/type/email">{m.addSupportEmail}</a></span>}</span>}
          </>} />
      </OpenRow>
      <LinkRow id="hc-row-ai" label={m.ai} value={ai.text} href={setup.ai.settings_url} where={m.aiAndAgents}
        extra={ai.missing ? <span className="hc-dot-warn" aria-hidden="true" /> : undefined} />
    </ul>
  </section>;
}

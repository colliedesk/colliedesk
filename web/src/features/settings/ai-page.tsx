import { useEffect, useId, useRef, useState } from 'react';
import type { ReactNode } from 'react';
import type { AIProvider, AISlot, AISlotInput, AISlotName } from '../../api/ai';
import { panelID, tabID, Tabs } from '../../ui/tabs';
import { HelpTip } from '../../ui/help-tip';
import { PartUnavailable } from '../../ui/lazy-part';
import { aiLookupsPart } from './ai-lookups-part';
import { proceduresPart } from './procedures/procedures-part';
import { messages } from '../../messages';
import { aiMessages as m } from './ai-messages';
import { aiChatMessages as chatMessages } from './ai-chat-messages';
import { AIChatPanel } from './ai-chat-panel';
import { AutoDraftDialog, AutoSendDialog, AutoTriageDialog } from './ai-level-dialogs';
import { SettingsEditsProvider } from './settings-edits';
import { SettingsNav } from './settings-nav';
import { slotInput } from './ai-slot-input';
import { PlusIcon } from './ai-icons';
import { canAddProvider } from './ai-no-keys';
import { Features } from './ai-features';
import { Usage, recentMonths } from './ai-usage-panel';
import { Providers } from './ai-providers-panel';
import { History } from './ai-history-panel';
import { AddDialog, DeleteDialog, KeyDialog } from './ai-provider-dialogs';
import { AutomaticDialog } from './ai-automatic-dialog';
import type { AIPageProps, AITab } from './ai-page-props';
import { settingsMessages } from './settings-messages';
import './ai-settings.css';

export { recentMonths };
export type { AIPageProps, AITab, FieldError } from './ai-page-props';

// focusSwitch puts focus back on a feature's default level once its dialog closes (the dialog is gone
// from the page, so the browser would leave it on the body).
const focusSwitch = (slot: AISlotName) => requestAnimationFrame(() => document.querySelector<HTMLInputElement>(`#ai-auto-${slot} input:checked`)?.focus());

// useFocusAfterSave puts focus back on an automatic mode's switch once the change it started is saved:
// the row is drawn again meanwhile, and focus would otherwise land on the body.
function useFocusAfterSave(busySlot: AISlotName | undefined) {
  const pending = useRef<AISlotName>(undefined);
  useEffect(() => {
    if (busySlot === undefined && pending.current) {
      focusSwitch(pending.current);
      pending.current = undefined;
    }
  }, [busySlot]);
  return (slot: AISlotName) => { pending.current = slot; };
}

// BuiltInPanel is the built-in AI as the panel of its tab; where the page has no tabs it adds no element.
function BuiltInPanel({ panel, children }: { panel?: { id: string; label: string }; children: ReactNode }) {
  return panel ? <div role="tabpanel" id={panel.id} aria-labelledby={panel.label} className="ai-view-panel">{children}</div> : <>{children}</>;
}

export function AIPage(props: AIPageProps) {
  const { settings, isAdmin } = props;
  const focusAfterSave = useFocusAfterSave(props.busySlot);
  const setSlot = (slot: AISlotName, input: AISlotInput) => { focusAfterSave(slot); return props.onSetSlot(slot, input); };
  // A change that is not a switch (a dialog's Turn on, a level) shows a refusal in the page's notice: nothing waits for it here.
  const setSlotNow = (slot: AISlotName, input: AISlotInput) => { void Promise.resolve(setSlot(slot, input)).catch(() => undefined); };
  const [tab, setTab] = useState<AITab>(props.initialTab ?? 'features');
  const [dialog, setDialog] = useState<{ kind: 'add' } | { kind: 'automatic' } | { kind: 'auto-triage' | 'auto-draft' | 'auto-send'; slot: AISlot } | { kind: 'key' | 'delete'; provider: AIProvider }>();
  const ids = { tabs: useId(), views: useId() };
  const full = settings ? settings.providers.length >= settings.provider_limit : false;
  // Where nobody can add a provider, the Providers tab says why beside its button, and no other tab offers it.
  const canAdd = !settings || canAddProvider(settings);
  // With no provider at all the Features tab carries its own Add provider in a notice, so the tab row does not repeat it.
  const noProvider = Boolean(settings) && settings?.providers.length === 0 && !settings?.server;
  const tabs: { id: AITab; label: string; count?: number }[] = [
    { id: 'features', label: m.tabFeatures }, { id: 'providers', label: m.tabProviders, count: settings ? settings.providers.length + (settings.server ? 1 : 0) : undefined },
    { id: 'procedures', label: m.tabProcedures }, { id: 'lookups', label: m.tabLookups }, { id: 'chat', label: chatMessages.tab }, ...(props.backtest ? [{ id: 'backtest' as const, label: m.tabBacktest }] : []),
    ...(isAdmin ? [{ id: 'usage' as const, label: m.tabUsage }] : []), { id: 'history', label: m.tabHistory },
  ];
  // The Lookups tab is a chunk of its own, asked for once the settings are read.
  const lookups = aiLookupsPart.use(Boolean(settings));
  const procedures = proceduresPart.use(Boolean(settings));
  // A procedure being written is asked about before the page shows something else.
  const leaveProcedures = useRef<(() => boolean) | undefined>(undefined);
  const stay = () => leaveProcedures.current?.() === false;
  const [month, setMonth] = useState(() => recentMonths()[0]);
  const show = (next: AITab) => {
    if (next !== tab && stay()) return;
    setTab(next);
    if (next === 'usage') props.onUsageMonth(month);
  };
  const openAdd = () => { setTab('providers'); if (canAdd) setDialog({ kind: 'add' }); };
  // A step taken from the Backtest tab moves the page to another tab, so the control that took it is gone: the
  // focus goes to the tab it opened, and back to it when the Add provider dialog it opened closes.
  const backAfterAdd = useRef(false);
  const focusTab = (id: AITab) => requestAnimationFrame(() => document.getElementById(tabID(ids.tabs, id))?.focus());
  const backtestSteps = {
    openFeatures: () => { show('features'); focusTab('features'); },
    addProvider: () => { openAdd(); if (canAdd) backAfterAdd.current = true; else focusTab('providers'); },
  };
  const closeAdd = () => {
    setDialog(undefined);
    if (backAfterAdd.current) { backAfterAdd.current = false; focusTab('providers'); }
  };
  // Two views: the built-in AI, and the agents that work through a token. A person who may not read the AI
  // settings has the agents alone, and a page given no agents has the built-in AI alone: neither has a tab row.
  const views = props.builtIn !== false && props.agents !== undefined;
  // An address that names the agents opens the built-in AI where there are no agents to show.
  const view = props.builtIn === false ? 'external' : views ? props.view ?? 'built-in' : 'built-in';
  const viewTabs = [{ id: 'built-in' as const, label: settingsMessages.tabBuiltIn }, { id: 'external' as const, label: settingsMessages.tabExternal }];
  return (
    <main className="settings-page panel ai-settings">
      <header><h1>{messages.aiAndAgents}</h1><p>{m.pageLead}</p></header>
      <div className="settings-layout">
        <SettingsNav page="/settings/ai" shown={props.shown} />
        <div className="settings-sections ai-page"><SettingsEditsProvider>
          {views && <Tabs label={messages.aiAndAgents} variant="underline" tabs={viewTabs} value={view} onChange={(next, how) => { if (next !== view && !stay()) props.onView?.(next, how); }} prefix={ids.views} />}
          {view === 'built-in' && <BuiltInPanel panel={views ? { id: panelID(ids.views, 'built-in'), label: tabID(ids.views, 'built-in') } : undefined}>
          {props.builtIn !== false && (views
            // The selected tab names the view: the panel keeps its one line and its tip, not the name again.
            ? <div className="section-heading ai-intro"><p>{m.lead} <HelpTip label={m.heading} text={m.description} /></p></div>
            : <div className="section-heading ai-intro"><div className="heading-with-tip"><h2>{m.heading}</h2><HelpTip label={m.heading} text={m.description} /></div><p>{m.lead}</p></div>)}
          {props.note}
          {props.loadFailed && <p role="alert" className="error-copy">{m.loadFailed}</p>}
          {!settings ? (!props.loadFailed && <div className="ai-loading" aria-busy="true" />) : <>
            <div className="ai-tabs-row">
              <Tabs label={m.tabs} tabs={tabs} value={tab} onChange={show} prefix={ids.tabs} />
              {isAdmin && !(tab === 'features' && noProvider) && tab !== 'lookups' && tab !== 'procedures' && (canAdd || tab === 'providers') && <button type="button" className="ai-add" aria-label={m.addProvider} onClick={openAdd} disabled={full || !canAdd}
                aria-describedby={full ? 'ai-limit-why' : canAdd ? undefined : 'ai-no-keys-why'}><PlusIcon /><span className="ai-wide">{m.addProvider}</span><span className="ai-narrow">{m.addShort}</span></button>}
            </div>
            {props.error && <p role="alert" className="error-copy">{props.error}</p>}
            <div role="tabpanel" id={panelID(ids.tabs, tab)} aria-labelledby={tabID(ids.tabs, tab)} className="ai-panel-stack">
              {tab === 'features' && <Features {...props} settings={settings} onOpenAdd={openAdd} onOpenAutomatic={() => setDialog({ kind: 'automatic' })}
                onConfirmAuto={(slot) => setDialog({ kind: slot.slot === 'draft' ? 'auto-draft' : 'auto-triage', slot })} onSetAuto={setSlotNow} onSetSlot={setSlot}
                onConfirmAutoSend={(slot) => setDialog({ kind: 'auto-send', slot })} />}
              {tab === 'chat' && <AIChatPanel timezone={props.timezone} onOpen={(id) => props.onOpenChat?.(id)} slot={settings.slots.find((slot) => slot.slot === 'chat')}
                onSetCap={props.onSetChatCap} isAdmin={isAdmin} serverPrices={settings.server !== null} />}
              {tab === 'backtest' && props.backtest?.(backtestSteps)}
              {tab === 'usage' && <Usage usage={props.usage} failed={props.usageFailed} month={month} onMonth={(next) => { setMonth(next); props.onUsageMonth(next); }} />}
              {tab === 'providers' && <Providers {...props} settings={settings}
                onKey={(provider) => setDialog({ kind: 'key', provider })} onDelete={(provider) => setDialog({ kind: 'delete', provider })} />}
              {tab === 'procedures' && (procedures.status === 'ready' ? <procedures.module.ProceduresPanel settings={settings} timezone={props.timezone} leaveRef={leaveProcedures}
                onOpenProviders={() => { setTab('providers'); focusTab('providers'); }} onOpenFeatures={() => { setTab('features'); focusTab('features'); }}
                onOpenLookups={() => { setTab('lookups'); focusTab('lookups'); }} />
                : procedures.status === 'error' ? <PartUnavailable /> : <div className="ai-loading" aria-busy="true" />)}
              {tab === 'lookups' && (lookups.status === 'ready' ? <lookups.module.LookupsPanel settings={settings} timezone={props.timezone} onOpenAutomatic={() => setDialog({ kind: 'automatic' })}
                onOpenFeatures={() => { show('features'); focusTab('features'); }} />
                : lookups.status === 'error' ? <PartUnavailable /> : <div className="ai-loading" aria-busy="true" />)}
              {tab === 'history' && <History events={settings.events} timezone={props.timezone} />}
            </div>
          </>}
          </BuiltInPanel>}
          {view === 'external' && (views ? <div role="tabpanel" id={panelID(ids.views, view)} aria-labelledby={tabID(ids.views, view)} className="ai-view-panel">{props.agents}</div> : props.agents)}
        </SettingsEditsProvider></div>
      </div>
      {dialog?.kind === 'add' && settings && <AddDialog settings={settings} onClose={closeAdd} onAdd={props.onAdd} onListModels={props.onListModels} />}
      {dialog?.kind === 'key' && <KeyDialog provider={dialog.provider} onClose={() => setDialog(undefined)} onSetKey={props.onSetKey} />}
      {dialog?.kind === 'automatic' && settings && <AutomaticDialog settings={settings} onClose={() => setDialog(undefined)} onSave={props.onSetAutomatic} />}
      {dialog?.kind === 'delete' && settings && <DeleteDialog provider={dialog.provider} settings={settings} onClose={() => setDialog(undefined)} onRemove={props.onRemove} />}
      {dialog?.kind === 'auto-draft' && settings && <AutoDraftDialog slot={dialog.slot} settings={settings} onClose={() => { setDialog(undefined); focusSwitch('draft'); }}
        onTurnOn={() => { setDialog(undefined); setSlotNow('draft', { ...slotInput(dialog.slot), default_level: 'suggest' }); }} />}
      {dialog?.kind === 'auto-send' && <AutoSendDialog autoSend={props.autoSend} timezone={props.timezone} onClose={() => { setDialog(undefined); focusSwitch('draft'); }}
        onConfirm={() => Promise.resolve(props.onSetSlot('draft', { ...slotInput(dialog.slot), default_level: 'auto', confirm_auto_send: true }))} />}
      {dialog?.kind === 'auto-triage' && <AutoTriageDialog slot={dialog.slot} onClose={() => { setDialog(undefined); focusSwitch('triage'); }}
        onTurnOn={() => { setDialog(undefined); setSlotNow('triage', { ...slotInput(dialog.slot), default_level: 'auto' }); }} />}
    </main>
  );
}

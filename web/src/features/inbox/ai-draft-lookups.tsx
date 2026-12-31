import { useId, useRef, useState } from 'react';
import { useQuery } from '@tanstack/react-query';
import { aiDraftApi, writing } from './ai-draft-api';
import type { AIDraft, AIDraftLookup } from './ai-draft-api';
import { CircleAlertIcon, LockIcon, SparklesIcon, TriangleAlertIcon } from '../../ui/icons';
import { useClamped } from '../../lib/use-clamped';
import './ai-draft-lookups.css';

// What AI looked up in the workspace's other systems for a draft, and the warning about who wrote. It is in the AI
// draft chunk, so its strings live here. Everything a server answered is plain text: no links, no formatting.

const text = {
  lookedUp: 'Looked up',
  lookups: (n: number) => `${n} lookups`,
  asking: (tool: string, server: string, more: number) => `Looking up ${tool} in ${server}${more > 0 ? ` and ${more} more` : ''}…`,
  waiting: 'Waiting for the answer…',
  failed: 'failed',
  failedCount: (n: number) => `${n} failed`,
  anyone: 'not limited to this customer',
  anyoneCount: (n: number) => `${n} not limited to this customer`,
  anyoneHead: 'Not limited to this customer',
  in: (server: string) => `in ${server}`,
  filled: 'Filled in by Colliedesk:',
  chosen: 'Chosen by AI:',
  erased: 'What was asked is no longer kept.',
  nothing: 'The server answered with nothing.',
  showAll: 'Show all',
  showLess: 'Show less',
  showAllOf: (tool: string) => `Show all of the answer from ${tool}`,
  showLessOf: (tool: string) => `Show less of the answer from ${tool}`,
  answerFrom: (tool: string) => `Answer from ${tool}`,
  loading: 'Loading…',
  loadFailed: 'The full answer could not be loaded.',
  tryAgain: 'Try again',
  cut: 'Cut: the answer was longer than Colliedesk keeps.',
  couldNot: (tool: string, server: string) => `Could not look up ${tool} in ${server}:`,
  without: 'AI drafted without lookups:',
  checkYourself: 'Check what failed yourself if the reply needs it.',
  open: 'Open Lookups',
  askAdmin: 'Ask an admin to check it.',
  flagWho: 'Check who wrote the newest message first.',
  flagAnyone: 'It looked up data not limited to this customer.',
  flagFailed: 'A lookup failed.',
  flagPerson: 'This one is for a person',
  flagPickFailed: 'Could not choose a procedure',
};

// Why a lookup failed, and whether an admin can fix it in the Lookups tab.
const failures: Record<string, [string, boolean?]> = {
  timeout: ['no answer in 10 seconds.'],
  unreachable: ['the server could not be reached.'],
  blocked_address: ['its address is on a private network.', true],
  auth: ['the server refused the key.', true],
  invalid_response: ['the answer could not be read.'],
  too_large: ['the answer was too long (over 1 MB).'],
  tool_error: ['the tool answered with an error.'],
  changed: ['the tool changed since an admin allowed it.', true],
  other_customer: ['AI tried another customer’s email, so nothing was sent.'],
  budget_reached: ['today’s lookups are used.', true],
  limit_reached: ['this draft reached its limit of lookups.'],
  tools_refused: ['the AI provider refused them.', true],
};

const isUnproven = (warning: AIDraft['warnings'][number]) => warning.kind === 'unverified_customer';
// The warnings the list of things to check shows: who wrote has its own box.
export const otherWarnings = (draft: AIDraft) => draft.warnings.filter((warning) => !isUnproven(warning));
// warningTexts is what goes to the reply box with a draft, to check before sending.
export const warningTexts = (draft: AIDraft) => draft.warnings.map((warning) => {
  if (!isUnproven(warning)) return warning.value;
  return warning.value ? `the newest message came from ${warning.value}` : 'the newest message has no sender address';
});

const shown = (value: unknown) => (typeof value === 'string' ? value : JSON.stringify(value));

// The email Colliedesk filled in for the first lookup that answered.
function filledEmail(lookups: AIDraftLookup[]): string {
  const call = lookups.find((item) => item.status === 'ok' && item.filled_by_colliedesk && item.input);
  const value = call && call.input![call.filled_by_colliedesk!];
  return typeof value === 'string' ? value : '';
}

export function WriterWarning({ draft }: { draft: AIDraft }) {
  const warning = draft.warnings.find(isUnproven);
  if (!warning) return null;
  const wrote = warning.value;
  const email = filledEmail(draft.lookups);
  const other = email && wrote && wrote.toLowerCase() !== email.toLowerCase();
  return <div className="ai-who" role="alert"><TriangleAlertIcon /><span>
    {other ? <><b>Someone else wrote last.</b> {wrote} sent the newest message, but this draft uses data about {email}. Send it only if that person may see it.</>
      : <><b>The sender is not confirmed.</b> {!wrote ? 'The newest message has no address to check. This draft uses looked-up data: make sure the customer wrote it before you send.'
        : email ? `The newest message says it is from ${email}, but nothing proves it. This draft uses that customer’s data: make sure it is them before you send.`
          : `The newest message came from ${wrote}, and nothing proves it is the customer. This draft uses looked-up data: make sure they may see it before you send.`}</>}
  </span></div>;
}

// lookedFlag is what a folded draft says on its row; hideUse when it must be read before it can be used.
export function lookedFlag(draft: AIDraft) {
  const flag = (icon: 'warn' | 'failed', words: string, hideUse: boolean) => ({ hideUse,
    node: <p className="ai-looked-flag">{icon === 'warn' ? <TriangleAlertIcon /> : <CircleAlertIcon />}{words}</p> });
  if (draft.warnings.some(isUnproven)) return flag('warn', text.flagWho, true);
  if (draft.procedure?.handed_off) return flag('warn', text.flagPerson, true);
  if (draft.lookups.some((call) => call.status === 'ok' && call.any_customer)) return flag('warn', text.flagAnyone, true);
  if (draft.procedure_pick === 'failed') return flag('warn', text.flagPickFailed, false);
  if (draft.lookups.some((call) => call.status !== 'ok')) return flag('failed', text.flagFailed, false);
  return undefined;
}

// askingNow says what a draft being written is asking another system, for the panel's status line.
export function askingNow(draft: AIDraft) {
  const [call, ...more] = draft.lookups.filter((item) => item.status === 'started');
  return call && text.asking(call.title ?? call.tool, call.server_label, more.length);
}

export function AILookups({ draft, canManage }: { draft: AIDraft; canManage: boolean }) {
  const id = useId();
  const calls = draft.lookups;
  if (calls.length === 0) return null;
  const busy = writing(draft);
  const failed = calls.filter((call) => call.status === 'error').length;
  const anyone = calls.filter((call) => call.status === 'ok' && call.any_customer).length;
  const one = calls.length === 1;
  // The count would change with every lookup: it is said once the draft is written.
  const summary = busy ? text.lookedUp : [text.lookedUp, !one && text.lookups(calls.length), failed > 0 && (one ? text.failed : text.failedCount(failed)),
    anyone > 0 && (one ? text.anyone : text.anyoneCount(anyone))].filter(Boolean).join(' · ');
  return <div className="ai-looked">
    <h4 id={id}>{summary}</h4>
    <ul className="ai-looked-list" aria-labelledby={id}>{calls.map((call) => (call.status === 'ok' ? <Answered key={call.id} draft={draft} call={call} />
      : call.status === 'started' ? <Asking key={call.id} call={call} /> : <Failed key={call.id} call={call} canManage={canManage} />))}</ul>
    {!busy && failed > 0 && <p className="ai-looked-next">{text.checkYourself}</p>}
  </div>;
}

// Who filled in each value that was sent: what AI chose is what the person checks.
function Inputs({ call }: { call: AIDraftLookup }) {
  const input = call.input;
  if (!input) return null;
  const filled = call.filled_by_colliedesk;
  if (!filled && call.chosen_by_ai.length === 0) return null;
  return <dl className="ai-looked-inputs">
    {filled && <div data-by="cd"><LockIcon /><dt>{text.filled}</dt> <dd>{filled} = {shown(input[filled])}</dd></div>}
    {call.chosen_by_ai.map((name) => <div data-by="ai" key={name}><SparklesIcon /><dt>{text.chosen}</dt> <dd>{name} = {shown(input[name])}</dd></div>)}
  </dl>;
}

function Asking({ call }: { call: AIDraftLookup }) {
  return <li>
    <p className="ai-looked-head"><span><b>{call.title ?? call.tool}</b> {text.in(call.server_label)}</span></p>
    <Inputs call={call} />
    <p className="ai-looked-next">{text.waiting}</p>
  </li>;
}

function Failed({ call, canManage }: { call: AIDraftLookup; canManage: boolean }) {
  const [why, fixable] = failures[call.status === 'error' ? call.error_code ?? '' : ''] ?? ['it did not work.'];
  return <li>
    <p className="ai-looked-failed"><CircleAlertIcon /><span>
      <b>{call.error_code === 'tools_refused' ? text.without : text.couldNot(call.title ?? call.tool, call.server_label)}</b> {why}
      {fixable && <> {canManage ? <a href="/settings/ai#lookups" target="_blank" rel="noopener">{text.open}</a> : text.askAdmin}</>}
    </span></p>
    <Inputs call={call} />
  </li>;
}

// previewOf takes the JSON wrapping off an answer, so its first two lines say something.
function previewOf(result: string): string {
  const answer = result.trim();
  if (!answer.startsWith('{') && !answer.startsWith('[')) return answer;
  return answer.replace(/":\s*/g, ': ').replace(/,\s*(?=")/g, ' · ').replace(/\},\s*\{/g, ' · ').replace(/[{}[\]"]/g, '').replace(/\s+/g, ' ').trim();
}

function indented(result: string): string {
  try { return JSON.stringify(JSON.parse(result), null, 2); } catch { return result; }
}

const previewLimit = 120;

function Answered({ draft, call }: { draft: AIDraft; call: AIDraftLookup }) {
  const [open, setOpen] = useState(false);
  // A list carries only the start of a long answer; the whole draft is read once, when a person asks for it.
  const full = useQuery({ queryKey: ['ai-draft-full', draft.id], queryFn: () => aiDraftApi.get(draft.conversation_id, draft.id), enabled: open && call.result_cut });
  const tool = call.title ?? call.tool;
  const preview = call.result === null ? null : previewOf(call.result);
  const read = call.result_cut ? full.data?.lookups.find((item) => item.id === call.id) : call;
  const whole = open && read?.result ? indented(read.result) : undefined;
  const block = useRef<HTMLParagraphElement>(null);
  // A short answer of many lines, or a narrow screen, can hide some of it too.
  const clamped = useClamped(block, open, preview);
  const long = call.result_cut || (preview?.length ?? 0) > previewLimit || clamped;
  return <li>
    <p className="ai-looked-head"><span><b>{tool}</b> {text.in(call.server_label)}</span>
      {call.any_customer && <span className="ai-looked-any"><TriangleAlertIcon />{text.anyoneHead}</span>}</p>
    {call.input ? <Inputs call={call} /> : <p className="ai-looked-next">{text.erased}</p>}
    {preview !== null && (whole !== undefined
      ? <p className="ai-looked-answer" data-open tabIndex={0} aria-label={text.answerFrom(tool)}>{whole}</p>
      : <p className="ai-looked-answer" ref={block}>{preview || text.nothing}</p>)}
    {whole !== undefined && read?.result_cut && <p className="ai-looked-next">{text.cut}</p>}
    {open && full.isError && <p role="alert" className="ai-looked-failed"><span>{text.loadFailed} <button type="button" className="link-button" onClick={() => void full.refetch()}>{text.tryAgain}</button></span></p>}
    {preview !== null && long && <button type="button" className="link-button" aria-expanded={open} aria-label={open ? text.showLessOf(tool) : text.showAllOf(tool)}
      onClick={() => setOpen(!open)}>{open && call.result_cut && full.isFetching ? text.loading : open ? text.showLess : text.showAll}</button>}
  </li>;
}

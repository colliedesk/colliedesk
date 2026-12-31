import { useState } from 'react';
import type { ReactNode } from 'react';
import type { ChatItem, IntakeCandidate, IntakeDecideInput, IntakeGatheringDetail, IntakeSuggestion } from '../../api/intake';
import { dayGroup, formatListTime, formatShortDate } from '../../lib/format-date';
import { messages } from '../../messages';
import { HelpTip } from '../../ui/help-tip';
import { CandidateMessages, lastMessages } from './candidate-messages';
import { followInput } from './ai-suggestion';
import { onlyFileMarks } from './chat-body';
import { QuestionThread } from './question-thread';
import { reviewMessages as m } from './review-messages';

interface QuestionCardProps {
  item: IntakeGatheringDetail;
  timezone: string;
  channelName: (id: string) => string;
  agentName: (id: string | null) => string;
  // Resolves once the server saved it (or someone decided the card first; the page says so) and rejects when it
  // was not saved.
  onDecide: (input: IntakeDecideInput) => Promise<unknown>;
}

// The other conversations shown before a press.
const othersShown = 3;

// subjectOf is the first line the customer wrote in words, without a command they typed in front of it.
function subjectOf(items: ChatItem[], commands: string[]) {
  const first = items.find((entry) => entry.role === 'customer' && entry.body.trim() !== '' && !onlyFileMarks(entry.body))?.body ?? '';
  let line = first.split('\n').find((text) => text.trim() !== '')?.trim() ?? '';
  const command = commands.find((name) => line.toLowerCase() === name.toLowerCase() || line.toLowerCase().startsWith(`${name.toLowerCase()} `));
  if (command) line = line.slice(command.length).trim();
  return line.slice(0, 200);
}

const titleOf = (ref: string | null | undefined, subject: string) => (ref ? `${ref} ${subject}` : subject);

// suggestedTitle is what AI suggested, in the words of the choice that does it.
function suggestedTitle(suggestion: IntakeSuggestion, target?: IntakeCandidate) {
  if (suggestion.action === 'create') return m.newConversation(suggestion.subject ?? '');
  if (suggestion.action === 'ignore') return suggestion.ignore_reason ? m.nothingToDoWhy(m.ignoreReasons[suggestion.ignore_reason]) : m.nothingToDo;
  return titleOf(target?.conversation_ref, target?.subject ?? suggestion.target_subject ?? m.aConversation);
}

// QuestionCard asks a person one question about what a customer wrote in a chat: what should happen with it.
// It reads top to bottom: what was said, whether the team answered, then every choice with its own button, AI's
// pick first (docs/user/review.md; Paper "17 Review", R2-a and R2-b).
export function QuestionCard({ item, timezone, channelName, agentName, onDecide }: QuestionCardProps) {
  const headingId = `intake-${item.id}`;
  const [problem, setProblem] = useState(false);
  const [busy, setBusy] = useState(false);
  const [allOthers, setAllOthers] = useState(false);
  const decide = async (input: IntakeDecideInput) => {
    setBusy(true);
    setProblem(false);
    try {
      await onDecide(input);
    } catch {
      setProblem(true);
    } finally {
      setBusy(false);
    }
  };
  const name = item.sender.name ?? m.someone;
  const group = item.place?.kind === 'group';
  const place = item.place ? group ? m.groupPlace(item.place.name) : m.directPlace : undefined;
  const opened = formatListTime(item.opened_at, timezone);
  const when = dayGroup(item.opened_at, timezone) === 'today' ? m.today(opened) : opened;
  const back = item.rules.rule === 'detached' ? item.requeued_by_agent_id ? m.takenBackBy(agentName(item.requeued_by_agent_id)) : m.takenBack
    : item.review_reason === 'requeued' && item.requeued_by_agent_id ? m.requeuedBy(agentName(item.requeued_by_agent_id)) : undefined;

  // One press follows AI only when it read every message on the card.
  const suggestion = item.suggestion?.reads_whole_card ? item.suggestion : null;
  const stale = item.suggestion && !suggestion ? item.suggestion : null;
  const follow = suggestion ? followInput(suggestion) : undefined;
  const target = (value: IntakeSuggestion | null) => item.candidates.find((entry) => entry.conversation_id === value?.target_conversation_id);
  const picked = suggestion?.action === 'attach' ? suggestion.target_conversation_id : null;
  const runnerUp = suggestion?.runner_up_conversation_id;
  const others = item.candidates.filter((entry) => entry.conversation_id !== picked)
    .sort((a, b) => Number(b.conversation_id === runnerUp) - Number(a.conversation_id === runnerUp));
  const shown = allOthers ? others : others.slice(0, othersShown);
  const answered = item.team_reply ? (item.team_reply.customer_wrote_since ? m.answeredThenWrote : m.answered)(item.team_reply.name ?? m.oneTeammate, group, name) : m.notAnswered;

  const suggestedBy = suggestion && <>
    <p className="question-ai">{suggestion.confidence === null ? m.aiSuggests : m.aiSuggestsSure(suggestion.confidence)}</p>
  </>;
  const why = suggestion?.reason && <p className="question-why"><strong>{m.whyPicked}</strong> {suggestion.reason}</p>;
  const create = (offered: IntakeSuggestion | null) => <CreateChoice key="create" subject={offered?.subject ?? subjectOf(item.items, item.commands)}
    command={offered?.command ?? ''} commands={item.commands} busy={busy} suggested={Boolean(offered)} before={offered && suggestedBy} after={offered && why}
    onCreate={(input) => void decide({ ...input, ...(offered ? { follows_decision_id: offered.decision_id } : {}) })} />;

  return <article className="intake-card question-card" aria-labelledby={headingId} data-state={item.state}>
    <header className="question-head">
      <h3 id={headingId}>{m.question(name, item.item_count)}</h3>
      <p>{[place, channelName(item.channel_id)].filter(Boolean).join(' · ')} · <time dateTime={item.opened_at}>{when}</time></p>
      {back && <p>{back}</p>}
    </header>
    {(item.review_reason === 'credential' || item.suggestion?.not_applied_reason === 'credential')
      && <p className="notice notice-danger" role="note"><span>{m.credentialWarning}</span></p>}
    {item.review_reason === 'lane_blocked' && <p className="muted-copy"><span>{m.laneBlocked}</span><HelpTip label={m.laneBlockedLabel(name)} text={m.laneBlockedWhy} /></p>}
    {item.items.length > 0 && <QuestionThread card={item} timezone={timezone} agentName={agentName} />}
    <p className="question-answered">{answered}</p>
    {stale && <p className="question-stale">{m.staleSuggestion(name, suggestedTitle(stale, target(stale)))}</p>}
    <ul className="question-choices" aria-label={m.choices}>
      {suggestion?.action === 'attach' && follow && picked && <Choice suggested title={suggestedTitle(suggestion, target(suggestion))} before={suggestedBy}
        button={m.addTo(target(suggestion)?.conversation_ref, suggestedTitle(suggestion, target(suggestion)))} busy={busy} onPress={() => void decide(follow)}
        after={<>
          {why}
          <CandidateMessages conversationID={picked} name={target(suggestion)?.conversation_ref ?? m.thisConversation} timezone={timezone} />
        </>}>
        <p>{target(suggestion) ? describe(target(suggestion)!, timezone, suggestion.reply_kind === 'acknowledgement')
          : suggestion.target_status && standing(suggestion.target_status, suggestion.reply_kind === 'acknowledgement')}</p>
      </Choice>}
      {suggestion?.action === 'create' && create(suggestion)}
      {suggestion?.action === 'ignore' && follow && <Choice suggested title={suggestedTitle(suggestion)} before={suggestedBy} after={why} button={m.ignoreButton} busy={busy} onPress={() => void decide(follow)} />}
      {shown.map((entry) => <CandidateChoice key={entry.conversation_id} candidate={entry} timezone={timezone} busy={busy}
        onAdd={() => void decide({ action: 'attach', conversation_id: entry.conversation_id })} />)}
      {others.length > shown.length && <li className="question-fold"><button type="button" className="question-link" onClick={() => setAllOthers(true)}>{m.showMoreConversations(others.length - shown.length)}</button></li>}
      {suggestion?.action !== 'create' && create(null)}
      {suggestion?.action !== 'ignore' && <Choice title={m.nothingToDo} button={m.ignoreButton} busy={busy}
        onPress={() => void decide({ action: 'ignore', ignore_reason: item.team_reply ? 'handled_in_chat' : 'chat' })} />}
    </ul>
    {problem && <p role="alert" className="error-copy">{m.failedAction}</p>}
  </article>;
}

// standing is how a conversation stands and what adding to it changes: a resolved or closed one reopens, but a
// thank-you keeps a resolved one resolved.
function standing(status: IntakeCandidate['status'], thanks: boolean) {
  if (status === 'resolved' && thanks) return m.staysResolved;
  return status === 'resolved' || status === 'closed' ? m.addingReopens(messages.statuses[status]) : messages.statuses[status];
}

// describe is the line under a conversation: how it stands, who has it and its last message.
function describe(candidate: IntakeCandidate, timezone: string, thanks = false) {
  const last = candidate.last_message;
  return [standing(candidate.status, thanks), candidate.assignee_name,
    last?.body && `“${last.body.replace(/\s+/g, ' ').trim()}”`, formatShortDate(last?.at ?? candidate.updated_at, timezone)].filter(Boolean).join(' · ');
}

function Choice({ title, button, busy, onPress, suggested = false, before, after, children }: { title: string; button: string; busy: boolean; onPress: () => void;
  suggested?: boolean; before?: ReactNode; after?: ReactNode; children?: ReactNode }) {
  return <li className="question-choice" data-suggested={suggested || undefined}>
    <div className="question-choice-main">
      <div>{before}<p className="question-choice-title">{title}</p>{children}</div>
      <button type="button" className={suggested ? 'primary-action' : undefined} disabled={busy} onClick={onPress}>{button}</button>
    </div>
    {after}
  </li>;
}

function CandidateChoice({ candidate, timezone, busy, onAdd }: { candidate: IntakeCandidate; timezone: string; busy: boolean; onAdd: () => void }) {
  const [open, setOpen] = useState(false);
  const title = titleOf(candidate.conversation_ref, candidate.subject);
  const name = candidate.conversation_ref ?? `“${candidate.subject}”`;
  return <Choice title={title} button={m.addTo(candidate.conversation_ref, candidate.subject)} busy={busy} onPress={onAdd}
    after={open && <CandidateMessages conversationID={candidate.conversation_id} name={name} timezone={timezone} />}>
    <p>{describe(candidate, timezone)}</p>
    {candidate.message_count > 0 && <button type="button" className="question-link" aria-expanded={open} onClick={() => setOpen(!open)}>
      {open ? m.hideMessages : m.showCandidate(candidate.message_count, lastMessages)}{' '}<span className="sr-only">{m.ofConversation(name)}</span></button>}
  </Choice>;
}

function CreateChoice({ subject: first, command: suggestedCommand, commands, busy, suggested, before, after, onCreate }: { subject: string; command: string; commands: string[];
  busy: boolean; suggested: boolean; before?: ReactNode; after?: ReactNode; onCreate: (input: IntakeDecideInput) => void }) {
  // What the person typed; until then the card's own words, which change when the customer writes more.
  const [typed, setTyped] = useState<{ subject?: string; command?: string }>({});
  const [editing, setEditing] = useState(false);
  const subject = typed.subject ?? first;
  const command = typed.command ?? (commands.includes(suggestedCommand) ? suggestedCommand : '');
  return <Choice suggested={suggested} before={before} title={m.newConversation(subject.trim())} button={m.createButton} busy={busy}
    onPress={() => onCreate({ action: 'create', ...(subject.trim() ? { subject: subject.trim() } : {}), ...(command ? { command } : {}) })}
    after={<>
      {after}
      {editing && <div className="intake-fields">
        <label className="field"><span>{m.subject}</span><input value={subject} maxLength={200} onChange={(event) => setTyped({ ...typed, subject: event.target.value })} /></label>
        {commands.length > 0 && <label className="field"><span>{m.command}</span>
          <select value={command} onChange={(event) => setTyped({ ...typed, command: event.target.value })}>
            <option value="">{m.noCommand}</option>
            {commands.map((name) => <option key={name} value={name}>{name}</option>)}
          </select></label>}
      </div>}
    </>}>
    {command && !editing && <p>{command}</p>}
    {!editing && <button type="button" className="question-link" onClick={() => setEditing(true)}>{m.changeSubject}</button>}
  </Choice>;
}

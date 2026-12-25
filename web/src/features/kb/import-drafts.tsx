import { useEffect, useId, useRef, useState } from 'react';
import type { ReactNode, RefObject } from 'react';
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { ConflictError, InvalidRequestError, PlanLimitError } from '../../api/client';
import type { RequestBody } from '../../api/client';
import { useCreateAction } from '../../api/use-create';
import { formatMonthDay } from '../../lib/format-date';
import { useHolds } from '../../lib/permissions-context';
import { HelpTip } from '../../ui/help-tip';
import { CheckIcon, ClockIcon, InfoIcon, MinusIcon, TriangleAlertIcon, XIcon } from '../../ui/icons';
import { SkeletonLine } from '../../ui/skeleton';
import { usd } from '../backtest/backtest-entry-messages';
import { gapsApi } from './gaps-api';
import type { KBImportDrafts, KBImportDraftsTopic } from './gaps-api';
import { gapsMessages } from './gaps-messages';
import { kbApi } from './kb-api';

const m = gapsMessages.importDrafts;
type Start = RequestBody<'startKBImportDrafts'>;
type Mark = 'queued' | 'drafting' | 'drafted' | 'skipped_covered' | 'skipped_closed' | 'failed' | 'unchosen';

// The topics a person may choose now: every pending or failed one of an offer ready or stopped; after a run only the failed.
function choosable(offer: KBImportDrafts): KBImportDraftsTopic[] {
  if (offer.status === 'ready' || offer.status === 'stopped') return offer.topics.filter((topic) => topic.status === 'pending' || topic.status === 'failed');
  if (offer.status === 'done') return offer.topics.filter((topic) => topic.status === 'failed');
  return [];
}

// How far the newest run got: of the topics its start chose, those that ended (drafted, skipped or failed).
const progress = (offer: KBImportDrafts) => ({ done: offer.ended, of: offer.chosen });

const count = (offer: KBImportDrafts, status: KBImportDraftsTopic['status']) => offer.topics.filter((topic) => topic.status === status).length;

// ImportDrafts is the offer above the gap list after a Freshdesk or Help Scout import: the topics most people asked
// about that no article covers, chosen with a checkbox each, their cost read before the one press that drafts them.
// Every state keeps the same frame (a row per topic, one foot), so a run that starts, stops or ends never moves the page.
export function ImportDrafts({ offer, timeZone }: { offer: KBImportDrafts; timeZone: string }) {
  const holds = useHolds();
  const client = useQueryClient();
  const id = useId();
  const canCreate = holds('kb_articles:create');
  const source = m.source[offer.source_name];
  const open = choosable(offer);
  const editable = canCreate && open.length > 0;
  // The choice starts as every topic open to choose, and again whenever the offer's state changes.
  const choiceKey = `${offer.id}:${offer.status}:${open.map((topic) => topic.gap_id).join()}`;
  const [choice, setChoice] = useState({ key: choiceKey, ids: open.map((topic) => topic.gap_id) });
  if (choice.key !== choiceKey) setChoice({ key: choiceKey, ids: open.map((topic) => topic.gap_id) });
  const chosen = open.filter((topic) => choice.ids.includes(topic.gap_id));
  const k = chosen.length;
  // A run's start, stop or end is said once, by the one status line of the block.
  const [said, setSaid] = useState({ status: offer.status, text: '' });
  if (said.status !== offer.status) setSaid({ status: offer.status, text: offer.status in m.announce ? m.announce[offer.status as keyof typeof m.announce] : '' });
  const [pickedCollection, setPickedCollection] = useState<string>();
  const [refusal, setRefusal] = useState<{ price?: number | null; text?: string }>();
  const action = useRef<HTMLButtonElement>(null);
  // "Choose the first N" opens the action, so the focus goes to it once it is enabled, on the next render.
  const [focusAction, setFocusAction] = useState(0);
  useEffect(() => { if (focusAction > 0) action.current?.focus(); }, [focusAction]);
  const collections = useQuery({ queryKey: ['kb-collections'], queryFn: kbApi.collections, enabled: canCreate && offer.status !== 'waiting' && offer.status !== 'too_few' });
  const live = collections.data?.items ?? [];
  // The collection an earlier start used holds only while it is live (not in the trash); else the person picks, as before
  // a first start. While the list loads nothing is sent, and the server picks the same way.
  const kept = live.some((collection) => collection.id === offer.collection_id) ? offer.collection_id ?? undefined : undefined;
  const into = collections.isSuccess ? kept ?? pickedCollection ?? live[0]?.id : undefined;
  const intoName = live.find((collection) => collection.id === into)?.name;
  const noCollection = collections.isSuccess && live.length === 0;

  const refresh = () => client.invalidateQueries({ queryKey: ['kb-gaps'] });
  const keep = (saved: KBImportDrafts) => client.setQueriesData<{ items: unknown[]; import_drafts: KBImportDrafts | null }>({ queryKey: ['kb-gaps'] },
    (page) => (page?.import_drafts?.id === saved.id ? { ...page, import_drafts: saved } : page));
  // One key per press: a double press starts one run; a new choice or a new price is a new press.
  const starting = useCreateAction((value: Start, key: string) => gapsApi.startImportDrafts(offer.id, value, key));
  const update = useMutation({
    mutationFn: (body: RequestBody<'updateKBImportDrafts'>) => gapsApi.updateImportDrafts(offer.id, body),
    onSuccess: (saved) => { setRefusal(undefined); keep(saved); },
    onError: (_error, body) => setRefusal({ text: body.status === 'stopped' ? m.stopFailed : m.hideFailed }),
    onSettled: refresh,
  });
  const start = () => {
    setRefusal(undefined);
    const perDraft = offer.estimate.per_draft_micro_usd;
    starting.run({ gap_ids: chosen.map((topic) => topic.gap_id), collection_id: into, cost_micro_usd: perDraft === null ? null : perDraft * k }).then(
      (saved) => { keep(saved); void refresh(); },
      (error: unknown) => {
        const code = error instanceof InvalidRequestError ? error.detail?.code : undefined;
        // The price, the allowance or the model changed since the page read them: read the offer again, which shows why.
        if (code === 'estimate_changed') setRefusal({ price: perDraft });
        else if (error instanceof PlanLimitError || error instanceof ConflictError) setRefusal(undefined);
        else setRefusal({ text: error instanceof InvalidRequestError ? error.message : m.startFailed });
        void refresh();
      },
    );
  };
  const toggle = (gapId: string) => {
    setRefusal(undefined);
    setChoice({ key: choiceKey, ids: choice.ids.includes(gapId) ? choice.ids.filter((one) => one !== gapId) : [...choice.ids, gapId] });
  };
  const chooseAll = (all: boolean) => { setRefusal(undefined); setChoice({ key: choiceKey, ids: all ? open.map((topic) => topic.gap_id) : [] }); };
  const chooseFirst = (n: number) => { setChoice({ key: choiceKey, ids: open.slice(0, n).map((topic) => topic.gap_id) }); setFocusAction((n) => n + 1); };

  const toggleButton = canCreate && (
    <button type="button" disabled={update.isPending} aria-expanded={offer.hidden ? false : undefined}
      onClick={() => update.mutate({ hidden: !offer.hidden })}>{offer.hidden ? m.show : m.notNow}</button>
  );
  const run = progress(offer);
  const drafted = count(offer, 'drafted');
  const skipped = count(offer, 'skipped_covered') + count(offer, 'skipped_closed');
  const failed = count(offer, 'failed');
  const headingId = `${id}-heading`;

  if (offer.hidden) {
    const summary = offer.status === 'waiting' ? m.readingShort : offer.status === 'too_few' ? m.tooFewShort : offer.status === 'ready' ? m.topicCount(offer.topics.length)
      : offer.status === 'running' ? m.drafting(run.done, run.of) : drafted > 0 ? m.ready(drafted) : m.stoppedShort;
    return (
      <section className="kb-import-drafts" aria-labelledby={headingId} data-state={offer.status} data-collapsed="">
        {/* The same first child as the open block, so the toggle keeps its place and its focus. */}
        <span className="sr-only" role="status">{said.text}</span>
        <header className="kb-import-head">
          <div className="kb-import-title"><h3 id={headingId}>{m.collapsed(source)}</h3><p data-quiet="state">{summary}</p></div>
          {toggleButton}
        </header>
      </section>
    );
  }

  const day = formatMonthDay(offer.import_finished_at, timeZone);
  const line = (() => {
    switch (offer.status) {
      case 'waiting': return <><span className="spinner" aria-hidden="true" /><span role="status" data-quiet="state">{m.reading(offer.conversations_read, source)}</span></>;
      case 'too_few': return m.from(source, day);
      case 'done': return <span data-quiet="state">{[drafted > 0 && m.ready(drafted), skipped > 0 && m.skipped(skipped), failed > 0 && m.notDrafted(failed)].filter(Boolean).join(' · ')}</span>;
      case 'stopped': return <span data-quiet="state">{offer.stop_reason === 'stopped' && offer.stopped_by ? m.stoppedBy(offer.stopped_by.name, run.done, run.of)
        : m.stoppedAt(run.done, run.of, offer.stop_reason === 'stopped' ? null : offer.stop_reason)}</span>;
      default: return `${m.from(source, day)} · ${m.solved(offer.conversations_read)}`;
    }
  })();
  const listId = `${id}-topics`;
  const firstQueued = offer.topics.find((topic) => topic.status === 'queued')?.gap_id;
  const markOf = (topic: KBImportDraftsTopic): Mark => {
    if (topic.status === 'queued') return topic.gap_id === firstQueued ? 'drafting' : 'queued';
    if (topic.status === 'pending') return 'unchosen';
    return topic.status;
  };

  return (
    <section className="kb-import-drafts" aria-labelledby={headingId} data-state={offer.status}>
      <span className="sr-only" role="status">{said.text}</span>
      <header className="kb-import-head">
        <div className="kb-import-title">
          <h3 id={headingId}>{m.title}<HelpTip label={m.tipLabel} text={m.tip} /></h3>
          <p>{line}</p>
        </div>
        {toggleButton}
      </header>
      {offer.status === 'waiting' && <ol className="kb-import-topics" aria-hidden="true">{[0, 1, 2].map((row) => (
        <li key={row}><div className="kb-import-topic"><span className="kb-import-mark" /><span className="kb-import-text"><SkeletonLine width="60%" /><SkeletonLine width="30%" /></span></div></li>
      ))}</ol>}
      {offer.topics.length > 0 && offer.status !== 'waiting' && offer.status !== 'too_few' && <>
        {editable && offer.status !== 'done'
          ? <label className="kb-import-all"><AllBox all={k === open.length} some={k > 0} controls={listId} onChange={chooseAll} />{m.all}<span className="kb-import-chosen">{m.chosen(k, open.length)}</span></label>
          : <p className="kb-import-all">{m.topics}<span className="kb-import-chosen">{
            !canCreate ? m.topicCount(offer.topics.length) : offer.status === 'done' ? (failed > 0 ? m.again(failed) : m.topicCount(offer.topics.length))
              : m.chosen(offer.chosen, offer.topics.length)}</span></p>}
        <ol className="kb-import-topics" id={listId} aria-label={m.topics}>{offer.topics.map((topic) => {
          const words = <TopicWords topic={topic} mark={canCreate ? markOf(topic) : undefined} status={offer.status} />;
          if (editable && open.includes(topic)) {
            return <li key={topic.gap_id}><label className="kb-import-topic"><input type="checkbox" checked={choice.ids.includes(topic.gap_id)} onChange={() => toggle(topic.gap_id)} />{words}</label></li>;
          }
          const mark = canCreate && offer.status !== 'ready' ? markOf(topic) : undefined;
          return <li key={topic.gap_id} data-state={mark ?? 'ro'}><div className="kb-import-topic"><span className="kb-import-mark" data-state={mark ?? 'ro'}>{mark && <MarkIcon mark={mark} />}</span>{words}</div></li>;
        })}</ol>
      </>}
      <Foot offer={offer} canCreate={canCreate} k={k} noCollection={noCollection} kept={kept !== undefined} source={source} live={live} into={into} intoName={intoName} pickInto={setPickedCollection}
        run={run} drafted={drafted} skipped={skipped} failed={failed} action={action} busy={starting.pending || update.isPending}
        onStart={start} onStop={() => update.mutate({ status: 'stopped' })} onChooseFirst={chooseFirst} refusal={refusal} canSetAI={holds('ai_settings:update')} />
    </section>
  );
}

// AllBox chooses every topic or none; it reads as mixed while some are chosen.
function AllBox({ all, some, controls, onChange }: { all: boolean; some: boolean; controls: string; onChange: (all: boolean) => void }) {
  return <input type="checkbox" checked={all} aria-controls={controls} aria-checked={some && !all ? 'mixed' : all}
    ref={(box) => { if (box) box.indeterminate = some && !all; }} onChange={() => onChange(!all)} />;
}

function MarkIcon({ mark }: { mark: Mark }) {
  switch (mark) {
    case 'drafting': return <span className="spinner" aria-hidden="true" />;
    case 'drafted': return <CheckIcon />;
    case 'queued': return <ClockIcon />;
    case 'skipped_covered': case 'skipped_closed': return <MinusIcon />;
    case 'failed': return <XIcon />;
    default: return null;
  }
}

// TopicWords is a topic's name (a link once its draft is written) and its counts, with its state while or after it runs.
function TopicWords({ topic, mark, status }: { topic: KBImportDraftsTopic; mark?: Mark; status: KBImportDrafts['status'] }) {
  const state = mark === undefined ? undefined
    : topic.status === 'failed' ? <span data-state="failed">{m.state.failed(topic.error_code)}</span>
      : status === 'ready' ? undefined
        : mark === 'unchosen' ? (status === 'stopped' ? undefined : <span>{m.state.unchosen}</span>)
          : <span>{mark === 'drafting' ? m.state.drafting : mark === 'queued' ? m.state.waiting : mark === 'drafted' ? m.state.drafted : mark === 'skipped_closed' ? m.state.closed : m.state.skipped}</span>;
  return (
    <span className="kb-import-text">
      <span className="kb-import-name">{topic.article ? <a href={`/knowledge/articles/${topic.article.id}`}>{topic.title}</a> : topic.title}</span>
      <span className="kb-import-meta"><span>{m.conversations(topic.conversations)}</span><span>{m.askers(topic.askers)}</span>{state}</span>
    </span>
  );
}

interface FootProps {
  offer: KBImportDrafts; canCreate: boolean; k: number; noCollection: boolean; kept: boolean; source: string; live: { id: string; name: string }[]; into?: string; intoName?: string;
  pickInto: (id: string) => void; run: { done: number; of: number }; drafted: number; skipped: number; failed: number;
  action: RefObject<HTMLButtonElement | null>; busy: boolean; onStart: () => void; onStop: () => void; onChooseFirst: (n: number) => void;
  refusal?: { price?: number | null; text?: string }; canSetAI: boolean;
}

// Foot says where the drafts go, what they cost and the one thing to press, or why it waits.
function Foot({ offer, canCreate, k, noCollection, kept, source, live, into, intoName, pickInto, run, drafted, skipped, failed, action, busy, onStart, onStop, onChooseFirst, refusal, canSetAI }: FootProps) {
  const id = useId();
  const whyId = `${id}-why`;
  const intoId = `${id}-into`;
  if (offer.status === 'waiting') return <div className="kb-import-foot"><p className="kb-import-note">{m.soon}</p></div>;
  if (offer.status === 'too_few') {
    return <div className="kb-import-foot"><Why tone="info">{m.tooFew(source, offer.conversations_read, offer.min_conversations)}</Why></div>;
  }
  if (!canCreate) return <div className="kb-import-foot"><p className="kb-import-note">{m.readOnly}</p></div>;
  const review = `/knowledge?${new URLSearchParams({ status: 'draft', ...(offer.collection_id ? { collection: offer.collection_id } : {}) })}`;
  const intoLine = kept || live.length === 1
    ? (intoName ? <p className="kb-import-into">{m.into} <strong>{intoName}</strong></p> : null)
    : live.length > 1 ? <label className="kb-import-into" htmlFor={intoId}>{m.into} <select id={intoId} value={into} onChange={(event) => pickInto(event.target.value)}>
      {live.map((collection) => <option key={collection.id} value={collection.id}>{collection.name}</option>)}</select></label> : null;
  const error = refusal?.text && <p role="alert" className="error-copy kb-import-why">{refusal.text}</p>;
  const note = <p className="kb-import-note">{m.unpublished}</p>;

  if (offer.status === 'running') {
    const pct = run.of > 0 ? Math.round((run.done / run.of) * 100) : 0;
    return (
      <div className="kb-import-foot">
        {intoLine}
        <div className="kb-import-progress">
          <span>{m.drafting(run.done, run.of)}</span>
          <span className="kb-import-bar" role="progressbar" aria-label={m.progressLabel} aria-valuemin={0} aria-valuemax={run.of} aria-valuenow={run.done}
            aria-valuetext={m.progressText(run.done, run.of)}><span style={{ width: `${pct}%` }} /></span>
        </div>
        <div className="button-row"><button type="button" ref={action} disabled={busy} onClick={onStop}>{m.stop}</button></div>
        {error}
        {note}
      </div>
    );
  }
  // Done with nothing to draft again: the foot gives the result and the way to the drafts.
  if (offer.status === 'done' && failed === 0) {
    return (
      <div className="kb-import-foot">
        {intoLine}
        <p className="kb-import-cost" data-quiet="state"><strong>{m.ready(drafted)}</strong>{skipped > 0 && <span>{m.skipped(skipped)}</span>}</p>
        <div className="button-row"><a className="button primary-action" href={review}>{m.review}</a></div>
        {note}
      </div>
    );
  }

  const { estimate } = offer;
  const perDraft = estimate.per_draft_micro_usd;
  const fits = estimate.fits;
  const usedUp = fits !== null && fits === 0;
  const why = k === 0 ? { info: true, text: <>{m.chooseOne}</> }
    : !offer.ai.on ? { text: canSetAI ? <>{m.aiOffWhy} <a href="/settings/ai">{m.openAI}</a></> : <>{m.aiOffWhy} {m.aiOffAdmin}</> }
      : noCollection ? { text: <>{m.noCollection} <a href="/knowledge">{m.makeCollection}</a></> }
        : usedUp ? { text: <>{m.usedUp} <a href="/settings/ai">{m.addOwnProvider}</a></> }
          : fits !== null && k > fits ? { text: <>{m.fitsWhy(fits, k)} <a href="/settings/ai">{m.addProvider}</a>.{' '}
            <button type="button" className="link-action" onClick={() => onChooseFirst(fits)}>{m.chooseFirst(fits)}</button></> }
            : undefined;
  const cost = !offer.ai.on ? <><strong>{m.noCost}</strong><span>{m.aiOff}</span></>
    : estimate.billed_to === 'workspace' ? <><strong>{k === 0 ? m.noTopic : m.tokens((estimate.input_tokens + estimate.output_tokens) * k, k)}</strong><span>{m.byo}</span></>
      : <><strong>{k === 0 || perDraft === null ? m.noTopic : m.cost(perDraft * k, k)}</strong>
        {estimate.allowance_left_micro_usd !== null && <span>{m.left(estimate.allowance_left_micro_usd)}</span>}</>;
  const label = offer.status === 'stopped' && k > 0 ? m.more(k) : offer.status === 'done' ? m.draftAgain(k) : m.draft(k);
  const press = (
    <button type="button" ref={action} className={offer.status === 'done' ? undefined : 'primary-action'} disabled={why !== undefined || busy}
      aria-describedby={why ? whyId : undefined} onClick={onStart}>{label}</button>
  );
  return (
    <div className="kb-import-foot">
      {intoLine}
      <p className="kb-import-cost" aria-live="polite">{cost}</p>
      <div className="button-row">{press}{offer.status === 'done' && <a className="button primary-action" href={review}>{m.review}</a>}</div>
      {why && <Why id={whyId} tone={why.info ? 'info' : undefined}>{why.text}</Why>}
      {/* Said once the offer is read again with its new price, never with the one the refusal was about. */}
      {refusal?.price !== undefined && perDraft !== null && perDraft !== refusal.price && <Why alert>{m.priceChanged(usd(perDraft * k), k)}</Why>}
      {error}
      {note}
    </div>
  );
}

// Why is a line across the foot that says why the action waits: ink words beside a warning (or info) icon.
function Why({ id, tone, alert, children }: { id?: string; tone?: 'info'; alert?: boolean; children: ReactNode }) {
  return (
    <p className="kb-import-why" id={id} data-tone={tone} data-quiet="state" role={alert ? 'alert' : undefined}>
      {tone === 'info' ? <InfoIcon /> : <TriangleAlertIcon />}<span>{children}</span>
    </p>
  );
}

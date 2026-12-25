import type { ReactNode } from 'react';
import { useQuery } from '@tanstack/react-query';
import { autoAnswerApi } from '../../api/auto-answer';
import type { AutoAnswerReplay } from '../../api/auto-answer';
import type { Backtest, BacktestFilter } from '../../api/backtests';
import { formatDay } from '../../lib/format-date';
import { HelpTip } from '../../ui/help-tip';
import { CheckCircleIcon, InfoIcon, XIcon } from '../../ui/icons';
import { SkeletonLine } from '../../ui/skeleton';
import { retryAnswered } from './backtest-data';
import { modelName, percent } from './backtest-format';
import { backtestMessages } from './backtest-messages';

const m = backtestMessages;
const a = m.autoAnswer;
// The 400 past conversations a check replays (fewer when the workspace has fewer left).
const checkSize = 400;

export interface AutoAnswerReplayProps {
  run: Backtest;
  timezone: string;
  // readsRows: the numbers open the replayed conversations; isAdmin: may start another check; readsSettings: See readiness.
  readsRows: boolean;
  isAdmin: boolean;
  readsSettings: boolean;
  filter: (filter: BacktestFilter, children: ReactNode, className?: string) => ReactNode;
  runLink: (runId: string, children: ReactNode) => ReactNode;
  // onCheck opens #99's run dialog as a check of the workspace ("Run the replay").
  onCheck: () => void;
}

type Verdict = { kind: 'opens' | 'wrong' | 'too_few' | 'model' | 'superseded'; words: string };

// verdict says what this run does for auto-answer: the newest valid check decides; an older one that passed is
// superseded by a newer one with wrong answers; a check on another model than drafts use now does not open it.
function verdictOf(replay: AutoAnswerReplay, timezone: string): Verdict {
  const workspace = replay.workspace;
  const newest = workspace.replay;
  if (replay.opens) return { kind: 'opens', words: a.opens(replay.drafted) };
  if (!replay.decides && newest && newest.run_id !== replay.run_id && replay.wrong === 0 && replay.drafted >= replay.needed) {
    return { kind: 'superseded', words: a.superseded(replay.finished_at ? formatDay(replay.finished_at, timezone) : '', newest.wrong,
      newest.finished_at ? formatDay(newest.finished_at, timezone) : '') };
  }
  if (replay.wrong > 0) return { kind: 'wrong', words: a.keepsOff(replay.wrong, replay.drafted) };
  if (replay.drafted < replay.needed) return { kind: 'too_few', words: a.tooFew(replay.drafted, replay.needed) };
  return { kind: 'model', words: a.model(workspace.drafts_model ?? '') };
}

const icons = { opens: <CheckCircleIcon />, wrong: <XIcon />, too_few: <InfoIcon />, model: <InfoIcon />, superseded: <InfoIcon /> };

// AutoAnswerReplay is "Auto-answer on replay" on the report of a check of the workspace (#281): whether it opens
// auto-answer, its four numbers (each opening those replayed conversations), and the next step. A backtest people
// started, or a run still going, has no card: only a check decides the gate.
export function AutoAnswerReplayCard(props: AutoAnswerReplayProps) {
  const { run, timezone } = props;
  const gateRun = run.purpose === 'auto_answer_gate' && run.state === 'finished';
  const replay = useQuery({ queryKey: ['backtest-auto-answer', run.id], queryFn: () => autoAnswerApi.replay(run.id), enabled: gateRun, retry: retryAnswered });
  if (!gateRun) return null;
  const head = <header><div className="heading-with-tip"><h2 id="bt-auto-gate">{a.title}</h2>
    <HelpTip label={a.title} text={a.tip} link={{ href: a.docs, label: m.learnMore }} /></div>
    {run.finished_at && <span className="results-muted">{formatDay(run.finished_at, timezone)}</span>}</header>;
  const card = (children: ReactNode) => <section className="results-card bt-card bt-auto-gate" aria-labelledby="bt-auto-gate">{head}{children}</section>;
  if (replay.isPending) return card(<div className="bt-skeleton"><SkeletonLine width="60%" /><SkeletonLine width="40%" /><span role="status" className="sr-only">{a.loading}</span></div>);
  if (replay.isError || !replay.data) {
    return card(<div role="alert" className="bt-empty"><p className="error-copy">{a.failed}</p><button type="button" onClick={() => void replay.refetch()}>{a.tryAgain}</button></div>);
  }
  const data = replay.data;
  if (data.not_a_gate !== '') return null;
  if (data.drafted === 0) return card(<p className="results-muted">{a.noReply}</p>);
  const verdict = verdictOf(data, timezone);
  const number = (part: 'drafted' | 'sendable' | 'handed' | 'wrong', n: number, word: string) => {
    const text = String(n);
    if (!props.readsRows || n === 0) return <p className={part === 'wrong' && n > 0 ? 'bt-big bt-cell-wrong' : 'bt-big'}>{text}</p>;
    return props.filter(part === 'drafted' ? {} : { auto_answer: part }, <span aria-label={a.open(n, word)}>{text}</span>, part === 'wrong' ? 'results-number bt-cell-wrong' : 'results-number');
  };
  const cells = [
    ['drafted', data.drafted, a.drafted, a.draftedLine],
    ['sendable', data.sendable, a.sendable, a.sendableLine(percent(data.sendable, data.drafted))],
    ['handed', data.handed, a.handed, a.handedLine],
    ['wrong', data.wrong, a.wrong, a.wrongLine],
  ] as const;
  const button = (label: string, aria?: string) => props.isAdmin && <button type="button" aria-label={aria} onClick={props.onCheck}>{label}</button>;
  const newest = data.workspace.replay;
  const usedUp = data.workspace.history_used_up && data.workspace.gate === 'closed';
  return card(<>
    <p className="bt-verdict" data-verdict={verdict.kind}>{icons[verdict.kind]}<span>{verdict.words}</span></p>
    <div className="bt-three bt-four">{cells.map(([part, n, title, line]) => <div key={part}>
      <p className="results-cell-title">{part === 'wrong' && n > 0 ? <span className="bt-cell-wrong"><XIcon />{title}</span> : title}</p>
      {number(part, n, title.toLowerCase())}
      <p className="results-muted">{line}</p></div>)}</div>
    {data.needs_actions && <p className="results-notice" data-quiet="state"><strong>{a.needsActions(percent(data.needs_action, data.drafted))}</strong>{a.needsActionsRest}
      <a href={a.lookupsHref} target="_blank" rel="noopener">{a.lookups}</a></p>}
    <div className="bt-gate-acts">
      {/* Past conversations used up: no check can run until more are resolved; an earlier check with wrong answers
          (workspace.replay) is linked when this one is not it. */}
      {usedUp && verdict.kind !== 'opens' && verdict.kind !== 'superseded' && <p className="gate-next" data-quiet="state">
        {verdict.kind === 'wrong' ? a.recheck(data.workspace.resolved_to_recheck) : a.recheckOnly(data.workspace.resolved_to_recheck)}
        {newest && newest.run_id !== data.run_id && newest.wrong > 0 && <>{' '}<a href={`/results/backtest/${newest.run_id}?auto_answer=wrong#rows`}>{a.wrongCheck(newest.wrong)}</a></>}</p>}
      {!usedUp && verdict.kind === 'wrong' && <><p className="gate-next" data-quiet="state">{a.next}</p>{button(a.checkAnother(checkSize))}</>}
      {!usedUp && verdict.kind === 'too_few' && button(a.checkAnother(checkSize))}
      {!usedUp && verdict.kind === 'model' && button(a.runForModel, a.runForModelOf(data.workspace.drafts_model ?? ''))}
      {verdict.kind === 'superseded' && newest && props.runLink(newest.run_id, <span className="button">{a.openNewer}</span>)}
      {verdict.kind === 'opens' && props.readsSettings && <a className="results-muted" href="/settings/ai">{a.seeReadiness}</a>}
    </div>
    <dl className="bt-facts bt-facts-two">
      <div><dt>{a.modelLabel}</dt><dd>{modelName(data.model)}<small>{verdict.kind === 'model' ? a.modelThen : a.modelNow}</small></dd></div>
      <div><dt>{a.knowledge}</dt><dd>{a.knowledgeThen}<small>{a.knowledgeLine}</small></dd></div>
    </dl>
  </>);
}

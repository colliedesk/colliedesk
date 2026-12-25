import type { ReactNode } from 'react';
import type { Backtest, BacktestFilter, BacktestProcedureTally } from '../../api/backtests';
import { HelpTip } from '../../ui/help-tip';
import { shares } from './backtest-format';
import { backtestMessages as m } from './backtest-messages';
import './backtest-procedures.css';

const p = m.procedures;
// Fewer scored conversations than this say nothing about a procedure.
const enough = 10;

interface Links {
  filter: (filter: BacktestFilter, children: ReactNode, className?: string) => ReactNode;
}

// A version of a procedure a try read that is no longer the newest.
export interface ChangedProcedure { name: string; tried: number; newest: number }

function Procedure({ row, links, readsRows }: { row: BacktestProcedureTally; links: Links; readsRows: boolean }) {
  const only = { procedure: row.id };
  // A number opens its conversations; 0 has none to open, and without conversations:read none can be.
  const opens = (filter: BacktestFilter, count: number, words: string | number) => (readsRows && count > 0 ? links.filter(filter, words) : words);
  const share = shares(row);
  return <tr>
    <th scope="row">{row.name}<span className="bt-tag-meta">{p.version(row.version)}
      {row.needed_lookup > 0 && <> · {opens({ ...only, cause: 'needed_lookup' }, row.needed_lookup, p.needed(row.needed_lookup))}</>}
      {row.handed_off > 0 && <> · {opens({ ...only, handed_off: true }, row.handed_off, p.handed(row.handed_off))}</>}</span></th>
    <td className="n">{opens(only, row.chosen, row.chosen)}</td>
    {row.scored < enough ? <td className="few" colSpan={4}>{p.few}</td> : <>
      {(['close', 'partly', 'off'] as const).map((score) => <td key={score} className={`n${score === 'close' ? '' : ' hide-sm'}`}>
        {opens({ ...only, score }, row[score], `${share[score]}%`)}</td>)}
      <td className="bar hide-sm"><div className="bt-bar bt-bar-sm" aria-hidden="true">
        {(['close', 'partly', 'off'] as const).map((score) => share[score] > 0 && <i key={score} data-score={score} style={{ width: `${share[score]}%` }} />)}
      </div></td>
    </>}
  </tr>;
}

// ByProcedure says what each procedure came to: how often AI chose it and how close its drafts came. A try also says
// how often any fitted, what was not written, and the way to make one live.
export function ByProcedure({ run, links, readsRows }: { run: Backtest; links: Links; readsRows: boolean }) {
  if (run.by_procedure.length === 0) return null;
  const trial = run.purpose === 'procedures';
  const found = run.by_procedure.reduce((sum, row) => sum + row.chosen, 0);
  const extra = (name: string, note: string, procedure: 'none' | 'failed', count: number) => count > 0 && <tr>
    <th scope="row">{name}</th><td className="n">{readsRows ? links.filter({ procedure }, count) : count}</td><td className="few" colSpan={4}>{note}</td></tr>;
  return <section className="results-card bt-card bt-procedures" aria-labelledby="bt-procedures">
    <header><div className="heading-with-tip"><h2 id="bt-procedures">{p.card}</h2><HelpTip label={p.card} text={p.tip} /></div></header>
    {trial && <p className="bt-found">{p.found} <b>{p.foundOf(found, found + run.counts.no_procedure)}</b> {p.foundTail}</p>}
    <table className="bt-table">
      <thead><tr><th scope="col">{p.head}</th><th scope="col" className="n">{p.usedFor}</th>
        {(['close', 'partly', 'off'] as const).map((score) => <th key={score} scope="col" className={`n${score === 'close' ? '' : ' hide-sm'}`}>{m.score[score]}</th>)}
        <th scope="col" className="bar hide-sm"><span className="sr-only">{m.share}</span></th></tr></thead>
      <tbody>{run.by_procedure.map((row) => <Procedure key={row.id} row={row} links={links} readsRows={readsRows} />)}
        {trial && extra(p.none, p.noneNote, 'none', run.counts.no_procedure)}
        {trial && extra(p.failed, p.failedNote, 'failed', run.counts.pick_failed)}</tbody>
    </table>
    {trial && <p className="results-muted">{p.happy} <a className="link-action" href="/settings/ai#procedures">{p.makeLive}</a></p>}
  </section>;
}

// ProcedureNotices say what a try did not do, and which procedures were edited since.
export function ProcedureNotices({ run, changed }: { run: Backtest; changed: ChangedProcedure[] }) {
  if (run.purpose !== 'procedures') return null;
  const needed = run.by_procedure.some((row) => row.needed_lookup > 0);
  // A suggestion is never scored on the conversations it was written from.
  const left = run.procedure_sources_left_out;
  const one = run.procedures.length === 1 ? run.procedures[0]!.name : undefined;
  if (!needed && changed.length === 0 && left === 0) return null;
  return <div className="results-notices">
    {needed && <div className="results-notice"><p data-quiet="state"><strong>{p.noLookupHead}</strong> {p.noLookupTail}</p></div>}
    {left > 0 && <div className="results-notice"><p data-quiet="state">{p.leftOut(left, one)}</p></div>}
    {changed.map((item) => <div key={item.name} className="results-notice"><p data-quiet="state">{p.changed(item.name, item.tried, item.newest)}</p></div>)}
  </div>;
}

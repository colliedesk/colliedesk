import { useRef, useState } from 'react';
import type { ResultsHistory } from '../../../api/results-history';
import { HelpTip } from '../../../ui/help-tip';
import type { HistoryAccess } from './history-conclusion';
import { CountLink } from './history-links';
import { historyMessages as m, n } from './history-messages';

// How many questions show before "Show more".
const first = 8;

type Question = ResultsHistory['questions'][number];

function Row({ question, row }: { question: Question; row?: (node: HTMLTableRowElement | null) => void }) {
  const { state, article, tickets, replayed, close } = question;
  const title = question.title ?? '';
  const q = m.questions;
  const target = state !== 'none' && article ? `/knowledge/articles/${article.id}` : '/knowledge/gaps';
  return <tr ref={row}>
    <td>{title}</td>
    <td data-col="tickets"><span className="results-narrow">{q.columns.tickets}</span><CountLink result={question.result} label={q.ticketsLabel(tickets, title)}>{n(tickets)}</CountLink></td>
    <td data-col="share"><span className="results-narrow">{q.columns.share}</span>{question.share_percent === 0 && tickets > 0 ? q.underOne : `${question.share_percent}%`}</td>
    <td data-col="close"><span className="results-narrow">{q.columns.close}</span>{replayed === 0 ? <span className="history-none">{q.noneTested}</span> : q.closeOf(close, replayed)}</td>
    <td data-col="state"><span className="history-state" data-state={state}>{q.states[state]}</span></td>
    <td data-col="act"><a href={target} aria-label={q.actionLabel(q.actions[state], title)} className="history-link">{q.actions[state]}</a></td>
  </tr>;
}

// HistoryQuestions is the repeat questions, the most asked first, each with what the help center has for it.
export function HistoryQuestions({ history, access }: { history: ResultsHistory; access: HistoryAccess }) {
  const { articles, questions, questions_total: total } = history;
  const days = history.window?.days ?? 90;
  const [all, setAll] = useState(false);
  // "Show more" is gone once pressed: the focus goes to the first row it added.
  const focusAdded = useRef(false);
  const added = (node: HTMLTableRowElement | null) => {
    if (!node || !focusAdded.current) return;
    focusAdded.current = false;
    node.querySelector('a')?.focus();
  };
  const q = m.questions;
  const sentence = articles.state === 'computing' ? q.reading
    : articles.state === 'import_again' ? q.importAgain
      : articles.state === 'too_few' ? m.proofs.tooFew
        : total === 0 ? q.noneTwice(days)
          : access.knowledge ? undefined : q.noAccess(total);
  if (sentence) {
    return <section className="results-card history-card" aria-labelledby="history-questions">
      <h2 id="history-questions">{q.heading}</h2><p className="history-about">{sentence}</p>
      {articles.state === 'import_again' && access.import && <p><a href="/settings/data" className="history-link">{m.openImport}</a></p>}
    </section>;
  }
  const shown = all ? questions : questions.slice(0, first);
  const more = questions.length - shown.length;
  return <section className="results-card history-card" aria-labelledby="history-questions">
    <header><div className="heading-with-tip"><h2 id="history-questions">{q.heading}</h2><HelpTip label={q.tipLabel} text={q.tip} /></div>
      <p className="results-muted">{q.count(total, days)}</p></header>
    <table className="results-helpcenter-table history-questions" aria-labelledby="history-questions">
      <thead><tr><th scope="col">{q.columns.question}</th><th scope="col">{q.columns.tickets}</th><th scope="col">{q.columns.share}</th><th scope="col">{q.columns.close}</th>
        <th scope="col" data-col="state">{q.columns.state}</th><th scope="col" data-col="act"><span className="sr-only">{q.columns.action}</span></th></tr></thead>
      <tbody>{shown.map((question, index) => <Row key={question.id} question={question} row={index === first ? added : undefined} />)}</tbody>
    </table>
    {(more > 0 || shown.length < total) && <div className="history-more">
      {more > 0 && <button type="button" onClick={() => { focusAdded.current = true; setAll(true); }}>{q.showMore(more)}</button>}
      <span>{q.showing(shown.length, total)}</span>
      {more === 0 && access.knowledge && <a href="/knowledge/gaps" className="history-link">{q.rest}</a>}
    </div>}
  </section>;
}

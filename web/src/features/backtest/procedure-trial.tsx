import { useEffect, useId, useRef, useState } from 'react';
import { useQuery, useQueryClient } from '@tanstack/react-query';
import { Link, useNavigate } from '@tanstack/react-router';
import type { AIProcedure } from '../../api/ai-procedures';
import { backtestsApi } from '../../api/backtests';
import { InvalidRequestError } from '../../api/client';
import { useCreateMutation } from '../../api/use-create';
import { Dialog, Field } from '../../ui/dialog';
import { SearchIcon, UserIcon } from '../../ui/icons';
import { errorCode } from './backtest-data';
import { backtestMessages as m } from './backtest-messages';

const p = m.procedures;
// So the cost stays near the top of the dialog.
const shownAtFirst = 5;

// The dialog that tries procedures on past conversations: which ones, how many conversations, and the most it can cost
// before anything is sent. Its list's styles are the Procedures tab's own (procedures.css), which is where it opens.
export function ProcedureTrialDialog({ procedures, only, onClose, onAddProvider }: {
  procedures: AIProcedure[]; only?: string; onClose: () => void; onAddProvider: () => void;
}) {
  const id = useId();
  const navigate = useNavigate();
  const client = useQueryClient();
  // The one it was opened from is among those shown at first.
  const [order] = useState(() => (procedures.findIndex((item) => item.id === only) >= shownAtFirst
    ? [...procedures].sort((a, b) => Number(b.id === only) - Number(a.id === only)) : procedures));
  const [ticked, setTicked] = useState<ReadonlySet<string>>(() => new Set(only ? [only] : procedures.map((item) => item.id)));
  const [all, setAll] = useState(false);
  const [typed, setTyped] = useState('');
  const [size, setSize] = useState<number>();
  // The typed number is asked for once typing pauses.
  useEffect(() => {
    const value = Number.parseInt(typed, 10);
    const timer = setTimeout(() => setSize(Number.isFinite(value) && value >= 1 ? Math.min(value, 1000) : undefined), 300);
    return () => clearTimeout(timer);
  }, [typed]);
  const picked = order.filter((item) => ticked.has(item.id));
  const asked = { purpose: 'procedures' as const, procedures: picked.map((item) => item.id), sample_size: size };
  const estimate = useQuery({ queryKey: ['backtest-estimate', 'procedures', size ?? null, asked.procedures.join(',')],
    queryFn: () => backtestsApi.estimate(asked), enabled: picked.length > 0, retry: false });
  // With none ticked, or while another choice is read, the last estimate keeps its numbers.
  const last = useRef(estimate.data);
  if (estimate.data) last.current = estimate.data;
  const shown = estimate.data ?? last.current;
  const [refusal, setRefusal] = useState<{ code: string; message: string }>();
  const alertRef = useRef<HTMLParagraphElement>(null);
  const start = useCreateMutation({
    create: (body: typeof asked & { estimate_micro_usd: number | null }, key: string) => backtestsApi.start(body, key),
    onSuccess: (run) => {
      client.setQueryData(['backtest', run.id], run);
      void client.invalidateQueries({ queryKey: ['backtests'] });
      onClose();
      void navigate({ to: '/results/backtest/$runId', params: { runId: run.id } });
    },
    onError: (error) => {
      const code = errorCode(error) ?? 'failed';
      setRefusal({ code, message: error.message });
      if (code === 'backtest_estimate_changed') void estimate.refetch();
      requestAnimationFrame(() => alertRef.current?.focus());
    },
  });
  const onServer = (shown?.recipients ?? []).some((item) => item.source === 'server');
  const cost = shown?.estimate_micro_usd ?? null;
  const count = shown?.sample_size ?? 0;
  const left = shown?.procedure_sources_left_out ?? 0;
  const blocked = !estimate.data || picked.length === 0 || count === 0 || !estimate.data.enough_replies || estimate.data.allowance_short !== null
    || start.isPending || refusal?.code === 'backtest_running';
  const submit = () => {
    if (!estimate.data || blocked) return;
    setRefusal(undefined);
    start.mutate({ ...asked, estimate_micro_usd: estimate.data.estimate_micro_usd });
  };
  const toggle = (procedure: string) => setTicked((set) => {
    const next = new Set(set);
    if (!next.delete(procedure)) next.add(procedure);
    return next;
  });
  return (
    <Dialog title={p.tryTitle} help={p.tryHelp} onClose={onClose} onSubmit={submit} closeLabel={m.cancel} className="ai-dialog"
      footer={<><button type="button" className="ghost" onClick={onClose}>{m.cancel}</button>
        <button type="submit" className="primary-action" disabled={blocked}>{cost !== null && onServer ? p.tryFor(m.usd(cost)) : p.tryCount(count)}</button></>}>
      {refusal && <p role="alert" tabIndex={-1} ref={alertRef} className="error-copy">{refusal.code === 'backtest_estimate_changed' ? m.estimateChanged
        : refusal.code === 'backtest_running' ? <>{m.alreadyRunning} <Link to="/results/backtest" onClick={onClose}>{m.openIt}</Link></> : refusal.message}</p>}
      {estimate.isError && (estimate.error instanceof InvalidRequestError ? <p role="alert" className="error-copy">{estimate.error.message}</p>
        : <div role="alert" className="bt-estimate-failed"><p className="error-copy">{m.estimateFailed}.</p>
          <button type="button" onClick={() => void estimate.refetch()}>{m.retry}</button></div>)}
      <fieldset className="pr-pick"><legend className="sr-only">{p.pick}</legend>
        <div className="pr-pick-head"><span className="field-label" aria-hidden="true">{p.pick}</span><span>
          <button type="button" className="link-button" onClick={() => setTicked(new Set(order.map((item) => item.id)))}>{p.selectAll}</button>
          <button type="button" className="link-button" onClick={() => setTicked(new Set())}>{p.clear}</button></span></div>
        {(all ? order : order.slice(0, shownAtFirst)).map((item) => <label key={item.id} className="check-row">
          <input type="checkbox" checked={ticked.has(item.id)} onChange={() => toggle(item.id)} />
          <span>{item.name} <small>{p.pickVersion(item.version)}{item.live_version === null ? p.notLive : item.version > item.live_version ? p.liveIs(item.live_version) : ''}</small></span>
        </label>)}
        {!all && order.length > shownAtFirst && <button type="button" className="link-button" onClick={() => setAll(true)}>{p.showAll(order.length)}</button>}
      </fieldset>
      <Field label={m.sizeLabel} id={`${id}-size`} help={shown ? [m.sizeHelp(shown.available), left > 0 && p.leaves(left)].filter(Boolean).join(' ') : undefined}>
        {(attrs) => <input {...attrs} autoFocus type="number" inputMode="numeric" min={1} max={1000} placeholder={String(shown ? Math.min(200, shown.available) : 200)} value={typed}
          onChange={(event) => setTyped(event.target.value)} />}
      </Field>
      {shown?.allowance_short && <p className="warning-note" role="alert">{m.allowanceShort(m.usd(shown.allowance_short.left_micro_usd), shown.allowance_short.replays,
        m.usd(shown.allowance_short.needed_micro_usd))} <button type="button" className="link-button" onClick={onAddProvider}>{m.addOwnProvider}</button></p>}
      {shown?.capped_to !== null && shown?.capped_to !== undefined && <p className="warning-note">{m.allowanceCut(shown.capped_to)}</p>}
      {shown && !shown.enough_replies && <p className="warning-note">{(left > 0 ? p.leftToTry : p.notEnough)(shown.available, shown.min_replies)}</p>}
      {shown && <dl className="bt-facts" aria-busy={picked.length > 0 && estimate.isFetching}>
        <div><dt>{m.calls}</dt><dd>{p.atMost(shown.calls)}<small>{p.perConversation}</small></dd></div>
        <div><dt>{m.cost}</dt><dd>{cost !== null ? p.atMost(m.usd(cost)) : onServer ? m.costUnpriced : m.costOnKey}
          {onServer && shown.allowance && <small>{p.month(m.usd(shown.allowance.left_micro_usd), m.usd(shown.allowance.limit_micro_usd))}</small>}</dd></div>
        <div><dt>{m.time}</dt><dd>{m.timeValue(Math.max(shown.minutes, 1))}<small>{p.leave}</small></dd></div>
      </dl>}
      <ul className="pr-facts">
        {picked.some((item) => item.tools.length > 0) && <li><SearchIcon /><span>{p.noLookups}</span></li>}
        <li><UserIcon /><span>{p.nothingSent}</span></li>
      </ul>
    </Dialog>
  );
}

import { useQuery } from '@tanstack/react-query';
import { aiApi } from '../../api/ai';
import { InvalidRequestError, NotFoundError, PlanLimitError } from '../../api/client';
import { backtestsApi } from '../../api/backtests';
import { retryQuery } from '../../query-client';
import type { Backtest, BacktestEstimate, BacktestList } from '../../api/backtests';

// What the report, the Results card, the import line and the Settings tab read alike. No words and no styles here:
// the entries (backtest-entry.tsx) and the report part (backtest-route.tsx) each bring their own.

// A run is live while it waits for its turn (queued, or waiting for the model before it in a comparison) or replays;
// the pages read it every 3 seconds until it ended.
export const isLive = (run: Pick<Backtest, 'state'> | undefined) => run !== undefined && (run.state === 'queued' || run.state === 'running' || run.state === 'waiting');
// groupLive: the run, or another model of its comparison, is live.
export const groupLive = (run: Backtest | undefined) => run !== undefined && (isLive(run) || run.group.some((entry) => isLive(entry)));

// isNotFound is a 404: what a link names is not in this workspace (deleted, or another workspace's; the API answers both alike).
export const isNotFound = (error: unknown) => error instanceof NotFoundError || (error instanceof InvalidRequestError && error.detail?.code === 'not_found');

// errorCode is the code of a refusal (409 backtest_running, backtest_estimate_changed, 400 ai_feature_off…).
export const errorCode = (error: unknown) => (error instanceof InvalidRequestError && typeof error.detail?.code === 'string' ? error.detail.code : undefined);

// retryAnswered is the app's retry for the backtest's reads, which take a 404 (not there, or another workspace's: the
// API answers both alike) and any 402 as their answer: asking again would get the same. Other pages keep the app's.
export const retryAnswered = (failures: number, error: Error) => !(error instanceof NotFoundError) && !(error instanceof PlanLimitError) && retryQuery(failures, error);

export function useBacktestRuns(enabled = true) {
  return useQuery({ queryKey: ['backtests'], queryFn: backtestsApi.list, enabled, retry: retryAnswered,
    refetchInterval: (query) => (query.state.data?.items.some(isLive) ? 3_000 : false) });
}

// backtests are the runs that replay the drafts: a try of procedures is no backtest of them.
export const backtests = (items: Backtest[]) => items.filter((item) => item.purpose !== 'procedures');

// useNoBacktest says no backtest of the drafts ran yet: the card on Results has no number, only its next step.
export function useNoBacktest(enabled: boolean): boolean {
  const runs = useBacktestRuns(enabled);
  return runs.data !== undefined && backtests(runs.data.items).length === 0;
}

// Why no run can start, before one did, and its one next step (an admin's): no provider at all, the Reply drafts
// feature without a model (a backtest drafts on it), another refusal in its own words, or a failed read.
export type OfferBlock = 'add_provider' | 'pick_drafts' | 'refused' | 'failed';

export function useBacktestOffer(enabled: boolean) {
  const estimate = useQuery({ queryKey: ['backtest-estimate', null, 'as_of_reply'], queryFn: () => backtestsApi.estimate({}), enabled, retry: false });
  const settings = useQuery({ queryKey: ['ai-settings'], queryFn: aiApi.settings, enabled: enabled && estimate.isError });
  const refusal = estimate.error instanceof InvalidRequestError ? estimate.error : undefined;
  const hasProvider = Boolean(settings.data && ((settings.data.server?.models.draft?.length ?? 0) > 0 || settings.data.providers.length > 0));
  const blocked: OfferBlock | undefined = !estimate.isError ? undefined : settings.data && !hasProvider ? 'add_provider'
    : errorCode(refusal) === 'ai_feature_off' ? 'pick_drafts' : refusal ? 'refused' : 'failed';
  // Until the settings are read after a refusal, no block is told: it could name the wrong one.
  const waiting = enabled && (estimate.isPending || (estimate.isError && Boolean(refusal) && settings.isPending));
  return { estimate, blocked: waiting ? undefined : blocked, waiting, message: refusal?.message ?? '', retry: () => void estimate.refetch() };
}
export type Offer = ReturnType<typeof useBacktestOffer>;

// What a workspace with no run yet is told (an admin; the others are told an admin can run one).
export type NoRun =
  | { kind: 'blocked'; block: OfferBlock; message: string }
  | { kind: 'allowance'; left: number; needed: number; replays: number }
  | { kind: 'allowance_sort'; left: number }
  | { kind: 'nothing' }
  | { kind: 'own_key'; estimate: BacktestEstimate; importFinishedAt: string }
  // sortOnly: too few replies to replay; a run sorts the inbox instead.
  | { kind: 'offer'; estimate: BacktestEstimate; draftsOff: boolean; sortOnly: boolean };

// noRun decides it from the list's first_run (why the run after an import did not start by itself) and the estimate.
// The allowance comes before "Nothing to replay yet": a run the allowance cuts to 0 is not an empty workspace.
export function noRun(list: BacktestList, offer: Offer): NoRun | undefined {
  if (offer.blocked) return { kind: 'blocked', block: offer.blocked, message: offer.message };
  const estimate = offer.estimate.data;
  if (!estimate) return undefined;
  if (estimate.allowance_short) {
    return { kind: 'allowance', left: estimate.allowance_short.left_micro_usd, needed: estimate.allowance_short.needed_micro_usd, replays: estimate.allowance_short.replays };
  }
  // With no reply to replay, a run sorts: an allowance that cannot pay for one sort stops it too.
  if (estimate.sample_size === 0 && estimate.sorting?.capped_to === 0) return { kind: 'allowance_sort', left: estimate.allowance?.left_micro_usd ?? 0 };
  // No conversation to replay and none to sort (an empty workspace): the next step is an import.
  if (estimate.available === 0 && (estimate.sorting?.sort_size ?? 0) === 0) return { kind: 'nothing' };
  if (list.first_run?.reason === 'own_key') return { kind: 'own_key', estimate, importFinishedAt: list.first_run.import_finished_at };
  return { kind: 'offer', estimate, draftsOff: list.first_run?.reason === 'drafts_off', sortOnly: !estimate.enough_replies };
}

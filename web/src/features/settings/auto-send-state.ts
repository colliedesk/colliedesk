import type { AutoAnswerArticleGate, AutoAnswerReadiness } from '../../api/auto-answer';

// What Settings knows of auto-answer when an admin picks Auto: the readiness of the workspace and its articles, read once
// by the route and shared by the level, its dialog and the list under it.
// readsRows: the person may open a check's replayed conversations (conversations:read), so its numbers are links.
export interface AutoSendState { readiness?: AutoAnswerReadiness; loading: boolean; failed: boolean; retry: () => void; readsRows?: boolean }

// readyArticles are the articles AI may send from now: each open, and the workspace open too.
export const readyArticles = (readiness?: AutoAnswerReadiness): AutoAnswerArticleGate[] =>
  (readiness && readiness.workspace.gate === 'open' ? readiness.articles.filter((article) => article.gate === 'open' && article.public) : []);

// workspaceLockText says what the workspace's check needs, in the state it is in (Settings and the channel tab).
export function workspaceLock(readiness?: AutoAnswerReadiness): { kind: 'check' | 'checking' | 'wrong' | 'too_few' | 'model' | 'used_up'; drafted: number; wrong: number; model: string; now: string; recheck: number } {
  const workspace = readiness?.workspace;
  const replay = workspace?.replay;
  const base = { drafted: replay?.drafted ?? 0, wrong: replay?.wrong ?? 0, model: replay?.model ?? '', now: workspace?.drafts_model ?? '', recheck: workspace?.resolved_to_recheck ?? 0 };
  if (replay && replay.finished_at === null) return { kind: 'checking', ...base };
  const missing = workspace?.missing[0];
  if (missing === 'replay_wrong') return { kind: 'wrong', ...base };
  // Past conversations used up: no check can run until more are resolved, whatever the last one found.
  if (workspace?.history_used_up && workspace.gate === 'closed') return { kind: 'used_up', ...base };
  if (missing === 'replay_too_few') return { kind: 'too_few', ...base };
  if (missing === 'replay_model') return { kind: 'model', ...base };
  return { kind: 'check', ...base };
}

export type AutoLock = NonNullable<AutoAnswerReadiness['auto_send']['locked_reason']> | 'unknown';

// autoLock says why Auto cannot be picked: the first reason the server names, in the order an admin fixes them (the
// sender check, the workspace's check on past conversations, no article ready). Unknown readiness (loading, failed)
// locks it too; the dialog would have nothing to list.
export function autoLock(state?: AutoSendState): AutoLock | undefined {
  const readiness = state?.readiness;
  if (!readiness) return 'unknown';
  return readiness.auto_send.locked_reason ?? undefined;
}

import type { AutoAnswerArticleGate, AutoAnswerReadiness } from '../../api/auto-answer';

// What Settings knows of auto-answer when an admin picks Auto: the readiness of the workspace and its articles, read once
// by the route and shared by the level, its dialog and the list under it.
export interface AutoSendState { readiness?: AutoAnswerReadiness; loading: boolean; failed: boolean; retry: () => void }

// readyArticles are the articles AI may send from now: each open, and the workspace open too.
export const readyArticles = (readiness?: AutoAnswerReadiness): AutoAnswerArticleGate[] =>
  (readiness && readiness.workspace.gate === 'open' ? readiness.articles.filter((article) => article.gate === 'open' && article.public) : []);

export type AutoLock = NonNullable<AutoAnswerReadiness['auto_send']['locked_reason']> | 'unknown';

// autoLock says why Auto cannot be picked: the first reason the server names, in the order an admin fixes them (the
// sender check, the workspace's check on past conversations, no article ready). Unknown readiness (loading, failed)
// locks it too; the dialog would have nothing to list.
export function autoLock(state?: AutoSendState): AutoLock | undefined {
  const readiness = state?.readiness;
  if (!readiness) return 'unknown';
  return readiness.auto_send.locked_reason ?? undefined;
}

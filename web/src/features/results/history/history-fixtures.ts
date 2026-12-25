import type { ResultsHistory } from '../../../api/results-history';

// A history as the server sends it, for tests.
const snapshot = '11111111-1111-4111-8111-111111111111';
const at = (metric: string) => `${snapshot}:history.${metric}`;
const counted = (count: number, metric: string) => ({ count, result: at(metric) });

const stepURL = { import: '/settings/data', answers: '/knowledge/gaps', invite: '/settings/members', domain: '/knowledge/settings', email: '/settings/channels', cancel: null };

export function historyFixture(overrides: Partial<ResultsHistory> = {}): ResultsHistory {
  return {
    state: 'ready', source_name: 'Freshdesk', snapshot_id: snapshot, computed_at: '2026-10-23T11:20:00Z',
    window: { from: '2026-07-25T09:00:00Z', to: '2026-10-23T09:00:00Z', days: 90 },
    minutes: { value: 12, from: 'time_entries', measured: 12, sample: counted(40, 'timed') },
    articles: { state: 'ready', progress: null, tickets: counted(120, 'article'), tickets_a_month: 40, hours_a_month: 8, uncovered: counted(30, 'uncovered') },
    drafts: {
      state: 'ready', stopped: false, progress: null, backtest_id: '33333333-3333-4333-8333-333333333333', scored: counted(200, 'scored'), close: counted(122, 'close'),
      partly: counted(50, 'partly'), off: counted(28, 'off'), close_percent: 61, tickets: counted(340, 'other'), tickets_a_month: 70, hours_a_month: 7,
    },
    hours_a_month: 15,
    totals: { tickets: counted(620, 'tickets'), questions: 12, repeat_tickets: counted(240, 'repeat'), drafts_ready: 5, articles_still_asked: 2, still_asked_tickets: counted(18, 'still_asked') },
    questions: [{ id: '44444444-4444-4444-8444-444444444444', title: 'How do I reset my password?', tickets: 42, share_percent: 7, replayed: 12, close: 9, state: 'draft', article: null, result: at('question.44444444-4444-4444-8444-444444444444') }],
    questions_total: 12,
    measured: null,
    switch: {
      steps: (['import', 'answers', 'invite', 'domain', 'email', 'cancel'] as const).map((key) => ({ key, status: key === 'import' ? 'done' : 'todo', detail: null, count: key === 'answers' ? 5 : null, url: stepURL[key] })),
      renews_on: null, cancelled_at: null,
    },
    ...overrides,
  };
}

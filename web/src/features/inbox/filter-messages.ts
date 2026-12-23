import { channelUI } from '../../channels/registry';

// Wording of the Filter menu, the filter chips and the saved views menu. It loads with those lazy parts
// of the inbox, not with the first screen; the words the first screen shows stay in src/messages.ts.
export const filterMessages = {
  // How a conversation started without a channel; a channel type's label is its registry entry's (channelLabel).
  origins: { imported: 'Imported', agent: 'Started by the team', problem_report: 'Problem report', article_feedback: 'Article feedback' } as Record<string, string>,
  priority: 'Priority',
  assignee: 'Assignee',
  anyoneAssigned: 'Assigned to anyone',
  tags: 'Tags',
  // A tag chip names one tag.
  tag: 'Tag',
  matchAllTags: 'Has every chosen tag',
  noTags: 'No tags yet.',
  awaitingOptions: { team: 'Waiting on us', customer: 'Waiting on the customer' },
  channel: 'Channel',
  // A type with two or more channels lists them, so one mailbox or form can be chosen.
  channelsOf: (type: string) => `${type} channels`,
  removedChannel: (name: string) => `${name} (removed)`,
  source: 'Source',
  sources: { imported: 'Imported', native: 'Created in Colliedesk' },
  attention: 'Needs attention',
  hasPendingDraft: 'Reply draft waiting to be sent',
  noPendingDraft: 'No reply draft waiting',
  deliveryFailed: 'Reply delivery failed',
  noDeliveryFailed: 'No failed delivery',
  aiToCheck: 'AI sent · to check',
  organization: 'Organization',
  targets: 'Targets',
  targetStates: { overdue: 'Overdue', due_soon: 'Due soon' } as Record<'overdue' | 'due_soon', string>,
  reference: 'Reference',
  contact: 'Customer',
  created: 'Created',
  updated: 'Last activity',
  dateRange: (from?: string, to?: string) => (from && to ? `${from} to ${to}` : from ? `from ${from}` : `until ${to}`),
  active: 'Active filters',
  remove: (label: string) => `Remove filter ${label}`,
  clearAll: 'Clear',
  countedIn: (metric: string, window: string) => `Counted in: ${metric}, ${window}`,
  countedInSide: (metric: string, side: string, range: string) => `Counted in: ${metric}, ${side}, ${range}`,
  anyStatus: 'The conversations behind this number, in any status.',
  resultWindows: { '30d': 'last 30 days', '7d': 'last 7 days' } as Record<string, string>,
  resultMetrics: {
    first_response: 'First response', first_response_waiting: 'Waiting for a first reply', resolution: 'Time to resolve', unresolved: 'Not resolved or still settling',
    without_resolve_time: 'Without a resolve time', reopened: 'Reopened within 7 days', volume: 'Conversations per week', handle: 'Handle time',
    ai_sent_unchanged: 'AI drafts sent nearly unchanged', ai_sent_edited: 'AI drafts sent after edits', ai_discarded: 'AI drafts discarded',
    ai_shadow_precision: 'AI would have sent: labelled', ai_shadow_right: 'AI would have sent: sent unchanged', ai_shadow_wrong: 'AI would have sent: edited or not used',
    ai_auto_sent: 'Replies AI sent by itself', ai_auto_checked_right: 'AI replies checked right', ai_auto_checked_wrong: 'AI replies checked wrong',
    ai_auto_to_check: 'AI replies to check', ai_auto_confirmed: 'Questions AI resolved by itself', ai_auto_didnt: 'AI replies the customer said did not help',
    satisfaction_good: 'Good ratings', satisfaction_bad: 'Bad ratings', satisfaction_rated: 'Ratings', satisfaction_asked: 'Rating requests sent',
    ai_shadow_unlabelled: 'AI would have sent: no label', ai_shadow_would_send: 'AI would have sent by itself', ai_shadow_eligible: 'Automatic drafts for emails that needed a reply',
  } as Record<string, string>,
  // A number of "In your history" (`result=<snapshot>:history.<metric>`).
  yourHistory: 'your history',
  historyMetrics: {
    tickets: 'Imported tickets', repeat: 'Tickets that repeat a question', article: 'Tickets an article answers', uncovered: 'Repeat tickets with no article yet',
    still_asked: 'Tickets about a published article', other: 'Other solved tickets', timed: 'Conversations with logged time', scored: 'Past tickets drafted by AI',
    close: 'AI drafts close', partly: 'AI drafts partly close', off: 'AI drafts off', question: 'One repeat question',
  } as Record<string, string>,
  backToResults: 'Back to Reports',
  // A count of the team report (`report=<metric>:<from>:<to>[:row]`): its column, its row and its days.
  reportMetrics: { created: 'Team report, created', answered: 'Team report, answered', waiting: 'Team report, waiting', resolved: 'Team report, resolved' } as Record<string, string>,
  noTag: 'No tag',
  // What the customer said when last asked for a rating (Reports links and saved views; no control in the menu).
  rating: 'Rating',
  ratings: { good: 'Good', bad: 'Bad', unrated: 'No answer yet', asked: 'Asked', none: 'Not asked' } as Record<string, string>,
  rated: 'Rated',
  ratedAfter: (day: string) => `after ${day}`,
  ratedBefore: (day: string) => `before ${day}`,
  unassignedAgent: 'Unassigned',
  unknownAgent: 'Former teammate',
  unknownTag: 'Deleted tag',
  selectedContact: 'Selected customer',
} as const;

// channelLabel names how a conversation started: the channel type's label, or the origin's.
export const channelLabel = (value: string): string => channelUI(value)?.label ?? filterMessages.origins[value] ?? value;

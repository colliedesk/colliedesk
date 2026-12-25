import type { SetupStepKey } from '../../api/schemas';

export const setupMessages = {
  progress: (done: number, total: number) => `${done} of ${total}`,
  progressLabel: 'Setup progress',
  // Quick start's two groups, and the link that leaves the second one out.
  setUp: 'Set up',
  tryMore: 'Try more',
  skip: 'Skip these',
  unskip: 'Show these',
  recommended: 'Recommended',
  done: 'Done',
  title: {
    email: 'Receive customer email',
    import: 'Import from Freshdesk',
    ai_drafts: 'Turn on AI drafts',
    reply_targets: 'Set reply targets',
    agent: 'Connect your AI agent',
    invite: 'Invite your team',
    saved_replies: 'Add a saved reply',
    tags: 'Add reason tags',
    first_reply: 'Answer your first email',
  } satisfies Record<SetupStepKey, string>,
  // The empty inbox's button for the step it offers.
  emptyInboxAction: { email: 'Connect your support email' } as Partial<Record<SetupStepKey, string>>,
  // Minutes it takes, shown while a step is still to do.
  time: { email: '5 min', import: '10 min', ai_drafts: '1 min', reply_targets: '1 min', agent: '3 min', invite: '1 min', saved_replies: '3 min', tags: '1 min', first_reply: '2 min' } satisfies Record<SetupStepKey, string>,
  // The words under a step's title, by the state the server reports. Unknown states say nothing.
  state: {
    email: { none: 'Connect the address your customers write to', waiting: 'Waiting for the first email', working: 'Done', needs_attention: 'Needs attention' },
    import: { none: 'Moves your history over', running: 'Importing', done: 'Done' },
    ai_drafts: { none: 'A draft waits in each new conversation', nothing_to_read: 'Better after an import or an article', unavailable: 'Nothing to do: no built-in AI on this server', on: 'Done' },
    reply_targets: { none: 'Today puts the closest deadline first', on: 'Done' },
    agent: { none: 'Let Claude, ChatGPT or Cursor work the queue', connected: 'Done' },
    invite: { alone: 'Just you so far', invited: 'Invite sent', joined: 'Done' },
    saved_replies: { none: 'Answer common questions in one click', added: 'Done' },
    tags: { none: 'See why customers write in', added: 'Fewer than 3 tags so far' },
    first_reply: { none: 'Not yet', sent: 'Done' },
  } satisfies Record<SetupStepKey, Record<string, string>>,
};

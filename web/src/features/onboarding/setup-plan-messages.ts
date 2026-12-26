import type { MigrationTool, OnboardingAnswers } from '../../api/schemas';

// Words of the setup plan (#242): the plan page, About your team, Move my data for me and the two new steps. They load
// with the setup flow's chunk (and Quick start's), never in the first bundle.
export const planMessages = {
  title: 'Your setup plan',
  editAnswers: 'Edit answers',
  empty: 'Tell us about your team to tailor this plan.',
  answerQuestions: 'Answer 2 questions',
  progress: (done: number, total: number, dismissed: number) => `${done} of ${total} done${dismissed > 0 ? ` · ${dismissed} dismissed` : ''}`,
  progressLabel: 'Setup plan progress',
  stepsLabel: 'Plan steps',
  tryReply: 'Send your first reply now',
  tryMore: 'Try more',
  start: 'Start',
  startStep: (title: string) => `Start: ${title}`,
  complete: 'Your plan is complete.',
  openInbox: 'Open the inbox',
  openPlan: 'Open your setup plan',
  dismiss: 'Dismiss',
  bringBack: 'Bring back',
  dismissed: 'Dismissed',
  done: 'Done',
  attention: 'Needs attention',
  dismissedNow: (title: string) => `Dismissed: ${title}.`,
  broughtBack: (title: string) => `Brought back: ${title}.`,
  dismissFailed: 'Could not dismiss this step. Try again.',
  bringBackFailed: 'Could not bring this step back. Try again.',
  joined: (done: number, total: number) => `${done} of ${total} joined`,
  requested: (day: string) => `Requested on ${day}. We will email you.`,
  // The step names the answers call for (the server's names alike, server/internal/store/setup-plan.go).
  importTitle: { freshdesk: 'Import from Freshdesk', helpscout: 'Import from Help Scout', zendesk: 'Move your Zendesk data', other: 'Move your data', unknown: 'Import your history' },
  importLead: { helpscout: 'We move your Help Scout inbox for you.', zendesk: 'We move your Zendesk tickets for you.', other: 'We move your tickets from your help desk.' } as Partial<Record<MigrationTool, string>>,
  importMissing: 'Send the request above to continue.',
  inviteOne: 'Invite your teammate',
  inviteMany: (n: number) => `Invite your ${n} teammates`,
};

const noAnswer = 'No answer';

// The questions of About your team, and the three that Move my data for me asks: tickets, renewal and pains.
export const aboutMessages = {
  title: 'About your team',
  lead: 'Your setup plan follows these two answers.',
  leadEdit: 'Change or clear any answer. Your setup plan follows.',
  people: 'How many people answer support?',
  tool: 'What do you use for support today?',
  noAnswer,
  skip: 'Skip',
  seePlan: 'See your plan',
  save: 'Save and go back to your plan',
  saving: 'Saving…',
  tryAgain: 'Try again',
  missing: 'Answer one to continue, or skip.',
  failed: 'Your answers were not saved. Try again, or skip.',
  failedEdit: 'Your answers were not saved. Try again.',
  numberInvalid: 'Enter a number from 1 to 1000.',
  teamSize: 'Team size',
  // The quick picks fill the first number of their range into the box, which stays editable.
  sizes: [{ label: '1', value: 1, max: 1 }, { label: '2–3', value: 2, max: 3 }, { label: '4–6', value: 4, max: 6 }, { label: '7–10', value: 7, max: 10 }, { label: '11+', value: 11, max: 1000 }],
  number: 'Number of people',
  tools: { freshdesk: 'Freshdesk', helpscout: 'Help Scout', zendesk: 'Zendesk', email_only: 'Only an email inbox', other: 'Something else' } satisfies Record<NonNullable<OnboardingAnswers['current_tool']>, string>,
  tickets: { under_100: 'Under 100', '100_500': '100–500', '500_2000': '500–2,000', over_2000: 'Over 2,000' } satisfies Record<NonNullable<OnboardingAnswers['tickets_per_month']>, string>,
  pains: {
    cost: 'The price', slow_replies: 'Slow replies', too_complex: 'Too complex to use', missing_features: 'Missing features', switching_effort: 'The work of switching', other: 'Something else',
  } satisfies Record<NonNullable<OnboardingAnswers['pain']>, string>,
};

export const moveMessages = {
  title: 'Move my data for me',
  tipLabel: 'moving your data',
  tip: 'We copy your tickets, replies, contacts and attachments, then send a report that proves nothing was lost.',
  lead: 'We move it for you and email you when it is done.',
  open: 'Move my data for me',
  helpDesk: 'Help desk',
  tools: { freshdesk: 'Freshdesk', helpscout: 'Help Scout', zendesk: 'Zendesk', other: 'Other' } satisfies Record<MigrationTool, string>,
  tickets: 'Tickets a month (optional)',
  renewal: 'Month your current plan renews (optional)',
  pain: 'What hurts most today (optional)',
  noAnswer,
  toolName: 'Name of your help desk',
  toolNameMissing: 'Enter the name of your help desk.',
  consequence: 'We email you within one working day.',
  cancel: 'Cancel',
  mailUnavailableBefore: 'We could not send it from here. Email ',
  mailUnavailableAfter: '.',
  rateLimited: 'You just sent one. Try again in a minute.',
  noPermission: 'Ask an admin to request the move.',
  cli: 'Import with the CLI',
  cliHref: 'https://colliedesk.com/docs/import-helpscout',
};

export const savedReplyStepMessages = {
  examplesLabel: 'Start from an example',
  examples: [
    { title: 'Thanks, we\'re on it', body: 'Thanks for writing in. We\'re looking into this and will reply as soon as we can.' },
    { title: 'Ask for details', body: 'Thanks for reaching out. Could you send a screenshot and the steps that led to this?' },
    { title: 'How refunds work', body: 'You can ask for a refund within 30 days. Reply to this email and we\'ll take care of it.' },
  ],
  save: 'Save reply',
  saved: 'Saved. Your team can use it in any reply.',
  have: (n: number) => `You have ${n} saved ${n === 1 ? 'reply' : 'replies'}.`,
  imported: 'Imported',
  seeAll: (n: number) => `See all ${n} in Settings`,
  listLabel: 'Your saved replies',
};

export const tagStepMessages = {
  suggestedLabel: 'Suggested tags',
  suggested: ['billing', 'bug', 'how-to', 'account', 'feature request'],
  already: 'Already in your tags',
  add: 'Add',
  addLabel: 'Add a tag',
  count: (n: number) => (n >= 3 ? `${n} tags. You can add more any time.` : `${n} of 3 tags`),
  failed: (name: string) => `Could not add #${name}. Try again.`,
  removeFailed: (name: string) => `Could not remove #${name}. Try again.`,
  haveLabel: 'Your tags',
  more: (n: number) => `and ${n} more`,
  manage: 'Manage tags in Settings',
};

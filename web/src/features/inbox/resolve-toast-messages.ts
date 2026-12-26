// The resolve toast's words (#269), in the toast's own chunk: line 1 names what was resolved, line 2 what else
// happened, and the buttons where to go next.
export const resolveToastMessages = {
  resolvedTitle: 'Conversation resolved.',
  resolvedSubject: (subject: string) => `Resolved: ${subject}`,
  resolvedMore: (told?: string, rating?: { contact: string; at: string }) =>
    [told ? `${told} told the customer.` : '', rating ? `${rating.contact} gets a rating request at ${rating.at}.` : ''].filter(Boolean).join(' '),
  draftKept: 'Your draft is still here, not sent.',
  lastOneInList: 'That was the last one in this list.',
  ratingCancelled: (status: string) => `Back to ${status}. The rating request is cancelled.`,
  nextConversation: 'Next conversation',
};

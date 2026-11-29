// Strings of the auto-answer marks on the timeline. They load with their part (auto-answer-part.ts), not in the
// first bundle.
export const autoAnswerMessages = {
  // Shadow: what AI would have done with an automatic draft, shown once a person decided.
  shadow: {
    would: 'AI would have sent this',
    wouldNot: 'AI would not have sent this:',
    wouldNotShort: 'AI would not have sent it',
    reasons: {
      workspace_not_ready: 'the workspace check is not done',
      no_reply_needed: 'it thought no reply was needed',
      not_email: 'the message did not come by email',
      missing_info: 'it found information missing',
      warnings: 'it flagged something to check',
      no_article: 'it cited no article',
      not_open: 'the conversation was not open',
      not_public: 'it cites a team-only source',
      sender_unverified: 'the sender was not verified',
    } as Record<string, string | undefined>,
    articleNotReady: (title: string) => `“${title}” is not ready yet`,
    articlesNotReady: (n: number) => `${n} articles are not ready yet`,
    notReady: (titles: string) => ` Not ready: ${titles}.`,
    discarded: (name: string) => `${name} discarded the AI draft`,
    about: 'this mark',
    tip: 'AI marks what it would have sent once its articles are ready. Your decision is the label.',
    seeReadiness: 'See readiness',
    someone: 'Someone',
  },
};

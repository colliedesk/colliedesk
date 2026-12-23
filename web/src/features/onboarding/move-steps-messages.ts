// Strings of the path off Freshdesk at the team's own pace (MoveSteps) and of the plan lines beside an import. They
// load with the inbox's start pane and the import page, never with the first screen.
export const moveStepsMessages = {
  heading: 'Move at your own pace',
  tipLabel: 'moving at your own pace',
  // A new import of the same account runs the same passes on the same ledger as the first one, so replies written in
  // Freshdesk since the last run come over and nothing is copied twice
  // (server/internal/freshdesk/recent_test.go TestImportingAgainInTheAppBringsTheRepliesWrittenInFreshdeskSince).
  // Only replies are promised: status, priority and tags are not asserted there.
  steps: [
    'Keep answering in Freshdesk while you try Colliedesk',
    'Import again to bring over new replies',
    'Forward your support email here to switch',
  ],
  tip: 'An import never copies a ticket twice. Run it again just before you switch: new replies since the last run come over.',
  // While an import keeps Colliedesk in sync (#98), the passes every 5 minutes replace importing again.
  syncingSteps: [
    'Keep answering in Freshdesk while you try Colliedesk',
    'Colliedesk stays in sync every 5 minutes',
    'Forward your support email here, then switch',
  ],
  syncingTip: 'Colliedesk brings over Freshdesk changes until you switch. Forward your support email first, then select I have switched.',
  learnMore: 'Learn more',
  learnMoreURL: 'https://colliedesk.com/docs/import-freshdesk#move-at-your-own-pace',
  // docs/user/freshdesk-mcp-map.md, published by the website (server/internal/mcpserver/freshdesk_map_test.go).
  agents: {
    summary: 'We use AI agents with Freshdesk',
    body: 'Keep the same work. This page names the Colliedesk tool for each Freshdesk action.',
    link: 'See the tools',
    linkURL: 'https://colliedesk.com/docs/freshdesk-mcp-map',
  },
  planLines: {
    trial30: 'Your first import extends your trial to 30 days.',
    founding: 'On Founding, we do the move for you.',
    seeFounding: 'See Founding',
    foundingPaid: 'Your plan includes the move, done for you.',
    requestMove: 'Request the move',
    moveRequested: (date: string) => `Move requested ${date}.`,
    team25Paid: 'Your plan includes the import, done with you.',
    planIt: 'Plan it',
  },
};

import type { KBVisibility } from './kb-api';

// Who can see an article or a collection: the words the editor, the lists and the reply picker use.
export const visibilityMessages = {
  heading: 'Who can see this',
  names: { everyone: 'Everyone', signed_in: 'Signed-in customers', help_chat: 'Help chat only', agents: 'Agents only' } satisfies Record<KBVisibility, string>,
  lines: {
    everyone: 'The help center, help chat and your team.',
    signed_in: 'Help center pages for customers who sign in.',
    help_chat: 'Help chat quotes it without a link. Never on the help center.',
    agents: 'Only your team: reply suggestions and AI drafts, never linked.',
  } satisfies Record<KBVisibility, string>,
  done: {
    everyone: 'Everyone can see this article now.',
    signed_in: 'Only signed-in customers can see this article now.',
    help_chat: 'Only help chat can use this article now.',
    agents: 'Only your team can see this article now.',
  } satisfies Record<KBVisibility, string>,
  because: (visibility: KBVisibility, collection: string) => `${visibilityMessages.names[visibility]} because of ${collection}.`,
  // Signed-in customers and help chat only together leave nobody outside the team: the article's own and the collection's.
  mixed: (own: KBVisibility, other: KBVisibility, collection: string) =>
    `${visibilityMessages.names.agents}: ${visibilityMessages.names[own]} here and ${visibilityMessages.names[other]} on ${collection}.`,
  // The same from two collections, one each.
  mixedCollections: (first: KBVisibility, firstName: string, second: KBVisibility, secondName: string) =>
    `${visibilityMessages.names.agents}: ${visibilityMessages.names[first]} on ${firstName} and ${visibilityMessages.names[second]} on ${secondName}.`,
  signedInTip: 'Customers who sign in to My requests with their email: anyone who has written to you or sent a request. Help chat and auto-answers never use it. Not for secrets: use Agents only for those.',
  signedInDocs: { href: 'https://colliedesk.com/docs/help-center-requests#articles-for-signed-in-customers', label: 'Learn more' },
  openSettings: (name: string) => `Open ${name} settings`,
  openAnySettings: 'Open help center settings',
  failed: 'Who can see this could not be changed. Try again.',
  collectionHelp: 'Applies to every article in it and its collections.',
  collectionTip: 'An article is as restricted as the most restrictive of itself and every collection it is in.',
  filter: 'Who can see',
  anyone: 'Anyone',
  insertText: 'Inserts its text: this article has no public page to link.',
  // A reply to someone who can sign in on the help center links an article for signed-in customers; else its text.
  linkSignedIn: 'Links to a page the customer reads after signing in.',
  insertSignedIn: 'Inserts its text: this customer can’t sign in to read it.',
  // The conversation's help center (the primary when it came through none) does not show the article, or is off.
  insertNotShown: 'Inserts its text: not on this conversation’s help center.',
  insertCenterOff: 'Inserts its text: this conversation’s help center is off.',
  insertFailed: 'Its text could not be read. Try again.',
} as const;

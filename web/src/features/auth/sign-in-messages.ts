// The words of the sign-in page (a pairing or invite link, the sign-in form's email step, a hand-off): they load
// with its chunk (sign-in-part.ts), not with the first bundle every page loads.
export const signInMessages = {
  redeemExplanation: 'Colliedesk uses one-time links instead of passwords.',
  cloudSignInExplanation: 'Enter your work email and we will send you a one-time code.',
  cloudTrialExplanation: '14 days, no card needed. Enter your work email and we will send you a one-time code. Then you name your workspace and the trial starts.',
  handoffFailed: 'This sign-in link has expired or was already used. Sign in again.',
  invalidLink: 'This link is invalid, expired, or already used. Ask your workspace admin for a new link.',
  buyingTitle: (plan: string) => (plan === 'founding' ? 'Join Founding' : 'Create your Colliedesk account'),
  // The identity step comes first (an emailed code), then the workspace name, then payment.
  buyingExplanation: 'Enter your work email and we will send you a one-time code. Then you name your workspace and pay.',
  linkPlanLimited: 'This workspace has reached the agent limit of its plan, so the link cannot add you yet. Ask a workspace admin to upgrade, then use this link again before it expires, or ask for a new link.',
  signInTagline: 'The open-source helpdesk for small support teams leaving Freshdesk.',
  // The sign-in page links what general availability guarantees and, on Colliedesk Cloud, its status page.
  gaGuarantees: 'What general availability guarantees',
  gaGuaranteesURL: 'https://github.com/colliedesk/colliedesk/blob/main/docs/general-availability.md',
  serviceStatus: 'Service status',
  statusURL: 'https://status.colliedesk.com',
  signInFootnote: 'AGPL-3.0 · Self-host or Colliedesk Cloud',
  openSecureLink: 'Open your secure link',
  requestLink: 'Ask your workspace admin for a pairing or invite link.',
  oneTimeLinkInstead: 'Got a one-time link from an admin? Open it in this browser.',
  // The website's "Start free trial" link (`intent=trial`): the same form, titled for a new team.
  cloudTrialTitle: 'Start your free trial',
  workspaceExplained: "Your workspace is your team's inbox. Use your company name.",
  cloudTrialSignInInstead: 'Already have a workspace? The same form signs you in.',
  cloudTrialWorkspace: 'A workspace is one shared name, such as Acme Support.',
  consentBefore: 'By continuing you agree to the ',
  consentTerms: 'Terms',
  consentAnd: ' and ',
  consentPrivacy: 'Privacy Policy',
  pricingLink: 'Pricing',
  termsURL: 'https://colliedesk.com/terms',
  privacyURL: 'https://colliedesk.com/privacy',
  pricingURL: 'https://colliedesk.com/pricing',
  chooseWorkspace: 'Choose a workspace',
  useAnotherEmail: 'Use another email',
  cloudSignInFailed: 'Cloud sign-in failed. Try again.',
  redeeming: 'Opening workspace…',
  signedOutCloud: 'You are signed out.',
  // The identity methods are switched on in the identity provider, not here, so no provider is named.
  cloudNewHere: 'New? Use this form to start a 14-day trial. No card needed.',
  // What a Founding buyer was promised on colliedesk.com, repeated where they sign up.
  buyingFoundingOffer: '$99 every 3 months · up to 10 agents · 30-day money-back guarantee',
};

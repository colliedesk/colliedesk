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
};

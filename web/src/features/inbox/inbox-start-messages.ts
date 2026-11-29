import type { SetupStepKey } from '../../api/schemas';

// Strings of the start pane of a brand-new workspace (inbox-start.tsx); they load with its chunk, not with the inbox.
export const inboxStartMessages = {
  nextStep: 'Next step',
  heading: { import: 'Bring your Freshdesk history over' } as Partial<Record<SetupStepKey, string>>,
  lead: { import: 'Tickets, contacts, saved replies. Freshdesk is not changed.' } as Partial<Record<SetupStepKey, string>>,
  // The button of a step already begun (waiting for the first email, needs attention, importing): it opens the step
  // to see how it goes.
  begunAction: { email: 'Open email setup', import: 'See the import' } as Partial<Record<SetupStepKey, string>>,
  orEmail: 'Or connect your support email first',
  orImport: 'Coming from Freshdesk? Import your history',
  // The way off Freshdesk at the team's own pace, in one line under the import link (move-steps-messages.ts has the steps).
  gradual: 'Keep Freshdesk, import again, forward email last.',
  learnMore: 'Learn more',
  nothingYet: 'Nothing to answer yet',
  waitingForEmail: 'Conversations show here once email is connected.',
  // The admins by name (on Colliedesk Cloud the plan names them), joined as "A", "A or B", "A, B or C".
  askAdmins: (names: readonly string[]) => `Ask ${names.length === 1 ? names[0] : `${names.slice(0, -1).join(', ')} or ${names[names.length - 1]}`} to connect email or import from Freshdesk.`,
  askAdmin: 'Ask an admin to connect email or import from Freshdesk.',
};

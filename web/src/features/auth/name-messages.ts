// Strings of the first and last name fields (sign-up, invite) and of the page that asks for them once.
export const nameMessages = {
  firstName: 'First name',
  lastName: 'Last name',
  firstNameUse: 'Your team sees your first name when they assign work.',
  firstNameMissing: 'Enter your first name.',
  askTitle: 'What is your name?',
  askWhy: (email: string) => `Your team sees ${email} until you add one.`,
  saveAndContinue: 'Save and continue',
  saving: 'Saving…',
  notNow: 'Not now',
  notSaved: 'Your name was not saved. Try again.',
};

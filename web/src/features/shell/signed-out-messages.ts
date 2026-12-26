// The words of the signed-out screen, in its own chunk.
export const signedOutMessages = {
  signedOut: 'You are signed out. Ask your workspace admin for a new link.',
  selfHosted: 'Running your own server?',
  printLink: 'Print a new link',
  // The command needs the workspace and the email filled in, and how to run it: the guide says both.
  printLinkURL: 'https://colliedesk.com/docs/self-host/troubleshooting#the-sign-in-link-expired',
} as const;

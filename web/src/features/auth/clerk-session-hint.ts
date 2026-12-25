// What says Clerk must load as soon as the page does, before a person touches the sign-in form (the form of
// cloud-sign-in-start.tsx waits for a touch otherwise):
// - a Clerk session still alive (Clerk keeps __client_uat, or a suffixed __client_uat_…, readable, and 0
//   once signed out): the page must go straight in, not ask for a code;
// - a fragment starting `#/`: Google, or a later step of Clerk, returns to the page with it;
// - a workspace chosen ahead, or "Use another email": Clerk has to act (sign in there, or sign out).
export function clerkNeededNow({ hash, cookie, workspace, anotherEmail }: {
  hash: string;
  cookie: string;
  workspace: string | undefined;
  anotherEmail: boolean;
}): boolean {
  if (workspace !== undefined || anotherEmail || hash.startsWith('#/')) return true;
  return cookie.split(';').some((entry) => {
    const [name, value] = entry.trim().split('=');
    return name.startsWith('__client_uat') && value !== '0';
  });
}

import { navigation } from '../lib/stale-build';

// The workspace this page was answered for (GET /api/v1/auth/me). Every request made with the session names it, so
// the server refuses one that reaches another workspace's session (another tab went back from a sandbox, or signed
// in elsewhere on this address): nothing is shown or sent under the wrong name, and the page loads again.
let workspace: string | undefined;
let reloading = false;

// knowWorkspace records it; undefined before a call that changes the session, and once there is none.
export function knowWorkspace(id: string | undefined) {
  workspace = id;
  if (!id) reloading = false;
}

export const workspaceHeader = (): Record<string, string> => (workspace ? { 'X-Workspace-Id': workspace } : {});

export async function sessionFetch(path: string, init?: RequestInit): Promise<Response> {
  const response = await fetch(path, { credentials: 'same-origin', ...init, ...(workspace && { headers: { ...init?.headers, ...workspaceHeader() } }) });
  if (response.status === 409) {
    const body = await response.clone().json().catch(() => null) as { error?: { code?: unknown } } | null;
    // Refused, not repeated: the page loads again, once, and what was not sent stays in its draft.
    if (body?.error?.code === 'workspace_changed' && !reloading) {
      reloading = true;
      navigation.reload();
    }
  }
  return response;
}

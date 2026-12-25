import type { Query, QueryClient } from '@tanstack/react-query';

// What a reset leaves as it was: the session and who holds a token in it, the sandbox itself, the server's config.
const kept = new Set<unknown>(['me', 'sandbox', 'sessions', 'public-config']);

// dropSandboxContent forgets what was read before a reset deleted it. What is on screen is read again in place (a
// cleared cache would take the page down, and the focus with it); the rest is dropped.
export function dropSandboxContent(client: QueryClient) {
  const predicate = (query: Query) => !kept.has(query.queryKey[0]);
  client.removeQueries({ predicate, type: 'inactive' });
  void client.invalidateQueries({ predicate, type: 'active' });
}

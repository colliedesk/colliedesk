import { json, request } from './client';
import type { RequestBody } from './client';
import { agentSchema } from './schemas';

// updateOwnNames changes the names of the person signed in, or answers the question for one (ask_name). It is not in
// the shared client, so the first bundle does not carry it.
export const updateOwnNames = (value: RequestBody<'updateAgentDisplayName'>) =>
  request('/api/v1/agents/me/display-name', agentSchema, { method: 'PATCH', body: json<'updateAgentDisplayName'>(value) });

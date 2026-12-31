import type { Conversation } from '../../api/schemas';
import { messages } from '../../messages';

export function StatusLabel({ status }: { status: Conversation['status'] }) {
  return <span className={`status status-${status}`}>{messages.statuses[status]}</span>;
}

import { FormIcon } from '../../ui/icons';
import { lazyPart } from '../../ui/lazy-part';
import type { ChannelUI } from '../registry';

const capabilities: Record<string, string> = { form: 'Submit a request on the help center', attachments_in: 'Receives files' };

// A help center's Submit a request and My requests pages (#290). It is added and turned on from the help
// center's card (request_form), never from Add channel; its page says where.
export const helpCenterRequestChannel: ChannelUI = {
  type: 'help_center_request',
  label: 'Help center requests',
  description: 'Requests from the help center’s Submit a request page.',
  connectLabel: 'Add help center requests',
  Icon: FormIcon,
  capabilityLabel: (code) => capabilities[code],
  tabs: [{ id: 'pages', label: 'Pages' }],
  panels: lazyPart(() => import('./panels')),
  caches: ['help-center', 'help-centers'],
};

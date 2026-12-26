import { useQuery } from '@tanstack/react-query';
import { api } from '../../api/client';
import type { SetupStepKey } from '../../api/schemas';
import { setupMessages } from './setup-messages';

// useHostedMail: this server gives each workspace an address to forward mail to. Without one, mail arrives at the
// inbound URL and a forwarder has to be set up first. False until the server's answer is read.
export const useHostedMail = (): boolean => useQuery({ queryKey: ['public-config'], queryFn: api.config }).data?.features?.hosted_mail?.enabled === true;

// useStepTime gives the minutes a setup step takes. Email has none where a forwarder has to be set up: how long that
// takes depends on the team's mail provider.
export function useStepTime(): (key: SetupStepKey) => string | undefined {
  const hosted = useHostedMail();
  return (key) => (key === 'email' && !hosted ? undefined : setupMessages.time[key]);
}

import { z } from 'zod';
import { json, request } from './client';
import type { RequestBody } from './client';
import { onboardingAnswersSchema, setupProgressSchema } from './schemas';
import type { JsonResponse, SetupStepKey } from './schemas';

// The setup plan's calls (#242) load with the setup flow, Settings and the locked screen, never in the first bundle.
const trialEmailsSchema = z.object({ subscribed: z.boolean() }) satisfies z.ZodType<JsonResponse<'setTrialEmails', 200>>;

export const setupPlanApi = {
  // Only the answers sent change; null clears one, {} records that the questions were skipped.
  setAnswers: (answers: RequestBody<'setOnboardingAnswers'>) => request('/api/v1/workspace/onboarding', onboardingAnswersSchema,
    { method: 'PATCH', body: json<'setOnboardingAnswers'>(answers) }),
  dismiss: (step: SetupStepKey) => request(`/api/v1/workspace/setup/steps/${step}/dismissal`, setupProgressSchema, { method: 'PUT' }),
  restore: (step: SetupStepKey) => request(`/api/v1/workspace/setup/steps/${step}/dismissal`, setupProgressSchema, { method: 'DELETE' }),
  setTrialEmails: (subscribed: boolean) => request('/api/v1/agents/me/trial-emails', trialEmailsSchema, { method: 'PUT', body: json<'setTrialEmails'>({ subscribed }) }),
};

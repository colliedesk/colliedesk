import { InvalidRequestError, UnauthorizedError } from '../../../api/client';
import { procedureMessages as m } from './procedure-messages';

// The server's own reason when it gives one.
export const problemText = (error: unknown) => (error instanceof InvalidRequestError ? error.message : error instanceof UnauthorizedError ? m.signedOut : m.actionFailed);
export const problemCode = (error: unknown) => (error instanceof InvalidRequestError ? error.detail?.code : undefined);

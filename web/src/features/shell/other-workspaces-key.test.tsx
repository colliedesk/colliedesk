import { render } from '@testing-library/react';
import { expect, test, vi } from 'vitest';
import { OtherWorkspaces } from './other-workspaces';

// The real Clerk package, not a mock: a server whose identity provider key is malformed.
test('a key the identity provider refuses fails the list, not the page the person works on', () => {
  vi.spyOn(console, 'error').mockImplementation(() => undefined);
  vi.spyOn(console, 'warn').mockImplementation(() => undefined);
  const onResult = vi.fn();
  render(<OtherWorkspaces publishableKey="pk_test_e2e_colliedesk" onResult={onResult} />);
  expect(onResult).toHaveBeenCalledExactlyOnceWith({ status: 'failed', reason: 'not-loaded' });
});

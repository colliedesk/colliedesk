import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { render, screen } from '@testing-library/react';
import { expect, test, vi } from 'vitest';
import type { SetupProgress } from '../../api/schemas';
import { permissionsOf } from '../../test-roles';
import { InboxPage } from './inbox-page';

// The start pane loads from its own chunk (inbox-start-part.ts). Until it is there the centre pane keeps "Nothing to
// open here." and the page frame stays as it is, so the next step replaces it in one move, never an empty pane first.
vi.mock('./inbox-start', () => new Promise(() => {}));
vi.stubGlobal('fetch', vi.fn(() => new Promise<Response>(() => {})));

test('while the pane\'s chunk is on its way the centre pane still says there is nothing to open', () => {
  const setup = { steps: [{ key: 'email', name: 'email', state: 'none', detail: null }], complete: false, recommended: null } as unknown as SetupProgress;
  render(<QueryClientProvider client={new QueryClient()}><InboxPage conversations={[]} start={{ setup, me: { permissions: permissionsOf('admin') }, step: 'email' }} /></QueryClientProvider>);
  expect(screen.getByText('Nothing to open here.')).toBeInTheDocument();
  expect(screen.queryByRole('region', { name: 'Get started' })).not.toBeInTheDocument();
  expect(document.querySelector('.inbox-shell')).not.toHaveAttribute('data-start');
});

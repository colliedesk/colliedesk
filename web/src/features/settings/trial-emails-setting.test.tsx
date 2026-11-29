import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { fireEvent, render, screen, waitFor } from '@testing-library/react';
import { afterEach, expect, test, vi } from 'vitest';
import { TrialEmailsSetting } from './trial-emails-setting';

const fetchMock = vi.fn();
vi.stubGlobal('fetch', fetchMock);
afterEach(() => fetchMock.mockReset());

// The unsubscribe link of a trial email opens /settings/account#trial-emails: the checkbox is that anchor.
test('turning the trial emails off saves it for this person, and a refusal says so', async () => {
  fetchMock.mockResolvedValueOnce(new Response(JSON.stringify({ subscribed: false }), { status: 200 }))
    .mockResolvedValueOnce(new Response('{}', { status: 500 }));
  const { container } = render(<QueryClientProvider client={new QueryClient()}><TrialEmailsSetting on instant={false} /></QueryClientProvider>);
  expect(container.querySelector('#trial-emails')).not.toBeNull();
  const box = screen.getByRole('checkbox', { name: 'Emails from Chinh about your trial' });
  fireEvent.click(box);
  await waitFor(() => expect(fetchMock).toHaveBeenCalledWith('/api/v1/agents/me/trial-emails', expect.objectContaining({ method: 'PUT', body: JSON.stringify({ subscribed: false }) })));
  fireEvent.click(box);
  expect(await screen.findByRole('alert')).toHaveTextContent('Could not save. Try again.');
});

import { fireEvent, render, screen } from '@testing-library/react';
import { useState } from 'react';
import { afterEach, expect, test, vi } from 'vitest';
import type { ConsoleData } from './app';
import type { Setting } from './api';
import { ConsoleDialog } from './dialog';
import Review from './review';

afterEach(() => vi.restoreAllMocks());

// UI review risk a: a console dialog takes the focus when it opens, so Escape closes it at once and Tab stays inside.
const setting = (key: string, extra: Partial<Setting> = {}): Setting => ({ key, group: 'email', secret: false, hot: false, guards: [], set: false, source: 'default', editable: true, ...extra });
const data = {
  me: { operator: { id: 'o1', email: 'ops@example.com', totp_enabled: true }, session: { id: 's1' }, console: { origin: '', path_mode: true } },
  status: { desired_version: 1 },
  config: { version: 1, settings: [setting('smtp.host', { guards: ['reauth'] })], bootstrap: [], key_ring: { configured: true, key_ids: ['k1'] } },
  reload: async () => {},
} as unknown as ConsoleData;

test('the review takes the focus on its first field, and Escape from there closes it', () => {
  const opener = document.createElement('button');
  document.body.append(opener);
  opener.focus();
  vi.spyOn(globalThis, 'fetch').mockImplementation(() => Promise.resolve(new Response(JSON.stringify({ ok: true, errors: {}, guards: [] }), { status: 200 })));
  const closed = vi.fn();
  render(<Review data={data} draft={{ set: { 'smtp.host': 'mail.example.org' }, unset: [], secrets: {} }} onClose={closed} onSaved={() => {}} onInvalid={() => {}} onConflict={() => {}} />);
  expect(document.activeElement).toBe(screen.getByLabelText(/Authenticator code/));
  fireEvent.keyDown(document.activeElement!, { key: 'Escape' });
  expect(closed).toHaveBeenCalled();
  opener.remove();
});

test('a dialog that takes the place of another starts on its button, though the first one gives its focus back as it closes', () => {
  function Token() {
    const [step, setStep] = useState<'closed' | 'form' | 'token'>('closed');
    return <><button type="button" onClick={() => setStep('form')}>Create a token</button>
      {step === 'form' && <ConsoleDialog key="form" title="Create a token" closeLabel="Close" onClose={() => setStep('closed')} footer={<button type="submit">Create</button>} onSubmit={() => setStep('token')}><input aria-label="Name" /></ConsoleDialog>}
      {step === 'token' && <ConsoleDialog key="token" title="Your token" closeLabel="Close" onClose={() => setStep('closed')} footer={<button type="button">Stored</button>}><code>abc</code></ConsoleDialog>}</>;
  }
  render(<Token />);
  const opener = screen.getByRole('button', { name: 'Create a token' });
  opener.focus();
  fireEvent.click(opener);
  expect(screen.getByRole('textbox', { name: 'Name' })).toHaveFocus();
  fireEvent.submit(screen.getByRole('dialog', { name: 'Create a token' }));
  expect(screen.getByRole('button', { name: 'Stored' })).toHaveFocus();
});

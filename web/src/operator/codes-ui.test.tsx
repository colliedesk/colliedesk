import { fireEvent, render, screen } from '@testing-library/react';
import { useState } from 'react';
import { afterEach, beforeEach, expect, test, vi } from 'vitest';
import type { ConsoleData } from './app';
import type { Setting } from './api';
import type { Draft } from './guards';

// In Vietnamese, an error the server sends with a code shows translated beside its setting; one without a code
// shows the server's English (codes.ts).
beforeEach(() => { vi.resetModules(); });
afterEach(() => { vi.unstubAllGlobals(); localStorage.clear(); document.documentElement.lang = 'en'; });

const setting = (key: string): Setting => ({ key, group: 'limits', secret: false, hot: true, guards: [], set: false, source: 'default', editable: true, default: '209715200' } as Setting);

test('a coded error of a setting shows in Vietnamese', async () => {
  vi.stubGlobal('fetch', vi.fn().mockResolvedValue(new Response(JSON.stringify({
    ok: false,
    errors: { 'kb_video.max_bytes': 'kb_video.max_bytes must be a whole number of bytes above zero', 'mail_image_cache.max_bytes': 'words without a code' },
    field_errors: { 'kb_video.max_bytes': { code: 'kb_video_max_invalid' } },
  }), { status: 200 })));
  localStorage.setItem('colliedesk.operator.lang', 'vi');
  await (await import('./lang')).loadLang();
  const { ConfigPage } = await import('./config-page');
  const { emptyDraft } = await import('./guards');
  const { fields } = await import('./fields');
  const { m } = await import('./messages');
  const data = {
    me: { operator: { id: 'o1', email: 'ops@example.com', totp_enabled: false }, session: { id: 's1' }, console: { origin: '', path_mode: true } },
    status: { desired_version: 4, warnings: [] },
    config: { version: 4, settings: [setting('kb_video.max_bytes'), setting('mail_image_cache.max_bytes')], bootstrap: [], key_ring: { configured: true, key_ids: ['k1'] }, features: [] },
    reload: async () => {},
  } as unknown as ConsoleData;
  function Page() {
    const [draft, setDraft] = useState<Draft>(emptyDraft());
    return <ConfigPage group="limits" data={data} draft={draft} setDraft={setDraft} />;
  }
  render(<Page />);
  fireEvent.change(screen.getByLabelText(fields['kb_video.max_bytes'].label), { target: { value: '0' } });
  fireEvent.click(screen.getByRole('button', { name: m.save }));
  expect(await screen.findByText('kb_video.max_bytes phải là số byte nguyên lớn hơn 0')).toBeInTheDocument();
  expect(screen.getByText('words without a code')).toBeInTheDocument();
});

test('the hourly caps of the knowledge base address are numbers under Limits, and a refused one names its setting in Vietnamese', async () => {
  vi.stubGlobal('fetch', vi.fn().mockResolvedValue(new Response(JSON.stringify({
    ok: false,
    errors: { 'kb_email.max_per_workspace_per_hour': 'kb_email.max_per_workspace_per_hour must be a whole number of mails from 1 to 10000' },
    field_errors: { 'kb_email.max_per_workspace_per_hour': { code: 'kb_email_cap_invalid', params: { key: 'kb_email.max_per_workspace_per_hour', max: 10000 } } },
  }), { status: 200 })));
  localStorage.setItem('colliedesk.operator.lang', 'vi');
  await (await import('./lang')).loadLang();
  const { ConfigPage } = await import('./config-page');
  const { emptyDraft } = await import('./guards');
  const { fields, sections } = await import('./fields');
  const { m } = await import('./messages');
  const keys = ['kb_email.max_per_sender_per_hour', 'kb_email.max_per_workspace_per_hour'];
  for (const key of keys) expect([key, fields[key]?.kind]).toEqual([key, 'number']);
  expect(sections.limits[0].keys).toEqual(expect.arrayContaining(keys));
  const data = {
    me: { operator: { id: 'o1', email: 'ops@example.com', totp_enabled: false }, session: { id: 's1' }, console: { origin: '', path_mode: true } },
    status: { desired_version: 4, warnings: [] },
    config: { version: 4, settings: keys.map((key) => ({ ...setting(key), default: key.includes('sender') ? '20' : '100' })), bootstrap: [], key_ring: { configured: true, key_ids: ['k1'] }, features: [] },
    reload: async () => {},
  } as unknown as ConsoleData;
  function Page() {
    const [draft, setDraft] = useState<Draft>(emptyDraft());
    return <ConfigPage group="limits" data={data} draft={draft} setDraft={setDraft} />;
  }
  render(<Page />);
  fireEvent.change(screen.getByLabelText(fields['kb_email.max_per_workspace_per_hour'].label), { target: { value: '0' } });
  fireEvent.click(screen.getByRole('button', { name: m.save }));
  expect(await screen.findByText('kb_email.max_per_workspace_per_hour phải là số mail nguyên từ 1 đến 10000')).toBeInTheDocument();
});

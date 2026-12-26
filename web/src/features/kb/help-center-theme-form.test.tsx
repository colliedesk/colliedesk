import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import { afterEach, expect, test, vi } from 'vitest';
import { previewPolicy } from './help-center-preview';
import { HelpCenterThemeForm, HelpCenterThemeSection } from './help-center-theme-form';
import { ids, json, serve } from './kb.test.fixture';

afterEach(() => vi.unstubAllGlobals());

const check = (pair: string, field: string, foreground: string, background: string, ratio: number, required = 4.5) =>
  ({ pair, field, foreground, background, ratio, required, passes: ratio >= required, suggestion: ratio >= required ? null : '#5c5c5c' });
const defaultChecks = [
  check('text_on_background', 'colors.text', '#16201c', '#f5f7f5', 15.51), check('link_on_background', 'colors.link', '#17675a', '#f5f7f5', 6.24),
  check('header_text_on_header', 'colors.header_text', '#16201c', '#ffffff', 16.7), check('ink_on_primary', 'colors.primary', '#ffffff', '#17675a', 6.72),
  check('footer_ink_on_footer', 'colors.footer', '#16201c', '#ffffff', 16.7), check('primary_on_background', 'colors.primary', '#17675a', '#f5f7f5', 6.24, 3),
];
const noSocial = { x: null, linkedin: null, facebook: null, youtube: null, github: null, instagram: null };
const noColors = { primary: null, header: null, header_text: null, background: null, text: null, link: null, footer: null };
const saved = {
  logo_media_id: ids.image, favicon_media_id: null, logo_alt: 'Acme', linkback_url: 'https://acme.example/', contact_url: null, contact_phone: '+1 555 0100',
  colors: { ...noColors, primary: '#0b5cad' }, body_font: 'humanist-sans', heading_font: null, custom_css: '',
  home_label: null, solutions_label: null, tab_defaults: { home: 'Home', solutions: 'Solutions' }, content_version: 4, updated_at: '2026-10-22T00:00:00Z', checks: defaultChecks,
  contact_off: false, contact_default: null,
  header_links: [], footer_links: [], social_links: noSocial, show_article_counts: false,
};
const preview = {
  html: `<!doctype html><meta charset="utf-8">\n<meta http-equiv="Content-Security-Policy" content="${previewPolicy(window.location.origin)}">\n<h1>Acme help</h1>`,
  ok: true, checks: defaultChecks, fields: {},
};

function open(canManage: boolean) {
  return render(<QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}><HelpCenterThemeForm canManage={canManage} /></QueryClientProvider>);
}

test('a refused save shows each message next to its control and moves the focus to the first one', async () => {
  const text = 'Text on the background is 2.85:1; it needs 4.5:1. #5c5c5c passes.';
  const calls = serve({
    'GET /api/v1/help-center/theme': () => json(200, saved),
    'POST /api/v1/help-center/theme/preview': () => json(200, preview),
    'PUT /api/v1/help-center/theme': () => json(422, { error: { code: 'contrast_too_low', message: `${text} Nothing was saved.`, fields: { 'colors.text': text, 'colors.link': 'Links on the background is 3:1; it needs 4.5:1.' } } }),
  });
  open(true);
  const textColor = await screen.findByRole('textbox', { name: 'Text color' });
  fireEvent.change(textColor, { target: { value: '#999999' } });
  fireEvent.click(screen.getByRole('button', { name: 'Save brand' }));
  await waitFor(() => expect(textColor).toHaveFocus());
  expect(textColor).toHaveAttribute('aria-invalid', 'true');
  expect(textColor).toHaveAccessibleDescription(expect.stringContaining(text));
  expect(screen.getByRole('textbox', { name: 'Link color' })).toHaveAccessibleDescription(expect.stringContaining('Links on the background is 3:1'));
  const body = calls.find((call) => call.method === 'PUT')?.body as { colors: Record<string, string | null> };
  expect(body.colors).toEqual({ ...noColors, primary: '#0b5cad', text: '#999999' });
});

test('an admin saves the brand and is told it is live on the next page load', async () => {
  const calls = serve({
    'GET /api/v1/help-center/theme': () => json(200, saved),
    'POST /api/v1/help-center/theme/preview': () => json(200, preview),
    'PUT /api/v1/help-center/theme': (call) => json(200, { ...saved, ...(call.body as object), content_version: 5 }),
  });
  open(true);
  fireEvent.change(await screen.findByRole('textbox', { name: 'Your website' }), { target: { value: ' https://acme.example/help ' } });
  fireEvent.change(screen.getByRole('combobox', { name: 'Heading font' }), { target: { value: 'system-sans' } });
  fireEvent.click(screen.getByRole('button', { name: 'Save brand' }));
  expect(await screen.findByText('Saved. Live on the next page load.')).toHaveAttribute('role', 'status');
  expect(calls.find((call) => call.method === 'PUT')?.body).toEqual({
    logo_media_id: ids.image, favicon_media_id: null, logo_alt: 'Acme', home_label: null, solutions_label: null,
    linkback_url: 'https://acme.example/help', contact_url: null, contact_phone: '+1 555 0100',
    colors: { ...noColors, primary: '#0b5cad' }, body_font: 'humanist-sans', heading_font: 'system-sans', custom_css: '', contact_off: false,
    header_links: [], footer_links: [], social_links: noSocial, show_article_counts: false,
  });
});

test('each font offers sans and serif, the default first and never twice; a font saved before is kept and shown', async () => {
  const calls = serve({
    'GET /api/v1/help-center/theme': () => json(200, saved),
    'POST /api/v1/help-center/theme/preview': () => json(200, preview),
    'PUT /api/v1/help-center/theme': (call) => json(200, { ...saved, ...(call.body as object) }),
  });
  open(true);
  const names = (select: HTMLElement) => within(select).getAllByRole('option').map((option) => option.textContent);
  const body = await screen.findByRole('combobox', { name: 'Text font' });
  // The workspace saved Humanist sans before the choice narrowed: it stays, and stays chosen.
  expect(names(body)).toEqual(['Sans', 'Serif', 'Humanist sans']);
  expect(body).toHaveValue('humanist-sans');
  const heading = screen.getByRole('combobox', { name: 'Heading font' });
  expect(names(heading)).toEqual(['Serif', 'Sans']);
  expect(heading).toHaveValue('classic-serif');
  // Choosing the default stores no font, as before: the server's default applies.
  fireEvent.change(body, { target: { value: 'system-sans' } });
  fireEvent.click(screen.getByRole('button', { name: 'Save brand' }));
  await screen.findByText('Saved. Live on the next page load.');
  expect(calls.find((call) => call.method === 'PUT')?.body).toMatchObject({ body_font: null, heading_font: null });
});

test('each color resets to its default, and the whole brand resets to the default look until saved', async () => {
  const calls = serve({
    'GET /api/v1/help-center/theme': () => json(200, saved),
    'POST /api/v1/help-center/theme/preview': () => json(200, preview),
    'PUT /api/v1/help-center/theme': (call) => json(200, { ...saved, ...(call.body as object) }),
  });
  open(true);
  const primary = await screen.findByRole('textbox', { name: 'Primary color' });
  expect(primary).toHaveValue('#0b5cad');
  expect(screen.getByRole('button', { name: 'Reset text color to default' })).toBeDisabled();
  fireEvent.click(screen.getByRole('button', { name: 'Reset primary color to default' }));
  expect(primary).toHaveValue('');
  // An empty color shows the color in use as its hint, read from the checks.
  expect(primary).toHaveAttribute('placeholder', '#17675a');

  fireEvent.click(screen.getByRole('button', { name: 'Reset to default look' }));
  expect(screen.getByRole('textbox', { name: 'Your website' })).toHaveValue('');
  expect(screen.getByRole('combobox', { name: 'Text font' })).toHaveValue('system-sans');
  expect(screen.queryByRole('img', { name: 'Logo' })).not.toBeInTheDocument();
  fireEvent.click(screen.getByRole('button', { name: 'Save brand' }));
  await screen.findByText('Saved. Live on the next page load.');
  expect(calls.find((call) => call.method === 'PUT')?.body).toEqual({
    logo_media_id: null, favicon_media_id: null, logo_alt: '', home_label: null, solutions_label: null, linkback_url: null, contact_url: null, contact_phone: null,
    colors: noColors, body_font: null, heading_font: null, custom_css: '', contact_off: false,
    header_links: [], footer_links: [], social_links: noSocial, show_article_counts: false,
  });
});

test('the preview sends the theme being edited and each color shows its contrast from the answer', async () => {
  const calls = serve({
    'GET /api/v1/help-center/theme': () => json(200, saved),
    'POST /api/v1/help-center/theme/preview': (call) => {
      const failing = (call.body as { theme: { colors: { text: string | null } } }).theme.colors.text === '#999999';
      return json(200, failing
        ? { ...preview, ok: false, checks: [check('text_on_background', 'colors.text', '#999999', '#f5f7f5', 2.67), ...defaultChecks.slice(1)], fields: { 'colors.text': 'Text on the background is 2.67:1; it needs 4.5:1. #5c5c5c passes.' } }
        : preview);
    },
  });
  open(true);
  const text = await screen.findByRole('textbox', { name: 'Text color' });
  await waitFor(() => expect(text).toHaveAccessibleDescription(expect.stringContaining('Contrast 15.51:1 (needs 4.5:1)')));
  fireEvent.change(text, { target: { value: '#999999' } });
  await waitFor(() => expect(text).toHaveAccessibleDescription(expect.stringContaining('Text on the background is 2.67:1')));
  // Not an error yet: the field is not marked invalid until a save is refused.
  expect(text).not.toHaveAttribute('aria-invalid');
  const sent = calls.filter((call) => call.method === 'POST').at(-1)?.body as { page: string; theme: { colors: Record<string, string | null> } };
  expect(sent.page).toBe('home');
  expect(sent.theme.colors.text).toBe('#999999');
});

test('an admin renames the Home and Solutions tabs for the primary language; an empty label goes back to the translated word', async () => {
  const french = { ...saved, solutions_label: 'Base de connaissances', tab_defaults: { home: 'Accueil', solutions: 'Solutions' } };
  const calls = serve({
    'GET /api/v1/help-center/theme': () => json(200, french),
    'GET /api/v1/help-centers': () => json(200, { help_centers: [{ id: '00000000-0000-4000-8000-000000000001', name: 'Acme', handle: null, primary: true, enabled: true, title: 'Acme',
      locale: 'fr', require_approval: false, show_tags: false, show_author: false, request_form: false, request_suggestions: true, content_version: 4, updated_at: null, url: 'https://acme.example' }], limit: 25 }),
    'POST /api/v1/help-center/theme/preview': () => json(200, preview),
    'PUT /api/v1/help-center/theme': (call) => json(200, { ...french, ...(call.body as object) }),
  });
  open(true);
  const home = await screen.findByRole('textbox', { name: 'Home label' });
  const solutions = screen.getByRole('textbox', { name: 'Solutions label' });
  expect(home).toHaveAttribute('placeholder', 'Accueil');
  // 40 characters, counted by the server: an emoji is two UTF-16 units, so the field takes 80 and the server says when it is too long.
  expect(home).toHaveAttribute('maxLength', '80');
  expect(solutions).toHaveValue('Base de connaissances');
  await waitFor(() => expect(home).toHaveAccessibleDescription('Used on French pages; other languages keep theirs.'));
  fireEvent.change(home, { target: { value: ' Démarrer ' } });
  // The preview shows the label as it is typed.
  await waitFor(() => expect((calls.filter((call) => call.method === 'POST').at(-1)?.body as { theme: { home_label: string | null } }).theme.home_label).toBe('Démarrer'));
  fireEvent.change(solutions, { target: { value: '   ' } });
  fireEvent.click(screen.getByRole('button', { name: 'Save brand' }));
  expect(await screen.findByText('Saved. Live on the next page load.')).toBeInTheDocument();
  expect(calls.find((call) => call.method === 'PUT')?.body).toMatchObject({ home_label: 'Démarrer', solutions_label: null });
  // Reset to default look empties both, so the translated words come back on save.
  fireEvent.click(screen.getByRole('button', { name: 'Reset to default look' }));
  expect(home).toHaveValue('');
  expect(solutions).toHaveValue('');
});

test('a tab label longer than 40 characters stays out of the preview and its field says so, before any save', async () => {
  const calls = serve({
    'GET /api/v1/help-center/theme': () => json(200, saved),
    'POST /api/v1/help-center/theme/preview': () => json(200, preview),
  });
  open(true);
  const home = await screen.findByRole('textbox', { name: 'Home label' });
  // 40 emoji are 40 characters: the field takes them, and the preview shows them.
  fireEvent.change(home, { target: { value: '😀'.repeat(40) } });
  await waitFor(() => expect((calls.filter((call) => call.method === 'POST').at(-1)?.body as { theme: { home_label: string | null } }).theme.home_label).toBe('😀'.repeat(40)));
  expect(home).toHaveAccessibleDescription('Other languages keep their own word.');
  fireEvent.change(home, { target: { value: 'a'.repeat(41) } });
  await waitFor(() => expect(home).toHaveAccessibleDescription(expect.stringContaining('Not in the preview yet: use at most 40 characters.')));
  await waitFor(() => expect((calls.filter((call) => call.method === 'POST').at(-1)?.body as { theme: { home_label: string | null } }).theme.home_label).toBeNull());
  expect(home).not.toHaveAttribute('aria-invalid');
  expect(screen.queryByText('The preview could not be shown.')).not.toBeInTheDocument();
});

test('a tab label the server refuses takes the focus and says why; before the language is known the note still says the rule', async () => {
  serve({
    'GET /api/v1/help-center/theme': () => json(200, saved),
    'POST /api/v1/help-center/theme/preview': () => json(200, preview),
    'PUT /api/v1/help-center/theme': () => json(422, { error: { code: 'validation_failed', message: 'Check the highlighted fields. Nothing was saved.', fields: { solutions_label: 'Use at most 40 characters.' } } }),
  });
  open(true);
  const solutions = await screen.findByRole('textbox', { name: 'Solutions label' });
  expect(solutions).toHaveAccessibleDescription('Other languages keep their own word.');
  fireEvent.change(solutions, { target: { value: 'Help' } });
  fireEvent.click(screen.getByRole('button', { name: 'Save brand' }));
  await waitFor(() => expect(solutions).toHaveFocus());
  expect(solutions).toHaveAttribute('aria-invalid', 'true');
  expect(solutions).toHaveAccessibleDescription(expect.stringContaining('Use at most 40 characters.'));
  // Typing again clears the refusal.
  fireEvent.change(solutions, { target: { value: 'Help center' } });
  expect(solutions).not.toHaveAttribute('aria-invalid');
});

test('an agent sees the brand but has no control to change it', async () => {
  serve({ 'GET /api/v1/help-center/theme': () => json(200, saved), 'POST /api/v1/help-center/theme/preview': () => json(200, preview) });
  open(false);
  const values = await screen.findByRole('list', { name: 'Brand' });
  expect(within(values).getByText('https://acme.example/')).toBeInTheDocument();
  expect(within(values).getByText('#0b5cad')).toBeInTheDocument();
  expect(within(values).getByText('Humanist sans')).toBeInTheDocument();
  expect(within(values).getByText('Custom CSS').nextElementSibling).toHaveTextContent('None');
  expect(within(values).getByText('Home label').nextElementSibling).toHaveTextContent('Default (Home)');
  expect(screen.getByText('Only admins can change the brand.')).toBeInTheDocument();
  expect(screen.queryByRole('textbox')).not.toBeInTheDocument();
  expect(screen.queryByRole('combobox')).not.toBeInTheDocument();
  expect(screen.queryByRole('button', { name: /Save|Reset|Upload|Remove/ })).not.toBeInTheDocument();
});

test('a website, contact link or phone number still being typed leaves the preview working: it is sent as empty and its field says the shape', async () => {
  const calls = serve({
    'GET /api/v1/help-center/theme': () => json(200, saved),
    'POST /api/v1/help-center/theme/preview': () => json(200, preview),
    'PUT /api/v1/help-center/theme': () => json(422, { error: { code: 'validation_failed', message: 'Check the highlighted fields. Nothing was saved.', fields: { linkback_url: 'Send an absolute http or https address with a host name and no user name.' } } }),
  });
  open(true);
  const website = await screen.findByRole('textbox', { name: 'Your website' });
  const contact = screen.getByRole('textbox', { name: 'Contact link' });
  const phone = screen.getByRole('textbox', { name: 'Phone number' });
  fireEvent.change(website, { target: { value: 'https:' } });
  fireEvent.change(contact, { target: { value: 'mailto:help@' } });
  fireEvent.change(phone, { target: { value: '+1 555 01a' } });
  await waitFor(() => {
    const sent = calls.filter((call) => call.method === 'POST').at(-1)?.body as { theme: Record<string, unknown> } | undefined;
    expect(sent?.theme).toMatchObject({ linkback_url: null, contact_url: null, contact_phone: null });
  });
  expect(website).toHaveAccessibleDescription('Not in the preview yet: write an address such as https://example.com.');
  expect(contact).toHaveAccessibleDescription('Not in the preview yet: write an https:// address, or mailto: and one email address.');
  expect(phone).toHaveAccessibleDescription('Not in the preview yet: use digits, spaces and + - ( ).');
  expect(website).not.toHaveAttribute('aria-invalid');
  expect(screen.queryByRole('alert')).not.toBeInTheDocument();

  // Complete values go to the preview as typed.
  fireEvent.change(website, { target: { value: 'https://acme.example' } });
  fireEvent.change(contact, { target: { value: 'mailto:help@acme.example' } });
  fireEvent.change(phone, { target: { value: '+1 (555) 010-2030' } });
  await waitFor(() => {
    const sent = calls.filter((call) => call.method === 'POST').at(-1)?.body as { theme: Record<string, unknown> };
    expect(sent.theme).toMatchObject({ linkback_url: 'https://acme.example', contact_url: 'mailto:help@acme.example', contact_phone: '+1 (555) 010-2030' });
  });
  expect(website).toHaveAccessibleDescription('Linked from the top of every page. An address starting with https:// or http://.');

  // Save still sends what is written, and the server decides.
  fireEvent.change(website, { target: { value: 'https:' } });
  fireEvent.click(screen.getByRole('button', { name: 'Save brand' }));
  await waitFor(() => expect(website).toHaveAttribute('aria-invalid', 'true'));
  expect((calls.find((call) => call.method === 'PUT')?.body as { linkback_url: string }).linkback_url).toBe('https:');
});

test('editing a field a refused save named clears its message there, shows its live hint again, and leaves the focus where the person types', async () => {
  const text = 'Text on the background is 2.85:1; it needs 4.5:1. #5c5c5c passes.';
  const link = 'Links on the background is 3:1; it needs 4.5:1.';
  serve({
    'GET /api/v1/help-center/theme': () => json(200, saved),
    'POST /api/v1/help-center/theme/preview': () => json(200, preview),
    'PUT /api/v1/help-center/theme': () => json(422, { error: { code: 'contrast_too_low', message: `${text} Nothing was saved.`, fields: { 'colors.text': text, 'colors.link': link, linkback_url: 'Send an absolute http or https address.' } } }),
  });
  open(true);
  const textColor = await screen.findByRole('textbox', { name: 'Text color' });
  fireEvent.change(textColor, { target: { value: '#999999' } });
  fireEvent.click(screen.getByRole('button', { name: 'Save brand' }));
  const website = screen.getByRole('textbox', { name: 'Your website' });
  await waitFor(() => expect(website).toHaveFocus());

  fireEvent.change(textColor, { target: { value: '#5c5c5c' } });
  textColor.focus();
  expect(textColor).not.toHaveAttribute('aria-invalid');
  await waitFor(() => expect(textColor).toHaveAccessibleDescription('Contrast 15.51:1 (needs 4.5:1)'));
  // The others keep theirs until they are edited, and the focus stays in the field being typed in.
  expect(screen.getByRole('textbox', { name: 'Link color' })).toHaveAttribute('aria-invalid', 'true');
  expect(website).toHaveAttribute('aria-invalid', 'true');
  expect(textColor).toHaveFocus();

  fireEvent.change(website, { target: { value: 'https://acme.example' } });
  expect(website).not.toHaveAttribute('aria-invalid');
  expect(website).toHaveAccessibleDescription('Linked from the top of every page. An address starting with https:// or http://.');
});

test('the preview waits for the saved brand: no request for the default look while it loads', async () => {
  let loaded: (response: Response) => void = () => {};
  const calls = serve({
    'GET /api/v1/help-center/theme': () => new Promise<Response>((resolve) => { loaded = resolve; }),
    'POST /api/v1/help-center/theme/preview': () => json(200, preview),
  });
  open(true);
  await new Promise((resolve) => setTimeout(resolve, 450));
  expect(calls.filter((call) => call.method === 'POST')).toHaveLength(0);
  loaded(json(200, saved));
  await waitFor(() => expect(calls.filter((call) => call.method === 'POST')).toHaveLength(1));
  expect((calls.find((call) => call.method === 'POST')?.body as { theme: { linkback_url: string } }).theme.linkback_url).toBe('https://acme.example/');
});

const cssRefusal = (message: string) => json(422, { error: { code: 'custom_css_refused', message: `The custom CSS was refused: ${message}. Nothing was saved.`, fields: { custom_css: message } } });

test('custom CSS sits under Advanced, is saved as written, and a refusal opens it with the message there and the caret at the reported line', async () => {
  const message = 'line 2, column 14: url() is not allowed';
  const calls = serve({
    'GET /api/v1/help-center/theme': () => json(200, saved),
    'POST /api/v1/help-center/theme/preview': () => json(200, preview),
    'PUT /api/v1/help-center/theme': () => cssRefusal(message),
  });
  open(true);
  await screen.findByRole('textbox', { name: 'Text color' });
  const css = screen.getByRole('textbox', { name: 'Custom CSS' });
  expect(css).not.toBeVisible();
  const advanced = screen.getByText('Advanced');
  fireEvent.click(advanced);
  expect(css).toBeVisible();
  expect(css).toHaveAccessibleDescription(expect.stringContaining('The contrast checks above do not cover it'));
  const first = '.masthead{border-bottom:2px solid #0b5cad}\n';
  const written = `${first}a{background:url(x)}\n`;
  fireEvent.change(css, { target: { value: written } });
  // Folded again: the refusal must open it to show where.
  fireEvent.click(advanced);
  expect(css).not.toBeVisible();
  fireEvent.click(screen.getByRole('button', { name: 'Save brand' }));
  await waitFor(() => expect(css).toHaveFocus());
  expect(css).toBeVisible();
  expect(css).toHaveAttribute('aria-invalid', 'true');
  expect(css).toHaveAccessibleDescription(message);
  expect((css as HTMLTextAreaElement).selectionStart).toBe(first.length + 13);
  expect((calls.find((call) => call.method === 'PUT')?.body as { custom_css: string }).custom_css).toBe(written);
});

test('the preview shows custom CSS as it is typed, and while the server refuses it keeps the last page and says why at the field', async () => {
  const message = 'line 1, column 14: url() is not allowed';
  const calls = serve({
    'GET /api/v1/help-center/theme': () => json(200, { ...saved, custom_css: '.masthead{border-bottom:2px solid #0b5cad}' }),
    'POST /api/v1/help-center/theme/preview': (call) => ((call.body as { theme: { custom_css: string } }).theme.custom_css.includes('url(') ? cssRefusal(message) : json(200, preview)),
  });
  open(true);
  // Saved custom CSS shows unfolded.
  const css = await screen.findByRole('textbox', { name: 'Custom CSS' });
  expect(css).toBeVisible();
  await screen.findByTitle('Preview of the help center');
  fireEvent.change(css, { target: { value: 'a{background:url(x)}' } });
  await waitFor(() => expect(css).toHaveAccessibleDescription(`Not in the preview yet: ${message}`));
  expect(css).not.toHaveAttribute('aria-invalid');
  expect(screen.getByTitle('Preview of the help center')).toBeInTheDocument();
  expect(screen.getByRole('alert')).toHaveTextContent('The preview keeps the last custom CSS it could show.');
  expect((calls.filter((call) => call.method === 'POST').at(-1)?.body as { theme: { custom_css: string } }).theme.custom_css).toBe('a{background:url(x)}');
});

test('a first preview the server fails to make says so with Retry, and Retry shows the saved brand', async () => {
  let fail = true;
  serve({ 'GET /api/v1/help-center/theme': () => json(200, saved), 'POST /api/v1/help-center/theme/preview': () => (fail ? json(500) : json(200, preview)) });
  open(true);
  const alert = await screen.findByRole('alert');
  expect(alert).toHaveTextContent('The preview could not be shown: the server did not send it.');
  fail = false;
  fireEvent.click(within(alert).getByRole('button', { name: 'Retry' }));
  await screen.findByTitle('Preview of the help center');
  expect(screen.queryByRole('alert')).not.toBeInTheDocument();
});

test('a preview made for another web address is not shown, says so, and Retry asks again', async () => {
  let elsewhere = true;
  const calls = serve({
    'GET /api/v1/help-center/theme': () => json(200, saved),
    'POST /api/v1/help-center/theme/preview': () => json(200, elsewhere ? { ...preview, html: preview.html.replaceAll(window.location.origin, 'https://app.example.com') } : preview),
  });
  open(true);
  const alert = await screen.findByRole('alert');
  expect(alert).toHaveTextContent('The preview could not be shown: it does not match this page. If Retry does not help, reload the page; changes you have not saved are lost.');
  expect(screen.queryByTitle('Preview of the help center')).not.toBeInTheDocument();
  elsewhere = false;
  fireEvent.click(within(alert).getByRole('button', { name: 'Retry' }));
  await screen.findByTitle('Preview of the help center');
  expect(calls.filter((call) => call.method === 'POST')).toHaveLength(2);
});

test('a first preview refused for a field says so in the panel and beside that field', async () => {
  const message = 'The logo must be an image of the media library, outside its trash.';
  serve({
    'GET /api/v1/help-center/theme': () => json(200, saved),
    'POST /api/v1/help-center/theme/preview': () => json(422, { error: { code: 'media_not_found', message: 'The logo and favicon must be images of the media library, outside its trash. Nothing was saved.', fields: { logo_media_id: message } } }),
  });
  open(true);
  const alert = await screen.findByText('The preview could not be shown: a setting is not accepted. The field marked in the form says why.');
  expect(alert).toHaveAttribute('role', 'alert');
  expect(within(alert).queryByRole('button', { name: 'Retry' })).not.toBeInTheDocument();
  expect(screen.getByText(`Not in the preview yet: ${message}`)).toBeInTheDocument();
});

test('a preview refused for a link says so at that link, counting the rows the preview left out', async () => {
  const reason = 'Use a public https address.';
  serve({
    'GET /api/v1/help-center/theme': () => json(200, { ...saved, header_links: [{ label: 'One', url: 'https://one.example/' }, { label: 'Two', url: 'https://two.example/' }] }),
    'POST /api/v1/help-center/theme/preview': ({ body }) => ((body as { theme: { header_links: unknown[] } }).theme.header_links.length === 1
      ? json(422, { error: { code: 'validation_failed', message: 'Nothing was saved.', fields: { 'header_links.0.url': reason } } }) : json(200, preview)),
  });
  open(true);
  await screen.findByTitle('Preview of the help center');
  // Without its address the first link is not sent, so the second one is the first the server counts.
  fireEvent.change(screen.getAllByLabelText('Address')[0]!, { target: { value: '' } });
  expect(await screen.findByText(`Not in the preview yet: ${reason}`)).toBeInTheDocument();
  expect(screen.getAllByLabelText('Address')[0]).not.toHaveAttribute('aria-invalid');
  expect(screen.getAllByLabelText('Address')[1]).toHaveAttribute('aria-invalid', 'true');
});

test('a saved brand whose first preview is refused never claims to show an earlier one, and names a step the reader has', async () => {
  const refuse = () => json(422, { error: { code: 'validation_failed', message: 'Nothing was saved.', fields: { custom_css: 'line 1, column 1: url() is not allowed.' } } });
  serve({ 'GET /api/v1/help-center/theme': () => json(200, { ...saved, custom_css: 'a{background:url(x)}' }), 'POST /api/v1/help-center/theme/preview': refuse });
  const admin = open(true);
  expect(await screen.findByRole('alert')).toHaveTextContent('The preview could not be shown: a setting is not accepted. The field marked in the form says why.');
  expect(screen.getByText('Not in the preview yet: line 1, column 1: url() is not allowed.')).toBeInTheDocument();
  admin.unmount();
  // Someone who is not an admin has no form to look at.
  open(false);
  expect(await screen.findByRole('alert')).toHaveTextContent('The preview could not be shown: a saved setting is not accepted. An admin can change it here.');
});

test('the custom CSS field counts bytes of UTF-8, as the server limits it, and marks a text over 32,768 bytes', async () => {
  serve({ 'GET /api/v1/help-center/theme': () => json(200, saved), 'POST /api/v1/help-center/theme/preview': () => json(200, preview) });
  open(true);
  await screen.findByRole('textbox', { name: 'Text color' });
  const css = screen.getByRole('textbox', { name: 'Custom CSS' });
  expect(screen.getByText('0 of 32,768 bytes')).toBeInTheDocument();
  // 3 + 6 + 3: each of the two CJK characters takes three bytes.
  fireEvent.change(css, { target: { value: '/* 日本 */' } });
  expect(screen.getByText('12 of 32,768 bytes')).not.toHaveClass('error-copy');
  fireEvent.change(css, { target: { value: 'é'.repeat(16_385) } });
  expect(screen.getByText('32,770 of 32,768 bytes')).toHaveClass('error-copy');
});

// Each row keeps one short line; the how and why sit in the tip next to it.
test('the brand says what it holds in one line, and that the preview shows it before saving in a tip', async () => {
  serve({ 'GET /api/v1/help-center/theme': () => json(200, saved), 'POST /api/v1/help-center/theme/preview': () => json(200, preview) });
  render(<QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}><HelpCenterThemeSection canManage /></QueryClientProvider>);
  const section = (await screen.findByRole('heading', { name: 'Brand' })).closest('section') as HTMLElement;
  expect(section).toHaveTextContent('Logo, colors, fonts and links of the public pages.');
  expect(within(section).getByRole('button', { name: 'About Brand' })).toHaveAccessibleDescription('The preview shows the result before you save.');
});

test('the colors say what empty means in one line, and what any color does to dark mode in a tip', async () => {
  serve({ 'GET /api/v1/help-center/theme': () => json(200, saved), 'POST /api/v1/help-center/theme/preview': () => json(200, preview) });
  open(true);
  const colors = (await screen.findByText('Empty uses the default.')).closest('fieldset') as HTMLElement;
  expect(within(colors).getByRole('button', { name: 'About Colors' })).toHaveAccessibleDescription(
    'With any color set, the pages stay light even for readers who use dark mode.');
});

test('the custom CSS field says what it is for in one line, and what is refused in a tip with a link to the guide', async () => {
  serve({ 'GET /api/v1/help-center/theme': () => json(200, { ...saved, custom_css: '.masthead{color:red}' }), 'POST /api/v1/help-center/theme/preview': () => json(200, preview) });
  open(true);
  const field = (await screen.findByRole('textbox', { name: 'Custom CSS' })).closest('.field') as HTMLElement;
  expect(field).toHaveTextContent('For details the fields above do not cover.');
  const tip = within(field).getByRole('button', { name: 'About Custom CSS' });
  expect(tip).toHaveAccessibleDescription(
    'It is added after the brand on every public page. Nothing may load from elsewhere: url(), @import and @font-face are refused. The contrast checks above do not cover it, so check the preview.');
  fireEvent.click(tip);
  expect(within(field).getByRole('link', { name: 'Learn more' })).toHaveAttribute('href', 'https://colliedesk.com/docs/knowledge-base#custom-css');
});

test('the custom CSS field, while a refusal shows in place of the help, describes itself only with ids that are on the page', async () => {
  serve({
    'GET /api/v1/help-center/theme': () => json(200, { ...saved, custom_css: 'a{color:red}' }),
    'POST /api/v1/help-center/theme/preview': () => json(200, preview),
    'PUT /api/v1/help-center/theme': () => cssRefusal('line 1, column 3: url() is not allowed'),
  });
  open(true);
  const css = await screen.findByRole('textbox', { name: 'Custom CSS' });
  fireEvent.change(css, { target: { value: 'a{background:url(x)}' } });
  fireEvent.click(screen.getByRole('button', { name: 'Save brand' }));
  await waitFor(() => expect(css).toHaveAttribute('aria-invalid', 'true'));
  const missing = (css.getAttribute('aria-describedby') ?? '').split(/\s+/).filter((part) => part && !document.getElementById(part));
  expect(missing).toEqual([]);
});

test('the contact link says it falls back to the support address, and unticking Show a contact link hides it on every page once saved', async () => {
  const calls = serve({
    'GET /api/v1/help-center/theme': () => json(200, { ...saved, contact_default: 'mailto:help@acme.example' }),
    'POST /api/v1/help-center/theme/preview': () => json(200, preview),
    'PUT /api/v1/help-center/theme': (call) => json(200, { ...saved, ...(call.body as object), contact_default: 'mailto:help@acme.example' }),
  });
  open(true);
  const show = await screen.findByRole('checkbox', { name: 'Show a contact link' });
  const contact = screen.getByRole('textbox', { name: 'Contact link' });
  expect(show).toBeChecked();
  expect(contact).toHaveAccessibleDescription('Empty uses help@acme.example.');
  expect(contact).toHaveAttribute('placeholder', 'mailto:help@acme.example');
  // The checkbox sits between the website and the contact link, in the order of the page.
  const order = [screen.getByRole('textbox', { name: 'Your website' }), show, contact];
  order.slice(1).forEach((control, i) => expect(order[i]!.compareDocumentPosition(control) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy());

  fireEvent.click(show);
  expect(show).not.toBeChecked();
  // The link stays editable: only the hint says the state.
  expect(contact).toBeEnabled();
  expect(contact).toHaveAccessibleDescription('Hidden on every page. The phone number still shows.');
  await waitFor(() => {
    const sent = calls.filter((call) => call.method === 'POST').at(-1)?.body as { theme: Record<string, unknown> };
    expect(sent.theme).toMatchObject({ contact_off: true });
  });
  fireEvent.click(screen.getByRole('button', { name: 'Save brand' }));
  await screen.findByText('Saved. Live on the next page load.');
  expect(calls.find((call) => call.method === 'PUT')?.body).toMatchObject({ contact_off: true, contact_url: null });

  // A written link says where it shows, and Reset to default look ticks the box again.
  fireEvent.click(show);
  fireEvent.change(contact, { target: { value: 'https://acme.example/contact' } });
  expect(contact).toHaveAccessibleDescription('Shown in the footer: an https:// address, or mailto: and one email address.');
  fireEvent.click(show);
  fireEvent.click(screen.getByRole('button', { name: 'Reset to default look' }));
  expect(show).toBeChecked();
  expect(contact).toHaveValue('');
});

test('with no email channel, the empty contact link says there is no link and where to connect one', async () => {
  serve({ 'GET /api/v1/help-center/theme': () => json(200, saved), 'POST /api/v1/help-center/theme/preview': () => json(200, preview) });
  open(true);
  const contact = await screen.findByRole('textbox', { name: 'Contact link' });
  expect(contact).toHaveAccessibleDescription('Empty: no link. Connect email to use its address.');
  expect(contact).not.toHaveAttribute('placeholder');
  fireEvent.click(screen.getByRole('button', { name: 'About Contact link' }));
  expect(screen.getByRole('link', { name: 'Open email channels' })).toHaveAttribute('href', '/settings/channels');
});

test('a refusal of the contact switch moves the focus to it', async () => {
  serve({
    'GET /api/v1/help-center/theme': () => json(200, saved),
    'POST /api/v1/help-center/theme/preview': () => json(200, preview),
    'PUT /api/v1/help-center/theme': () => json(422, { error: { code: 'validation_failed', message: 'Check the highlighted fields. Nothing was saved.', fields: { contact_off: 'Send true or false.', contact_phone: 'Use digits.' } } }),
  });
  open(true);
  const show = await screen.findByRole('checkbox', { name: 'Show a contact link' });
  fireEvent.click(screen.getByRole('button', { name: 'Save brand' }));
  await waitFor(() => expect(show).toHaveFocus());
  expect(show).toHaveAttribute('aria-invalid', 'true');
  expect(show).toHaveAccessibleDescription('Send true or false.');
});

test('someone who cannot change the brand reads whether the pages show a contact link and which', async () => {
  const values = async (theme: object) => {
    serve({ 'GET /api/v1/help-center/theme': () => json(200, { ...saved, ...theme }), 'POST /api/v1/help-center/theme/preview': () => json(200, preview) });
    const { unmount } = render(<QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}><HelpCenterThemeForm canManage={false} /></QueryClientProvider>);
    const shown = within(await screen.findByRole('list', { name: 'Brand' })).getByText('Contact link').nextElementSibling?.textContent;
    unmount();
    return shown;
  };
  expect(await values({ contact_default: 'mailto:help@acme.example' })).toBe('help@acme.example (default)');
  expect(await values({ contact_default: 'mailto:help@acme.example', contact_url: 'https://acme.example/contact' })).toBe('https://acme.example/contact');
  expect(await values({ contact_default: 'mailto:help@acme.example', contact_off: true })).toBe('Off');
  expect(await values({})).toBe('None');
});

test('an admin adds, orders and removes header links; Save sends them in order and leaves out a row with nothing written', async () => {
  const calls = serve({
    'GET /api/v1/help-center/theme': () => json(200, { ...saved, header_links: [{ label: 'Pricing', url: 'https://acme.example/pricing' }] }),
    'POST /api/v1/help-center/theme/preview': () => json(200, preview),
    'PUT /api/v1/help-center/theme': (call) => json(200, { ...saved, ...(call.body as object) }),
  });
  open(true);
  const list = await screen.findByRole('group', { name: 'Header links' });
  expect(within(list).getByText('1 of 5')).toBeInTheDocument();
  fireEvent.click(within(list).getByRole('button', { name: 'Add header link' }));
  // The new row's label takes the focus, and the list says what happened.
  const second = within(list).getByRole('group', { name: 'Link 2' });
  await waitFor(() => expect(within(second).getByRole('textbox', { name: 'Label' })).toHaveFocus());
  expect(within(list).getByRole('status')).toHaveTextContent('Link 2 added.');
  fireEvent.change(within(second).getByRole('textbox', { name: 'Label' }), { target: { value: ' Status ' } });
  fireEvent.change(within(second).getByRole('textbox', { name: 'Address' }), { target: { value: 'https://status.acme.example' } });
  // Moving the second row up keeps the focus on it and reads out its new place.
  fireEvent.click(within(second).getByRole('button', { name: 'Move link 2 up' }));
  await waitFor(() => expect(within(list).getByRole('status')).toHaveTextContent('Moved link 2 to place 1 of 2.'));
  expect(within(within(list).getByRole('group', { name: 'Link 1' })).getByRole('textbox', { name: 'Label' })).toHaveValue(' Status ');
  // A third row left empty is not sent.
  fireEvent.click(within(list).getByRole('button', { name: 'Add header link' }));
  fireEvent.click(screen.getByRole('button', { name: 'Save brand' }));
  await screen.findByText('Saved. Live on the next page load.');
  expect(calls.find((call) => call.method === 'PUT')?.body).toMatchObject({
    header_links: [{ label: 'Status', url: 'https://status.acme.example' }, { label: 'Pricing', url: 'https://acme.example/pricing' }],
  });
  // Removing a row moves the focus to the remove button of the row that takes its place.
  const after = screen.getByRole('group', { name: 'Header links' });
  fireEvent.click(within(after).getByRole('button', { name: 'Remove link 1' }));
  expect(within(after).getByRole('button', { name: 'Remove link 1' })).toHaveFocus();
  expect(within(after).getByRole('status')).toHaveTextContent('Status removed.');
  fireEvent.click(within(after).getByRole('button', { name: 'Remove link 1' }));
  expect(within(after).getByRole('button', { name: 'Add header link' })).toHaveFocus();
  expect(within(after).getByText('None')).toBeInTheDocument();
});

test('at five header links Add says the limit and adds nothing; a row still being typed stays out of the preview', async () => {
  const five = Array.from({ length: 5 }, (_, index) => ({ label: `Link ${index}`, url: `https://acme.example/${index}` }));
  const calls = serve({
    'GET /api/v1/help-center/theme': () => json(200, { ...saved, header_links: five.slice(0, 4) }),
    'POST /api/v1/help-center/theme/preview': () => json(200, preview),
  });
  open(true);
  const list = await screen.findByRole('group', { name: 'Header links' });
  fireEvent.click(within(list).getByRole('button', { name: 'Add header link' }));
  const fifth = within(list).getByRole('group', { name: 'Link 5' });
  fireEvent.change(within(fifth).getByRole('textbox', { name: 'Address' }), { target: { value: 'http://acme.example/blog' } });
  expect(within(fifth).getByText('Not in the preview: needs a label and an https:// address.')).toBeInTheDocument();
  await waitFor(() => {
    const last = calls.filter((call) => call.path.endsWith('/theme/preview')).at(-1)?.body as { theme: { header_links: unknown[] } } | undefined;
    expect(last?.theme.header_links).toEqual(five.slice(0, 4));
  });
  const add = within(list).getByRole('button', { name: 'Add header link' });
  expect(add).toHaveAttribute('aria-disabled', 'true');
  expect(add).toHaveAccessibleDescription('Up to 5 header links.');
  expect(within(list).getByText('5 of 5')).toBeInTheDocument();
  fireEvent.click(add);
  expect(within(list).queryByRole('group', { name: 'Link 6' })).not.toBeInTheDocument();
});

test('a refused link names its field; the focus goes to the first, and an edit of the row clears only that message', async () => {
  serve({
    'GET /api/v1/help-center/theme': () => json(200, saved),
    'POST /api/v1/help-center/theme/preview': () => json(200, preview),
    'PUT /api/v1/help-center/theme': () => json(422, { error: { code: 'validation_failed', message: 'Nothing was saved.', fields: {
      'footer_links.0.url': 'Send an absolute https address.', 'social_links.x': 'An X address is on x.com or twitter.com.',
    } } }),
  });
  open(true);
  const footer = await screen.findByRole('group', { name: 'Footer links' });
  fireEvent.click(within(footer).getByRole('button', { name: 'Add footer link' }));
  const row = within(footer).getByRole('group', { name: 'Link 1' });
  fireEvent.change(within(row).getByRole('textbox', { name: 'Label' }), { target: { value: 'Blog' } });
  fireEvent.change(within(row).getByRole('textbox', { name: 'Address' }), { target: { value: 'http://acme.example/blog' } });
  const x = screen.getByRole('textbox', { name: 'X' });
  fireEvent.change(x, { target: { value: 'https://mastodon.example/@acme' } });
  // Before saving, the social field already says where an X address is.
  expect(x).toHaveAccessibleDescription('An X address is on x.com or twitter.com.');
  fireEvent.click(screen.getByRole('button', { name: 'Save brand' }));
  const address = within(row).getByRole('textbox', { name: 'Address' });
  await waitFor(() => expect(address).toHaveFocus());
  expect(address).toHaveAttribute('aria-invalid', 'true');
  expect(address).toHaveAccessibleDescription('Send an absolute https address.');
  expect(x).toHaveAttribute('aria-invalid', 'true');
  fireEvent.change(address, { target: { value: 'https://acme.example/blog' } });
  expect(address).not.toHaveAttribute('aria-invalid');
  expect(x).toHaveAttribute('aria-invalid', 'true');
});

test('social accounts send one address per network, empty as null, and an agent reads the links and accounts set', async () => {
  const calls = serve({
    'GET /api/v1/help-center/theme': () => json(200, saved),
    'POST /api/v1/help-center/theme/preview': () => json(200, preview),
    'PUT /api/v1/help-center/theme': (call) => json(200, { ...saved, ...(call.body as object) }),
  });
  open(true);
  const github = await screen.findByRole('textbox', { name: 'GitHub' });
  expect(screen.getAllByRole('textbox').filter((box) => box.id.startsWith('theme-social-links-')).map((box) => box.id))
    .toEqual(['x', 'linkedin', 'facebook', 'youtube', 'github', 'instagram'].map((key) => `theme-social-links-${key}`));
  fireEvent.change(github, { target: { value: ' https://github.com/acme ' } });
  fireEvent.click(screen.getByRole('button', { name: 'Save brand' }));
  await screen.findByText('Saved. Live on the next page load.');
  expect(calls.find((call) => call.method === 'PUT')?.body).toMatchObject({ social_links: { ...noSocial, github: 'https://github.com/acme' } });
});

test('someone who cannot change the brand reads its links and social accounts by name', async () => {
  serve({
    'GET /api/v1/help-center/theme': () => json(200, {
      ...saved, header_links: [{ label: 'Pricing', url: 'https://acme.example/pricing' }, { label: 'Status', url: 'https://status.acme.example' }],
      social_links: { ...noSocial, x: 'https://x.com/acme', linkedin: 'https://linkedin.com/company/acme' },
    }),
    'POST /api/v1/help-center/theme/preview': () => json(200, preview),
  });
  open(false);
  const values = await screen.findByRole('list', { name: 'Brand' });
  expect(within(values).getByText('Header links').nextElementSibling).toHaveTextContent('Pricing, Status');
  expect(within(values).getByText('Footer links').nextElementSibling).toHaveTextContent('None');
  expect(within(values).getByText('Social accounts').nextElementSibling).toHaveTextContent('X, LinkedIn');
});

test('a refusal of a link after an empty row marks the row that was refused, not the empty one', async () => {
  const calls = serve({
    'GET /api/v1/help-center/theme': () => json(200, saved),
    'POST /api/v1/help-center/theme/preview': () => json(200, preview),
    // The server counts only the links sent: the empty first row is left out, so "Blog" is footer_links.0.
    'PUT /api/v1/help-center/theme': () => json(422, { error: { code: 'validation_failed', message: 'Nothing was saved.', fields: { 'footer_links.0.url': 'Send an absolute https address.' } } }),
  });
  open(true);
  const footer = await screen.findByRole('group', { name: 'Footer links' });
  fireEvent.click(within(footer).getByRole('button', { name: 'Add footer link' }));
  fireEvent.click(within(footer).getByRole('button', { name: 'Add footer link' }));
  const [empty, blog] = [within(footer).getByRole('group', { name: 'Link 1' }), within(footer).getByRole('group', { name: 'Link 2' })];
  fireEvent.change(within(blog).getByRole('textbox', { name: 'Label' }), { target: { value: 'Blog' } });
  fireEvent.change(within(blog).getByRole('textbox', { name: 'Address' }), { target: { value: 'http://acme.example/blog' } });
  fireEvent.click(screen.getByRole('button', { name: 'Save brand' }));
  const address = within(blog).getByRole('textbox', { name: 'Address' });
  await waitFor(() => expect(address).toHaveFocus());
  expect((calls.find((call) => call.method === 'PUT')?.body as { footer_links: unknown[] }).footer_links).toEqual([{ label: 'Blog', url: 'http://acme.example/blog' }]);
  expect(address).toHaveAttribute('aria-invalid', 'true');
  expect(address).toHaveAccessibleDescription('Send an absolute https address.');
  expect(within(empty).getByRole('textbox', { name: 'Address' })).not.toHaveAttribute('aria-invalid');
});

test('a link label of 40 emoji fits the field and the preview; at 41 the preview leaves it out and says to shorten it', async () => {
  const calls = serve({
    'GET /api/v1/help-center/theme': () => json(200, saved),
    'POST /api/v1/help-center/theme/preview': () => json(200, preview),
  });
  open(true);
  const header = await screen.findByRole('group', { name: 'Header links' });
  fireEvent.click(within(header).getByRole('button', { name: 'Add header link' }));
  const row = within(header).getByRole('group', { name: 'Link 1' });
  const label = within(row).getByRole('textbox', { name: 'Label' });
  // The field counts UTF-16 units: 40 emoji are 80 of them.
  expect(label).toHaveAttribute('maxLength', '80');
  fireEvent.change(label, { target: { value: '🙂'.repeat(40) } });
  fireEvent.change(within(row).getByRole('textbox', { name: 'Address' }), { target: { value: 'https://acme.example/' } });
  await waitFor(() => {
    const last = calls.filter((call) => call.path.endsWith('/theme/preview')).at(-1)?.body as { theme: { header_links: unknown[] } } | undefined;
    expect(last?.theme.header_links).toEqual([{ label: '🙂'.repeat(40), url: 'https://acme.example/' }]);
  });
  expect(within(row).queryByText('Not in the preview: needs a label and an https:// address.')).not.toBeInTheDocument();
  fireEvent.change(label, { target: { value: '🙂'.repeat(41) } });
  expect(within(row).getByText('Not in the preview: use at most 40 characters.')).toBeInTheDocument();
  expect(within(row).queryByText('Not in the preview: needs a label and an https:// address.')).not.toBeInTheDocument();
});

test('Topics, after the footer and before the colors, turns on the number of articles beside each topic; the preview and Save send it and Reset turns it off', async () => {
  const calls = serve({
    'GET /api/v1/help-center/theme': () => json(200, saved),
    'POST /api/v1/help-center/theme/preview': () => json(200, preview),
    'PUT /api/v1/help-center/theme': (call) => json(200, { ...saved, ...(call.body as object) }),
  });
  open(true);
  const counts = await screen.findByRole('checkbox', { name: 'Show the number of articles beside each topic' });
  expect(counts).not.toBeChecked();
  expect(counts).toHaveAccessibleDescription('Also beside sections; home cards end with “View all 12”.');
  expect(within(screen.getByRole('group', { name: 'Topics' })).getByRole('checkbox')).toBe(counts);
  // In the order of the page: the footer's social accounts, then Topics, then the colors.
  const order = [screen.getByRole('textbox', { name: 'Instagram' }), counts, screen.getByRole('textbox', { name: 'Primary color' })];
  order.slice(1).forEach((control, i) => expect(order[i]!.compareDocumentPosition(control) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy());

  fireEvent.click(counts);
  expect(counts).toBeChecked();
  await waitFor(() => {
    const sent = calls.filter((call) => call.method === 'POST').at(-1)?.body as { theme: Record<string, unknown> };
    expect(sent.theme).toMatchObject({ show_article_counts: true });
  });
  fireEvent.click(screen.getByRole('button', { name: 'Save brand' }));
  await screen.findByText('Saved. Live on the next page load.');
  expect(calls.find((call) => call.method === 'PUT')?.body).toMatchObject({ show_article_counts: true });
  expect(counts).toBeChecked();

  fireEvent.click(screen.getByRole('button', { name: 'Reset to default look' }));
  expect(counts).not.toBeChecked();
});

test('a refusal of the article counts moves the focus to its checkbox and says why under it', async () => {
  serve({
    'GET /api/v1/help-center/theme': () => json(200, saved),
    'POST /api/v1/help-center/theme/preview': () => json(200, preview),
    'PUT /api/v1/help-center/theme': () => json(422, { error: { code: 'validation_failed', message: 'Check the highlighted fields. Nothing was saved.', fields: { show_article_counts: 'Send true or false.', 'colors.text': 'Use #rrggbb.' } } }),
  });
  open(true);
  const counts = await screen.findByRole('checkbox', { name: 'Show the number of articles beside each topic' });
  fireEvent.click(screen.getByRole('button', { name: 'Save brand' }));
  await waitFor(() => expect(counts).toHaveFocus());
  expect(counts).toHaveAttribute('aria-invalid', 'true');
  expect(counts).toHaveAccessibleDescription('Send true or false.');
});

test('someone who cannot change the brand reads whether the pages show article counts', async () => {
  const value = async (on: boolean) => {
    serve({ 'GET /api/v1/help-center/theme': () => json(200, { ...saved, show_article_counts: on }), 'POST /api/v1/help-center/theme/preview': () => json(200, preview) });
    const { unmount } = render(<QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}><HelpCenterThemeForm canManage={false} /></QueryClientProvider>);
    const item = within(await screen.findByRole('list', { name: 'Brand' })).getByText('Article counts');
    const shown = item.nextElementSibling?.textContent;
    // Right after the social accounts, as on the form.
    expect(item.closest('li')?.previousElementSibling?.textContent).toMatch(/^Social accounts/);
    unmount();
    return shown;
  };
  expect(await value(true)).toBe('On');
  expect(await value(false)).toBe('Off');
});

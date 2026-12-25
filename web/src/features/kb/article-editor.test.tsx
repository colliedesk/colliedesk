import { focusManager, QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { act, fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import { afterEach, expect, test, vi } from 'vitest';
import { ArticleRoute } from './article-editor';
import { article, collections, ids, json, me, refusal, serve, noStats } from './kb.test.fixture';

const navigate = vi.hoisted(() => vi.fn());
const blocker = vi.hoisted(() => vi.fn());
vi.mock('@tanstack/react-router', () => ({ useNavigate: () => navigate, useBlocker: blocker }));
// The editor is a field with its contract here (editor/fake-editor.test.fixture.tsx); codemirror-editor.test.tsx
// runs the real one.
vi.mock('./editor/codemirror-editor', () => import('./editor/fake-editor.test.fixture'));
// A video's parts go through XMLHttpRequest (for the progress); here they land at once.
const sentParts = vi.hoisted(() => [] as string[]);
vi.mock('./media-api', async (original) => ({
  ...(await original<typeof import('./media-api')>()),
  sendPart: async (_id: string, part: Blob, first: number, size: number, onSent: (bytes: number) => void) => {
    sentParts.push(`${first}+${part.size}/${size}`);
    onSent(part.size);
    return { status: 200, body: { id: '77777777-0000-4000-8000-000000000001', kind: 'video', name: 'tour', size, offset: first + part.size, part_size: 8,
      expires_at: '2026-10-22T00:00:00Z', media_id: null, created_by: null, created_at: '2026-10-21T00:00:00Z' }, offset: String(first + part.size) };
  },
}));
afterEach(() => { navigate.mockReset(); blocker.mockReset(); vi.unstubAllGlobals(); localStorage.clear(); });

// settle waits for the editor to tell the page of what was typed, as it does a moment after typing stops.
const settle = () => act(() => new Promise((resolve) => { setTimeout(resolve, 150); }));
const uploaded = { id: ids.image, kind: 'image', content_type: 'image/png', size: 4, sha256: 'ab', url: `/api/v1/kb/images/${ids.image}`, name: 'login screen', alt: '', width: 1, height: 1,
  duration_ms: null, codecs: [], thumbnail_url: null, poster_url: null, kept: false, deleted_at: null, created_at: '2026-10-02T00:00:00Z', updated_at: '2026-10-02T00:00:00Z' };

function open(props: { articleId?: string; collectionId?: string }, client = new QueryClient({ defaultOptions: { queries: { retry: false } } })) {
  render(<QueryClientProvider client={client}><ArticleRoute {...props} /></QueryClientProvider>);
  return client;
}

const noVotes = { article_id: ids.article, helpful: 0, not_helpful: 0, imported: { helpful: 0, not_helpful: 0 }, votes: [], resets: [] };
const base = { 'GET /api/v1/auth/me': () => json(200, me), 'GET /api/v1/kb/collections': () => json(200, { items: collections }),
  [`GET /api/v1/kb/articles/${ids.article}/votes`]: () => json(200, noVotes), [`GET /api/v1/kb/articles/${ids.article}/stats`]: () => json(200, noStats) };

test('a new article is saved as a draft in the collection it was started from, then opens as itself', async () => {
  const calls = serve({ ...base, 'POST /api/v1/kb/articles': () => json(201, article({ title: 'Reset your password', body_md: '# Steps' })) });
  open({ collectionId: ids.setup });
  fireEvent.change(await screen.findByRole('textbox', { name: 'Title' }), { target: { value: '  Reset your password ' } });
  fireEvent.change(screen.getByRole('textbox', { name: 'Text (Markdown)' }), { target: { value: '# Steps' } });
  expect(screen.getByRole('combobox', { name: 'Collections' })).toHaveValue(ids.setup);
  fireEvent.click(screen.getByRole('button', { name: 'Save draft' }));
  await waitFor(() => expect(navigate).toHaveBeenCalledWith({ to: '/knowledge/articles/$articleId', params: { articleId: ids.article }, replace: true }));
  expect(calls.find((call) => call.method === 'POST')?.body).toEqual({ collection_id: ids.setup, title: 'Reset your password', body_md: '# Steps', status: 'draft' });
});

test('an article a sent reply contradicts says it may be out of date and lists the reply', async () => {
  const conflicts = { article_id: ids.article, open: 1, conflicts: [{ id: '11111111-1111-4111-8111-111111111111', reason: 'The reply says 48 hours, the article 24.',
    created_at: '2026-11-20T09:00:00Z', reply: { message_id: '11111111-1111-4111-8111-111111111119', excerpt: 'The link works for 48 hours.', author: { agent_id: null, name: 'Bea' },
      sent_at: '2026-11-20T08:59:00Z', conversation: null }, cleared_at: null, cleared_by: null, cleared_with_token: null }] };
  serve({ ...base, [`GET /api/v1/kb/articles/${ids.article}`]: () => json(200, article({ open_conflicts: 1 })),
    [`GET /api/v1/kb/articles/${ids.article}/conflicts`]: () => json(200, conflicts) });
  open({ articleId: ids.article });
  const box = await screen.findByRole('region', { name: 'May be out of date' });
  expect(await within(box).findByText('The link works for 48 hours.')).toBeInTheDocument();
});

test('an article no reply contradicts loads no conflicts', async () => {
  const calls = serve({ ...base, [`GET /api/v1/kb/articles/${ids.article}`]: () => json(200, article()) });
  open({ articleId: ids.article });
  await screen.findByRole('region', { name: 'Readers\' votes' });
  expect(screen.queryByRole('region', { name: 'May be out of date' })).not.toBeInTheDocument();
  expect(calls.some((call) => call.path.endsWith('/conflicts'))).toBe(false);
});

// The sent replies the small model flagged on the article, open first; cleared ones stay listed below.
const conflictsPath = `/api/v1/kb/articles/${ids.article}/conflicts`;
const flag = (n: number, cleared = false) => ({ id: `1111111${n}-1111-4111-8111-111111111111`, reason: 'The reply says 48 hours, the article 24.', created_at: '2026-11-20T09:00:00Z',
  reply: { message_id: `1111111${n}-1111-4111-8111-111111111119`, excerpt: `Reply ${n}: the link works for 48 hours.`, author: { agent_id: null, name: 'Bea' }, sent_at: '2026-11-20T08:59:00Z', conversation: null },
  cleared_at: cleared ? '2026-11-21T10:00:00Z' : null, cleared_by: cleared ? { agent_id: me.agent.id, name: 'Ada' } : null, cleared_with_token: null });
const replies = (open: number, total: number) => ({ article_id: ids.article, open, conflicts: Array.from({ length: total }, (_, at) => flag(at + 1, at >= open)) });
type Cached = { open_conflicts: number; updated_at: string };
// pageNotice is the editor's line for screen readers: what just happened, said once.
// conflictsBox is the box whatever its heading says.
const conflictsBox = () => document.querySelector('section.kb-conflicts-box');
const pageNotice = () => document.querySelector('main > p.sr-only[role="status"]');

test('clearing the last flag removes the box at once, keeps what is typed, and the list and the article read none open', async () => {
  const flagged = article({ open_conflicts: 2 });
  const calls = serve({ ...base, [`GET /api/v1/kb/articles/${ids.article}`]: () => json(200, flagged),
    [`GET ${conflictsPath}`]: () => json(200, replies(2, 2)), [`POST ${conflictsPath}/clear`]: () => json(200, replies(0, 2)) });
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  client.setQueryData(['kb-articles', 'approved'], { items: [] });
  open({ articleId: ids.article }, client);
  const box = await screen.findByRole('region', { name: 'May be out of date' });
  fireEvent.change(screen.getByRole('textbox', { name: 'Title' }), { target: { value: 'Reset your password in two steps' } });
  const before = calls.length;
  fireEvent.click(await within(box).findByRole('button', { name: 'Clear the flag' }));
  await waitFor(() => expect(conflictsBox()).toBeNull());
  expect(screen.queryByRole('region', { name: 'Replies that disagreed' })).not.toBeInTheDocument();
  expect(screen.queryByRole('list', { name: 'Replies, open first' })).not.toBeInTheDocument();
  expect(screen.queryByRole('button', { name: 'Clear the flag' })).not.toBeInTheDocument();
  expect(screen.getByRole('textbox', { name: 'Title' })).toHaveValue('Reset your password in two steps');
  expect(pageNotice()).toHaveTextContent('Flag cleared. The replies stay on record.');
  const cached = client.getQueryData<Cached>(['kb-article', ids.article]);
  expect(cached?.open_conflicts).toBe(0);
  expect(cached?.updated_at).toBe(flagged.updated_at);
  expect(client.getQueryState(['kb-articles', 'approved'])?.isInvalidated).toBe(true);
  await waitFor(() => expect(screen.getByRole('heading', { name: 'Readers\' votes' })).toHaveFocus());
  // Only the lists that show the mark are read again: not the tree, the trash or a help center's home.
  const after = calls.slice(before).filter((call) => call.method === 'GET').map((call) => call.path);
  expect(after.filter((path) => path.endsWith('/kb/collections') || path.includes('trash') || path.includes('help-center'))).toEqual([]);
});

test('clearing one of several keeps the box with the count the server answered', async () => {
  serve({ ...base, [`GET /api/v1/kb/articles/${ids.article}`]: () => json(200, article({ open_conflicts: 2 })),
    [`GET ${conflictsPath}`]: () => json(200, replies(2, 2)), [`POST ${conflictsPath}/clear`]: () => json(200, replies(1, 3)) });
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  client.setQueryData(['kb-articles', 'approved'], { items: [] });
  open({ articleId: ids.article }, client);
  const box = await screen.findByRole('region', { name: 'May be out of date' });
  fireEvent.click(await within(box).findByRole('button', { name: 'Clear the flag' }));
  expect(await within(box).findByText('1 sent reply says something the article does not.')).toBeInTheDocument();
  await waitFor(() => expect(client.getQueryData<Cached>(['kb-article', ids.article])?.open_conflicts).toBe(1));
  expect(client.getQueryState(['kb-articles', 'approved'])?.isInvalidated).toBe(true);
  expect(within(box).getByRole('button', { name: 'Clear the flag' })).toBeInTheDocument();
  expect(pageNotice()).not.toHaveTextContent('Flag cleared');
});

test('a flag cleared elsewhere leaves when the replies are read again', async () => {
  let openNow = 2;
  serve({ ...base, [`GET /api/v1/kb/articles/${ids.article}`]: () => json(200, article({ open_conflicts: openNow })),
    [`GET ${conflictsPath}`]: () => json(200, replies(openNow, 2)) });
  const client = open({ articleId: ids.article }, new QueryClient({ defaultOptions: { queries: { retry: false, staleTime: 0 } } }));
  const box = await screen.findByRole('region', { name: 'May be out of date' });
  expect(await within(box).findByText('2 sent replies say something the article does not.')).toBeInTheDocument();
  const title = screen.getByRole('textbox', { name: 'Title' });
  title.focus();
  // Another tab, or an AI agent through MCP, clears the flag; the page reads the replies again when its window comes back.
  openNow = 0;
  act(() => { focusManager.setFocused(false); });
  act(() => { focusManager.setFocused(true); });
  await waitFor(() => expect(conflictsBox()).toBeNull());
  expect(client.getQueryData<Cached>(['kb-article', ids.article])?.open_conflicts).toBe(0);
  expect(title).toHaveFocus();
  expect(pageNotice()).not.toHaveTextContent('Flag cleared');
  act(() => { focusManager.setFocused(undefined); });
});

test('replies cached from an earlier clear do not hide a new flag before they are read again', async () => {
  let answer: (response: Response) => void = () => {};
  const calls = serve({ ...base, [`GET /api/v1/kb/articles/${ids.article}`]: () => json(200, article({ open_conflicts: 1 })),
    [`GET ${conflictsPath}`]: () => new Promise<Response>((resolve) => { answer = resolve; }) });
  const client = new QueryClient({ defaultOptions: { queries: { retry: false, staleTime: 60_000 } } });
  client.setQueryData(['kb-article-conflicts', ids.article], replies(0, 2));
  open({ articleId: ids.article }, client);
  const box = await screen.findByRole('region', { name: 'May be out of date' });
  await waitFor(() => expect(calls.some((call) => call.method === 'GET' && call.path === conflictsPath)).toBe(true));
  expect(box).toBeInTheDocument();
  expect(client.getQueryData<Cached>(['kb-article', ids.article])?.open_conflicts).toBe(1);
  answer(json(200, { ...replies(1, 3), conflicts: [flag(3), flag(1, true), flag(2, true)] }));
  expect(await within(box).findByText('1 sent reply says something the article does not.')).toBeInTheDocument();
  expect(screen.getByRole('region', { name: 'May be out of date' })).toBe(box);
});

test('a failed read of the replies with an older clear cached does not hide a new flag', async () => {
  serve({ ...base, [`GET /api/v1/kb/articles/${ids.article}`]: () => json(200, article({ open_conflicts: 1 })),
    [`GET ${conflictsPath}`]: () => refusal(500, 'internal', 'Down') });
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  client.setQueryData(['kb-article-conflicts', ids.article], replies(0, 2));
  open({ articleId: ids.article }, client);
  const box = await screen.findByRole('region', { name: 'May be out of date' });
  expect(await within(box).findByRole('alert')).toHaveTextContent('Could not load the replies. Reload the page to try again.');
  expect(conflictsBox()).not.toBeNull();
  expect(client.getQueryData<Cached>(['kb-article', ids.article])?.open_conflicts).toBe(1);
});

test('a failed read after a good one keeps the replies on screen and says so', async () => {
  let down = false;
  serve({ ...base, [`GET /api/v1/kb/articles/${ids.article}`]: () => json(200, article({ open_conflicts: 2 })),
    [`GET ${conflictsPath}`]: () => (down ? refusal(500, 'internal', 'Down') : json(200, replies(2, 2))) });
  const client = open({ articleId: ids.article });
  const box = await screen.findByRole('region', { name: 'May be out of date' });
  expect(await within(box).findByText('2 sent replies say something the article does not.')).toBeInTheDocument();
  down = true;
  await act(() => client.refetchQueries({ queryKey: ['kb-article-conflicts', ids.article] }));
  expect(await within(box).findByRole('alert')).toHaveTextContent('Could not load the replies.');
  expect(within(box).getByText('2 sent replies say something the article does not.')).toBeInTheDocument();
  expect(within(box).getAllByRole('listitem')).toHaveLength(2);
});

test('an edit sends only what changed with the version it was made on, and the next save uses the answer\'s version', async () => {
  const first = article({ updated_at: '2026-10-02T00:00:00Z' });
  const calls = serve({ ...base, 'GET /api/v1/kb/articles/55555555-5555-4555-8555-555555555555': () => json(200, first),
    'PATCH /api/v1/kb/articles/55555555-5555-4555-8555-555555555555': (call) => {
      const sent = call.body as { body_md?: string; status?: string };
      return json(200, article({ ...sent, body_md: sent.body_md ?? first.body_md, updated_at: calls.filter((item) => item.method === 'PATCH').length === 1 ? '2026-10-03T00:00:00Z' : '2026-10-04T00:00:00Z' }));
    } });
  open({ articleId: ids.article });
  fireEvent.change(await screen.findByRole('textbox', { name: 'Text (Markdown)' }), { target: { value: 'Open **Settings**, then Security.' } });
  await settle();
  fireEvent.click(screen.getByRole('button', { name: 'Save' }));
  await waitFor(() => expect(calls.filter((call) => call.method === 'PATCH')).toHaveLength(1));
  expect(calls.find((call) => call.method === 'PATCH')?.body).toEqual({ updated_at: '2026-10-02T00:00:00Z', body_md: 'Open **Settings**, then Security.' });
  fireEvent.click(await screen.findByRole('button', { name: 'Publish' }));
  await waitFor(() => expect(calls.filter((call) => call.method === 'PATCH')).toHaveLength(2));
  expect(calls.filter((call) => call.method === 'PATCH')[1].body).toEqual({ updated_at: '2026-10-03T00:00:00Z', status: 'published' });
  // Unpublish is in the article's ⋯ menu, with the other article actions.
  fireEvent.click(await screen.findByRole('button', { name: 'More article actions' }));
  expect(await screen.findByRole('menuitem', { name: /^Unpublish/ })).toBeInTheDocument();
});

test('when someone else saved first, the text stays on screen and the person chooses: keep mine saves over theirs', async () => {
  let current = article({ updated_at: '2026-10-02T00:00:00Z' });
  const calls = serve({ ...base,
    'GET /api/v1/kb/articles/55555555-5555-4555-8555-555555555555': () => json(200, current),
    'PATCH /api/v1/kb/articles/55555555-5555-4555-8555-555555555555': (call) => ((call.body as { updated_at: string }).updated_at === current.updated_at
      ? json(200, (current = article({ body_md: (call.body as { body_md: string }).body_md, updated_at: '2026-10-05T00:00:00Z' })))
      : refusal(409, 'changed_elsewhere', 'This article was saved by someone else.')) });
  open({ articleId: ids.article });
  const text = await screen.findByRole('textbox', { name: 'Text (Markdown)' });
  current = article({ body_md: 'Their text', updated_at: '2026-10-03T00:00:00Z' });
  fireEvent.change(text, { target: { value: 'My text' } });
  await settle();
  fireEvent.click(screen.getByRole('button', { name: 'Save' }));
  expect(await screen.findByText(/Someone saved this article after you opened it/)).toBeInTheDocument();
  expect(text).toHaveValue('My text');
  fireEvent.click(screen.getByRole('button', { name: 'Save mine over theirs' }));
  await waitFor(() => expect(calls.filter((call) => call.method === 'PATCH')).toHaveLength(2));
  expect(calls.filter((call) => call.method === 'PATCH')[1].body).toEqual({ updated_at: '2026-10-03T00:00:00Z', body_md: 'My text' });
  await waitFor(() => expect(screen.queryByText(/Someone saved this article/)).not.toBeInTheDocument());
});

test('discarding mine shows their version', async () => {
  let current = article({ updated_at: '2026-10-02T00:00:00Z' });
  serve({ ...base,
    'GET /api/v1/kb/articles/55555555-5555-4555-8555-555555555555': () => json(200, current),
    'PATCH /api/v1/kb/articles/55555555-5555-4555-8555-555555555555': () => refusal(409, 'changed_elsewhere', 'Saved by someone else.') });
  open({ articleId: ids.article });
  const text = await screen.findByRole('textbox', { name: 'Text (Markdown)' });
  current = article({ body_md: 'Their text', updated_at: '2026-10-03T00:00:00Z' });
  fireEvent.change(text, { target: { value: 'My text' } });
  await settle();
  fireEvent.click(screen.getByRole('button', { name: 'Save' }));
  fireEvent.click(await screen.findByRole('button', { name: 'Discard mine and show theirs' }));
  await waitFor(() => expect(text).toHaveValue('Their text'));
});

test('a text over 100,000 characters is never cut: saving waits until it is shorter, counting characters as the server does', async () => {
  serve({ ...base, 'GET /api/v1/kb/articles/55555555-5555-4555-8555-555555555555': () => json(200, article()) });
  open({ articleId: ids.article });
  const text = await screen.findByRole('textbox', { name: 'Text (Markdown)' });
  expect(text).not.toHaveAttribute('maxlength');
  // 50,000 emoji are 100,000 UTF-16 units but 50,000 characters: within the limit.
  fireEvent.change(text, { target: { value: '😀'.repeat(50000) } });
  await settle();
  expect(screen.getByRole('button', { name: 'Save' })).toBeEnabled();
  fireEvent.change(text, { target: { value: 'a'.repeat(100002) } });
  await settle();
  expect(text).toHaveValue('a'.repeat(100002));
  expect(screen.getByRole('alert')).toHaveTextContent('2 characters over the limit');
  expect(screen.getByRole('button', { name: 'Save' })).toBeDisabled();
});

test('a pasted image is uploaded as raw bytes and goes in as a paragraph of its own', async () => {
  const calls = serve({ ...base, 'GET /api/v1/kb/articles/55555555-5555-4555-8555-555555555555': () => json(200, article({ body_md: 'Before after' })),
    'POST /api/v1/kb/images': () => json(201, uploaded) });
  open({ articleId: ids.article });
  const text = await screen.findByRole('textbox', { name: 'Text (Markdown)' });
  const file = new File([new Uint8Array([137, 80, 78, 71])], 'login screen.png', { type: 'image/png' });
  fireEvent.paste(text, { clipboardData: { files: [file] } });
  await waitFor(() => expect(text).toHaveValue(`Before after\n\n![login screen](/api/v1/kb/images/${ids.image})`));
  const upload = calls.find((call) => call.path === '/api/v1/kb/images')!;
  expect(upload.headers['Content-Type']).toBe('image/png');
  expect(upload.body).toBe(file);
});

test('an image pasted at a web address is imported by the server under a key that names the paste', async () => {
  const calls = serve({ ...base, 'GET /api/v1/kb/articles/55555555-5555-4555-8555-555555555555': () => json(200, article({ body_md: 'Before' })),
    'POST /api/v1/kb/images/import': () => json(201, uploaded) });
  open({ articleId: ids.article });
  const text = await screen.findByRole('textbox', { name: 'Text (Markdown)' });
  const html = '<p><img src="https://example.com/i/login.png"></p>';
  fireEvent.paste(text, { clipboardData: { files: [], getData: (type: string) => (type === 'text/html' ? html : '') } });
  await waitFor(() => expect(text).toHaveValue(`Before\n\n![](/api/v1/kb/images/${ids.image})`));
  const imported = calls.find((call) => call.path === '/api/v1/kb/images/import')!;
  expect(imported.body).toEqual({ url: 'https://example.com/i/login.png' });
  expect(imported.headers['Idempotency-Key']).toMatch(/^[0-9a-f-]{36}$/);
});

test('an image the server refuses leaves no placeholder and says why; a wrong type is refused before any upload', async () => {
  const calls = serve({ ...base, 'GET /api/v1/kb/articles/55555555-5555-4555-8555-555555555555': () => json(200, article({ body_md: '' })),
    'POST /api/v1/kb/images': () => refusal(403, 'storage_limit_reached', 'Storage is full.') });
  open({ articleId: ids.article });
  const text = await screen.findByRole('textbox', { name: 'Text (Markdown)' });
  fireEvent.paste(text, { clipboardData: { files: [new File(['x'], 'shot.png', { type: 'image/png' }), new File(['<svg/>'], 'logo.svg', { type: 'image/svg+xml' })] } });
  expect(await screen.findByText('logo.svg is not a PNG, JPEG, GIF or WebP image, nor an MP4 or WebM video.')).toBeInTheDocument();
  expect(await screen.findByText('Storage is full.')).toBeInTheDocument();
  expect(text).toHaveValue('');
  expect(calls.filter((call) => call.path === '/api/v1/kb/images')).toHaveLength(1);
});

test('the preview renders Markdown with tables, and raw HTML never runs', async () => {
  serve({ ...base, 'GET /api/v1/kb/articles/55555555-5555-4555-8555-555555555555': () => json(200, article({ body_md: '| Plan | Agents |\n| --- | --- |\n| Team | 10 |\n\n<img src=x onerror="alert(1)">' })) });
  open({ articleId: ids.article });
  fireEvent.click(await screen.findByRole('tab', { name: 'Preview' }));
  const panel = screen.getByRole('tabpanel', { name: 'Preview' });
  // The preview draws after the editor is on screen.
  expect(await within(panel).findByRole('table')).toHaveTextContent('Team10');
  expect(panel.querySelector('img')).toBeNull();
});

test('the preview shows YouTube and Vimeo players and library videos as the help center does, and names the HTML it leaves out', async () => {
  const body = 'Watch:\n\n<iframe src="https://www.youtube.com/embed/jNQXAC9IVRw?start=65" onload="alert(1)"></iframe>\n\n'
    + 'Inline <iframe src="https://evil.example/embed/x"></iframe> and <b>bold</b>.\n\n<script>window.__xss = 1</script>\n\n'
    + '<video src="/api/v1/kb/media/0b6f8a8e-3c4d-4e5f-8a9b-0c1d2e3f4a5b" autoplay controls></video>';
  const libraryVideo = { id: '0b6f8a8e-3c4d-4e5f-8a9b-0c1d2e3f4a5b', kind: 'video', content_type: 'video/mp4', size: 10, sha256: 'a'.repeat(64),
    url: '/api/v1/kb/media/0b6f8a8e-3c4d-4e5f-8a9b-0c1d2e3f4a5b', name: 'Tour', alt: '', width: 1280, height: 720, duration_ms: 1000, codecs: [], thumbnail_url: null,
    poster_url: '/api/v1/kb/media/0b6f8a8e-3c4d-4e5f-8a9b-0c1d2e3f4a5b/poster/abcdef12', kept: false, deleted_at: null, created_at: '2026-10-01T00:00:00Z', updated_at: '2026-10-01T00:00:00Z', articles: [], earlier_versions: [] };
  serve({ ...base, 'GET /api/v1/kb/articles/55555555-5555-4555-8555-555555555555': () => json(200, article({ body_md: body + '\n\n<video src="/api/v1/kb/media/1b6f8a8e-3c4d-4e5f-8a9b-0c1d2e3f4a5b"></video>' })),
    'GET /api/v1/kb/media/0b6f8a8e-3c4d-4e5f-8a9b-0c1d2e3f4a5b/details': () => json(200, libraryVideo) });
  open({ articleId: ids.article });
  fireEvent.click(await screen.findByRole('tab', { name: 'Preview' }));
  const panel = screen.getByRole('tabpanel', { name: 'Preview' });
  // The preview draws after the editor is on screen.
  const warning = await within(panel).findByRole('status');
  const frames = panel.querySelectorAll('iframe');
  expect(frames).toHaveLength(1);
  expect(frames[0]).toHaveAttribute('src', 'https://www.youtube-nocookie.com/embed/jNQXAC9IVRw?start=65');
  expect(frames[0]).toHaveAttribute('sandbox', 'allow-scripts allow-same-origin allow-presentation allow-popups');
  expect(frames[0]).toHaveAttribute('referrerpolicy', 'strict-origin-when-cross-origin');
  expect(frames[0]).toHaveAttribute('loading', 'lazy');
  expect(frames[0]).not.toHaveAttribute('onload');
  expect(panel.querySelector('script, b')).toBeNull();
  const video = panel.querySelector('video');
  expect(video).toHaveAttribute('src', '/api/v1/kb/media/0b6f8a8e-3c4d-4e5f-8a9b-0c1d2e3f4a5b');
  expect(video).toHaveAttribute('controls');
  expect(video).not.toHaveAttribute('autoplay');
  // The library gives the poster and the size; a video it does not have is left out and named.
  await waitFor(() => expect(video).toHaveAttribute('poster', libraryVideo.poster_url));
  expect(video).toHaveAttribute('width', '1280');
  await waitFor(() => expect(panel.querySelectorAll('video')).toHaveLength(1));
  expect(panel).toHaveTextContent('Inline and bold.');
  await waitFor(() => expect(within(panel).getByRole('status')).toHaveTextContent('Left out of the article: iframe onload, iframe (evil.example), b, script, video autoplay, video (not in the library).'));
  expect(panel).not.toHaveTextContent('__xss');
  expect((window as { __xss?: number }).__xss).toBeUndefined();
});

test('restoring a version asks to save unsaved edits first, then makes the version current', async () => {
  const restored = article({ title: 'Old title', updated_at: '2026-10-06T00:00:00Z' });
  const version = (n: number, title: string) => ({ version: n, kind: n === 1 ? 'create' : 'edit', restored_from_version: null, changed_by: { agent_id: null, name: 'Ada' },
    token: null, agent_request_id: null, created_at: '2026-10-02T00:00:00Z', title, slug: 'reset', body_md: 'Open **Settings**.', seo_title: '', seo_description: '', show_contents: true, status: 'draft', collection_id: ids.setup });
  const calls = serve({ ...base, 'GET /api/v1/kb/articles/55555555-5555-4555-8555-555555555555': () => json(200, article()),
    'GET /api/v1/kb/articles/55555555-5555-4555-8555-555555555555/versions': () => json(200, { items: [version(2, 'Reset your password'), version(1, 'Old title')], next_before_version: null }),
    'POST /api/v1/kb/articles/55555555-5555-4555-8555-555555555555/versions/1/restore': () => json(200, restored) });
  open({ articleId: ids.article });
  fireEvent.click(await screen.findByRole('button', { name: 'More article actions' }));
  fireEvent.click(screen.getByRole('menuitem', { name: /^Version history/ }));
  const history = await screen.findByRole('region', { name: 'History of Reset your password' });
  expect(within(history).getAllByText('Title changed')).toHaveLength(1);
  fireEvent.change(screen.getByRole('textbox', { name: 'Title' }), { target: { value: 'Unsaved' } });
  fireEvent.click(within(history).getByRole('button', { name: 'Restore version 1' }));
  expect(await within(history).findByRole('alert')).toHaveTextContent('Save or undo your changes first');
  expect(calls.some((call) => call.path.endsWith('/restore'))).toBe(false);
  fireEvent.change(screen.getByRole('textbox', { name: 'Title' }), { target: { value: 'Reset your password' } });
  fireEvent.click(within(history).getByRole('button', { name: 'Restore version 1' }));
  await waitFor(() => expect(screen.getByRole('textbox', { name: 'Title' })).toHaveValue('Old title'));
  expect(calls.find((call) => call.path.endsWith('/restore'))?.body).toEqual({ updated_at: '2026-10-02T00:00:00Z' });
});

test('an article in the trash is not opened for editing, and a missing one says so', async () => {
  serve({ ...base, 'GET /api/v1/kb/articles/55555555-5555-4555-8555-555555555555': () => json(200, article({ deleted_at: '2026-10-03T00:00:00Z' })) });
  open({ articleId: ids.article });
  expect(await screen.findByText(/This article is in the trash/)).toBeInTheDocument();
  expect(screen.queryByRole('textbox', { name: 'Text (Markdown)' })).not.toBeInTheDocument();
});

test('a deleted article goes to the trash with the version it was read at, then the list opens', async () => {
  const calls = serve({ ...base, 'GET /api/v1/kb/articles/55555555-5555-4555-8555-555555555555': () => json(200, article()),
    'DELETE /api/v1/kb/articles/55555555-5555-4555-8555-555555555555': () => json(204) });
  open({ articleId: ids.article });
  // Delete is the last of the article's ⋯ menu, and asks first.
  fireEvent.click(await screen.findByRole('button', { name: 'More article actions' }));
  fireEvent.click(screen.getByRole('menuitem', { name: /^Delete article/ }));
  const confirm = screen.getByRole('alertdialog', { name: 'Move "Reset your password" to the trash?' });
  await act(async () => { fireEvent.click(within(confirm).getByRole('button', { name: 'Move to trash' })); });
  await waitFor(() => expect(navigate).toHaveBeenCalledWith({ to: '/knowledge' }));
  expect(calls.find((call) => call.method === 'DELETE')?.search.get('updated_at')).toBe('2026-10-02T00:00:00Z');
});

test('a save with nothing to send asks nothing of the server: Ctrl+S on an unchanged article, or an emptied address name', async () => {
  const calls = serve({ ...base, 'GET /api/v1/kb/articles/55555555-5555-4555-8555-555555555555': () => json(200, article()) });
  open({ articleId: ids.article });
  const text = await screen.findByRole('textbox', { name: 'Text (Markdown)' });
  fireEvent.keyDown(text, { key: 's', ctrlKey: true });
  fireEvent.change(screen.getByRole('textbox', { name: 'Address name' }), { target: { value: '  ' } });
  expect(screen.getByRole('button', { name: 'Save' })).toBeDisabled();
  fireEvent.keyDown(text, { key: 's', metaKey: true });
  await act(async () => { await Promise.resolve(); });
  expect(calls.filter((call) => call.method === 'PATCH')).toHaveLength(0);
  expect(screen.queryByRole('alert')).not.toBeInTheDocument();
});

test('saving waits while an image uploads, so a placeholder is never stored; a $ in the file name stays in the text', async () => {
  let finish: (response: Response) => void = () => {};
  const calls = serve({ ...base, 'GET /api/v1/kb/articles/55555555-5555-4555-8555-555555555555': () => json(200, article({ body_md: '' })),
    'POST /api/v1/kb/images': () => new Promise<Response>((resolve) => { finish = resolve; }) });
  open({ articleId: ids.article });
  const text = await screen.findByRole('textbox', { name: 'Text (Markdown)' });
  fireEvent.paste(text, { clipboardData: { files: [new File(['x'], 'cost$$ $&.png', { type: 'image/png' })] } });
  expect((text as HTMLTextAreaElement).value).toBe('');
  expect(screen.getByRole('button', { name: 'Save' })).toBeDisabled();
  // Nothing is in the text yet, so nothing is unsaved; publishing waits too.
  expect(screen.getByRole('button', { name: 'Publish' })).toBeDisabled();
  fireEvent.keyDown(text, { key: 's', ctrlKey: true });
  expect(calls.filter((call) => call.method === 'PATCH')).toHaveLength(0);
  await act(async () => { finish(json(201, uploaded)); });
  await waitFor(() => expect(text).toHaveValue(`![cost$$ $&](/api/v1/kb/images/${ids.image})`));
  await waitFor(() => expect(screen.getByRole('button', { name: 'Save' })).toBeEnabled());
});

test('a new article without a collection says why it cannot be saved yet', async () => {
  serve(base);
  open({});
  fireEvent.change(await screen.findByRole('textbox', { name: 'Title' }), { target: { value: 'Refunds' } });
  expect(screen.getByRole('button', { name: 'Save draft' })).toBeDisabled();
  expect(screen.getByRole('button', { name: 'Save draft' })).toHaveAccessibleDescription('Choose a collection below to save.');
  fireEvent.change(screen.getByRole('combobox', { name: 'Collections' }), { target: { value: ids.billing } });
  expect(screen.getByRole('button', { name: 'Save draft' })).toBeEnabled();
  expect(screen.queryByText('Choose a collection below to save.')).not.toBeInTheDocument();
});

test('the preview shows only images of the knowledge base, as the help center does', async () => {
  serve({ ...base, 'GET /api/v1/kb/articles/55555555-5555-4555-8555-555555555555': () => json(200, article({ body_md: `![ours](/api/v1/kb/images/${ids.image}) ![tracker](https://tracker.example/p.gif)` })) });
  open({ articleId: ids.article });
  fireEvent.click(await screen.findByRole('tab', { name: 'Preview' }));
  const panel = screen.getByRole('tabpanel', { name: 'Preview' });
  expect(await within(panel).findByRole('img', { name: 'ours' })).toHaveAttribute('src', `/api/v1/kb/images/${ids.image}`);
  expect(panel.querySelectorAll('img')).toHaveLength(1);
  expect(panel).toHaveTextContent('Image from another site, not shown here or on the help center: tracker');
});

test('an open history loads again after a save adds a version', async () => {
  let saved = false;
  const version = (n: number) => ({ version: n, kind: n === 1 ? 'create' : 'edit', restored_from_version: null, changed_by: { agent_id: null, name: 'Ada' },
    token: null, agent_request_id: null, created_at: '2026-10-02T00:00:00Z', title: 'Reset your password', slug: 'reset', body_md: `Text ${n}`, seo_title: '', seo_description: '', show_contents: true, status: 'draft', collection_id: ids.setup });
  serve({ ...base, 'GET /api/v1/kb/articles/55555555-5555-4555-8555-555555555555': () => json(200, article()),
    'GET /api/v1/kb/articles/55555555-5555-4555-8555-555555555555/versions': () => json(200, { items: saved ? [version(2), version(1)] : [version(1)], next_before_version: null }),
    'PATCH /api/v1/kb/articles/55555555-5555-4555-8555-555555555555': () => { saved = true; return json(200, article({ body_md: 'Text 2', updated_at: '2026-10-07T00:00:00Z' })); } });
  open({ articleId: ids.article });
  fireEvent.click(await screen.findByRole('button', { name: 'More article actions' }));
  fireEvent.click(screen.getByRole('menuitem', { name: /^Version history/ }));
  expect(await screen.findByText(/Version 1 ·/)).toBeInTheDocument();
  fireEvent.change(screen.getByRole('textbox', { name: 'Text (Markdown)' }), { target: { value: 'Text 2' } });
  await settle();
  fireEvent.click(screen.getByRole('button', { name: 'Save' }));
  expect(await screen.findByText(/Version 2 ·/)).toBeInTheDocument();
});

test('the history names an author change with the author before and after, also one who left', async () => {
  const version = { version: 1, kind: 'create', restored_from_version: null, changed_by: { agent_id: null, name: 'Ada' }, token: null, agent_request_id: null,
    created_at: '2026-10-02T00:00:00Z', title: 'Reset your password', slug: 'reset', body_md: 'Text', seo_title: '', seo_description: '', show_contents: true, status: 'draft', collection_id: ids.setup };
  const credited = { ...version, version: 2, kind: 'author_change', created_at: '2026-10-03T00:00:00Z',
    author_change: { from: { agent_id: ids.article, name: 'Ben Tran', left: true }, to: { agent_id: ids.setup, name: 'Lan Pham', left: false } } };
  serve({ ...base, 'GET /api/v1/kb/articles/55555555-5555-4555-8555-555555555555': () => json(200, article()),
    'GET /api/v1/kb/articles/55555555-5555-4555-8555-555555555555/versions': () => json(200, { items: [credited, version], next_before_version: null }) });
  open({ articleId: ids.article });
  fireEvent.click(await screen.findByRole('button', { name: 'More article actions' }));
  fireEvent.click(screen.getByRole('menuitem', { name: /^Version history/ }));
  const history = await screen.findByRole('region', { name: 'History of Reset your password' });
  expect(await within(history).findByText(/Author changed by Ada/)).toBeInTheDocument();
  expect(within(history).getByText('Author: Ben Tran (left) → Lan Pham')).toBeInTheDocument();
});

test('spaces around the title or address name are not a change, so the form never stays unsaved with nothing to send', async () => {
  serve({ ...base, 'GET /api/v1/kb/articles/55555555-5555-4555-8555-555555555555': () => json(200, article()) });
  open({ articleId: ids.article });
  fireEvent.change(await screen.findByRole('textbox', { name: 'Title' }), { target: { value: 'Reset your password ' } });
  fireEvent.change(screen.getByRole('textbox', { name: 'Address name' }), { target: { value: ' reset-your-password' } });
  expect(screen.getByRole('button', { name: 'Save' })).toBeDisabled();
  expect(screen.queryByText('Unsaved changes')).not.toBeInTheDocument();
});

test('Ctrl+S right after typing saves what was typed, and leaving at once asks first', async () => {
  const calls = serve({ ...base, 'GET /api/v1/kb/articles/55555555-5555-4555-8555-555555555555': () => json(200, article()),
    'PATCH /api/v1/kb/articles/55555555-5555-4555-8555-555555555555': () => json(200, article({ body_md: 'Typed', updated_at: '2026-10-03T00:00:00Z' })) });
  open({ articleId: ids.article });
  const text = await screen.findByRole('textbox', { name: 'Text (Markdown)' });
  fireEvent.change(text, { target: { value: 'Typed' } });
  // The page has not heard of the typing yet; leaving and saving read the editor.
  expect(blocker.mock.calls.at(-1)?.[0].enableBeforeUnload()).toBe(true);
  fireEvent.keyDown(text, { key: 's', ctrlKey: true });
  await waitFor(() => expect(calls.filter((call) => call.method === 'PATCH')).toHaveLength(1));
  expect(calls.find((call) => call.method === 'PATCH')?.body).toEqual({ updated_at: '2026-10-02T00:00:00Z', body_md: 'Typed' });
  await waitFor(() => expect(screen.getByRole('button', { name: 'Save' })).toBeDisabled());
});

test('a wrong type or a file over 5 MB is refused before any upload', async () => {
  const calls = serve({ ...base, 'GET /api/v1/kb/articles/55555555-5555-4555-8555-555555555555': () => json(200, article()) });
  open({ articleId: ids.article });
  const big = new File(['x'], 'huge.png', { type: 'image/png' });
  Object.defineProperty(big, 'size', { value: 6 * 1024 * 1024 });
  fireEvent.paste(await screen.findByRole('textbox', { name: 'Text (Markdown)' }), { clipboardData: { files: [new File(['<svg/>'], 'logo.svg', { type: 'image/svg+xml' }), big] } });
  expect(await screen.findByText('logo.svg is not a PNG, JPEG, GIF or WebP image, nor an MP4 or WebM video.')).toBeInTheDocument();
  expect(screen.getByText('huge.png is over 5 MB.')).toBeInTheDocument();
  expect(calls.some((call) => call.path === '/api/v1/kb/images')).toBe(false);
});

test('a restore puts the restored text in the editor', async () => {
  const restored = article({ body_md: 'Restored text', updated_at: '2026-10-06T00:00:00Z' });
  const version = { version: 1, kind: 'create', restored_from_version: null, changed_by: { agent_id: null, name: 'Ada' }, token: null, agent_request_id: null,
    created_at: '2026-10-02T00:00:00Z', title: 'Reset your password', slug: 'reset', body_md: 'Restored text', seo_title: '', seo_description: '', show_contents: true, status: 'draft', collection_id: ids.setup };
  serve({ ...base, 'GET /api/v1/kb/articles/55555555-5555-4555-8555-555555555555': () => json(200, article()),
    'GET /api/v1/kb/articles/55555555-5555-4555-8555-555555555555/versions': () => json(200, { items: [{ ...version, version: 2, body_md: 'Open **Settings**.' }, version], next_before_version: null }),
    'POST /api/v1/kb/articles/55555555-5555-4555-8555-555555555555/versions/1/restore': () => json(200, restored) });
  open({ articleId: ids.article });
  fireEvent.click(await screen.findByRole('button', { name: 'More article actions' }));
  fireEvent.click(screen.getByRole('menuitem', { name: /^Version history/ }));
  fireEvent.click(await within(await screen.findByRole('region', { name: 'History of Reset your password' })).findByRole('button', { name: 'Restore version 1' }));
  await waitFor(() => expect(screen.getByRole('textbox', { name: 'Text (Markdown)' })).toHaveValue('Restored text'));
  expect(screen.getByRole('button', { name: 'Save' })).toBeDisabled();
});

test('an article with Windows line endings opened untouched is no change: nothing to save, nothing to ask on leaving', async () => {
  const calls = serve({ ...base, 'GET /api/v1/kb/articles/55555555-5555-4555-8555-555555555555': () => json(200, article({ body_md: 'Steps\r\n\r\nOpen **Settings**.\r\n' })),
    'PATCH /api/v1/kb/articles/55555555-5555-4555-8555-555555555555': () => json(200, article({ status: 'published', updated_at: '2026-10-03T00:00:00Z' })) });
  open({ articleId: ids.article });
  await screen.findByRole('textbox', { name: 'Text (Markdown)' });
  expect(blocker.mock.calls.at(-1)?.[0].enableBeforeUnload()).toBe(false);
  expect(screen.getByRole('button', { name: 'Save' })).toBeDisabled();
  fireEvent.click(screen.getByRole('button', { name: 'Publish' }));
  await waitFor(() => expect(calls.filter((call) => call.method === 'PATCH')).toHaveLength(1));
  expect(calls.find((call) => call.method === 'PATCH')?.body).toEqual({ updated_at: '2026-10-02T00:00:00Z', status: 'published' });
});

test('a pasted video goes up in parts and goes in as the library video HTML, kept out of the library\'s keep', async () => {
  const upload = { id: '77777777-0000-4000-8000-000000000001', kind: 'video', name: 'tour', size: 12, offset: 0, part_size: 8, expires_at: '2026-10-22T00:00:00Z',
    media_id: null, created_by: null, created_at: '2026-10-21T00:00:00Z' };
  const media = { id: '77777777-0000-4000-8000-000000000002', kind: 'video', content_type: 'video/webm', size: 12, sha256: 'a'.repeat(64), url: '/api/v1/kb/media/77777777-0000-4000-8000-000000000002',
    name: 'tour', alt: '', width: 640, height: 360, duration_ms: 3000, codecs: ['V_VP9'], thumbnail_url: null, poster_url: null, kept: false, deleted_at: null,
    created_at: new Date().toISOString(), updated_at: new Date().toISOString() };
  const calls = serve({ ...base, 'GET /api/v1/kb/articles/55555555-5555-4555-8555-555555555555': () => json(200, article({ body_md: 'Intro' })),
    'POST /api/v1/kb/media-uploads': () => json(201, upload), [`GET /api/v1/kb/media-uploads/${upload.id}`]: () => json(200, upload),
    [`POST /api/v1/kb/media-uploads/${upload.id}/complete`]: () => json(201, media) });
  open({ articleId: ids.article });
  const text = await screen.findByRole('textbox', { name: 'Text (Markdown)' });
  fireEvent.paste(text, { clipboardData: { files: [new File([new Uint8Array(12)], 'tour.webm', { type: 'video/webm' })] } });
  await waitFor(() => expect(text).toHaveValue(`Intro\n\n<video controls preload="metadata" src="${media.url}" title="tour"></video>`));
  expect(calls.find((call) => call.path === '/api/v1/kb/media-uploads')?.body).toEqual({ size: 12, name: 'tour', keep: false });
  expect(sentParts.slice(-2)).toEqual(['0+8/12', '8+4/12']);
});

test('leaving the editor stops the videos waiting their turn, and cancels the one the server was starting', async () => {
  const upload = { id: '77777777-0000-4000-8000-000000000003', kind: 'video', name: 'one', size: 12, offset: 0, part_size: 8, expires_at: '2026-10-22T00:00:00Z',
    media_id: null, created_by: null, created_at: '2026-10-21T00:00:00Z' };
  let release: () => void = () => undefined;
  const calls = serve({ ...base, 'GET /api/v1/kb/articles/55555555-5555-4555-8555-555555555555': () => json(200, article({ body_md: 'Intro' })),
    'POST /api/v1/kb/media-uploads': () => new Promise<Response>((resolve) => { release = () => resolve(json(201, upload)); }),
    [`DELETE /api/v1/kb/media-uploads/${upload.id}`]: () => json(204) });
  const view = render(<QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}><ArticleRoute articleId={ids.article} /></QueryClientProvider>);
  const text = await screen.findByRole('textbox', { name: 'Text (Markdown)' });
  fireEvent.paste(text, { clipboardData: { files: [new File([new Uint8Array(12)], 'one.webm', { type: 'video/webm' }), new File([new Uint8Array(12)], 'two.webm', { type: 'video/webm' })] } });
  await waitFor(() => expect(calls.filter((call) => call.path === '/api/v1/kb/media-uploads')).toHaveLength(1));
  view.unmount();
  await act(async () => { release(); await new Promise((resolve) => { setTimeout(resolve, 50); }); });
  expect(calls.filter((call) => call.method === 'POST' && call.path === '/api/v1/kb/media-uploads')).toHaveLength(1);
  expect(calls.some((call) => call.method === 'DELETE' && call.path === `/api/v1/kb/media-uploads/${upload.id}`)).toBe(true);
});

test('a page the browser kept and shows again from Back uploads videos again', async () => {
  const upload = { id: '77777777-0000-4000-8000-000000000004', kind: 'video', name: 'tour', size: 12, offset: 0, part_size: 8, expires_at: '2026-10-22T00:00:00Z',
    media_id: null, created_by: null, created_at: '2026-10-21T00:00:00Z' };
  const media = { id: '77777777-0000-4000-8000-000000000005', kind: 'video', content_type: 'video/webm', size: 12, sha256: 'a'.repeat(64), url: '/api/v1/kb/media/77777777-0000-4000-8000-000000000005',
    name: 'tour', alt: '', width: 640, height: 360, duration_ms: 3000, codecs: [], thumbnail_url: null, poster_url: null, kept: false, deleted_at: null,
    created_at: new Date().toISOString(), updated_at: new Date().toISOString() };
  serve({ ...base, 'GET /api/v1/kb/articles/55555555-5555-4555-8555-555555555555': () => json(200, article({ body_md: 'Intro' })),
    'POST /api/v1/kb/media-uploads': () => json(201, upload), [`GET /api/v1/kb/media-uploads/${upload.id}`]: () => json(200, upload),
    [`POST /api/v1/kb/media-uploads/${upload.id}/complete`]: () => json(201, media) });
  open({ articleId: ids.article });
  const text = await screen.findByRole('textbox', { name: 'Text (Markdown)' });
  // The page goes into the back cache and comes out of it.
  window.dispatchEvent(new PageTransitionEvent('pagehide', { persisted: true }));
  window.dispatchEvent(new PageTransitionEvent('pageshow', { persisted: true }));
  fireEvent.paste(text, { clipboardData: { files: [new File([new Uint8Array(12)], 'tour.webm', { type: 'video/webm' })] } });
  await waitFor(() => expect(text).toHaveValue(`Intro\n\n<video controls preload="metadata" src="${media.url}" title="tour"></video>`));
});

test('Cancel in an upload\'s place stops a video, and a video that fails is thrown away on the server', async () => {
  const upload = { id: '77777777-0000-4000-8000-000000000006', kind: 'video', name: 'tour', size: 12, offset: 0, part_size: 8, expires_at: '2026-10-22T00:00:00Z',
    media_id: null, created_by: null, created_at: '2026-10-21T00:00:00Z' };
  const calls = serve({ ...base, 'GET /api/v1/kb/articles/55555555-5555-4555-8555-555555555555': () => json(200, article({ body_md: 'Intro' })),
    'POST /api/v1/kb/media-uploads': () => json(201, upload), [`GET /api/v1/kb/media-uploads/${upload.id}`]: () => json(200, upload),
    [`POST /api/v1/kb/media-uploads/${upload.id}/complete`]: () => refusal(400, 'unsupported_codec', 'This video is H.265.'),
    [`DELETE /api/v1/kb/media-uploads/${upload.id}`]: () => json(204) });
  open({ articleId: ids.article });
  const text = await screen.findByRole('textbox', { name: 'Text (Markdown)' });
  fireEvent.paste(text, { clipboardData: { files: [new File([new Uint8Array(12)], 'tour.webm', { type: 'video/webm' })] } });
  expect(await screen.findByText('This video is H.265.')).toBeInTheDocument();
  await waitFor(() => expect(calls.some((call) => call.method === 'DELETE' && call.path === `/api/v1/kb/media-uploads/${upload.id}`)).toBe(true));
  expect(text).toHaveValue('Intro');
});

test('publishing an article with an image without alt text asks first; the alt text goes in the text and in the library', async () => {
  const body = `Steps.\n\n![](/api/v1/kb/images/${ids.image})\n`;
  const calls = serve({ ...base, 'GET /api/v1/kb/articles/55555555-5555-4555-8555-555555555555': () => json(200, article({ body_md: body })),
    [`GET /api/v1/kb/media/${ids.image}/details`]: () => json(200, { ...uploaded, articles: [], earlier_versions: [] }),
    [`PATCH /api/v1/kb/media/${ids.image}`]: () => json(200, { ...uploaded, alt: 'The login screen' }),
    'PATCH /api/v1/kb/articles/55555555-5555-4555-8555-555555555555': (call) => json(200, article({ ...(call.body as object), updated_at: '2026-10-05T00:00:00Z' })) });
  open({ articleId: ids.article });
  // The side column names the image (from the library) and says publishing asks again.
  const side = await screen.findByRole('complementary', { name: 'Publishing and placement' });
  expect(await within(side).findByText('login screen')).toBeInTheDocument();
  expect(side).toHaveTextContent('1 image has no alt text');
  fireEvent.click(screen.getByRole('button', { name: 'Publish' }));
  const asking = screen.getByRole('alertdialog', { name: '1 image has no alt text' });
  expect(calls.some((call) => call.method === 'PATCH')).toBe(false);
  fireEvent.click(within(asking).getByRole('button', { name: 'Add alt text to login screen' }));
  const dialog = screen.getByRole('dialog', { name: 'Alt text for login screen' });
  fireEvent.change(within(dialog).getByRole('textbox', { name: 'Alt text' }), { target: { value: 'The login screen' } });
  fireEvent.click(within(dialog).getByRole('button', { name: 'Add alt text' }));
  await waitFor(() => expect(screen.getByRole('textbox', { name: 'Text (Markdown)' })).toHaveValue(`Steps.\n\n![The login screen](/api/v1/kb/images/${ids.image})\n`));
  expect(calls.find((call) => call.path === `/api/v1/kb/media/${ids.image}`)?.body).toEqual({ updated_at: uploaded.updated_at, alt: 'The login screen', kept: false });
  await waitFor(() => expect(screen.queryByText('1 image has no alt text')).not.toBeInTheDocument());
  // With the alt text in, Publish saves at once.
  fireEvent.click(screen.getByRole('button', { name: 'Save and publish' }));
  await waitFor(() => expect(calls.find((call) => call.path === '/api/v1/kb/articles/55555555-5555-4555-8555-555555555555' && call.method === 'PATCH')?.body)
    .toMatchObject({ status: 'published', body_md: `Steps.\n\n![The login screen](/api/v1/kb/images/${ids.image})\n` }));
});

test('Publish anyway publishes an article whose images still lack alt text', async () => {
  const calls = serve({ ...base, 'GET /api/v1/kb/articles/55555555-5555-4555-8555-555555555555': () => json(200, article({ body_md: '![](https://example.com/x.png)' })),
    'PATCH /api/v1/kb/articles/55555555-5555-4555-8555-555555555555': () => json(200, article({ status: 'published', updated_at: '2026-10-05T00:00:00Z' })) });
  open({ articleId: ids.article });
  fireEvent.click(await screen.findByRole('button', { name: 'Publish' }));
  fireEvent.click(within(screen.getByRole('alertdialog', { name: '1 image has no alt text' })).getByRole('button', { name: 'Publish anyway' }));
  await waitFor(() => expect(calls.find((call) => call.method === 'PATCH')?.body).toEqual({ updated_at: article().updated_at, status: 'published' }));
});

// withChanges is a published article whose unpublished changes have the text body.
const withChanges = (live: string, body: string) => article({ status: 'published', body_md: live, has_draft: true, draft: { title: 'Reset your password', slug: 'reset-your-password',
  body_md: body, seo_title: '', seo_description: '', collection_id: ids.setup, collection_ids: [ids.setup], show_contents: true, attachments: [], created_at: '2026-10-03T00:00:00Z', updated_at: '2026-10-03T00:00:00Z', updated_by: null, tags: [] } });

test('publishing changes does not ask about an image without alt text the published article already has', async () => {
  const old = '![](https://example.com/old.png)';
  const calls = serve({ ...base, [articlePath]: () => json(200, withChanges(old, `${old}\n\nMore.`)),
    [`POST /api/v1/kb/articles/${ids.article}/draft/publish`]: () => json(200, article({ status: 'published', body_md: `${old}\n\nMore.`, updated_at: '2026-10-04T00:00:00Z' })) });
  open({ articleId: ids.article });
  fireEvent.click(await screen.findByRole('button', { name: 'Publish changes' }));
  await waitFor(() => expect(calls.filter((call) => call.method === 'POST')).toHaveLength(1));
  expect(screen.queryByRole('alertdialog')).not.toBeInTheDocument();
});

test('on a phone a saved draft offers Publish in the bottom bar, and Details opens without a keyboard', async () => {
  const phone = { matches: true, addEventListener: () => undefined, removeEventListener: () => undefined };
  vi.stubGlobal('matchMedia', (text: string) => (text.includes('44rem') ? phone : { ...phone, matches: false }));
  serve({ ...base, 'GET /api/v1/kb/articles/55555555-5555-4555-8555-555555555555': () => json(200, article()) });
  open({ articleId: ids.article });
  const bar = await screen.findByRole('region', { name: 'Article actions' });
  expect(within(bar).getByRole('button', { name: 'Publish' })).toBeEnabled();
  expect(within(bar).queryByRole('button', { name: 'Save' })).not.toBeInTheDocument();
  fireEvent.click(within(bar).getByRole('button', { name: /^Details/ }));
  const sheet = screen.getByRole('dialog', { name: 'Details' });
  await waitFor(() => expect(document.activeElement).toBe(within(sheet).getByRole('button', { name: 'Close details' })));
});

test('an article is excluded from AI and let back without touching an edit in progress, and says since when and by whom', async () => {
  const shown = { ...article({ status: 'published', published_at: '2026-10-02T00:00:00Z' }), ai_drafts_this_month: 12 };
  const excluded = { ...shown, ai_exclusion: { at: '2026-10-22T09:00:00Z', by: { agent_id: me.agent.id, name: 'Mai Tran' } },
    last_change: { ...shown.last_change, version: 2, kind: 'ai_exclude' } };
  const calls = serve({ ...base, 'GET /api/v1/kb/articles/55555555-5555-4555-8555-555555555555': () => json(200, shown),
    'GET /api/v1/help-center': () => json(200, { enabled: true, title: 'Acme', locale: 'en', require_approval: false, content_version: 1, updated_at: null, show_tags: false, show_author: false, request_form: false, request_suggestions: true, feedback_conversations: false, url: 'https://desk.example.com/help/acme' }),
    'POST /api/v1/kb/articles/55555555-5555-4555-8555-555555555555/ai-exclusion': () => json(200, excluded),
    'DELETE /api/v1/kb/articles/55555555-5555-4555-8555-555555555555/ai-exclusion': () => json(200, { ...shown, last_change: { ...shown.last_change, version: 3, kind: 'ai_include' } }) });
  open({ articleId: ids.article });
  const box = await screen.findByRole('region', { name: 'Used by AI' });
  expect(within(box).getByText('When AI is on, reply drafts and suggestions can quote this article.')).toBeInTheDocument();
  expect(within(box).getByText('Used in 12 AI drafts this month.')).toBeInTheDocument();
  fireEvent.change(screen.getByRole('textbox', { name: 'Text (Markdown)' }), { target: { value: 'Open **Settings**, then Security.' } });
  await settle();
  within(box).getByRole('button', { name: 'Exclude from AI' }).focus();
  fireEvent.click(within(box).getByRole('button', { name: 'Exclude from AI' }));
  expect(await within(box).findByText('Off for this article since Oct 22, 2026, by Mai Tran.')).toBeInTheDocument();
  // The heading says the state too, so it never reads "Used by AI" above "Off for this article".
  expect(box).toHaveAccessibleName('Not used by AI');
  // The keyboard stays where it was.
  expect(document.activeElement).toBe(within(box).getByRole('button', { name: 'Let AI use it again' }));
  expect(screen.getByText('AI does not read this article.')).toBeInTheDocument();
  // The text typed before stays, unsaved.
  expect(screen.getByRole('textbox', { name: 'Text (Markdown)' })).toHaveValue('Open **Settings**, then Security.');
  expect(screen.getByRole('button', { name: 'Save' })).toBeEnabled();
  // The note above the text has the way back too.
  const note = screen.getByText('AI does not read this article.').closest('.kb-ai-note') as HTMLElement;
  fireEvent.click(within(note).getByRole('button', { name: 'Let AI use it again' }));
  expect(await within(box).findByRole('button', { name: 'Exclude from AI' })).toBeInTheDocument();
  expect(screen.queryByText('AI does not read this article.')).not.toBeInTheDocument();
  await waitFor(() => expect(document.activeElement).toBe(within(box).getByRole('button', { name: 'Exclude from AI' })));
  expect(calls.filter((call) => call.path.endsWith('/ai-exclusion')).map((call) => call.method)).toEqual(['POST', 'DELETE']);
});

test('a refused change of AI use says so and keeps the state', async () => {
  serve({ ...base, 'GET /api/v1/kb/articles/55555555-5555-4555-8555-555555555555': () => json(200, article()),
    'POST /api/v1/kb/articles/55555555-5555-4555-8555-555555555555/ai-exclusion': () => refusal(500, 'internal', 'Down') });
  open({ articleId: ids.article });
  const box = await screen.findByRole('region', { name: 'Used by AI' });
  expect(within(box).getByText('When AI is on, reply drafts and suggestions can quote this article once it is published.')).toBeInTheDocument();
  fireEvent.click(within(box).getByRole('button', { name: 'Exclude from AI' }));
  expect(await within(box).findByRole('alert')).toHaveTextContent('Could not change whether AI reads this article. Try again.');
  expect(within(box).getByRole('button', { name: 'Exclude from AI' })).toBeEnabled();
});

test('on a phone the AI box stands at the top of the page, not behind Details', async () => {
  const phone = { matches: true, addEventListener: () => undefined, removeEventListener: () => undefined };
  vi.stubGlobal('matchMedia', (text: string) => (text.includes('44rem') ? phone : { ...phone, matches: false }));
  serve({ ...base, 'GET /api/v1/kb/articles/55555555-5555-4555-8555-555555555555': () => json(200, article({ ai_exclusion: { at: '2026-10-22T09:00:00Z', by: null } })) });
  open({ articleId: ids.article });
  const box = await screen.findByRole('region', { name: 'Not used by AI' });
  expect(within(box).getByRole('button', { name: 'Let AI use it again' })).toBeInTheDocument();
  // One way back on a phone: the box, not the note too.
  expect(screen.queryByText('AI does not read this article.')).not.toBeInTheDocument();
  fireEvent.click(within(screen.getByRole('region', { name: 'Article actions' })).getByRole('button', { name: /^Details/ }));
  expect(within(screen.getByRole('dialog', { name: 'Details' })).queryByRole('region', { name: /used by AI/i })).not.toBeInTheDocument();
});

test('three fast clicks on Save draft create one article, and every request names the same submit', async () => {
  let answer: (response: Response) => void = () => undefined;
  const calls = serve({ ...base, 'POST /api/v1/kb/articles': () => new Promise<Response>((resolve) => { answer = resolve; }) });
  open({ collectionId: ids.setup });
  fireEvent.change(await screen.findByRole('textbox', { name: 'Title' }), { target: { value: 'Reset your password' } });
  fireEvent.change(screen.getByRole('textbox', { name: 'Text (Markdown)' }), { target: { value: '# Steps' } });
  const button = screen.getByRole('button', { name: 'Save draft' });
  act(() => { button.click(); button.click(); button.click(); });
  await waitFor(() => expect(calls.filter((call) => call.method === 'POST')).toHaveLength(1));
  const key = (calls.find((call) => call.method === 'POST')?.headers as Record<string, string>)['Idempotency-Key'];
  expect(key).toMatch(/^[\x21-\x7e]{1,200}$/);
  await act(async () => { answer(json(201, article({ title: 'Reset your password', body_md: '# Steps' }))); });
  await waitFor(() => expect(navigate).toHaveBeenCalled());
  expect(calls.filter((call) => call.method === 'POST')).toHaveLength(1);
});

test('a save that failed is retried under the same key, so a request that did arrive is not stored twice', async () => {
  let attempt = 0;
  const calls = serve({ ...base, 'POST /api/v1/kb/articles': () => (++attempt === 1 ? Promise.reject(new TypeError('Failed to fetch')) : json(200, article({ title: 'Reset your password', body_md: '# Steps' }))) });
  open({ collectionId: ids.setup });
  fireEvent.change(await screen.findByRole('textbox', { name: 'Title' }), { target: { value: 'Reset your password' } });
  fireEvent.change(screen.getByRole('textbox', { name: 'Text (Markdown)' }), { target: { value: '# Steps' } });
  fireEvent.click(screen.getByRole('button', { name: 'Save draft' }));
  expect(await screen.findByRole('alert')).toBeInTheDocument();
  fireEvent.click(screen.getByRole('button', { name: 'Save draft' }));
  await waitFor(() => expect(navigate).toHaveBeenCalled());
  const keys = calls.filter((call) => call.method === 'POST').map((call) => (call.headers as Record<string, string>)['Idempotency-Key']);
  expect(keys).toHaveLength(2);
  expect(keys[0]).toMatch(/^[\x21-\x7e]{1,200}$/);
  expect(keys[1]).toBe(keys[0]);
});

test('an article\'s search title and meta description are edited beside its address name, with the defaults shown, and sent only when changed', async () => {
  const first = article({ updated_at: '2026-10-02T00:00:00Z', seo_description: 'Choose a new password.' });
  const calls = serve({ ...base, 'GET /api/v1/kb/articles/55555555-5555-4555-8555-555555555555': () => json(200, first),
    'PATCH /api/v1/kb/articles/55555555-5555-4555-8555-555555555555': (call) => json(200, article({ ...(call.body as object), updated_at: '2026-10-03T00:00:00Z' })) });
  open({ articleId: ids.article });
  const title = await screen.findByRole('textbox', { name: 'Search title' });
  // Empty uses the article's title; the description shows what is saved.
  expect(title).toHaveValue('');
  expect(title).toHaveAttribute('placeholder', 'Reset your password');
  expect(screen.getByRole('textbox', { name: 'Meta description' })).toHaveValue('Choose a new password.');
  fireEvent.change(title, { target: { value: 'x'.repeat(121) } });
  expect(screen.getByText('121 / 120 characters')).toBeInTheDocument();
  expect(screen.getByRole('button', { name: 'Save' })).toBeDisabled();
  fireEvent.change(title, { target: { value: '  Reset an Acme password ' } });
  fireEvent.click(screen.getByRole('button', { name: 'Save' }));
  await waitFor(() => expect(calls.filter((call) => call.method === 'PATCH')).toHaveLength(1));
  expect(calls.find((call) => call.method === 'PATCH')?.body).toEqual({ updated_at: '2026-10-02T00:00:00Z', seo_title: 'Reset an Acme password' });
});

test('the On this page switch is on for an article, and turning it off is a change that is saved', async () => {
  const first = article({ updated_at: '2026-10-02T00:00:00Z', show_contents: true });
  const calls = serve({ ...base, 'GET /api/v1/kb/articles/55555555-5555-4555-8555-555555555555': () => json(200, first),
    'PATCH /api/v1/kb/articles/55555555-5555-4555-8555-555555555555': (call) => json(200, article({ ...(call.body as object), updated_at: '2026-10-03T00:00:00Z' })) });
  open({ articleId: ids.article });
  const box = await screen.findByRole('checkbox', { name: 'Show On this page' });
  expect(box).toBeChecked();
  expect(box).toHaveAccessibleDescription('Lists the headings of an article with 3 or more.');
  fireEvent.click(box);
  fireEvent.click(screen.getByRole('button', { name: 'Save' }));
  await waitFor(() => expect(calls.filter((call) => call.method === 'PATCH')).toHaveLength(1));
  expect(calls.find((call) => call.method === 'PATCH')?.body).toEqual({ updated_at: '2026-10-02T00:00:00Z', show_contents: false });
});

// Each row keeps one short line; the how and why sit in the tip next to it.
const articlePath = 'GET /api/v1/kb/articles/55555555-5555-4555-8555-555555555555';

test('the search fields say what search engines show in one line, and what an empty field uses in a tip', async () => {
  serve({ ...base, [articlePath]: () => json(200, article()) });
  open({ articleId: ids.article });
  const box = (await screen.findByRole('heading', { name: 'Search engines' })).closest('section') as HTMLElement;
  expect(box).toHaveTextContent('What search engines show for this article.');
  expect(within(box).getByRole('button', { name: 'About Search engines' })).toHaveAccessibleDescription('Left empty, the title and the start of the text are used.');
});

test('the address name shows the address in one line, and why an older link still leads here in a tip', async () => {
  serve({ ...base, [articlePath]: () => json(200, article({ slug: 'reset-your-password' })) });
  open({ articleId: ids.article });
  const field = (await screen.findByRole('textbox', { name: 'Address name' })).closest('.field') as HTMLElement;
  expect(field).toHaveTextContent('The help center address ends in /a/7-reset-your-password.');
  expect(within(field).getByRole('button', { name: 'About Address name' })).toHaveAccessibleDescription('The number never changes, so links with an older address name still lead here.');
});

test('the collections say which one is the home in one line, and that the others never change the address in a tip', async () => {
  serve({ ...base, [articlePath]: () => json(200, article()) });
  open({ articleId: ids.article });
  const home = (await screen.findByRole('combobox', { name: 'Collections' })).closest('.field') as HTMLElement;
  expect(home).toHaveTextContent('The first one is the home: it gives the breadcrumb.');
  expect(within(home).getByRole('button', { name: 'About Collections' })).toHaveAccessibleDescription('Adding or removing others never changes the address.');
});

test('an imported article says so in one line, and where its original HTML is kept in a tip', async () => {
  serve({ ...base, [articlePath]: () => json(200, article({ has_source_html: true })) });
  open({ articleId: ids.article });
  const note = (await screen.findByText('Imported from another help desk.')).closest('p') as HTMLElement;
  expect(within(note).getByRole('button', { name: 'About the import' })).toHaveAccessibleDescription('The original HTML is kept in the workspace export.');
});

test('deleting an article says it leaves the help center and can come back in one line, and what comes back in a tip', async () => {
  serve({ ...base, [articlePath]: () => json(200, article()) });
  open({ articleId: ids.article });
  fireEvent.click(await screen.findByRole('button', { name: 'More article actions' }));
  fireEvent.click(screen.getByRole('menuitem', { name: /^Delete article/ }));
  const confirm = screen.getByRole('alertdialog', { name: 'Move "Reset your password" to the trash?' });
  expect(confirm).toHaveTextContent('Leaves the help center at once; restorable for 30 days.');
  expect(within(confirm).getByRole('button', { name: 'About the trash' })).toHaveAccessibleDescription('It comes back from the trash with its history.');
});

test('the question before publishing asks in one line, and says why alt text matters in a tip', async () => {
  serve({ ...base, [articlePath]: () => json(200, article({ body_md: '![](https://example.com/x.png)' })) });
  open({ articleId: ids.article });
  fireEvent.click(await screen.findByRole('button', { name: 'Publish' }));
  const asking = screen.getByRole('alertdialog', { name: '1 image has no alt text' });
  expect(asking).toHaveTextContent('Add alt text now, or publish as it is.');
  expect(within(asking).getByRole('button', { name: 'About Alt text' })).toHaveAccessibleDescription('Screen readers say nothing for an image without alt text.');
});

test('the question before publishing changes says a new image goes live in one line, and why alt text matters in a tip', async () => {
  serve({ ...base, [articlePath]: () => json(200, withChanges('Steps.', 'Steps.\n\n![](https://example.com/new.png)')) });
  open({ articleId: ids.article });
  fireEvent.click(await screen.findByRole('button', { name: 'Publish changes' }));
  const asking = screen.getByRole('alertdialog', { name: '1 image has no alt text' });
  expect(asking).toHaveTextContent('Published: an image without alt text goes live at once.');
  expect(within(asking).getByRole('button', { name: 'About Alt text' })).toHaveAccessibleDescription('Screen readers say nothing for an image without alt text. Add it now, or publish as it is.');
});

test('View on help center opens the article as the team\'s preview, and Copy link copies the address a reader gets', async () => {
  const shown = { ...article({ status: 'published', published_at: '2026-10-02T00:00:00Z' }), url: 'https://help.acme.example/a/7-reset-your-password' };
  serve({ ...base, [`GET /api/v1/kb/articles/${ids.article}`]: () => json(200, shown),
    'GET /api/v1/help-center': () => json(200, { enabled: true, title: 'Acme', locale: 'en', require_approval: false, content_version: 1, updated_at: null, show_tags: false, show_author: false, request_form: false, request_suggestions: true, feedback_conversations: false, url: 'https://help.acme.example' }) });
  const opened = vi.fn();
  vi.stubGlobal('open', opened);
  const writeText = vi.fn(() => Promise.resolve());
  vi.stubGlobal('navigator', { ...navigator, clipboard: { writeText } });
  open({ articleId: ids.article });
  fireEvent.click(await screen.findByRole('button', { name: 'More article actions' }));
  const view = await screen.findByRole('menuitem', { name: /^View on help center/ });
  await waitFor(() => expect(view).not.toHaveAttribute('aria-disabled', 'true'));
  fireEvent.click(view);
  expect(opened).toHaveBeenCalledWith('https://help.acme.example/a/7-reset-your-password?colliedesk_team=1', '_blank', 'noopener');
  fireEvent.click(await screen.findByRole('button', { name: 'More article actions' }));
  fireEvent.click(await screen.findByRole('menuitem', { name: /^Copy link/ }));
  expect(writeText).toHaveBeenCalledWith('https://help.acme.example/a/7-reset-your-password');
});

import { readFileSync } from 'node:fs';
import { join } from 'node:path';
import { afterEach, beforeEach, expect, test, vi } from 'vitest';

// The help chat's live chat (#124), the way a visitor uses it: the end of an AI answer (Yes / No, a
// person), the hand-off in the thread, a person answering in the chat, and the site's widget button.
// chat.js and widget.js run on help center pages and company sites, not in this app; these run them in
// jsdom against a stand-in server that answers as contracts/openapi.yaml says (HelpCenterChat).
const web = join(__dirname, '../../server/internal/channels/helpchat/web');
const chatScript = readFileSync(join(web, 'chat.js'), 'utf8');
const widgetScript = readFileSync(join(web, 'widget.js'), 'utf8');

type Call = { method: string; path: string; query: URLSearchParams; body?: unknown };
type Reply = Response | Promise<Response>;
const never = () => new Promise<Response>(() => {});
const json = (body: unknown, status = 200, headers: Record<string, string> = {}) => new Response(JSON.stringify(body), { status, headers });
const stream = (events: unknown[]) => new Response(events.map((event) => JSON.stringify(event)).join('\n') + '\n', { status: 200 });
const live = (over: Record<string, unknown> = {}) => ({ state: 'waiting', agent: null, agent_typing: false, reply_minutes: 5, email: null, messages: [], cursor: '2026-11-29T10:00:00Z', retry_ms: 0, ...over });
const answer = (status = 'answered') => stream([{ type: 'turn', turn_id: 't1' }, { type: 'delta', text: 'Open Settings [#1].' },
  { type: 'sources', sources: status === 'answered' ? [{ number: 1, url: '/a/1', title: 'Reset your password', folder: 'Account' }] : [] }, { type: 'done', status, links_allowed: [] }]);

let calls: Call[] = [];
let route: (call: Call) => Reply | undefined;
// liveAnswers are the answers of the held GET /chat/live?wait=1 in turn; once used up, the wait is held for
// ever. quickAnswers are those of a GET without wait (the look on load, a seen at once): 204 when used up.
let liveAnswers: Reply[] = [];
let quickAnswers: Reply[] = [];

beforeEach(() => {
  calls = [];
  liveAnswers = [];
  quickAnswers = [];
  route = () => undefined;
  HTMLDialogElement.prototype.showModal = function () { this.setAttribute('open', ''); };
  HTMLDialogElement.prototype.close = function () { this.removeAttribute('open'); this.dispatchEvent(new Event('close')); };
  vi.stubGlobal('fetch', vi.fn((url: string, init: RequestInit = {}) => {
    const u = new URL(url, 'https://help.example');
    const call = { method: init.method ?? 'GET', path: u.pathname, query: u.searchParams, body: init.body ? JSON.parse(init.body as string) : undefined };
    calls.push(call);
    const own = route(call);
    if (own) return Promise.resolve(own);
    if (call.path === '/chat/session') return Promise.resolve(json({ turns: [], idle_hours: 0 }));
    if (call.path === '/chat/live' && call.query.get('wait')) return Promise.resolve(liveAnswers.length ? liveAnswers.shift()! : never());
    if (call.path === '/chat/live') return Promise.resolve(quickAnswers.shift() ?? new Response(null, { status: 204 }));
    if (call.path === '/chat/turns') return Promise.resolve(answer());
    return Promise.resolve(new Response(null, { status: 204 }));
  }));
});

afterEach(() => {
  vi.unstubAllGlobals();
  vi.restoreAllMocks();
  document.body.textContent = '';
  sessionStorage.clear();
});

const words = {
  talkToPerson: 'Talk to a person', didThisAnswer: 'Did this answer your question?', yes: 'Yes', no: 'No', learnMore: 'Learn more in these articles',
  thanks: 'Thanks for the feedback', connecting: 'Connecting you with the {name} team.', reachYou: 'Where can we reach you if you leave?', send: 'Send',
  willEmail: 'If you leave, the reply comes by email to {email}.', nobodyFree: 'Nobody is free right now. Leave your email and the team will reply there.',
  nobodyFreeShort: 'Nobody is free right now', replyIn: 'Usually replies in {n} min', asSoonAs: 'As soon as we can', writeMessage: 'Write a message…',
  liveNote: 'A person from {name} answers here.', endChat: 'End chat', endTitle: 'End this chat?', endBodyNoEmail: 'Without an email, replies after this won’t reach you.',
  ended: 'Chat ended', joined: '{name} joined', isTyping: '{name} is typing', notSentShort: 'Not sent.', tryAgain: 'Try again', sending: 'Sending…',
  alsoEmailed: 'Also sent by email', change: 'Change', closeChat: 'Close chat', leaveEmail: 'Leave your email so the reply reaches you if you go.', teamTitle: '{name} support', startNew: 'Start new chat',
  newMessage: '1 new message', newMessages: '{n} new messages', newMessageFrom: '1 new message from {name}', optional: '(optional)', email: 'Email', aiTag: 'AI',
  howCanWeHelp: 'How can we help?', notInArticles: 'Couldn’t find this in the help articles.',
};

function mount(over: Record<string, unknown> = {}) {
  const config = { surface: 'page', name: 'Acme', siteTitle: 'Acme help', home: '/', search: '/search', api: '/chat', channel: 'c1', page: '/chat?channel=c1',
    trial: false, greeting: 'Hi!', suggestions: ['Reset my password'], text: words, ai: true, live: true, reply_minutes: 5, ...over };
  const node = document.createElement('div');
  node.id = 'chat';
  node.setAttribute('data-config', JSON.stringify(config));
  document.body.appendChild(node);
  new Function(chatScript)();
}
const loaded = () => vi.waitFor(() => expect(document.querySelector('.welcome, .turn, .resume')).not.toBeNull());
const q = <T extends Element = HTMLElement>(selector: string) => document.querySelector<T>(selector);
const button = (name: string) => Array.from(document.querySelectorAll('button')).find((b) => b.textContent === name || b.getAttribute('aria-label') === name) as HTMLButtonElement;
function type(text: string) {
  const box = q<HTMLTextAreaElement>('.composer textarea')!;
  box.value = text;
  box.dispatchEvent(new Event('input'));
  box.closest('form')!.dispatchEvent(new Event('submit', { cancelable: true }));
}
const sent = (path: string, method = 'POST') => calls.filter((call) => call.path === path && call.method === method);
const waits = () => calls.filter((call) => call.path === '/chat/live' && call.query.get('wait'));

async function asked() {
  mount();
  await loaded();
  type('How do I reset my password?');
  await vi.waitFor(() => expect(q('.check')).not.toBeNull());
}

test('an answer ends with its sources, Did this answer your question? Yes / No and a person, without thumbs', async () => {
  await asked();
  const turn = q('.turn')!;
  expect(turn.querySelector('.a-meta')!.textContent).toMatch(/^AI · /);
  expect(turn.querySelector('.sources-label')!.textContent).toBe('Learn more in these articles');
  const check = turn.querySelector('.check')!;
  expect(check.getAttribute('role')).toBe('group');
  expect(document.getElementById(check.getAttribute('aria-labelledby')!)!.textContent).toBe('Did this answer your question?');
  expect(Array.from(check.querySelectorAll('button.btn')).map((b) => b.textContent)).toEqual(['Yes', 'No']);
  expect(turn.querySelector('[aria-pressed]')).toBeNull();
  expect(turn.querySelector('.a > .person-cta')!.textContent).toBe('Talk to a person');

  button('Yes').click();
  expect(sent('/chat/turns/t1/feedback', 'PUT')[0].body).toEqual({ rating: 'helpful' });
  expect(turn.querySelector('.check-done')!.textContent).toBe('Thanks for the feedback');
  expect(document.activeElement).toBe(turn.querySelector('.check-done'));
  expect(turn.querySelector('.check .ask')).toBeNull();
  // A later answer is the one that asks; the earlier keeps its thanks and Copy.
  type('And my username?');
  await vi.waitFor(() => expect(document.querySelectorAll('.check').length).toBe(2));
  expect(document.querySelectorAll('.check .ask').length).toBe(3);
  expect(document.querySelectorAll('.person-cta').length).toBe(1);
});

test('an answer no article covers offers a person as its main action and asks nothing', async () => {
  route = (call) => (call.path === '/chat/turns' ? answer('no_source') : undefined);
  mount();
  await loaded();
  type('Can I pay from Vietnam?');
  await vi.waitFor(() => expect(q('.note-inline')).not.toBeNull());
  expect(q('.note-inline .person-cta')!.className).toContain('btn-primary');
  expect(q('.check')).toBeNull();
});

test('No records not helpful and connects the visitor with the team in the thread; the email card is optional', async () => {
  route = (call) => (call.path === '/chat/handoff' ? json({ reference: 'AB12', trial: false, live: 'waiting' }, 201) : undefined);
  await asked();
  button('No').click();
  expect(sent('/chat/turns/t1/feedback', 'PUT')[0].body).toEqual({ rating: 'not_helpful' });
  await vi.waitFor(() => expect(q('.bot')!.textContent).toBe('Connecting you with the Acme team.'));
  expect(sent('/chat/handoff')[0].body).toEqual({});
  // No already said it: no "Talk to a person" line of the visitor's.
  expect(Array.from(document.querySelectorAll('.group.me .q')).map((n) => n.textContent)).toEqual([]);
  const card = q('form.handoff-inline')!;
  expect(card.querySelector('h2')!.textContent).toBe('Where can we reach you if you leave?');
  expect(card.querySelector('label')!.textContent).toBe('Email (optional)');
  expect(card.querySelector<HTMLInputElement>('input[type=email]')!.required).toBe(false);
  // The header says who answers and when; the composer writes to them; the AI is out of it.
  expect(q('.chat-title > span')!.textContent).toBe('Acme support');
  expect(q('.chat-sub')!.textContent).toBe('Usually replies in 5 min');
  expect(q<HTMLElement>('.chat-top .ai-tag')!.hidden).toBe(true);
  expect(q<HTMLTextAreaElement>('.composer textarea')!.placeholder).toBe('Write a message…');
  expect(q('.composer-meta p')!.textContent).toBe('A person from Acme answers here.');
  expect(button('End chat')).toBeTruthy();
  expect(q('.check .ask')).toBeNull();
  await vi.waitFor(() => expect(waits().length).toBe(1));

  route = (call) => (call.path === '/chat/live/email' ? json({ email: 'ana@example.com' }) : undefined);
  card.querySelector<HTMLInputElement>('input')!.value = 'ana@example';
  card.dispatchEvent(new Event('submit', { cancelable: true }));
  expect(card.querySelector('.field-error')!.textContent).toBe('emailInvalid');
  expect(card.querySelector('input')!.getAttribute('aria-invalid')).toBe('true');
  card.querySelector<HTMLInputElement>('input')!.value = 'ana@example.com';
  card.dispatchEvent(new Event('submit', { cancelable: true }));
  await vi.waitFor(() => expect(q('form.handoff-inline')).toBeNull());
  expect(sent('/chat/live/email')[0].body).toEqual({ email: 'ana@example.com' });
  expect(document.querySelectorAll('.bot')[1].textContent).toBe('If you leave, the reply comes by email to ana@example.com. Change');
  expect(document.activeElement).toBe(q('.composer textarea'));
});

test('an email the chat already has stays: the visitor is told only the team changes it', async () => {
  route = (call) => (call.path === '/chat/handoff' ? json({ reference: 'AB12', trial: false, live: 'waiting' }, 201) : undefined);
  await asked();
  button('No').click();
  await vi.waitFor(() => expect(q('form.handoff-inline')).toBeTruthy());
  const card = q('form.handoff-inline')!;
  const words = 'This chat already has an email address; the team can change it.';
  route = (call) => (call.path === '/chat/live/email' ? json({ error: { code: 'email_set', message: words } }, 409) : undefined);
  card.querySelector<HTMLInputElement>('input')!.value = 'other@example.com';
  card.dispatchEvent(new Event('submit', { cancelable: true }));
  await vi.waitFor(() => expect(card.querySelector('.form-error')!.textContent).toBe(words));
  expect(card.querySelector('.form-error')!.getAttribute('role')).toBe('alert');
  // The chat goes on: the card is still there and nothing ended.
  expect(q('form.handoff-inline')).toBe(card);
  expect(button('End chat')).toBeTruthy();
});

test('a person joins, writes, types; the visitor’s own line shows at once and says when it was not sent', async () => {
  route = (call) => (call.path === '/chat/handoff' ? json({ reference: 'AB12', trial: false, live: 'waiting' }, 201) : undefined);
  liveAnswers = [json(live({ state: 'live', agent: { name: 'Linh' }, agent_typing: true, cursor: 'c2',
    messages: [{ id: 'm1', from: 'team', author_name: 'Linh', text: 'Hi! The link lasts 30 minutes.', at: '2026-11-29T10:01:00Z', delivered_by_email: false },
      { id: 'm2', from: 'team', author_name: 'Linh', text: 'I sent a new one.', at: '2026-11-29T10:01:20Z', delivered_by_email: true }] }))];
  mount();
  await loaded();
  button('Talk to a person').click();
  expect(q('.group.me .q')!.textContent).toBe('Talk to a person');
  await vi.waitFor(() => expect(q('.event-line')?.textContent).toBe('Linh joined'));
  const group = q('.group:not(.me):not(.typer)')!;
  expect(group.querySelector('.p-who')!.textContent).toBe('Linh');
  expect(Array.from(group.querySelectorAll('.p')).map((n) => n.textContent)).toEqual(['Hi! The link lasts 30 minutes.', 'I sent a new one.']);
  expect(group.querySelector('.also')!.textContent).toBe('Also sent by email');
  // The reply that just came ends the typing dots the server still reports for a few seconds after it.
  expect(q('.typer')).toBeNull();
  // The next wait asks from the cursor on, and says what the visible chat shows.
  await vi.waitFor(() => expect(waits().length).toBe(2));
  expect(waits()[0].query.get('since')).toBeNull();
  expect(waits()[1].query.get('since')).toBe('c2');
  expect(waits()[1].query.get('seen')).toBe('2026-11-29T10:01:20Z');

  let answerLine!: (r: Response) => void;
  route = (call) => (call.path === '/chat/live/messages' ? new Promise<Response>((resolve) => { answerLine = resolve; }) : undefined);
  type('Thanks, got it');
  const mine = Array.from(document.querySelectorAll('.group.me')).pop()!;
  expect(mine.querySelector('.q')!.textContent).toBe('Thanks, got it');
  expect(mine.querySelector('.q-meta')!.textContent).toBe('Sending…');
  const press = (sent('/chat/live/messages')[0].body as { press: string }).press;
  expect(press).toBeTruthy();
  answerLine(json({ id: 'm3', from: 'visitor', author_name: null, text: 'Thanks, got it', at: '2026-11-29T10:02:00Z', delivered_by_email: false }, 201));
  await vi.waitFor(() => expect(mine.querySelector('.q-meta')).toBeNull());

  route = (call) => (call.path === '/chat/live/messages' ? Promise.reject(new TypeError('offline')) : undefined);
  type('It works!');
  await vi.waitFor(() => expect(q('.group.me .q-error')).not.toBeNull());
  const failed = q('.group.me .q-error')!;
  expect(failed.textContent).toBe('Not sent. Try again');
  expect(failed.getAttribute('role')).toBe('alert');
  route = (call) => (call.path === '/chat/live/messages' ? json({ id: 'm4', from: 'visitor', author_name: null, text: 'It works!', at: '2026-11-29T10:03:00Z', delivered_by_email: false }, 201) : undefined);
  (failed.querySelector('button') as HTMLButtonElement).click();
  await vi.waitFor(() => expect(document.querySelector('.q-error')).toBeNull());
  const tries = sent('/chat/live/messages').slice(1).map((call) => call.body as { press: string });
  expect(tries[0].press).toBe(tries[1].press);
});

test('typing is told to the team at most once in 2 seconds; Enter while composing does not send', async () => {
  route = (call) => (call.path === '/chat/handoff' ? json({ reference: 'AB12', trial: false, live: 'waiting' }, 201) : undefined);
  mount();
  await loaded();
  button('Talk to a person').click();
  await vi.waitFor(() => expect(q('.bot')).not.toBeNull());
  const box = q<HTMLTextAreaElement>('.composer textarea')!;
  for (const text of ['H', 'He', 'Hel']) { box.value = text; box.dispatchEvent(new Event('input')); }
  expect(sent('/chat/live/typing').length).toBe(1);
  box.dispatchEvent(new KeyboardEvent('keydown', { key: 'Enter', isComposing: true }));
  expect(sent('/chat/live/messages').length).toBe(0);
});

test('nobody free: the email is required and the articles are one step away; two minutes unanswered asks for it again', async () => {
  route = (call) => (call.path === '/chat/handoff' ? json({ reference: 'AB12', trial: false, live: 'email' }, 201) : undefined);
  mount();
  await loaded();
  button('Talk to a person').click();
  await vi.waitFor(() => expect(q('.bot')!.textContent).toBe('Nobody is free right now. Leave your email and the team will reply there.'));
  expect(q('form.handoff-inline label')!.textContent).toBe('Email');
  expect(q<HTMLInputElement>('form.handoff-inline input')!.required).toBe(true);
  expect(q('.bot.meanwhile a')!.getAttribute('href')).toBe('/search');
  expect(q('.chat-sub')!.textContent).toBe('Nobody is free right now');

  document.body.textContent = '';
  calls = [];
  route = (call) => (call.path === '/chat/handoff' ? json({ reference: 'AB12', trial: false, live: 'waiting' }, 201) : undefined);
  liveAnswers = [json(live()), json(live({ state: 'email', reply_minutes: null }))];
  mount();
  await loaded();
  button('Talk to a person').click();
  await vi.waitFor(() => expect(Array.from(document.querySelectorAll('.bot')).map((n) => n.textContent)).toContain('Leave your email so the reply reaches you if you go.'));
  expect(document.querySelectorAll('form.handoff-inline').length).toBe(1);
});

test('End chat asks once, ends it and offers a new one; an end by the team says so too', async () => {
  route = (call) => (call.path === '/chat/handoff' ? json({ reference: 'AB12', trial: false, live: 'waiting' }, 201) : undefined);
  mount();
  await loaded();
  button('Talk to a person').click();
  await vi.waitFor(() => expect(button('End chat')).toBeTruthy());
  button('End chat').click();
  const dialog = q('dialog.confirm')!;
  expect(dialog.querySelector('h2')!.textContent).toBe('End this chat?');
  expect(dialog.querySelector('p')!.textContent).toBe('Without an email, replies after this won’t reach you.');
  (dialog.querySelectorAll('button')[1] as HTMLButtonElement).click();
  await vi.waitFor(() => expect(q('.event-line.ended')?.textContent).toBe('Chat ended'));
  expect(sent('/chat/session/end').length).toBe(1);
  expect(q('.composer textarea')).toBeNull();
  expect(document.activeElement).toBe(button('Start new chat'));

  button('Start new chat').click();
  await vi.waitFor(() => expect(q('.event-line')).toBeNull());
  expect(q('.welcome')).not.toBeNull();
  expect(q<HTMLTextAreaElement>('.composer textarea')!.placeholder).toBe('askQuestionAbout');
});

test('with the AI off the chat opens person-first and the first line is the hand-off', async () => {
  route = (call) => (call.path === '/chat/handoff' ? json({ reference: 'AB12', trial: false, live: 'waiting' }, 201) : undefined);
  mount({ ai: false });
  await loaded();
  expect(q('.welcome h2')!.textContent).toBe('How can we help?');
  expect(q('.welcome .who')).toBeNull();
  expect(q('.suggest')).toBeNull();
  expect(q('.chat-title > span')!.textContent).toBe('Acme support');
  expect(q('.chat-sub')!.textContent).toBe('Usually replies in 5 min');
  expect(Array.from(document.querySelectorAll<HTMLElement>('.ai-tag')).every((tag) => tag.hidden)).toBe(true);
  expect(q<HTMLTextAreaElement>('.composer textarea')!.placeholder).toBe('Write a message…');
  q('.composer textarea')!.dispatchEvent(new Event('focus'));
  type('My order is late');
  await vi.waitFor(() => expect(q('.bot')).not.toBeNull());
  expect(sent('/chat/handoff')[0].body).toEqual({ note: 'My order is late' });
  expect(sent('/chat/prewarm').length).toBe(0);
  expect(q('.group.me .q')!.textContent).toBe('My order is late');
  expect(q('.group.me .q-meta')).toBeNull();
  type('Order 1042');
  await vi.waitFor(() => expect(sent('/chat/live/messages').length).toBe(1));
  expect(sent('/chat/live/messages')[0].body).toMatchObject({ text: 'Order 1042' });
});

test('a question while a person answers the chat goes to them (409 live_chat), and a reload picks the chat up', async () => {
  quickAnswers = [new Response(null, { status: 204 }), json(live({ state: 'live', agent: { name: 'Linh' } }))];
  route = (call) => (call.path === '/chat/turns' ? json({ error: { code: 'live_chat', message: 'live' } }, 409)
    : call.path === '/chat/live/messages' ? json({ id: 'm9', from: 'visitor', author_name: null, text: 'Still there?', at: '2026-11-29T10:03:00Z', delivered_by_email: false }, 201) : undefined);
  mount();
  await loaded();
  await vi.waitFor(() => expect(sent('/chat/live', 'GET').length).toBe(1));
  expect(sent('/chat/live', 'GET')[0].query.get('wait')).toBeNull();
  type('Still there?');
  await vi.waitFor(() => expect(sent('/chat/live/messages').length).toBe(1));
  expect(q('.turn')).toBeNull();
  expect(q('.event-line')!.textContent).toBe('Linh joined');
  expect(q('.chat-title > span')!.textContent).toBe('Acme support');
  // From here the chat holds one wait for the team's lines.
  await vi.waitFor(() => expect(waits().length).toBe(1));
});

test('a live chat picks up again in a new frame: its lines show, none counts as unread, and the wait starts', async () => {
  const posted: { data: unknown; origin: string }[] = [];
  vi.spyOn(window, 'postMessage').mockImplementation(((data: unknown, origin: string) => { posted.push({ data, origin }); }) as typeof window.postMessage);
  quickAnswers = [json(live({ state: 'live', agent: { name: 'Linh' }, email: 'ana@example.com',
    messages: [{ id: 'm1', from: 'team', author_name: 'Linh', text: 'Hi!', at: '2026-11-29T10:01:00Z', delivered_by_email: false }] }))];
  mount({ surface: 'embed' });
  await vi.waitFor(() => expect(q('.p')?.textContent).toBe('Hi!'));
  await vi.waitFor(() => expect(waits().length).toBe(1));
  expect(q('.welcome')).toBeNull();
  window.dispatchEvent(new MessageEvent('message', { data: { cd: 'visible', open: false }, origin: 'https://shop.example', source: window }));
  expect(posted.map((p) => p.data)).toEqual([{ cd: 'live', on: true }]);
});

test('× closes the panel through the page that loaded the frame even before the widget greets it', async () => {
  const posted: { data: unknown; origin: string }[] = [];
  vi.spyOn(window, 'postMessage').mockImplementation(((data: unknown, origin: string) => { posted.push({ data, origin }); }) as typeof window.postMessage);
  vi.spyOn(document, 'referrer', 'get').mockReturnValue('https://shop.example/products/1');
  mount({ surface: 'embed', live: false });
  await loaded();
  button('Close chat').click();
  expect(posted).toEqual([{ data: { cd: 'close', colliedesk: 'close' }, origin: 'https://shop.example' }]);
});

test('in a site’s frame the chat says nothing until the widget greets it, then only to that origin and only of unread lines', async () => {
  const posted: { data: unknown; origin: string }[] = [];
  vi.spyOn(window, 'postMessage').mockImplementation(((data: unknown, origin: string) => { posted.push({ data, origin }); }) as typeof window.postMessage);
  route = (call) => (call.path === '/chat/handoff' ? json({ reference: 'AB12', trial: false, live: 'waiting' }, 201) : undefined);
  quickAnswers = [new Response(null, { status: 204 }), json(live({ state: 'live', agent: { name: 'Linh' }, cursor: 'c4' }))];
  liveAnswers = [json(live({ state: 'live', agent: { name: 'Linh' }, messages: [] })),
    json(live({ state: 'live', agent: { name: 'Linh' }, cursor: 'c3', messages: [{ id: 'm1', from: 'team', author_name: 'Linh', text: 'Hi!', at: '2026-11-29T10:01:00Z', delivered_by_email: false }] }))];
  mount({ surface: 'embed' });
  await loaded();
  button('Talk to a person').click();
  await vi.waitFor(() => expect(q('.p')).not.toBeNull());
  expect(posted).toEqual([]);
  // Its panel is closed: the line is unread, and the wait says nothing was seen.
  window.dispatchEvent(new MessageEvent('message', { data: { cd: 'visible', open: false }, origin: 'https://shop.example', source: window }));
  expect(new Set(posted.map((p) => p.origin))).toEqual(new Set(['https://shop.example']));
  expect(posted.map((p) => p.data)).toEqual([{ cd: 'live', on: false }, { cd: 'live', on: true },
    { cd: 'unread', n: 1, label: '1 new message', say: '1 new message from Linh' }]);
  await vi.waitFor(() => expect(waits().length).toBe(3));
  expect(waits()[2].query.get('seen')).toBeNull();
  // A message from anything but the page around the frame is ignored.
  window.dispatchEvent(new MessageEvent('message', { data: { cd: 'visible', open: true }, origin: 'https://evil.example', source: null }));
  expect(posted.length).toBe(3);
  // The panel opens: the count goes back to 0 and the line is seen at once (a quick GET, not a second wait).
  window.dispatchEvent(new MessageEvent('message', { data: { cd: 'visible', open: true }, origin: 'https://shop.example', source: window }));
  expect(posted[3]).toEqual({ data: { cd: 'unread', n: 0, label: '', say: '' }, origin: 'https://shop.example' });
  const quick = sent('/chat/live', 'GET').filter((call) => !call.query.get('wait'))[1];
  expect(quick.query.get('seen')).toBe('2026-11-29T10:01:00Z');
  expect(quick.query.get('wait')).toBeNull();
  button('Close chat').click();
  expect(posted[4]).toEqual({ data: { cd: 'close' }, origin: 'https://shop.example' });
});

/* ---------- widget.js on a company's site ---------- */

type Widget = { root: ShadowRoot; launcher: HTMLButtonElement; frame: () => HTMLIFrameElement | null };
let standIn: Window;
async function widget(): Promise<Widget> {
  const script = document.createElement('script');
  script.src = 'https://help.example/chat/widget.js';
  script.setAttribute('data-channel', 'c1');
  Object.defineProperty(document, 'currentScript', { configurable: true, get: () => script });
  let root!: ShadowRoot;
  const stand = document.createElement('iframe');
  document.body.appendChild(stand);
  standIn = stand.contentWindow!;
  vi.spyOn(HTMLIFrameElement.prototype, 'contentWindow', 'get').mockImplementation(() => standIn);
  const attach = Element.prototype.attachShadow;
  vi.spyOn(Element.prototype, 'attachShadow').mockImplementation(function (this: Element, init: ShadowRootInit) { root = attach.call(this, { ...init, mode: 'open' }); return root; });
  route = (call) => (call.path === '/chat/widget-config' ? json({ name: 'Acme', lang: 'en', label: 'Chat with Acme', close_label: 'Close chat', brand: null }) : undefined);
  new Function(widgetScript)();
  await vi.waitFor(() => expect(root).toBeTruthy());
  const launcher = root.querySelector<HTMLButtonElement>('button.l')!;
  return { root, launcher, frame: () => root.querySelector('iframe') };
}
const fromFrame = (w: Widget, data: unknown, origin = 'https://help.example') =>
  window.dispatchEvent(new MessageEvent('message', { data, origin, source: w.frame() ? standIn : null }));

test('the launcher counts unread lines from its own frame only, says the count, and asks nothing before the first press', async () => {
  const w = await widget();
  expect(calls.map((call) => call.path)).toEqual(['/chat/widget-config']);
  expect(w.frame()).toBeNull();
  w.launcher.click();
  const frame = w.frame()!;
  const greet = vi.spyOn(standIn, 'postMessage').mockImplementation(() => {});
  frame.dispatchEvent(new Event('load'));
  expect(greet).toHaveBeenCalledWith({ cd: 'visible', open: true, unread: 0 }, 'https://help.example');
  w.launcher.click();
  expect(greet).toHaveBeenLastCalledWith({ cd: 'visible', open: false, unread: 0 }, 'https://help.example');

  fromFrame(w, { cd: 'live', on: true });
  expect(sessionStorage.getItem('cd-live:c1')).toBe('1');
  expect(w.root.querySelector('.c')!.textContent).toBe('');
  fromFrame(w, { cd: 'unread', n: 3, label: '3 new messages', say: '1 new message from Linh' });
  expect(w.root.querySelector('.c')!.textContent).toBe('3');
  expect(w.launcher.getAttribute('aria-label')).toBe('Chat with Acme, 3 new messages');
  expect(w.root.querySelector('[role=status]')!.textContent).toBe('1 new message from Linh');
  fromFrame(w, { cd: 'unread', n: 12, label: '12 new messages', say: '1 new message from Linh' });
  expect(w.root.querySelector('.c')!.textContent).toBe('9+');
  // Another origin, or another window, changes nothing.
  fromFrame(w, { cd: 'unread', n: 1, label: '1 new message', say: 'x' }, 'https://evil.example');
  window.dispatchEvent(new MessageEvent('message', { data: { cd: 'close' }, origin: 'https://help.example', source: window }));
  expect(w.root.querySelector('.c')!.textContent).toBe('9+');
  fromFrame(w, { cd: 'live', on: false });
  expect(sessionStorage.getItem('cd-live:c1')).toBeNull();
  expect(w.root.querySelector('.c')).toBeNull();
  expect(w.launcher.getAttribute('aria-label')).toBe('Chat with Acme');
});

test('a live chat resumes on the next page of the site: the frame waits hidden and the launcher shows it', async () => {
  sessionStorage.setItem('cd-live:c1', '1');
  const w = await widget();
  const frame = w.frame()!;
  expect(frame).not.toBeNull();
  expect(w.root.querySelector('.p')!.classList.contains('o')).toBe(false);
  expect(w.root.querySelector('.c')).not.toBeNull();
  expect(w.launcher.getAttribute('aria-expanded')).toBe('false');
});

test('lines not read on one page of the site still count on the next one', async () => {
  sessionStorage.setItem('cd-live:c1', '1');
  sessionStorage.setItem('cd-live:c1:n', '1');
  const w = await widget();
  expect(w.root.querySelector('.c')!.textContent).toBe('1');
  // The frame is told the count it goes on from, and the count it says next is kept for the page after.
  const greet = vi.spyOn(standIn, 'postMessage').mockImplementation(() => {});
  w.frame()!.dispatchEvent(new Event('load'));
  expect(greet).toHaveBeenCalledWith({ cd: 'visible', open: false, unread: 1 }, 'https://help.example');
  fromFrame(w, { cd: 'unread', n: 2, label: '2 new messages', say: '1 new message from Linh' });
  expect(w.root.querySelector('.c')!.textContent).toBe('2');
  expect(sessionStorage.getItem('cd-live:c1:n')).toBe('2');
  fromFrame(w, { cd: 'live', on: false });
  expect(sessionStorage.getItem('cd-live:c1:n')).toBeNull();
});

test('a resumed frame goes on from the count of the page before', async () => {
  const posted: { data: unknown; origin: string }[] = [];
  vi.spyOn(window, 'postMessage').mockImplementation(((data: unknown, origin: string) => { posted.push({ data, origin }); }) as typeof window.postMessage);
  quickAnswers = [json(live({ state: 'live', agent: { name: 'Linh' }, email: 'ana@example.com',
    messages: [{ id: 'm1', from: 'team', author_name: 'Linh', text: 'Hi!', at: '2026-11-29T10:01:00Z', delivered_by_email: false }] }))];
  liveAnswers = [json(live({ state: 'live', agent: { name: 'Linh' }, email: 'ana@example.com', cursor: 'c2',
    messages: [{ id: 'm2', from: 'team', author_name: 'Linh', text: 'Still there?', at: '2026-11-29T10:02:00Z', delivered_by_email: false }] }))];
  mount({ surface: 'embed' });
  window.dispatchEvent(new MessageEvent('message', { data: { cd: 'visible', open: false, unread: 1 }, origin: 'https://shop.example', source: window }));
  await vi.waitFor(() => expect(posted.some((p) => (p.data as { n?: number }).n === 2)).toBe(true));
  expect(posted.find((p) => (p.data as { n?: number }).n === 2)!.data).toMatchObject({ cd: 'unread', n: 2, label: '2 new messages' });
});

test('a visitor back without an email is offered the email card again', async () => {
  quickAnswers = [json(live({ state: 'live', agent: { name: 'Linh' }, email: null,
    messages: [{ id: 'm1', from: 'team', author_name: 'Linh', text: 'Hi!', at: '2026-11-29T10:01:00Z', delivered_by_email: false }] }))];
  mount();
  await vi.waitFor(() => expect(q('.p')?.textContent).toBe('Hi!'));
  await vi.waitFor(() => expect(q('form.handoff-inline')).not.toBeNull());
  expect(Array.from(document.querySelectorAll('.bot')).map((n) => n.textContent)).toContain('Leave your email so the reply reaches you if you go.');
  expect(q('form.handoff-inline label')!.textContent).toBe('Email (optional)');
});

test('a visitor back with an email is not asked for it again', async () => {
  quickAnswers = [json(live({ state: 'live', agent: { name: 'Linh' }, email: 'ana@example.com',
    messages: [{ id: 'm1', from: 'team', author_name: 'Linh', text: 'Hi!', at: '2026-11-29T10:01:00Z', delivered_by_email: false }] }))];
  mount();
  await vi.waitFor(() => expect(q('.p')?.textContent).toBe('Hi!'));
  await vi.waitFor(() => expect(waits().length).toBe(1));
  expect(q('form.handoff-inline')).toBeNull();
});

test('the team typing shows once no reply came in the last seconds', async () => {
  const now = vi.spyOn(Date, 'now');
  let clock = Date.parse('2026-11-29T10:00:00Z');
  now.mockImplementation(() => clock);
  quickAnswers = [json(live({ state: 'live', agent: { name: 'Linh' }, email: 'ana@example.com', agent_typing: true,
    messages: [{ id: 'm1', from: 'team', author_name: 'Linh', text: 'Hi!', at: '2026-11-29T10:00:00Z', delivered_by_email: false }] }))];
  let next!: (r: Response) => void;
  liveAnswers = [new Promise<Response>((resolve) => { next = resolve; })];
  mount();
  await vi.waitFor(() => expect(q('.p')?.textContent).toBe('Hi!'));
  expect(q('.typer')).toBeNull();
  clock += 7_000;
  next(json(live({ state: 'live', agent: { name: 'Linh' }, email: 'ana@example.com', agent_typing: true, cursor: 'c2' })));
  await vi.waitFor(() => expect(q('.typer .p')?.getAttribute('aria-label')).toBe('Linh is typing'));
});

// A site's page may still run the widget.js of before the upgrade (cached for an hour, or a tab left open),
// which speaks the old key: the chat hears it and answers it, for one release (#944).
test('a site still on the cached widget.js: the chat hears its greeting, and the live state and × still reach it', async () => {
  const posted: Record<string, unknown>[] = [];
  vi.spyOn(window, 'postMessage').mockImplementation(((data: Record<string, unknown>) => { posted.push(data); }) as typeof window.postMessage);
  quickAnswers = [json(live({ state: 'live', agent: { name: 'Linh' }, email: 'ana@example.com',
    messages: [{ id: 'm1', from: 'team', author_name: 'Linh', text: 'Hi!', at: '2026-11-29T10:01:00Z', delivered_by_email: false }] }))];
  mount({ surface: 'embed' });
  await vi.waitFor(() => expect(q('.p')?.textContent).toBe('Hi!'));
  window.dispatchEvent(new MessageEvent('message', { data: { colliedesk: 'visible', open: true }, origin: 'https://shop.example', source: window }));
  expect(posted).toContainEqual(expect.objectContaining({ colliedesk: 'live', on: true }));
  button('Close chat').click();
  expect(posted.at(-1)).toMatchObject({ colliedesk: 'close' });
});

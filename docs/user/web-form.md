# Web form

A form on your website can open a conversation in your workspace. The visitor types an email
address (and, if you want, a message). Colliedesk finds or creates a contact for that address,
opens a conversation with the text as an incoming message, subject `Web form: <source>` and the tag
`web-form`. Colliedesk sends **nothing** to the visitor. The message is marked **Unverified sender
(web form)**: anyone can type any address, so check before you trust it.

You can reply from the conversation. On a Colliedesk Cloud **trial**, a reply to a web form
conversation is refused, because the form cannot prove who owns
the address: the conversation says so above the reply box before you write. A paid plan has no such rule. Self-hosted installs have no trial.

It works the same on self-hosted installs and on Colliedesk Cloud.

On your help center, use [Submit a request](help-center-requests.md) instead: it takes a subject and
files, keeps the visitor on the help center, and asks them to confirm their address by email, so a
trial can reply to it.

## Turn it on

1. Open **Settings → Channels**, select **Add a web form** (or **Add channel → Add a web form**)
   (needs `channels:update`, which admins hold; others see the state).
2. Under **Allowed origins** list every site that hosts the form, one per line, for example
   `https://example.com`. An origin is scheme, host and optional port, exactly as the browser shows
   it. No path, no trailing slash, no wildcard. `https://example.com` and `https://www.example.com`
   are two origins. At most 20.
3. Select **Save web form**. The button reads "Saving…" and stays disabled until the save ends. The
   form is added and on; its page opens on the **Embed** tab, where you change the origins later: a change to the sites waits for **Save** in the bar at the foot of the page, while the switch that
accepts submissions saves at once with **Saved** and **Undo**.

The form is **off** until you add it. Turn it off and on again with its switch in **Settings →
Channels** (see [Channels](channels.md#turn-a-channel-off)); your origins stay saved. While it is off, the form refuses
submissions exactly as if the workspace did not exist. A locked workspace (trial over, nothing paid) refuses them the same way.

## Several forms

A workspace can have several web forms, for example one on the shop and one on the careers page: add
another with **Settings → Channels → Add channel → Add a web form**. Each form has its own Submit URL
and its own allowed origins (two forms may list the same site), and a submission opens its
conversation in the form it was posted to, so the inbox can filter by form. Replies to a form
conversation are emailed from the default mailbox, and keep leaving from the mailbox of the first
reply.

The older address belongs to the form that had it, whichever form is the default; removing that
form makes the older address refuse every submission.

With several help centers, each form serves one, the primary unless you choose another (see
[Help center of a channel](channels.md#help-center-of-a-channel)). Its conversations are marked with it.

## Try it

The **Embed** tab explains the form in plain words and has a small **Try the form**: enter an email
address and a message and select **Try the form**. It sends one submission from that page, the way a
visitor's browser would, and says when the conversation is in your inbox. The form must be on; the
test needs no allowed origin, because it comes from Colliedesk's own page.

## Put the form on your website

1. Open the form's **Embed** tab.
2. Select **Copy submit URL**, or **Copy code** under **Code for your page** for the whole request a page
   sends.
3. Give it to whoever builds your website. The page must be on one of the allowed origins.

The page sends the visitor's email address and, if you want, a message and a source. The source becomes
the subject `Web form: <source>`; without it the subject is `Web form`. Keep the field named `website`
empty: it is a trap for spam bots, and a submission with it filled in is thrown away. A press of the
button that arrives twice (a double click, a retry) stores one message.

A workspace's first form also keeps an older address, so sites that already send to it keep working. Its
**Embed** tab lists it under **Older address**: use it only for such a site. The details of the request are
in [For developers and AI agents](#for-developers-and-ai-agents).

## Suggest articles while a visitor writes

Your page can show up to 3 articles of your primary help center while a visitor writes, so they may find
the answer without sending. The form's **Embed** tab has the switch **Suggest articles before a message is
sent** (on by default) and, while it is on, the code for your page:

1. After the visitor stops typing for a moment (at least 12 characters typed), the page shows up to 3
   articles that may answer them, each opening on your help center. While your help chat answers on the
   primary help center, the page can offer **Ask our assistant** too.
2. Each article has a **This answered my question** button. A press closes the form and counts one
   **request avoided** in [Reports](results.md#help-center), once per list of suggestions.
3. If the visitor sends the message after all, the request avoided that list counted is taken back
   (within 2 hours).

Only articles anyone may read on the help center are suggested. Colliedesk keeps nothing of what was
typed. A press from Colliedesk's own page (**Try the form**) or from a bot is answered but not counted.
Suggestions are limited to 30 per minute and the button to 10 per hour for each visitor address. The
details of the requests are in [For developers and AI agents](#for-developers-and-ai-agents).

## Limits and safety

- A browser may call the form only from a listed origin. Other origins get no CORS permission.
  Origin checks protect visitors' browsers; they do not authenticate the caller, because any script
  can set an `Origin` header. That is why the next limits exist.
- 5 submissions per minute for each visitor address and workspace, and 30 requests per minute for
  each visitor address across all forms (this includes the browser's preflight). A workspace also
  accepts at most 50 form conversations in 10 minutes. That ceiling is separate from email, so form
  spam never blocks incoming mail. The per-address counts live in the server process: a restart
  clears them.
- The limits count per visitor address. On your own server behind a reverse proxy, the server must
  trust that proxy to read the address; see [running behind a proxy](../self-host/running-behind-proxy.md).
- Extra fields in the JSON body, such as `name`, are ignored.
- Answers to a request that is refused before the form is found (too many requests from one
  address) carry no CORS permission on purpose (the origin list is not known yet and the server never echoes
  an unchecked `Origin`), so a browser reports a network error instead of the `429`. Wait a minute
  and retry.
- Anyone can submit any email address. A submission proves nothing about who owns the address, so
  do not treat it as verified.

## For developers and AI agents

The form's **Submit URL** is `<your Colliedesk address>/api/v1/public/web-forms/<form id>`. A
workspace's first form also answers the older address, `<your Colliedesk address>/api/v1/public/forms/<workspace slug>`.
Post JSON from a page on an allowed origin:

```js
// One key per press of the button: send the same key again if the page retries that press.
const key = crypto.randomUUID();
await fetch('https://desk.example.com/api/v1/public/forms/acme', {
  method: 'POST',
  headers: { 'Content-Type': 'application/json', 'Idempotency-Key': key },
  body: JSON.stringify({ email, message, source: 'site:updates', website: '' }),
});
```

The `Idempotency-Key` header is optional. With it, a press that arrives twice (a double click, a retry
after a lost answer) stores one message: the same key with the same email, message and source is
answered `202` and stores nothing new. The same key with other words is a new submission. Without the
header, every request is a submission.

| Field | Rule |
| --- | --- |
| `email` | Required, a plain valid address, at most 254 characters. |
| `message` | Optional, at most 5000 characters. Empty shows as "(no message)". |
| `source` | Optional, at most 100 characters. Becomes the subject `Web form: <source>`. Without it the subject is `Web form`. |
| `website` | A hidden trap for spam bots: keep it empty. A real visitor never sees it. If it holds text the message is thrown away: the answer is `202` like a success, so the bot does not learn it was caught, and nothing is stored. |

Answers:

- `202 {"ok": true}`: stored (or dropped as spam).
- `404`: unknown workspace or form, form off or removed, or workspace locked. The older address of a
  removed form answers `404` too.
- `422`: invalid input; `error.fields` names each field, for example `{"email": "Enter a valid email address."}`, and `error.message` joins those sentences, so a page can show it as it is. A message over the limit answers "Message is too long: at most 5,000 characters."
- `429`: too many submissions (see [Limits and safety](#limits-and-safety)). `Retry-After` says how long to wait.
- `415`: the body is not `application/json`.
- `400`: the `Idempotency-Key` header is not 1 to 200 printable characters without spaces.

On a Colliedesk Cloud trial, a reply to a web form conversation is refused with the error
`trial_outbound_restricted` and the reason `address_not_confirmed`.

### Article suggestions

A form's page asks for suggestions at `<your Colliedesk address>/api/v1/public/web-forms/<form id>/suggestions`
(the form's own address, also for a form that has the older one), posting `{subject, message}` as JSON after
the visitor stops typing for 400 ms. The answer has `articles` (each with `number`, `title`, `collection`,
`excerpt` and its `url` on the help center), a `token`, and `help_chat_url` while the help chat answers on
the primary help center. **This answered my question** posts `{token, article}` (the article's `number`) to
`.../web-forms/<form id>/avoided`. The message sent afterwards carries `suggestion_token` set to the last
list's token. The words go in the body and are not stored or logged.

```js
const FORM_URL = 'https://desk.example.com/api/v1/public/web-forms/<form id>';
let timer, token = null;
function suggest(subject, message) {
  clearTimeout(timer);
  if ((subject + message).length < 12) return;
  timer = setTimeout(async () => {
    const answer = await fetch(FORM_URL + '/suggestions', {
      method: 'POST', headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ subject, message }),
    }).then((r) => r.json());
    token = answer.token;
    showArticles(answer.articles); // your own markup: title, excerpt, link to url
  }, 400);
}
async function answered(number) {
  await fetch(FORM_URL + '/avoided', {
    method: 'POST', headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({ token, article: number }),
  });
}
// When the visitor sends: JSON.stringify({ email, message, website: '', suggestion_token: token })
```


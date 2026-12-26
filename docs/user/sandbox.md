# Sandbox: try an AI agent safely

A sandbox is a separate workspace with sample conversations, where replies look sent and reach nobody.
Use it to try an AI agent or a prompt before it can touch a real customer.

## Create and open it

1. In **Settings → AI & agents → External AI agents**, choose **Create sandbox**.
2. Choose **Open sandbox**.

Creating, resetting and deleting need `workspace:update`, which Admins have. Opening needs
`team:create_tokens`, which Admins and Agents have. A workspace has one sandbox, named after it with
"sandbox" at the end. It never expires, costs nothing and is not a trial.

A bar at the top of every page says you are in the sandbox. **Back to** your workspace's name takes you
back. Where the sandbox and your workspace share one address, the sandbox opens in place of your
workspace in every tab. If the way back is gone, sign in to your workspace again.

## What is in it

14 sample conversations with 10 sample customers, their tags, 3 saved replies and 4 help articles.
The people in it are the people of your workspace who opened it: an Admin of your workspace is an Admin
there, everyone else is an Agent. Roles are copied each time someone opens the sandbox, so taking the
Admin role away in your workspace takes effect in the sandbox at their next **Open**. Deactivating
someone in your workspace ends their access to the sandbox at once and revokes their sessions and tokens
there; reactivating them does not bring those back. Nothing from your real conversations is copied.

On Colliedesk Cloud a sandbox holds up to 2 GiB of attachments, whatever your plan. **Reset** frees the
space.

## What does not happen there

- No email or chat message is sent. A reply is marked **Sent (sandbox)**.
- No lookup server is called: its customers are made up.
- No notification email goes to your team: no mentions, review requests, response target alerts or reports.
- No email arrives.
- You cannot connect channels, add webhooks, import, set up Autofix or billing, invite people, share a results link,
  or turn on a public help center. Do these in your workspace.
- The AI that Colliedesk Cloud includes is off. To try drafts and automatic answers, add your own AI
  provider key in the sandbox ([AI providers and features](ai.md)).

## Connect an AI agent

Connect it with a token made in the sandbox, not with the browser sign-in (OAuth): that sign-in can
connect the agent to your real workspace, where its replies reach customers.

1. In the sandbox, open **Settings → AI & agents** and create an agent token. It reaches only the sandbox.
2. Add it to your AI app as a server named `colliedesk-sandbox`, with your server's address
   (`https://app.colliedesk.com/mcp` on Colliedesk Cloud). In Claude Code:

   ```sh
   claude mcp add --transport http colliedesk-sandbox https://app.colliedesk.com/mcp \
     --header "Authorization: Bearer <token>"
   ```

   For [Codex](connect-codex.md), [Cursor](connect-cursor.md), [VS Code](connect-vscode.md) and
   [Claude Desktop](connect-claude-desktop.md), follow the agent token steps on their page, with that name.
3. If the app is also connected to your real workspace, turn that connection off while you try. Then ask
   "Who am I in Colliedesk?": `colliedesk_whoami` of `colliedesk-sandbox` answers `sandbox: true`.

## Reset or delete it

- **Reset** deletes every conversation, customer, tag, saved reply, article, rule and group in the sandbox,
  also those you added, and adds the samples again. People, roles, agent tokens, AI settings and
  [conversation fields](conversation-fields.md) stay (their values go with the conversations).
- **Delete** removes the sandbox and everything in it for good; its agent tokens stop working. Delete
  it from your workspace. You can create a new one at any time.

Neither touches your workspace. Deleting your workspace deletes its sandbox too.

## For developers and AI agents

| Call | What it does | Needs |
|---|---|---|
| `GET /api/v1/sandbox` | Shows the sandbox of your workspace | `team:create_tokens` |
| `PUT /api/v1/sandbox` | Creates it, or answers the one there is | `workspace:update` |
| `POST /api/v1/sandbox/open` | Answers a one-time link into it, or back out of it | `team:create_tokens` |
| `POST /api/v1/sandbox/reset` | Puts the samples back | `workspace:update` |
| `DELETE /api/v1/sandbox` | Deletes it | `workspace:update` |

Over MCP, `colliedesk_sandbox_open` answers the link (and creates the sandbox first when your token may),
and `colliedesk_sandbox_reset` resets or deletes it. Inside a sandbox `colliedesk_whoami` says
`sandbox: true`, and a reply that was only recorded carries `simulated: true`. A call that would connect
the sandbox to something outside answers 409 `sandbox_refused` with what to do instead.

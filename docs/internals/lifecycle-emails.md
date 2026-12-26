# Trial emails (lifecycle)

The trial email sequence of a cloud sign-up (#242): plain-text emails from a person over the 14-day trial and
a week after it, `server/internal/lifecycle`. Operators set it up in [the operator console](../self-host/operator-console.md#trial-emails).
This page records the decisions and the traps.

## What runs

- One pass every 5 minutes (`lifecycle.Service.Run`), on the hosted cloud only: billing, outgoing mail,
  `lifecycle.from` and the **Trial emails** switch. `collie lifecycle run --now <time>` runs one pass as if it
  were another time, for a test server.
- The same loop sends the setup step funnel events (`TrackSteps`) whenever billing is on, without the switch
  or mail: `onboarding_step_started` and `onboarding_step_completed` once per step and workspace
  (`workspace_setup_steps`), for cloud sign-ups in their first 30 days.
- **Cutoff.** Only workspaces created at or after `lifecycle.since` enter the sequence and the step events;
  unset, the moment the migration that added them ran (`lifecycle_start`, one row). A deploy therefore sends
  no email in the middle of an older trial and no step event with the deploy's time for an old step; an
  operator who wants older trials sets `lifecycle.since` earlier (decided 2026-11-29, #242).
- A workspace is in the sequence when `workspace_onboarding.cloud_signup` is true. A self-hosted workspace
  that answers About your team gets a row too (`PATCH /api/v1/workspace/onboarding` upserts it) with
  `cloud_signup = false`; every reader that means "came from cloud sign-up" checks the column, never that
  the row exists.
- The trial-ending reminders (`trialreminder`) leave out the cloud sign-ups in the sequence (created at or
  after the cutoff) while it runs; an older trial keeps them, so nobody loses the notice. A
  team never gets two emails about the same end; E7 is not sent when that reminder already went for the
  same trial end.

## The emails

Days count from `workspaces.created_at` in 24-hour steps (the dates written in an email are in the
workspace's timezone), E6 to E9 from `trial_ends_at`,
which a first import moves to 30 days. Each email is due for 72 hours from its time, then skipped: an email
is never sent late (after a pause, for example).

| Key | When | Only if |
|---|---|---|
| E0 | when the team answered About your team, or 30 minutes after sign-up | always |
| E1 | day 1 | no import started, no Move my data request, and the team uses Freshdesk or Help Scout |
| E2 | day 2 | the email step is not working yet (no customer email arrived and no forwarding check came back; a test message does not count) |
| E3 | day 4 | an import finished and the help center has published articles; **drafted only** |
| E4 | day 5 | no person signed in after day 1 |
| E5 | day 7 | activated, and one next feature fits (below) |
| E6 | trial end − 5 days | agent count and renewal month answered (the month is asked in Move my data for me only), at most 10 agents and Founding places left |
| E7 | trial end − 2 days | always (the trial-ending notice) |
| E8 | trial end | always |
| E9 | trial end + 7 days | always |
| P1, P3, P7 | days 1, 3, 7 | the setup plan is not complete; names its first open step and links to it |
| paid_d14 | 14 days after the first payment | the workspace paid |

- A paid workspace (a `paid` milestone, or a plan other than `trial` and `none`) gets nothing but paid_d14,
  and no E3 draft; neither does a person who turned the emails off. A draft made before cannot be sent
  then (409 `not_sendable`).
- A person with `agents.trial_emails_off` gets only E7 (the account notice); `PUT /api/v1/agents/me/trial-emails`
  turns it on again, and works on a locked workspace so the unsubscribe link of E8 and E9 still works.
- At most one email a day: none when the workspace was sent one in the last 20 hours. When several are due,
  the first of E0…E9, paid_d14, P1, P3, P7 goes; the others wait inside their window.
- A pause (`lifecycle_pauses`) stops every automatic email: an operator's (Trials, 1 to 720 hours) or a reply's.
- The recipient is the first active person with `billing:manage` by creation time: the person who signed up.
- `List-Unsubscribe` on E4, E5, E8 and E9 points to Settings → Account (`#trial-emails`). Links carry
  `utm_source=lifecycle&utm_content=<key>`.

## Decisions

- **Exactly once.** The row `(workspace_id, email_key)` is claimed before the send (`claimed`), under the
  workspace's advisory lock, together with the one-a-day check, so two servers cannot both send. A send that
  fails for a passing reason deletes the claim and the next pass tries again; a relay that refuses the
  address for good settles it as `rejected`. A claim older than 10 minutes was left by a server that
  stopped mid-send: the next pass deletes it (a draft becomes a draft again), so it never holds the
  workspace back.
- **E3 never sends itself.** The pass writes it as `drafted` with its subject and body; only
  `POST /api/v1/operator/lifecycle-emails/{workspace}/E3/send` (an operator, or a token's request an operator
  approves) sends it, and `discard` drops it for good. The check reads the workspace's own published
  articles and calls nothing outside (no link checker, so no outbound request and no SSRF): links to the
  old `*.freshdesk.com` help center (gone once the team moved), with the article whose title is closest; two
  articles with the same title; an article under 80 characters. With no finding, nothing is drafted and a
  later pass inside the window looks again.
- **A reply pauses for 48 hours.** Answers go to a real inbox. When that inbox is a Colliedesk workspace
  (`lifecycle.reply_workspace`), an incoming email there from a recipient, after that workspace's last
  email, pauses it until 48 hours after the reply. Only the sender's address and the time are read; nothing
  of the message is copied. Without the setting, an operator pauses by hand.
- **The copy is the maintainer's, word for word** (issue #242, comment of 2026-10-28), in `lifecycle/text.go`,
  with these changes: E1 asks a Freshdesk team to invite us as an admin and paste its API key in its own
  workspace, never to send the key (decided 2026-12-23; a Help Scout team still gets the first text, because
  the app has no page that takes its key); E2 says "your support address" (the address the team forwards from
  is not known); E6 says the renewal month the team gave ("renews in February 2027") and the Founding price
  for the team, and drops the sentence about the current bill (we never ask for it, and it reads as a price
  comparison); E6 goes only while Founding places are left and the team has at most 10 agents, because the
  sentence "flat, however many agents you add up to 10" is only true of Founding; E7 says "choose a plan"
  instead of the Founding line when no place is left or the count is not known. P1, P3, P7 and paid_d14 were
  written for this sequence in the same voice. `TestLifecycleCopy` holds each text (`testdata/copy`).
- **E5's next feature** follows the copy's three rules, in this order: a workspace AI provider with drafts
  off (AI drafts with your own key), a team that said it has several agents with one member (invite a
  teammate), ten conversations answered and no saved reply (saved replies). None fits: no E5.

## The setup plan's complete

`complete` of the setup progress is every step of the plan done or dismissed, so a plan asks for a saved
reply and three reason tags too. A workspace that never answered About your team (`answers_updated_at`
NULL) and finished the four steps of the setup before the plan (email, import, invite, first reply) stays
complete, so its guide does not come back after the upgrade (decided 2026-11-29). Answering or skipping
the questions puts it on the plan.

The emails of In your history (`historymail`: history ready, old help desk renewal, plan renewal) are
not part of this sequence and go whether it runs or not.

## Traps

- `workspace_events` is append-only: the `activated` milestone is written once, in the reply's transaction
  (`milestones.RecordReply`), never updated. Its down migration is the one place that lifts the trigger.
- The Founding count lives in the API's memory (refreshed from Polar). The pass reads it through
  `httpapi.Server.FoundingLeft`; the command line cannot, so it skips E6.
- A new email key needs the CHECK of `lifecycle_emails.email_key`, `LifecycleEmailKey` in the contract and
  `lifecycle.Keys`.

# Sign in without passwords

Colliedesk has no passwords. You sign in with a one-time link.

- **Pairing link**: printed by the `create-workspace` or `pair` command for a specific person.
- **Invite link**: created by an admin in **Settings → Members → Invites** (see [Invite your team](invites.md)).

Each link works once. A pairing link expires after 15 minutes. An invite link lasts 7 days for someone with
no account in the workspace, and 15 minutes when it signs in an account that already exists. Colliedesk
stores only a hash of the link,
so nobody, including us, can read it back later. If a link is invalid, expired or already used,
ask your admin for a new one; where cloud sign-in is on, the page also shows the sign-in form, for someone who
already has access. If the page says the link could not be opened just now, the link was not refused, the
connection or the server failed: check your connection and try again. An invite link names its workspace, who invited you and your roles before
you join, and says which of these happened when it no longer works ([Invite your team](invites.md)).

Opening a link signs that browser in for 30 days; using Colliedesk extends it. A link for another
workspace switches the browser to that workspace; every page always shows which workspace and address you are
signed in as (in the sidebar, or in the top bar when the sidebar is folded or on a phone). You can see and
revoke every signed-in device in [Sessions and devices](sessions.md).

## Cloud sign-in

Some hosted Colliedesk instances show **Sign in** on the same page. Use it to authenticate with the
identity methods enabled by the instance owner, such as Google, Microsoft, email, or MFA.

Enter your email address, then the six-digit code Clerk sends to that address. You do not need to
create a Clerk account first: the same form works for everyone, and an agent who has been invited can
sign in this way even before they have one.

On Colliedesk Cloud the page offers **Continue with Google** and an **Email address** field with
**Continue**. The sign-in service (Clerk) loads when you first use the form, so the page is ready to type
in at once, also on a phone. After **Continue** you see Clerk's page for the code; **Continue with Google**
goes to Google. If Clerk asks for anything else, such as a check that you are a person, it shows in the
same place. If the sign-in service cannot be loaded, the page says so: check your connection or ad blocker,
then select **Try again** (or **Try Google again**). Your email stays in the field. While your Clerk
session in this browser is still valid, the page signs you in by itself, without a new code. If the
service cannot be loaded for that, or on a server that shows Clerk's own form, the page says so in the
same way after about 15 seconds, with **Try again**.

If the page says **Sign-in is not set up correctly on this server**, the server's sign-in key
(`CLERK_PUBLISHABLE_KEY`) is not a valid one. Trying again does not help: tell the person who runs the
server. A pairing or invite link still signs you in.

Signing in does not by itself add you to a workspace. Your verified primary email must belong to an
agent in at least one workspace. If it belongs to several workspaces, choose the workspace after
authentication. Colliedesk then creates its own ordinary browser session; the identity provider does
not receive or manage that Colliedesk session.

Where each workspace has its own address (`<workspace>.colliedesk.com` on Colliedesk Cloud), the main
address (`app.colliedesk.com`) takes a person with one workspace straight to it. A person with several
workspaces is asked which one to open every time, on a page titled **Choose a workspace**. It names the
email you signed in with and lists your workspaces by name, each with its address and your role there.
Select one to open it. To sign in with a different email, select **Use another email**. If your email has
not had a trial yet, **Create a workspace** under the list starts one, with you as its admin.

### Switch workspace

Inside a workspace on Colliedesk Cloud, the account menu (your name at the foot of the sidebar, or your
avatar on a phone) has **Switch workspace…**.

1. Open the account menu.
2. Select **Switch workspace…**.
3. Select the workspace to open. With the keyboard, use the up and down arrows, then Enter. Escape closes
   the list.

It opens signed in, without a new code, while your cloud sign-in in this browser is still valid. You
stay signed in to the workspace you came from. The current workspace is first in the list, marked
**Current**. The list comes from the email you verified with the sign-in provider. It leaves out a
workspace where you were deactivated. If it is your only workspace, the list says so and offers
**Create a workspace**.

If the list cannot be read, it says **Could not load your other workspaces**. This happens when you
signed in with a link and not with cloud sign-in, or when the sign-in provider cannot be reached. Select
**Try again**, or select **Choose on app.colliedesk.com** to pick the workspace on the main address.

## Create a workspace (hosted cloud)

New to Colliedesk Cloud? Use the same sign-in form. When the
verified email is not an agent of any workspace, the page asks for your first and last name (the last name is
optional) and a name for the workspace, and starts a 14-day free trial with you as its admin. No card is needed. See [Plan and billing](billing.md).
A workspace is your team's account in Colliedesk: one name, such as Acme Support, for everyone who
answers your customers. Under the form, a line links the [Terms](https://colliedesk.com/terms) and the
[Privacy Policy](https://colliedesk.com/privacy): continuing means you agree to them. The
[pricing](https://colliedesk.com/pricing) is linked with the page's other links, beside the service status.
The website's **Start free trial** link opens this page as `/sign-in?intent=trial`, titled
**Start your free trial**; it is the same form. Someone who already has a workspace, one or several, sees
**Choose a workspace**: open one of them, or select **Create a workspace** to name a new one and start its trial.
**Choose a workspace** under that form goes back to the list. Each mailbox gets one trial, so an email that
already had one is not offered another; with one workspace it is simply signed in. The Team 25 card links to `/sign-in?intent=trial&plan=team25`: the trial starts as
usual, and [Plan and billing](billing.md) then shows Team 25 first. No other `plan` value does anything.

The same page asks three short questions, each with a fixed list of answers: what you want
Colliedesk to do for you first, your role, and where you heard of Colliedesk. Every question can be left
out: your first name and the workspace name are the only answers the form needs. A name your sign-in provider
knows is filled in. Your first goal decides which step
[Quick start](setup-guide.md) (the setup guide) recommends (for example the import when you are moving off a
helpdesk), and the answers help us send you emails that fit. A visitor who came to buy (`/sign-in?buy=founding`)
or for a plan (`plan=team25`) finds the three questions under "Tell us about your team (optional)", closed, and
any answer given is kept.

Once you enter the emailed code, the page has one title, **Create your workspace**, whichever link you came
from: the words about the code and the sign-in are gone, since that step is done. Role and source sit one under
the other. **Use another account** goes back to the email step. **Start free trial** opens
[About your team](setup-guide.md#about-your-team), two questions on one screen that shape your setup plan.

The Founding link (`/sign-in?buy=founding`) is titled **Join Founding**. Under the title it repeats the offer,
"$99 every 3 months · up to 10 agents · 30-day money-back guarantee", and says what happens: you enter
your work email and the emailed code, give your first name, name your workspace, and pay. Like the trial page,
it tells someone who already has a workspace that the same form signs them in.

- **This email already started a trial.** Each mailbox gets one trial. The form then keeps only
  **Sign in to your workspace**, the main button, and **Use another account** (or **Choose a workspace**, when you
  came from your list of workspaces); or ask us for help.
- **Too many workspaces from this network.** At most 3 a day per network address. Try again tomorrow.
- **This name is not available.** Some names of well-known brands are reserved. Choose another
  name, or contact us if it is your own brand.
- **The name must be 2 to 60 characters.**
- **Use another account** signs the identity out so you can pick a different email.

On an instance without sign-up, an email that is not an agent is told to ask a workspace admin for
an invite link.

Self-hosted instances without cloud configuration behave exactly as before and do not load the cloud
sign-in code. One-time pairing and invite links remain available when cloud sign-in is enabled.

## For developers and AI agents

- A client that creates a workspace with `POST /api/v1/auth/cloud/signup` may leave out the three
  sign-up answers: `goal`, `role` and `source` are each optional.

# Changelog entries

One file per change a user can notice. colliedesk.com renders them at
[colliedesk.com/changelog](https://colliedesk.com/changelog), one page per entry at
`/changelog/<slug>`, and in the RSS feed `/changelog.xml`. Release notes for each version stay on the
[releases page](https://github.com/colliedesk/colliedesk/releases); breaking changes for self-hosting
stay in [CHANGELOG.md](../../CHANGELOG.md) too.

## File

`docs/changelog/YYYY-MM-DD-<slug>.md`. The date is the day (UTC) the change went live on Colliedesk Cloud: the merge day of its last pull request, since Cloud runs `main`. A security fix is dated the day its release was tagged (see Security fixes).
The slug is lowercase words and hyphens, unique across all entries, and becomes the URL.

```markdown
---
title: Rules route new conversations as they arrive
summary: Assign, tag, set priority and set status when a customer writes in, from rules an admin sets in Settings.
areas: [inbox]
docs: [../user/rules.md]
prs: [854]
---

Optional body: what to do, by when, what it does not do. Link the guides.
```

| Field | Required | What it holds |
|---|---|---|
| `title` | yes | The outcome, in sentence case, without a trailing period. Say what a person can do now, not what we built. |
| `summary` | yes | One sentence, ending with a period. It is the text in the list, the page description and the RSS item. |
| `areas` | yes | One or more of `inbox`, `channels`, `help-center`, `ai`, `agents`, `reports`, `setup`, `account`, `self-hosting`, `policies`. |
| `stage` | no | `ga`, `deprecated` or `breaking`. Leave it out for an ordinary change. Never call a change alpha or beta. |
| `docs` | no | Guides this change is about, as paths relative to this directory. Shown as related links. |
| `prs` | no | Pull requests of this repository that the entry covers. |
| `guid` | no | Only for entries that were already in the RSS feed, so readers do not get them twice. |

Every value fits on one line. Lists are written `[a, b]`.

## Writing

- One entry per change. A series of pull requests that ships one feature is one entry.
- Write for the person who runs a support team. No internal names, pull request jargon or numbers about
  the business.
- Say who gets it when it is not everyone (admins, Team plan, self-hosted servers).
- An entry describes what is live. Merged code that is not running on Colliedesk Cloud waits.

## Nothing falls through

[`not-listed.md`](not-listed.md) opens with the range it covers ("merged from 2026-11-09 to
YYYY-MM-DD", UTC days). Every pull request merged on `main` in that range is either in the `prs` of
an entry or a row of that file with the reason it has no entry. A weekly run writes the entries for
the pull requests merged since, moves the end date and opens one pull request for a maintainer to
review; while that pull request is open, the next run adds to it.

`.github/scripts/changelog-check.py check` (CI job `changelog-ledger` in `docs-site.yml`) fails on a
pull request missing from both, a pull request in both, an entry naming a pull request that never
merged, and numbers about the business. `changelog-check.py stale` fails when a pull request has
waited more than 8 days for an entry.

## Security fixes

An entry whose words describe a hole someone could use (the check lists the words) goes public only
once a release has the fix, so self-hosted servers can update before the hole is described. It ends
with the first release that contains every one of its pull requests:

```markdown
Self-hosted: fixed in v1.1.0.
```

Until a release has it, its pull requests stay in `not-listed.md` with a reason that starts
`held until release`, and a maintainer is asked to cut a release. Once a release tag contains such a
pull request the check fails until the row becomes an entry, dated the day the release was tagged.
`stale` fails when a fix has been held more than 14 days.

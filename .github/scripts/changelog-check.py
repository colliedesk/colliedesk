#!/usr/bin/env python3
"""Keeps docs/changelog whole: every pull request merged on main is in an entry or in not-listed.md, and
a security fix goes public only once a release has it. Reads merge commits ("Merge pull request #N"),
so it needs the full history of main (actions/checkout fetch-depth: 0). Format of the entries is the
site's job (docs-site.yml builds colliedesk.com against them).

  changelog-check.py check                 CI: ledger complete up to its date, entries sound
  changelog-check.py pending --until DATE  JSON of PRs merged after the ledger date up to DATE (UTC)
  changelog-check.py stale                 exit 1 when a PR waits more than 8 days for an entry, or a
                                           held security fix waits more than 14 days for a release
  changelog-check.py security-scan         entries whose words describe a security fix

The ledger date is the "merged from <start> to <through>" sentence at the top of not-listed.md. A row
whose reason starts with "held until release" is a security fix no release has yet: it counts as
covered until a release tag contains it, then it must become an entry. CHANGELOG_TODAY (YYYY-MM-DD)
sets the clock for tests.
"""
from __future__ import annotations

import datetime as dt
import json
import os
import re
import subprocess
import sys
from pathlib import Path

DIR = Path("docs/changelog")
STALE_DAYS = 8
HELD_DAYS = 14
MERGE = re.compile(r"^Merge pull request #(\d+) from ")
SPAN = re.compile(r"merged from (\d{4}-\d{2}-\d{2}) to (\d{4}-\d{2}-\d{2})")
ROW = re.compile(r"^\| \[#(\d+)\]\([^)]*\) \|.*\| ([^|]*) \|\s*$")
FIXED_IN = re.compile(r"^Self-hosted: fixed in (v\d+\.\d+\.\d+)\.?\s*$", re.M)
# Words that describe a hole an attacker could use. Tested against every entry: exactly the security
# fixes match (tests/changelog-check-test.py).
SECURITY = re.compile(
    r"\b(someone could|an attacker|attackers?|vulnerab\w*|exploit\w*|phishing|security (fix|issue|hole)|"
    r"can no longer steer|steer (ai|the ai)|prompt injection|injection|leak(ed|s|ing)?|bypass(ed|es|ing)?|"
    r"impersonat\w*|xss|csrf|cross-site|unauthori[sz]ed|without (the )?permission|another workspace)\b", re.I)
BUSINESS = re.compile(r"\b(MRR|ARR|Gate A|revenue)\b")


def git(*args: str) -> str:
    return subprocess.run(["git", *args], check=True, capture_output=True, text=True).stdout


def today() -> dt.date:
    fixed = os.environ.get("CHANGELOG_TODAY")
    return dt.date.fromisoformat(fixed) if fixed else dt.datetime.now(dt.timezone.utc).date()


def merged_prs() -> dict[int, dict]:
    """Pull requests merged on main: number → sha, UTC merge day, title."""
    out = {}
    for record in git("log", "--first-parent", "--merges", "--format=%H%x00%cI%x00%B%x1e", "HEAD").split("\x1e"):
        if not record.strip():
            continue
        sha, when, body = record.strip("\n").split("\x00", 2)
        lines = body.splitlines()
        m = MERGE.match(lines[0]) if lines else None
        if not m:
            continue
        day = dt.datetime.fromisoformat(when).astimezone(dt.timezone.utc).date()
        title = next((line.strip() for line in lines[1:] if line.strip()), "")
        out.setdefault(int(m.group(1)), {"sha": sha, "merged": day, "title": title})
    return out


def entries() -> dict[str, dict]:
    out = {}
    for path in sorted(DIR.glob("*.md")):
        if path.name in ("README.md", "not-listed.md"):
            continue
        text = path.read_text(encoding="utf-8")
        m = re.search(r"^prs:\s*\[([^\]]*)\]", text, re.M)
        prs = [int(n) for n in re.findall(r"\d+", m.group(1))] if m else []
        out[path.name] = {"text": text, "prs": prs}
    return out


def ledger() -> tuple[dt.date, dt.date, dict[int, str]]:
    path = DIR / "not-listed.md"
    if not path.exists():
        sys.exit(f"{path} is missing: it holds the ledger date and the pull requests with no entry")
    text = path.read_text(encoding="utf-8")
    span = SPAN.search(text)
    if not span:
        sys.exit(f'{path}: no "merged from YYYY-MM-DD to YYYY-MM-DD" sentence, so the covered range is unknown')
    rows = {int(m.group(1)): m.group(2).strip() for m in map(ROW.match, text.splitlines()) if m}
    return dt.date.fromisoformat(span.group(1)), dt.date.fromisoformat(span.group(2)), rows


def is_held(reason: str) -> bool:
    return reason.lower().startswith("held until release")


def release_with(sha: str) -> str | None:
    tags = git("tag", "--contains", sha, "--sort=v:refname", "--list", "v*").split()
    return tags[0] if tags else None


def contains(tag: str, sha: str) -> bool:
    return subprocess.run(["git", "merge-base", "--is-ancestor", sha, tag], capture_output=True).returncode == 0


def check() -> list[str]:
    errors = []
    start, through, rows = ledger()
    merged, found = merged_prs(), entries()
    in_entries = {n: name for name, e in found.items() for n in e["prs"]}
    for n, pr in sorted(merged.items()):
        if start <= pr["merged"] <= through and n not in in_entries and n not in rows:
            errors.append(f"#{n} ({pr['title']}, merged {pr['merged']}) is in no entry and not in not-listed.md: "
                          "write its entry or add a row saying why not")
    for n in sorted(set(in_entries) & set(rows)):
        errors.append(f"#{n} is both in {in_entries[n]} and in not-listed.md: keep one")
    for name, e in found.items():
        for n in e["prs"]:
            if n not in merged:
                errors.append(f"{name}: #{n} is not a pull request merged on main")
        if m := BUSINESS.search(e["text"]):
            errors.append(f"{name}: says {m.group(0)}; entries carry no numbers about the business (public repo)")
        if SECURITY.search(e["text"]):
            fixed = FIXED_IN.search(e["text"])
            if not fixed:
                errors.append(f"{name}: describes a security fix, so it goes public only once a release has it. "
                              "End it with 'Self-hosted: fixed in vX.Y.Z.' naming that release; until one exists, "
                              "hold its PRs in not-listed.md as 'held until release' and ask the owner to cut a release")
                continue
            tag = fixed.group(1)
            if not git("tag", "--list", tag).strip():
                errors.append(f"{name}: release {tag} does not exist")
                continue
            for n in e["prs"]:
                if n in merged and not contains(tag, merged[n]["sha"]):
                    errors.append(f"{name}: {tag} does not contain #{n}; name the first release that does")
    for n, reason in sorted(rows.items()):
        if is_held(reason) and n in merged and (tag := release_with(merged[n]["sha"])):
            errors.append(f"#{n} is in {tag} now: replace its 'held until release' row with its entry")
    return errors


def pending(until: dt.date) -> list[dict]:
    _, through, _ = ledger()
    out = []
    for n, pr in sorted(merged_prs().items(), key=lambda kv: (kv[1]["merged"], kv[0])):
        if through < pr["merged"] <= until:
            files = git("diff", "--name-only", f"{pr['sha']}^1", pr["sha"]).split()
            out.append({"number": n, "title": pr["title"], "merged": pr["merged"].isoformat(), "files": files})
    return out


def stale() -> list[str]:
    _, through, rows = ledger()
    merged, now = merged_prs(), today()
    errors = []
    waiting = sorted((pr["merged"], n) for n, pr in merged.items() if pr["merged"] > through)
    if waiting and (now - waiting[0][0]).days > STALE_DAYS:
        day, n = waiting[0]
        errors.append(f"#{n} ({merged[n]['title']}) merged {day} is live on Cloud and has waited "
                      f"{(now - day).days} days for a changelog entry (ledger covers up to {through}); "
                      f"{len(waiting)} PRs wait in all")
    for n, reason in sorted(rows.items()):
        if is_held(reason) and n in merged and not release_with(merged[n]["sha"]):
            days = (now - merged[n]["merged"]).days
            if days > HELD_DAYS:
                errors.append(f"#{n} is a security fix held {days} days for a release: ask the owner to cut a "
                              "release so self-hosted servers get it and its entry can go public")
    return errors


def main() -> int:
    cmd = sys.argv[1] if len(sys.argv) > 1 else "check"
    if cmd == "security-scan":
        print("\n".join(name for name, e in entries().items() if SECURITY.search(e["text"])))
        return 0
    if cmd == "pending":
        until = dt.date.fromisoformat(sys.argv[sys.argv.index("--until") + 1]) if "--until" in sys.argv else today()
        print(json.dumps(pending(until), indent=1))
        return 0
    if cmd not in ("check", "stale"):
        print(__doc__, file=sys.stderr)
        return 2
    errors = check() if cmd == "check" else stale()
    for e in errors:
        print(f"changelog-check: {e}", file=sys.stderr)
    if not errors:
        print(f"changelog-check: {cmd} ok")
    return 1 if errors else 0


if __name__ == "__main__":
    sys.exit(main())

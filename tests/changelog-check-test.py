#!/usr/bin/env python3
"""Nothing merged falls out of the changelog, and a security fix goes public only once a release has it
(.github/scripts/changelog-check.py). Runs the real script in throwaway git repositories whose pull
requests are merge commits like GitHub's, with the clock set through CHANGELOG_TODAY."""
import json
import os
import subprocess
import sys
import tempfile

ROOT = os.path.dirname(os.path.dirname(os.path.abspath(__file__)))
CHECK = os.path.join(ROOT, ".github", "scripts", "changelog-check.py")
failures = []


def git(repo, *args, date=None):
    env = dict(os.environ, GIT_AUTHOR_NAME="t", GIT_AUTHOR_EMAIL="t@example.com",
               GIT_COMMITTER_NAME="t", GIT_COMMITTER_EMAIL="t@example.com")
    if date:
        env["GIT_AUTHOR_DATE"] = env["GIT_COMMITTER_DATE"] = f"{date}T10:00:00Z"
    return subprocess.run(["git", "-C", repo, *args], check=True, capture_output=True, text=True, env=env).stdout


def write(repo, path, text):
    full = os.path.join(repo, path)
    os.makedirs(os.path.dirname(full), exist_ok=True)
    with open(full, "w", encoding="utf-8") as f:
        f.write(text)


def merge_pr(repo, number, title, date, path=None):
    """A pull request merged with GitHub's merge button: a branch commit, then a merge commit."""
    git(repo, "checkout", "-q", "-b", f"pr{number}", "main")
    write(repo, path or f"server/pr{number}.go", f"package x // {number}\n")
    git(repo, "add", "-A")
    git(repo, "commit", "-q", "-m", title, date=date)
    git(repo, "checkout", "-q", "main")
    git(repo, "merge", "-q", "--no-ff", f"pr{number}", "-m", f"Merge pull request #{number} from colliedesk/pr{number}\n\n{title}", date=date)


def entry(prs, title="Rules route new conversations", body="Rules run once.", extra=""):
    return (f"---\ntitle: {title}\nsummary: Assign and tag when a customer writes in.\nareas: [inbox]\n"
            f"prs: [{', '.join(map(str, prs))}]\n---\n\n{body}\n{extra}")


def ledger(rows, start="2026-11-09", through="2026-11-20"):
    head = f"# Not listed\n\nPull requests merged from {start} to {through} that have no changelog entry, and why.\n\n"
    table = "| PR | Title | Why not listed |\n|---|---|---|\n"
    return head + table + "".join(f"| [#{n}](https://github.com/colliedesk/colliedesk/pull/{n}) | t | {why} |\n" for n, why in rows)


def repo_with(files, prs, tags=()):
    tmp = tempfile.mkdtemp()
    git(tmp, "init", "-q", "-b", "main")
    write(tmp, "README.md", "x\n")
    git(tmp, "add", "-A")
    git(tmp, "commit", "-q", "-m", "start", date="2026-11-01")
    for number, title, date in prs:
        merge_pr(tmp, number, title, date)
        for tag, at in tags:
            if at == number:
                git(tmp, "tag", tag)
    for path, text in files.items():
        write(tmp, path, text)
    git(tmp, "add", "-A")
    git(tmp, "commit", "-q", "-m", "changelog", date="2026-11-25")
    return tmp


def run(repo, *args, today="2026-11-25"):
    env = dict(os.environ, CHANGELOG_TODAY=today)
    return subprocess.run([sys.executable, "-I", CHECK, *args], cwd=repo, env=env, capture_output=True, text=True)


def expect(name, result, ok, text=""):
    out = result.stdout + result.stderr
    if (result.returncode == 0) != ok or text not in out:
        failures.append(f"{name}: exit {result.returncode}, wanted {'0' if ok else 'non-zero'} with {text!r}\n{out}")


PRS = [(10, "Rules on arrival", "2026-11-10"), (11, "CI: cache", "2026-11-12"), (12, "Faster list", "2026-11-22")]
GOOD = {
    "docs/changelog/2026-11-10-rules.md": entry([10]),
    "docs/changelog/not-listed.md": ledger([(11, "CI")]),
}

expect("every PR up to the ledger date is in an entry or the ledger", run(repo_with(GOOD, PRS), "check"), True)

missing = dict(GOOD, **{"docs/changelog/not-listed.md": ledger([])})
expect("a merged PR in neither fails and is named", run(repo_with(missing, PRS), "check"), False, "#11")

typo = dict(GOOD, **{"docs/changelog/2026-11-10-rules.md": entry([10, 99])})
expect("an entry naming a PR that never merged fails", run(repo_with(typo, PRS), "check"), False, "#99")

internal = dict(GOOD, **{"docs/changelog/2026-11-10-rules.md": entry([10], body="Our MRR grew.")})
expect("business numbers in an entry fail", run(repo_with(internal, PRS), "check"), False, "MRR")

SEC = "Someone could have named an app after a known AI app and sent you its sign-in link."
unreleased = dict(GOOD, **{"docs/changelog/2026-11-10-rules.md": entry([10], body=SEC)})
expect("a security entry without its release fails", run(repo_with(unreleased, PRS), "check"), False, "Self-hosted: fixed in")

released = dict(GOOD, **{"docs/changelog/2026-11-10-rules.md": entry([10], body=SEC, extra="\nSelf-hosted: fixed in v1.1.0.\n")})
expect("a security entry whose release has the fix passes",
       run(repo_with(released, PRS, tags=[("v1.1.0", 11)]), "check"), True)
too_early = {
    "docs/changelog/2026-11-12-fix.md": entry([11], body=SEC, extra="\nSelf-hosted: fixed in v1.0.0.\n"),
    "docs/changelog/not-listed.md": ledger([(10, "docs only")]),
}
expect("a security entry whose release lacks the fix fails",
       run(repo_with(too_early, PRS, tags=[("v1.0.0", 10)]), "check"), False, "v1.0.0 does not contain #11")

held = dict(GOOD, **{"docs/changelog/not-listed.md": ledger([(11, "held until release: security fix")])})
expect("a held security fix no release has yet counts as covered", run(repo_with(held, PRS), "check"), True)
expect("a held fix that a release now has must become an entry",
       run(repo_with(held, PRS, tags=[("v1.1.0", 12)]), "check"), False, "#11 is in v1.1.0")

expect("a PR merged 3 days ago without an entry is not stale yet", run(repo_with(GOOD, PRS), "stale", today="2026-11-25"), True)
expect("a PR merged more than 8 days ago without an entry is stale",
       run(repo_with(GOOD, PRS), "stale", today="2026-12-01"), False, "#12")
expect("a fix held more than 14 days asks for a release",
       run(repo_with(held, PRS), "stale", today="2026-11-27"), False, "release")

pending = run(repo_with(GOOD, PRS + [(13, "Later", "2026-11-24")]), "pending", "--until", "2026-11-23")
try:
    got = [(p["number"], p["title"], p["merged"], p["files"]) for p in json.loads(pending.stdout)]
    if got != [(12, "Faster list", "2026-11-22", ["server/pr12.go"])]:
        failures.append(f"pending lists PRs after the ledger date up to --until: got {got}")
except ValueError:
    failures.append(f"pending prints JSON: {pending.stdout}{pending.stderr}")

# On the real entries the security wording rule flags exactly the two fixes that need it.
scan = subprocess.run([sys.executable, "-I", CHECK, "security-scan"], cwd=ROOT, capture_output=True, text=True)
want = ["2026-11-11-ai-app-sign-in-warns-and-checks-redirects.md", "2026-11-16-customer-text-cannot-steer-ai.md"]
if scan.stdout.split() != want:
    failures.append(f"security-scan on docs/changelog: got {scan.stdout.split()} {scan.stderr}, want {want}")

if failures:
    print("\n\n".join(failures))
    sys.exit(1)
print("changelog-check: all cases pass")

#!/usr/bin/env python3
"""This repository is public, so business metrics, internal sales goals and the names of the team's
customers stay out of it: tracked files, pull request text and commit messages
(.github/scripts/private-terms-check.py). Runs the real script in throwaway git repositories. The
metric words are built from pieces so this file does not match; the customer names here are invented."""
import os
import subprocess
import sys
import tempfile

ROOT = os.path.dirname(os.path.dirname(os.path.abspath(__file__)))
CHECK = os.path.join(ROOT, ".github", "scripts", "private-terms-check.py")
monthly, annual, goal = "M" "RR", "A" "RR", "Gate" " A"
NAMES = "Acme Phở\nNorthwind Tea\n"
failures = []


def git(repo, *args):
    env = dict(os.environ, GIT_AUTHOR_NAME="t", GIT_AUTHOR_EMAIL="t@example.com",
               GIT_COMMITTER_NAME="t", GIT_COMMITTER_EMAIL="t@example.com")
    subprocess.run(["git", "-C", repo, *args], check=True, capture_output=True, env=env)


def run(files, *texts, names="", required=False):
    """Commits files (path → str or bytes) to a new repository and runs the check inside it, with the
    customer names and texts (label, text) given."""
    with tempfile.TemporaryDirectory() as repo:
        git(repo, "init", "-q")
        for path, content in files.items():
            full = os.path.join(repo, path)
            os.makedirs(os.path.dirname(full), exist_ok=True)
            with open(full, "wb") as f:
                f.write(content if isinstance(content, bytes) else content.encode())
        git(repo, "add", "-A")
        git(repo, "commit", "-q", "--allow-empty", "-m", "fixture")
        args = []
        for label, text in texts:
            path = os.path.join(repo, ".git", label)
            with open(path, "w", encoding="utf-8") as f:
                f.write(text)
            args += ["--text", path]
        env = {k: v for k, v in os.environ.items() if not k.startswith("PRIVATE_NAMES")}
        env.update(PRIVATE_NAMES=names, PRIVATE_NAMES_REQUIRED="true" if required else "false")
        return subprocess.run([sys.executable, "-I", CHECK, *args], cwd=repo, capture_output=True, text=True, env=env)


def expect(name, result, ok, needle=None, absent=()):
    out = result.stdout + result.stderr
    wrong = [a for a in absent if a.lower() in out.lower()]
    if (result.returncode == 0) != ok or (needle and needle not in out) or wrong:
        failures.append(f"{name}: exit {result.returncode}{' printed ' + str(wrong) if wrong else ''}\n{out}")


CLEAN = {"README.md": "Colliedesk is a help desk.\n"}
expect("a clean tree passes", run(CLEAN), True)
expect("a metric in a doc fails with its file and line",
       run(dict(CLEAN, **{"docs/goal.md": f"# Goal\n\nOur {monthly} grew.\n"})), False, "docs/goal.md:3")
expect("an internal sales goal in a code comment fails",
       run(dict(CLEAN, **{"server/x.go": f"package x // reach {goal} first\n"})), False, "server/x.go:1")
expect("ordinary words that contain the letters pass",
       run(dict(CLEAN, **{"web/a.ts": "const arr = [];\nconst ARRAY = 1;\n// gate a PR on CI\n// Gate API calls\n"})), True)
expect("the changelog check names the words it refuses",
       run(dict(CLEAN, **{".github/scripts/changelog-check.py": f'BUSINESS = r"({monthly}|{annual})"\n',
                          "tests/changelog-check-test.py": f'body="Our {monthly} grew."\n'})), True)
expect("binary files are not read", run(dict(CLEAN, **{"web/logo.png": b"\x89PNG\x00" + monthly.encode()})), True)
expect("pull request text fails with its label",
       run(CLEAN, ("pr-body.md", f"## What\n\nThis lifts {annual}.\n")), False, "pr-body.md:3")
expect("clean pull request text passes", run(CLEAN, ("pr-body.md", "## What\n\nFaster inbox.\n")), True)

# Customer names: matched without case or Vietnamese marks, also written as one word (a domain or a
# slug), and reported by their number in the list, never by the name itself.
expect("a customer name in a fixture fails by number, without printing the name",
       run(dict(CLEAN, **{"web/a.test.tsx": "const channel = { name: 'Acme Phở OA' };\n"}), names=NAMES),
       False, "web/a.test.tsx:1: customer name #1", absent=("Acme", "Phở", "pho"))
expect("a customer name without its marks or capitals fails",
       run(dict(CLEAN, **{"docs/x.md": "Moved from acme pho last week.\n"}), names=NAMES), False, "customer name #1")
expect("a customer name as one word in an address fails",
       run(dict(CLEAN, **{"server/x_test.go": 'email := "paul@northwindtea.example"\n'}), names=NAMES), False, "customer name #2")
expect("a longer word that starts with a customer name passes",
       run(dict(CLEAN, **{"docs/x.md": "Northwind Teacups and Acme Phoenix.\n"}), names=NAMES), True)
expect("a customer name in pull request text fails",
       run(CLEAN, ("pr-body.md", "Asked by Northwind Tea.\n"), names=NAMES), False, "pr-body.md:1: customer name #2")
expect("a missing list fails where the list is required", run(CLEAN, required=True), False, "PRIVATE_NAMES")
expect("a missing list passes where it cannot be read (a fork's pull request)", run(CLEAN), True)

if failures:
    print("\n\n".join(failures))
    sys.exit(1)
print("private-terms-check: all cases pass")

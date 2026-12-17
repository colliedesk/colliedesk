#!/usr/bin/env python3
"""This repository is public, so business metrics and internal sales goals stay out of it: tracked
files, pull request text and commit messages (.github/scripts/business-terms-check.py). Runs the real
script in throwaway git repositories. The terms are built from pieces so this file does not match."""
import os
import subprocess
import sys
import tempfile

ROOT = os.path.dirname(os.path.dirname(os.path.abspath(__file__)))
CHECK = os.path.join(ROOT, ".github", "scripts", "business-terms-check.py")
monthly, annual, goal = "M" "RR", "A" "RR", "Gate" " A"
failures = []


def git(repo, *args):
    env = dict(os.environ, GIT_AUTHOR_NAME="t", GIT_AUTHOR_EMAIL="t@example.com",
               GIT_COMMITTER_NAME="t", GIT_COMMITTER_EMAIL="t@example.com")
    subprocess.run(["git", "-C", repo, *args], check=True, capture_output=True, env=env)


def run(files, *args):
    """Commits files (path → str or bytes) to a new repository and runs the check inside it."""
    with tempfile.TemporaryDirectory() as repo:
        git(repo, "init", "-q")
        for path, content in files.items():
            full = os.path.join(repo, path)
            os.makedirs(os.path.dirname(full), exist_ok=True)
            with open(full, "wb") as f:
                f.write(content if isinstance(content, bytes) else content.encode())
        git(repo, "add", "-A")
        git(repo, "commit", "-q", "--allow-empty", "-m", "fixture")
        texts = []
        for label, text in args:
            path = os.path.join(repo, ".git", label)
            with open(path, "w", encoding="utf-8") as f:
                f.write(text)
            texts += ["--text", path]
        return subprocess.run([sys.executable, "-I", CHECK, *texts], cwd=repo, capture_output=True, text=True)


def expect(name, result, ok, needle=None):
    out = result.stdout + result.stderr
    if (result.returncode == 0) != ok or (needle and needle not in out):
        failures.append(f"{name}: exit {result.returncode}\n{out}")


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

if failures:
    print("\n\n".join(failures))
    sys.exit(1)
print("business-terms-check: all cases pass")

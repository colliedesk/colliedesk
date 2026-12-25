#!/usr/bin/env python3
"""An agent journey's budget is never raised or dropped (.github/scripts/agent-journey-budget-check.py).
Runs the real script in throwaway git repositories."""
import os
import subprocess
import sys
import tempfile

ROOT = os.path.dirname(os.path.dirname(os.path.abspath(__file__)))
CHECK = os.path.join(ROOT, ".github", "scripts", "agent-journey-budget-check.py")
FILE = "server/internal/mcpserver/testdata/agent-journeys.json"
BASE = '{"triage": 3, "answer": 5}'
failures = []


def git(repo, *args):
    subprocess.run(["git", "-C", repo, *args], check=True, capture_output=True)


def write(repo, text):
    full = os.path.join(repo, FILE)
    os.makedirs(os.path.dirname(full), exist_ok=True)
    with open(full, "w", encoding="utf-8") as f:
        f.write(text)


def case(name, base, head, want_ok, want, rev="HEAD"):
    """base and head are the file's text in the base commit and the working tree; None: no file."""
    with tempfile.TemporaryDirectory() as repo:
        git(repo, "init", "-q")
        git(repo, "config", "user.email", "test@example.com")
        git(repo, "config", "user.name", "test")
        with open(os.path.join(repo, "README.md"), "w", encoding="utf-8") as f:
            f.write("base\n")
        if base is not None:
            write(repo, base)
        git(repo, "add", "-A")
        git(repo, "commit", "-q", "-m", "base")
        if head is None:
            os.remove(os.path.join(repo, FILE))
        else:
            write(repo, head)
        out = subprocess.run([sys.executable, "-I", CHECK, rev], cwd=repo, capture_output=True, text=True)
        text = out.stdout + out.stderr
        if (out.returncode == 0) != want_ok or want not in text:
            failures.append(f"{name}: exit {out.returncode}, output:\n{text}")


case("unchanged", BASE, BASE, True, "none raised or dropped")
case("raised", BASE, '{"triage": 4, "answer": 5}', False, "budget raised from 3 to 4")
case("lowered", BASE, '{"triage": 2, "answer": 5}', True, "lowered from 3 to 2")
case("journey dropped", BASE, '{"triage": 3}', False, "'answer' is gone")
case("journey renamed", BASE, '{"triage": 3, "reply": 5}', False, "'answer' is gone")
case("journey added", BASE, '{"triage": 3, "answer": 5, "report": 2}', True, "'report': new")
case("file removed", BASE, None, False, "cannot be read")
case("base without the file", None, '{"triage": 3}', True, "nothing to compare")
case("base not a commit", BASE, BASE, False, "is not a commit", "origin/mian")
case("base sha unknown", BASE, BASE, False, "is not a commit", "0123456789abcdef0123456789abcdef01234567")
case("not JSON", BASE, '{"triage": 3,', False, "not JSON")
case("not an object", BASE, '[3, 5]', False, "want an object")
case("empty object", BASE, '{}', False, "want an object")
case("budget 0", BASE, '{"triage": 0, "answer": 5}', False, "1 or more")
case("negative budget", BASE, '{"triage": -1, "answer": 5}', False, "1 or more")
case("budget as text", BASE, '{"triage": "3", "answer": 5}', False, "whole number")
case("fractional budget", BASE, '{"triage": 2.5, "answer": 5}', False, "whole number")
case("budget true", BASE, '{"triage": true, "answer": 5}', False, "whole number")

if failures:
    print("\n\n".join(failures))
    sys.exit(1)
print("agent journey budget check: all cases pass")

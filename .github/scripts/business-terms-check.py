#!/usr/bin/env python3
"""Fails when business metrics or internal sales goals reach this public repository. Everything here
is read by strangers (AGENTS.md, "Open at the core"); revenue figures and sales targets live in the
team's private tracker, not in code, docs, pull request text or commit messages.

  business-terms-check.py                 every tracked text file of the working tree
  business-terms-check.py --text FILE...  only these files (pull request title and body, commit
                                          messages), reported by file name

The terms are case-sensitive whole words, so identifiers such as `arr` or `ARRAY` pass. The
changelog check names the same words in its own pattern and test, so those two files are skipped.
The terms are built from pieces so this file does not match itself.
"""
import os
import re
import subprocess
import sys

TERMS = re.compile(r"\b(" + "|".join(["M" "RR", "A" "RR", "Gate" " A"]) + r")\b")
SKIP = {".github/scripts/changelog-check.py", "tests/changelog-check-test.py"}


def tracked():
    out = subprocess.run(["git", "ls-files", "-z"], check=True, capture_output=True).stdout
    return [p for p in out.decode().split("\0") if p and p not in SKIP]


def hits(path, label):
    try:
        with open(path, "rb") as f:
            data = f.read()
    except (FileNotFoundError, IsADirectoryError):
        return []
    if b"\0" in data:
        return []
    text = data.decode("utf-8", errors="replace")
    return [f"{label}:{n}: {m.group(1)}" for n, line in enumerate(text.splitlines(), 1) for m in TERMS.finditer(line)]


def main(argv):
    if "--text" in argv:
        paths = [argv[i + 1] for i, a in enumerate(argv) if a == "--text"]
        found = [h for p in paths for h in hits(p, os.path.basename(p))]
    else:
        found = [h for p in tracked() for h in hits(p, p)]
    if not found:
        print("business-terms-check: OK")
        return 0
    print("\n".join(found))
    print("This repository is public: keep revenue figures and internal sales goals out of it.", file=sys.stderr)
    return 1


if __name__ == "__main__":
    sys.exit(main(sys.argv[1:]))

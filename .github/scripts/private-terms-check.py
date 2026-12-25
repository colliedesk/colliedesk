#!/usr/bin/env python3
"""Fails when business metrics, internal sales goals or the names of the team's customers reach this
public repository. Everything here is read by strangers (AGENTS.md, "Open at the core"); revenue
figures, sales targets and who the customers are live in the team's private tracker, not in code,
docs, pull request text or commit messages.

  private-terms-check.py                 every tracked text file of the working tree
  private-terms-check.py --text FILE...  only these files (pull request title and body, commit
                                         messages), reported by file name

Metric words are case-sensitive whole words, so identifiers such as `arr` or `ARRAY` pass. The
changelog check names the same words in its own pattern and test, so those two files are skipped.
The words are built from pieces so this file does not match itself.

Customer names come from the PRIVATE_NAMES secret, one per line, because a list in this repository
would publish them. A name matches without case or Vietnamese marks, and also written as one word (a
domain or a slug). A hit is reported by the name's line number in the secret, never by the name.
PRIVATE_NAMES_REQUIRED=true fails when the list is empty; a pull request from a fork cannot read
secrets, so CI sets it to false there.
"""
import os
import re
import subprocess
import sys
import unicodedata

TERMS = re.compile(r"\b(" + "|".join(["M" "RR", "A" "RR", "Gate" " A"]) + r")\b")
SKIP = {".github/scripts/changelog-check.py", "tests/changelog-check-test.py"}


def fold(text):
    """Lower case without Vietnamese marks: "Đà Lạt" and "da lat" read the same."""
    text = text.replace("đ", "d").replace("Đ", "D")
    return "".join(c for c in unicodedata.normalize("NFD", text) if not unicodedata.combining(c)).lower()


def name_patterns(raw):
    patterns = []
    for name in (line.strip() for line in raw.splitlines()):
        if not name:
            continue
        words = fold(name).split()
        forms = {r"\s+".join(map(re.escape, words)), re.escape("".join(words))}
        patterns.append(re.compile(r"(?<![a-z0-9])(?:" + "|".join(sorted(forms)) + r")(?![a-z0-9])"))
    return patterns


def tracked():
    out = subprocess.run(["git", "ls-files", "-z"], check=True, capture_output=True).stdout
    return [p for p in out.decode().split("\0") if p and p not in SKIP]


def hits(path, label, names):
    try:
        with open(path, "rb") as f:
            data = f.read()
    except (FileNotFoundError, IsADirectoryError):
        return []
    if b"\0" in data:
        return []
    found = []
    for n, line in enumerate(data.decode("utf-8", errors="replace").splitlines(), 1):
        found += [f"{label}:{n}: {m.group(1)}" for m in TERMS.finditer(line)]
        folded = fold(line)
        found += [f"{label}:{n}: customer name #{i}" for i, p in enumerate(names, 1) if p.search(folded)]
    return found


def main(argv):
    raw = os.environ.get("PRIVATE_NAMES", "")
    if not raw.strip() and os.environ.get("PRIVATE_NAMES_REQUIRED") == "true":
        print("PRIVATE_NAMES is empty: set the repository secret to the customer names, one per line.", file=sys.stderr)
        return 1
    names = name_patterns(raw)
    if "--text" in argv:
        paths = [argv[i + 1] for i, a in enumerate(argv) if a == "--text"]
        found = [h for p in paths for h in hits(p, os.path.basename(p), names)]
    else:
        found = [h for p in tracked() for h in hits(p, p, names)]
    if not found:
        print(f"private-terms-check: OK ({len(names)} customer names)")
        return 0
    print("\n".join(found))
    print("This repository is public: keep revenue figures, internal sales goals and customer names out of it.",
          file=sys.stderr)
    return 1


if __name__ == "__main__":
    sys.exit(main(sys.argv[1:]))

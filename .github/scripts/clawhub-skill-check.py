#!/usr/bin/env python3
"""A ClawHub skill folder (clawhub/<name>/) is ready to publish.

ClawHub (the OpenClaw skill registry) reads SKILL.md: YAML frontmatter with `name` and
`description`, optional `metadata.openclaw`, then Markdown. Every skill there is MIT-0, so the
file carries no other license. The Colliedesk skill only talks to a remote MCP server, so it
declares no environment variables and no programs to install. Links to colliedesk.com carry
utm_source=clawhub, so visits from the listing can be told apart.

Usage: clawhub-skill-check.py <skill folder>. Exit 1 lists every problem and how to fix it.
Standard library only: CI runs it with `python3 -I`.
"""
import os
import re
import sys
from urllib.parse import parse_qs, urlsplit

NAME = re.compile(r"^[a-z0-9-]{1,64}$")
DESCRIPTION_MAX = 300  # ClawHub search shows the description; keep it to a few short sentences.
SITE_HOSTS = {"colliedesk.com", "www.colliedesk.com"}
LINK = re.compile(r"https?://[^\s)>\]\"'`]+")
LICENSE_ID = re.compile(r"\b(?:A?GPL|LGPL|MIT|Apache|BSD|MPL|EPL|Unlicense)[\w.\-]*")
FORBIDDEN_METADATA = ("requires", "primaryEnv", "envVars", "install")


def scalar(raw):
    """A plain YAML scalar value; returns (value, problem)."""
    value = raw.strip()
    if len(value) >= 2 and value[0] == value[-1] and value[0] in "\"'":
        return value[1:-1], None
    if ": " in value or value.endswith(":") or " #" in value:
        return value, "has ': ' or ' #' in an unquoted value, which YAML rejects or cuts; quote it"
    return value, None


def check(folder):
    problems = []
    path = next((os.path.join(folder, n) for n in ("SKILL.md", "skill.md")
                 if os.path.isfile(os.path.join(folder, n))), None)
    if path is None:
        return [f"{folder}: no SKILL.md"]
    with open(path, encoding="utf-8") as f:
        text = f.read()

    lines = text.split("\n")
    if not lines or lines[0].strip() != "---" or "---" not in [l.strip() for l in lines[1:]]:
        return [f"{path}: starts without YAML frontmatter between --- lines"]
    end = 1 + [l.strip() for l in lines[1:]].index("---")
    front = lines[1:end]

    top = {}
    for line in front:
        if not line.strip() or line.lstrip().startswith("#"):
            continue
        indented = line[0] in " \t"
        key, sep, raw = line.strip().partition(":")
        if not sep:
            continue
        if not indented:
            value, problem = scalar(raw)
            top[key] = value
            if problem:
                problems.append(f"{path}: frontmatter `{key}` {problem}")
        elif key.lstrip("- ") in FORBIDDEN_METADATA:
            problems.append(f"{path}: metadata declares `{key.lstrip('- ')}`; this skill runs nothing "
                            "locally, so it needs no environment variable or program. Remove it.")

    folder_name = os.path.basename(os.path.normpath(folder))
    name = top.get("name", "")
    if not NAME.match(name):
        problems.append(f"{path}: name `{name}` must match ^[a-z0-9-]{{1,64}}$")
    if name != folder_name:
        problems.append(f"{path}: name `{name}` must equal the folder name `{folder_name}`")

    description = top.get("description", "")
    if not description:
        problems.append(f"{path}: description is missing; ClawHub shows it in search")
    elif len(description) > DESCRIPTION_MAX:
        problems.append(f"{path}: description has {len(description)} characters; keep it to "
                        f"{DESCRIPTION_MAX} or fewer")

    if top.get("license", "MIT-0") != "MIT-0":
        problems.append(f"{path}: license `{top['license']}`; every ClawHub skill is MIT-0, "
                        "so write `license: MIT-0` or leave the line out")
    for found in sorted(set(LICENSE_ID.findall("\n".join(lines[end + 1:])))):
        if found != "MIT-0":
            problems.append(f"{path}: names the license `{found}`; every ClawHub skill is MIT-0 "
                            "and may carry no other license terms")

    for url in LINK.findall(text):
        url = url.rstrip(".,;:")
        parts = urlsplit(url)
        if parts.hostname in SITE_HOSTS and parse_qs(parts.query).get("utm_source") != ["clawhub"]:
            problems.append(f"{path}: {url} needs ?utm_source=clawhub&utm_medium=skill")
    return problems


def main():
    if len(sys.argv) != 2:
        print("usage: clawhub-skill-check.py <skill folder>", file=sys.stderr)
        return 2
    problems = check(sys.argv[1])
    if problems:
        print("\n".join(problems))
        return 1
    print(f"clawhub skill check: {sys.argv[1]} ok")
    return 0


if __name__ == "__main__":
    sys.exit(main())

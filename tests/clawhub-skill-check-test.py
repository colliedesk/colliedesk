#!/usr/bin/env python3
"""The ClawHub listing (clawhub/<name>/SKILL.md) passes .github/scripts/clawhub-skill-check.py.
Runs the real script on throwaway skill folders, one rule broken in each, and on clawhub/colliedesk."""
import os
import subprocess
import sys
import tempfile

ROOT = os.path.dirname(os.path.dirname(os.path.abspath(__file__)))
CHECK = os.path.join(ROOT, ".github", "scripts", "clawhub-skill-check.py")
REAL = os.path.join(ROOT, "clawhub", "colliedesk")
failures = []

GOOD_BODY = """
# Demo

Read [the inbox guide](https://colliedesk.com/docs/inbox.md?utm_source=clawhub&utm_medium=skill).
Connect to `https://app.colliedesk.com/mcp`, or your own `https://<your-server>/mcp`.
"""


def skill(name="demo", description="Work a Colliedesk support inbox. Needs the Colliedesk MCP server.",
          extra="", body=GOOD_BODY, metadata=None):
    if metadata is None:
        metadata = ("metadata:\n  openclaw:\n    emoji: \"🐕\"\n"
                    "    homepage: https://colliedesk.com/?utm_source=clawhub&utm_medium=skill\n")
    front = f"---\nname: {name}\ndescription: {description}\n{extra}{metadata}---\n"
    return front + body


def run(folder):
    out = subprocess.run([sys.executable, "-I", CHECK, folder], capture_output=True, text=True)
    return out.returncode, out.stdout + out.stderr


def case(label, text, want_ok, want="", folder="demo"):
    with tempfile.TemporaryDirectory() as tmp:
        path = os.path.join(tmp, folder)
        os.makedirs(path)
        if text is not None:
            with open(os.path.join(path, "SKILL.md"), "w", encoding="utf-8") as f:
                f.write(text)
        code, output = run(path)
    if (code == 0) != want_ok or want not in output:
        failures.append(f"{label}: exit {code}, output:\n{output}")


case("good skill", skill(), True, "ok")
case("license MIT-0 is allowed", skill(extra="license: MIT-0\n"), True, "ok")
case("no SKILL.md", None, False, "SKILL.md")
case("name differs from folder", skill(name="other"), False, "folder name")
case("name with capitals", skill(name="Demo"), False, "^[a-z0-9-]{1,64}$", folder="Demo")
case("no description", skill(description=""), False, "description")
case("description too long", skill(description="x" * 301), False, "300")
case("unquoted colon in description", skill(description="Work the inbox: triage and drafts."),
     False, "quote")
case("quoted colon in description", skill(description='"Work the inbox: triage and drafts."'), True, "ok")
case("AGPL license line", skill(extra="license: AGPL-3.0-only\n"), False, "MIT-0")
case("MIT license line", skill(extra="license: MIT\n"), False, "MIT-0")
case("license named in the body", skill(body=GOOD_BODY + "\nLicense: AGPL-3.0-only.\n"), False, "MIT-0")
case("requires env", skill(metadata="metadata:\n  openclaw:\n    requires:\n      env:\n        - COLLIEDESK_TOKEN\n"),
     False, "requires")
case("requires bins", skill(metadata="metadata:\n  openclaw:\n    requires:\n      bins:\n        - curl\n"),
     False, "requires")
case("primaryEnv", skill(metadata="metadata:\n  openclaw:\n    primaryEnv: COLLIEDESK_TOKEN\n"),
     False, "primaryEnv")
case("docs link without utm", skill(body=GOOD_BODY + "\n[Tags](https://colliedesk.com/docs/tags.md)\n"),
     False, "https://colliedesk.com/docs/tags.md")
case("www link without utm", skill(body=GOOD_BODY + "\nhttps://www.colliedesk.com/pricing\n"),
     False, "utm_source=clawhub")
case("utm from another source", skill(body=GOOD_BODY + "\nhttps://colliedesk.com/?utm_source=github\n"),
     False, "utm_source=clawhub")
case("homepage without utm", skill(metadata="metadata:\n  openclaw:\n    homepage: https://colliedesk.com\n"),
     False, "https://colliedesk.com")
case("app and self-hosted addresses need no utm",
     skill(body="https://app.colliedesk.com/mcp and https://desk.example.com/mcp\n"), True, "ok")

code, output = run(REAL)
if code != 0:
    failures.append(f"clawhub/colliedesk: exit {code}, output:\n{output}")

if failures:
    print("\n\n".join(failures))
    sys.exit(1)
print("clawhub skill check: all cases pass")

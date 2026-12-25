#!/usr/bin/env python3
"""Refuse a PR that raises or drops an agent journey's budget of MCP tool calls.

TestAgentJourneys (server/internal/mcpserver/agent_journeys_test.go) makes each journey use exactly its
budget, read from one file. A budget is only ever lowered, when a new tool or field saves a call; this
compares the file in the working tree with the base commit. It fails when a budget is higher than the
base's, when a journey of the base is gone or renamed, when the file is gone, and when the file is not
an object of journey names to positive whole numbers, or BASE is not a commit here. A base commit
without the file passes. There is no label to get past it.

Usage: agent-journey-budget-check.py BASE
"""
import json
import pathlib
import subprocess
import sys

FILE = 'server/internal/mcpserver/testdata/agent-journeys.json'


def parse(text, where):
    """The budgets in text, or an error message saying what is wrong with them."""
    try:
        data = json.loads(text)
    except ValueError as error:
        return None, f'{where}: not JSON ({error})'
    if not isinstance(data, dict) or not data:
        return None, f'{where}: want an object of journey names to budgets'
    for name, budget in data.items():
        # bool is an int in Python; true is not a budget.
        if not isinstance(budget, int) or isinstance(budget, bool) or budget < 1:
            return None, f'{where}: the budget of {name!r} is {budget!r}, want a whole number of calls, 1 or more'
    return data, None


def main():
    if len(sys.argv) != 2:
        print(__doc__, file=sys.stderr)
        return 2
    base = sys.argv[1]
    known = subprocess.run(['git', 'rev-parse', '--verify', '--quiet', f'{base}^{{commit}}'], capture_output=True, text=True)
    if known.returncode != 0:
        print(f'{base} is not a commit here: fetch it first. Nothing was compared.', file=sys.stderr)
        return 1
    shown = subprocess.run(['git', 'show', f'{base}:{FILE}'], capture_output=True, text=True)
    if shown.returncode != 0:
        print(f'{FILE} is not in {base}: nothing to compare')
        return 0
    before, error = parse(shown.stdout, f'{FILE} in {base}')
    if error:
        print(f'{error}; comparing against no budgets')
        before = {}
    try:
        text = pathlib.Path(FILE).read_text(encoding='utf-8')
    except OSError as error:
        print(f'{FILE} cannot be read ({error}). The agent journeys and their budgets stay.', file=sys.stderr)
        return 1
    after, error = parse(text, FILE)
    if error:
        print(error, file=sys.stderr)
        return 1
    problems = []
    for name, old in sorted(before.items()):
        if name not in after:
            problems.append(f'journey {name!r} is gone (budget {old} in {base}): a journey is never dropped or renamed')
        elif after[name] > old:
            problems.append(f'journey {name!r}: budget raised from {old} to {after[name]}')
        elif after[name] < old:
            print(f'journey {name!r}: budget lowered from {old} to {after[name]}')
    for name in sorted(set(after) - set(before)):
        print(f'journey {name!r}: new, budget {after[name]}')
    if problems:
        print('\n'.join(problems), file=sys.stderr)
        print('A budget of tool calls is never raised. Make the tools answer the journey in fewer calls '
              'instead (docs/internals/journeys.md, "Agent journeys").', file=sys.stderr)
        return 1
    print(f'agent journey budgets: none raised or dropped ({len(after)} journeys)')
    return 0


if __name__ == '__main__':
    sys.exit(main())

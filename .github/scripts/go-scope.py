#!/usr/bin/env python3
"""Which changes cannot reach the Go test shards, and the proof that they cannot.

  go-scope.py changed          untouched=true when the checked-out pull request merge changes only files below
  go-scope.py hide | show      make those files unreadable, and readable again
  go-scope.py without-readers  copy a go-test-run.py --list from stdin without the listed readers
  go-scope.py run-readers      run the listed readers; each must pass, a skip fails

A pull request that changes only such files skips the Go shards. The shards run with the files hidden,
so a Go test that starts to read one fails there until it is added to READERS. The readers run for every
pull request in a job of their own. Any doubt (no merge commit, an empty change) runs the shards, and so
does docs/user: the server embeds it.
"""
import os
import pathlib
import re
import subprocess
import sys

FOLDERS = ('web/', 'docs/internals/', 'docs/changelog/', 'docs/self-host/')
FILES = ('docs/feature-spec.md', 'docs/general-availability.md')
READERS = '.github/go-tests-reading-web-or-docs.txt'


def git(*args):
    return subprocess.run(['git', *args], check=True, stdout=subprocess.PIPE, text=True).stdout


def out_of_reach(path):
    if path.endswith('.go'):
        return False
    return path.startswith(FOLDERS) or path in FILES or ('/' not in path and path.endswith('.md'))


def changed():
    """Prints whether the merge commit brings only files out of reach. A moved file counts at both paths."""
    parents = git('rev-list', '--parents', '-n', '1', 'HEAD').split()[1:]
    files = []
    if len(parents) == 2:
        files = [f for f in git('diff', '--name-only', '--no-renames', '-z', 'HEAD^1', 'HEAD').split('\0') if f]
    reached = [f for f in files if not out_of_reach(f)]
    print(f'untouched={"true" if files and not reached else "false"}')
    print(f'{len(files)} files changed, {len(reached)} can reach the Go shards: {reached[:10]}', file=sys.stderr)


def hidden():
    """Mode and path of every tracked file out of reach, and the folders that hold nothing else."""
    files = {}
    for entry in git('ls-files', '-s', '-z').split('\0'):
        if entry:
            mode, path = entry.split(' ', 1)[0], entry.split('\t', 1)[1]
            files[path] = mode
    out = {path: mode for path, mode in files.items() if out_of_reach(path) and mode != '120000'}
    kept = {str(parent) for path in files if path not in out for parent in pathlib.PurePosixPath(path).parents}
    folders = {str(parent) for path in out for parent in pathlib.PurePosixPath(path).parents} - kept - {'.'}
    return out, sorted(folders)


def hide():
    files, folders = hidden()
    for path in files:
        os.chmod(path, 0)
    for folder in reversed(folders):
        os.chmod(folder, 0)
    print(f'hid {len(files)} files and {len(folders)} folders', file=sys.stderr)


def show():
    files, folders = hidden()
    for folder in folders:
        os.chmod(folder, 0o755)
    for path, mode in files.items():
        os.chmod(path, 0o755 if mode == '100755' else 0o644)


def readers():
    found = set()
    for line in pathlib.Path(READERS).read_text().splitlines():
        if line.strip() and not line.startswith('#'):
            package, name = line.split()
            found.add((package, name))
    if not found:
        sys.exit(f'go-scope: {READERS} lists no test')
    return found


def without_readers():
    wanted, seen, pending = readers(), set(), []
    for line in sys.stdin:
        pending.append(line)
        if line.startswith('ok '):
            package = line.split()[1]
            for name in pending:
                reader = next((r for r in wanted if r[1] == name.strip() and package.endswith('/' + r[0])), None)
                if reader:
                    seen.add(reader)
                else:
                    sys.stdout.write(name)
            pending = []
    sys.stdout.write(''.join(pending))
    if wanted - seen:
        sys.exit(f'go-scope: {READERS} names tests that do not exist: '
                 + ', '.join(' '.join(reader) for reader in sorted(wanted - seen)))


def run_readers():
    failed = []
    for package in sorted({package for package, _ in readers()}):
        names = sorted(name for holder, name in readers() if holder == package)
        result = subprocess.run(['go', 'test', '-count=1', '-v', '-run', f'^({"|".join(names)})$', f'./{package}'],
                                stdout=subprocess.PIPE, stderr=subprocess.STDOUT, text=True)
        print(result.stdout, flush=True)
        passed = set(re.findall(r'^--- PASS: (\w+) ', result.stdout, re.M))
        failed += [f'{package} {name}' for name in names if result.returncode or name not in passed]
    if failed:
        sys.exit('go-scope: these tests must run and pass: ' + ', '.join(failed))


COMMANDS = {'changed': changed, 'hide': hide, 'show': show,
            'without-readers': without_readers, 'run-readers': run_readers}
if len(sys.argv) != 2 or sys.argv[1] not in COMMANDS:
    sys.exit(__doc__)
os.chdir(git('rev-parse', '--show-toplevel').strip())
COMMANDS[sys.argv[1]]()

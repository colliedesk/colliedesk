#!/usr/bin/env python3
"""List or run the test binaries `go test -c -o DIR/ ./...` built, as `go test` would, without linking them again.

  go-test-run.py --binaries DIR --list > LIST
  go-test-run.py --binaries DIR --tests LIST [-p N] PATTERN PACKAGE...

Every `go test` links each package's test binary anew: 48 CPU seconds for 86 binaries, and a CI shard
called it four times. --list prints each package's test names and an 'ok PACKAGE' line, like
`go test -list .`. A run starts only the packages where LIST holds a name PATTERN matches ('./...' is
all of them), N at once, each in its package directory with go test's ten-minute limit, and prints a
package's output when it ends. It fails when a binary fails, when a named package has no binary, and
when PATTERN matches nothing (except '^$', an empty shard). `go vet` runs on its own (ci.yml).
"""
import argparse
import concurrent.futures
import json
import os
import pathlib
import re
import subprocess
import sys
import time

parser = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
parser.add_argument('--binaries', required=True, type=pathlib.Path)
parser.add_argument('--list', action='store_true')
parser.add_argument('--tests', type=pathlib.Path)
parser.add_argument('-p', type=int, default=os.cpu_count() or 1)
parser.add_argument('pattern', nargs='?')
parser.add_argument('packages', nargs='*')
args = parser.parse_args()
if args.list == bool(args.tests) or bool(args.tests) != bool(args.packages) or args.p < 1:
    parser.error('give --list, or --tests with a pattern and packages')


def built_packages():
    """Import path -> (directory, binary) of every package with tests; each must have been built."""
    out = subprocess.run(['go', 'list', '-json=ImportPath,Dir,TestGoFiles,XTestGoFiles', './...'],
                         check=True, stdout=subprocess.PIPE, text=True).stdout
    decoder, at, found = json.JSONDecoder(), 0, {}
    while at < len(out.rstrip()):
        package, at = decoder.raw_decode(out, at)
        while at < len(out) and out[at].isspace():
            at += 1
        if package.get('TestGoFiles') or package.get('XTestGoFiles'):
            path = package['ImportPath']
            binary = args.binaries.resolve() / (path.rsplit('/', 1)[-1] + '.test')
            if not binary.is_file():
                sys.exit(f'go-test-run: {path} has tests but no binary {binary}')
            found[path] = (package['Dir'], binary)
    if not found:
        sys.exit('go-test-run: no package with tests')
    return found


def run(package, *flags):
    directory, binary = built[package]
    started = time.monotonic()
    result = subprocess.run([str(binary), '-test.paniconexit0', '-test.timeout=10m0s', *flags], cwd=directory,
                            env={**os.environ, 'PWD': directory}, stdin=subprocess.DEVNULL,
                            stdout=subprocess.PIPE, stderr=subprocess.STDOUT)
    output = result.stdout.decode(errors='replace')
    if output and not output.endswith('\n'):
        output += '\n'
    verdict = 'ok  ' if result.returncode == 0 else 'FAIL'
    return result.returncode, f'{output}{verdict}\t{package}\t{time.monotonic() - started:.3f}s\n'


built = built_packages()
if args.list:
    chosen, flags = sorted(built), ['-test.list=.']
else:
    pattern, names, holders = re.compile(args.pattern), [], set()
    for line in args.tests.read_text().splitlines():
        if line.startswith('ok '):
            if any(pattern.search(name) for name in names):
                holders.add(line.split()[1])
            names = []
        else:
            names.append(line.strip())
    wanted = set(built) if args.packages == ['./...'] else set(args.packages)
    if wanted - set(built):
        sys.exit(f'go-test-run: no test binary for {sorted(wanted - set(built))}')
    chosen, flags = sorted(wanted & holders), ['-test.count=1', '-test.v=true', f'-test.run={args.pattern}']
    if not chosen and args.pattern != '^$':
        sys.exit(f'go-test-run: {args.pattern[:80]} matches no test')
failed = False
with concurrent.futures.ThreadPoolExecutor(args.p) as pool:
    for done in concurrent.futures.as_completed([pool.submit(run, package, *flags) for package in chosen]):
        status, output = done.result()
        failed = failed or status != 0
        sys.stdout.write(output)
        sys.stdout.flush()
sys.exit(failed)

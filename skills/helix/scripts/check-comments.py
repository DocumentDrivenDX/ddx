#!/usr/bin/env -S uv run --script
# /// script
# requires-python = ">=3.10"
# dependencies = []
# ///
from __future__ import annotations

import argparse
import fnmatch
import os
import re
import subprocess
import sys
from pathlib import Path

ALLOWED = (
    'Allowed comments: a URL reference, SAFETY: (Rust), @covers US-n-ACm, a bare ADR-/CONTRACT-/TD- reference, '
    'a license header, a build or codegen directive or shebang, or a suppression with a reason (attributes: reason = "..."). Delete anything else. See workflows/principles.md §Make Intent Explicit.'
)
SLASH = 'c h cc cpp hpp cs java kt kts swift scala sbt go rs js jsx mjs cjs ts tsx mts cts proto scss less dart php zig vue svelte'
MARKERS = {
    **dict.fromkeys(SLASH.split(), r'//|/\*|<!--'),
    **dict.fromkeys('py pyi sh bash zsh rb pl ps1 r ex exs mk dockerfile'.split(), r'(?<![^\s;])#'),
    **dict.fromkeys('sql lua hs elm'.split(), r'--|/\*'),
    **dict.fromkeys('tf tfvars hcl'.split(), r'(?<![^\s;])#|//|/\*'),
    'css': r'/\*',
}
HASH_NAMES = re.compile(r'^(?:(?:dockerfile|containerfile)(?:\..+)?|(?:gnu)?makefile|\.?justfile|\.(?:bashrc|zshrc|profile|envrc))$', re.I)
STRINGS = r'"(?:\\.|[^"\\])*"|\'(?:\\.|[^\'\\])*\'|`(?:\\.|[^`\\])*`'
CHAR_STRINGS = r'"(?:\\.|[^"\\])*"|\'(?:\\[^\']+|[^\'\\])\'|`[^`]*`'
CHAR_LANGUAGES = set('c h cc cpp hpp cs java kt kts scala go rs swift'.split())
ALLOW = re.compile(
    r'^$|https?://|^@covers US-\d+-AC\d+(?:[, ]+US-\d+-AC\d+)*$|^(?:ADR|CONTRACT|TD)-[\w-]*\d\.?$'
    r'|^SPDX-License-Identifier|^<reference |^(?:-\*- )?coding[:=] ?[-\w.]+'
    r'|^(?:NOLINTEND|eslint-enable|stylelint-enable|scalafix:on|biome-ignore-end)\b'
)
GO_DIRECTIVE = re.compile(r'^\s*//(?:go:[a-z]+\b|line \S+:\d+|export \w+$| ?\+build\b)')
LICENSE = re.compile(r'copyright|spdx-license-identifier|licensed under|all rights reserved|mit license|permission is hereby granted', re.I)
GENERATED = re.compile(r'^(?:code generated .*do not edit|@generated\b)', re.I)
SUPPRESSION = re.compile(
    r'((?i:(?:(?:ruff|flake8): *)?noqa)|type: *ignore|ty: *ignore|pyright: *ignore|pylint: *disable'
    r'|mypy: *ignore-errors|pragma: *no (?:cover|branch)|nolint|lint:ignore|#?nosec|shellcheck +disable'
    r'|eslint(?:-disable(?:-next-line|-line)?)?(?![\w-])|stylelint-disable[\w-]*|biome-ignore(?!-end)[\w-]*'
    r'|deno-lint-ignore[\w-]*|@ts-(?:ignore|expect-error|nocheck)|NOLINT(?!END)\w*|scalafix:(?:off|ok))(.*)'
)
ATTRIBUTE = re.compile(r'"(?:\\.|[^"\\])*"|//[^\n]*|(#!?\[\s*(?:allow|expect|cfg_attr)\b(?:"(?:\\.|[^"\\])*"|[^\]"])*\])')


def git(*arguments: str) -> bytes:
    completed = subprocess.run(['git', '--literal-pathspecs', *arguments], capture_output=True)
    if completed.returncode != 0:
        raise RuntimeError(f'git {arguments[0]} failed: {completed.stderr.decode(errors="replace").strip()}')
    return completed.stdout


def names(*arguments: str) -> list[str]:
    return [os.fsdecode(name) for name in git(*arguments).split(b'\0') if name]


def changed(base: str) -> list[tuple[str, bytes | None, set[int] | None]]:
    diff = (
        '-c', 'diff.relative=false', '-c', 'diff.suppressBlankEmpty=false', 'diff', '--no-ext-diff',
        '--no-textconv', '--no-color', '--text', '--find-renames', '-l0', '--diff-algorithm=myers',
    )
    versions = []
    for cached in (['--cached'], []):
        fields = iter(names(*diff, *cached, '--raw', '-z', base))
        for entry in fields:
            _, mode, _, _, status = entry.split()
            paths = [next(fields) for _ in range(2 if status[0] in 'RC' else 1)]
            if status[0] == 'D':
                continue
            if mode not in ('100644', '100755'):
                versions.append((paths[-1], None, None))
                continue
            lines, added, inside = [], set(), False
            for line in git(*diff, *cached, '--unified=1000000000', base, '--', *paths).split(b'\n'):
                if line.startswith((b'@@', b'diff --git')):
                    inside = line.startswith(b'@@')
                elif inside and line[:1] in (b' ', b'+'):
                    lines.append(line[1:])
                    if line[:1] == b'+':
                        added.add(len(lines))
            versions.append((paths[-1], b'\n'.join(lines), added))
    for path in names('ls-files', '--others', '--exclude-standard', '-z'):
        if Path(path).is_file() and not Path(path).is_symlink():
            versions.append((path, Path(path).read_bytes(), None))
    return versions


def language(path: str, first: str) -> str | None:
    suffix = Path(path).suffix.lower().lstrip('.')
    if HASH_NAMES.match(Path(path).name):
        return 'sh'
    if not suffix and first.startswith('#!'):
        return 'js' if 'node' in first else 'sh'
    return suffix if suffix in MARKERS else None


def comments(line: str, kind: str, block: tuple[str, bool] | None) -> tuple[list[tuple[str, bool, bool]], tuple[str, bool] | None]:
    strings = CHAR_STRINGS if kind in CHAR_LANGUAGES else STRINGS
    pattern = re.compile(f'({strings})|({MARKERS[kind]})')
    found: list[tuple[str, bool, bool]] = []
    position, start = 0, 0
    while True:
        if block is None:
            match = next((match for match in pattern.finditer(line, position) if match.group(2)), None)
            if match is None:
                return found, None
            marker, start, position = match.group(2), match.start(), match.end()
            closer = {'/*': '*/', '<!--': '-->'}.get(marker)
            form = line[position:position + 1] in {'/*': ('*', '!'), '//': ('/', '!')}.get(marker, ())
        else:
            closer, form = block
        end = line.find(closer, position) if closer else -1
        body = line[position:end if end >= 0 else None].lstrip('/!* \t').strip()
        found.append((body, not line[:start].strip(), form))
        if end < 0:
            return found, (closer, form) if closer else None
        block, position, start = None, end + len(closer), len(line)


def reasoned(name: str, rest: str) -> bool:
    if name.startswith('biome'):
        reason = rest.partition(':')[2]
    elif name.startswith('@ts'):
        reason = rest
    elif name == 'lint:ignore':
        reason = ' '.join(rest.split()[1:])
    else:
        reason = (re.split(r'\s(?:--|#|//)\s', rest, maxsplit=1) + [''])[1]
    words = re.findall(r'[A-Za-z]{2,}', reason)
    return len(words) >= 2 and not {'TODO', 'FIXME'} & {word.upper() for word in words}


def failures(text: str, kind: str, public_api: bool) -> set[range] | None:
    lines = [line.rstrip('\r') for line in text.split('\n')]
    parsed, state = [], None
    for line in lines:
        found, state = comments(line, kind, state)
        parsed.append(found)
    alone = [bool(found) and found[0][1] for found in parsed]
    header = next((i for i, line in enumerate(lines) if line.strip() and not alone[i]), len(lines))
    if any(GENERATED.match(body) for found in parsed[:header] for body, _, _ in found):
        return None
    start = next((i for i in range(header) if lines[i].strip() and not lines[i].startswith('#!')), header)
    end = next((i for i in range(start, header) if not lines[i].strip()), header)
    licensed = range(start, end) if any(LICENSE.search(line) for line in lines[start:end]) else range(0)
    failed = set()
    block = None
    for index, (line, found) in enumerate(zip(lines, parsed)):
        segments = [body[match.end():] for body, _, _ in found for match in re.finditer(r'^|`[^`]*`|(?<!:)(?:#|//)\s*', body) if not match[0].startswith('`')]
        if any(not reasoned(*match.groups()) for match in map(SUPPRESSION.match, segments) if match):
            failed.add(range(index + 1, index + 2))
        if block and alone[index]:
            block = None if block == 'script' and line == '# ///' else block
            continue
        block = None
        if line == '# /// script':
            block = 'script'
        elif kind == 'rs' and alone[index] and found[0][0].startswith('SAFETY:'):
            block = 'safety'
        elif index not in licensed:
            for body, _, doc in found:
                allowed = SUPPRESSION.match(body) or ALLOW.search(body) or index == 0 and line.startswith('#!')
                if not (public_api and doc or allowed or kind == 'go' and GO_DIRECTIVE.match(line)):
                    failed.add(range(index + 1, index + 2))
    for match in ATTRIBUTE.finditer(text) if kind == 'rs' else ():
        attribute = match.group(1) or ''
        reason = re.search(r'\breason\s*=\s*r?#*"([^"]*)"', attribute)
        if re.search(r'\b(?:allow|expect)\s*\(', attribute) and not (reason and reasoned('', ' # ' + reason.group(1))):
            first = text.count('\n', 0, match.start()) + 1
            failed.add(range(first, first + attribute.count('\n') + 1))
    return failed


def main() -> int:
    parser = argparse.ArgumentParser(description='Tripwire for disallowed comments on added lines.')
    scope = parser.add_mutually_exclusive_group(required=True)
    scope.add_argument('--base', help='revision to compare with, from its merge base with HEAD')
    scope.add_argument('--repo-wide', action='store_true', help='check every line of every file')
    parser.add_argument('--public-api', action='append', default=[], help='fnmatch glob (* crosses /) of externally consumed API files whose ///, //! and /** docs are allowed')
    args = parser.parse_args()
    os.environ.pop('GIT_DIFF_OPTS', None)
    try:
        os.chdir(os.fsdecode(git('rev-parse', '--show-toplevel').rstrip(b'\n')))
        if args.repo_wide:
            base = git('hash-object', '-t', 'tree', os.devnull).decode().strip()
        else:
            base = git('merge-base', '--end-of-options', args.base, 'HEAD').decode().strip()
            if os.environ.get('CI', '').lower() not in ('', '0', 'false') and base == git('rev-parse', 'HEAD').decode().strip():
                raise RuntimeError(f'--base {args.base} contains HEAD, so CI has nothing to compare; pass the previous push tip or PR base')
        versions = changed(base)
    except (RuntimeError, OSError) as error:
        print(f'check-comments: not checked: {error}', file=sys.stderr)
        return 2
    found: set[tuple[str, int]] = set()
    checked, skipped = set(), set()
    for path, data, added in versions:
        text = (data or b'').decode('utf-8-sig', errors='replace')
        kind = language(path, text.partition('\n')[0])
        unscanned = data is None or kind is None or '\0' in text
        failed = None if unscanned else failures(text, kind, any(fnmatch.fnmatch(path, glob) for glob in args.public_api))
        if failed is None:
            skipped.add(path)
            continue
        checked.add(path)
        found |= {(path, span.start) for span in failed if added is None or added.intersection(span)}
    for path, line in sorted(found):
        print(f'{path}:{line}: comment or suppression not allowed')
    if found:
        print(ALLOWED)
    print(f'check-comments: {len(checked)} files checked, {len(skipped - checked)} not checked', file=sys.stderr)
    return 1 if found else 0


if __name__ == '__main__':
    raise SystemExit(main())

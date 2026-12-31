"""Run one go test at several commits (or a commit with one change reverted) and print one line per commit.

    python -I tools/bisect_test.py PKG RUN_REGEX GREP_REGEX SPEC...
      SPEC = COMMIT          test at that commit
           = COMMIT-REV      test at COMMIT with commit REV reverted (no commit made: "which change in this merge did it")
           = --merges A..B   every first-parent merge in A..B, oldest first
    e.g. python -I tools/bisect_test.py ./internal/game/match 'TestX$/Barrier' 'ROW Barrier' --merges abc123..HEAD

The tests run in a detached worktree of this repository, bisect-wt in the tools' output folder (made on first use and
kept for reuse), with go test -v -count=1 -run RUN_REGEX PKG and the caller's environment (data paths, GOCACHE...).
Prints per SPEC: the commit's subject, PASS/FAIL and the first three output lines GREP_REGEX matches. The checkout this
runs from is never touched. Needs: git, go.
"""
import os
import re
import subprocess
import sys

sys.path.insert(0, os.path.dirname(os.path.abspath(__file__)))
import toolpaths  # noqa: E402


def git(wt, *args):
    return subprocess.run(["git", "-C", wt, *args], capture_output=True, text=True)


def main(argv):
    if len(argv) < 4 or argv[0] in ("-h", "--help"):
        print(__doc__)
        return 0 if argv[:1] in (["-h"], ["--help"]) else 2
    pkg, run, pat = argv[:3]
    rest = argv[3:]
    repo = toolpaths.ROOT
    wt = toolpaths.out("bisect-wt")
    if not os.path.isdir(os.path.join(wt, ".git")) and not os.path.isfile(os.path.join(wt, ".git")):
        if git(repo, "worktree", "add", "-f", "--detach", wt, "HEAD").returncode:
            print("bisect: cannot make the worktree %s" % wt)
            return 1
    specs = []
    i = 0
    while i < len(rest):
        if rest[i] == "--merges" and i + 1 < len(rest):
            specs += git(repo, "rev-list", "--first-parent", "--merges", "--reverse", "--abbrev-commit", rest[i + 1]).stdout.split()
            i += 2
        else:
            specs.append(rest[i])
            i += 1
    grep = re.compile(pat)
    for s in specs:
        c, _, r = s.partition("-")
        git(wt, "reset", "-q", "--hard")
        if git(wt, "checkout", "-q", "--detach", c).returncode:
            print("%s: checkout failed" % s)
            continue
        if r and git(wt, "revert", "-n", r).returncode:
            print("%s: revert conflict" % s)
            git(wt, "reset", "-q", "--hard")
            continue
        res = subprocess.run(["go", "test", pkg, "-run", run, "-count=1", "-v"], cwd=wt, capture_output=True, text=True,
                             errors="replace")
        out = (res.stdout + res.stderr).splitlines()
        line = " ".join([l for l in out if grep.search(l)][:3])
        st = "FAIL" if any(l.startswith("--- FAIL") or l.startswith("FAIL") for l in out) else "PASS"
        subject = git(wt, "log", "-1", "--format=%s", "HEAD").stdout.strip()[:50]
        print("%s %s: %s %s" % (s, subject, st, line[:300]))
    git(wt, "reset", "-q", "--hard")
    return 0


if __name__ == "__main__":
    sys.exit(main(sys.argv[1:]))

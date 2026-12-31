"""Is OpenWatch done? Checks the six conditions and prints one line each; the first line ends in READY or NOT READY.

    python tools/done.py [--skip-game]

1. the gate passes at HEAD, and HEAD's message carries the gate's line for its own tree;
2. `git status --short` prints nothing;
3. docs/MERGE-LEDGER.md has no undecided row; every "gap" row is in docs/KNOWN-GAPS.md;
4. every item of docs/PROOF.md is PROVEN at HEAD (or at a commit that differs from HEAD only in docs/) or names its
   gap; and the game's files match the manifest (the client's own CASC shmem pair against its baseline);
5. every finding of docs/REVIEW.md is fixed, refuted or a gap;
6. no tracked file or commit message breaks the content rules (the gate's rules check, run on HEAD's tree).
--skip-game skips the game-file check of line 4 (that line then cannot pass).
"""
import os
import re
import subprocess
import sys

ROOT = os.path.dirname(os.path.dirname(os.path.abspath(__file__)))
DOCS = os.path.join(ROOT, "docs")
LEDGER_OK = {"merged", "left out", "gap"}


def run(*args):
    r = subprocess.run(list(args), cwd=ROOT, capture_output=True, text=True, encoding="utf-8", errors="replace")
    return r.returncode, (r.stdout + r.stderr).strip()


def read(name):
    p = os.path.join(DOCS, name)
    return open(p, encoding="utf-8").read() if os.path.exists(p) else None


def table_rows(text):
    """Rows of every Markdown table in text, as lists of stripped cells (header and rule rows dropped)."""
    rows, header = [], None
    for line in text.splitlines():
        if not line.startswith("|"):
            header = None
            continue
        cells = [c.strip() for c in line.strip().strip("|").split("|")]
        if header is None:
            header = [c.lower() for c in cells]
            continue
        if all(re.fullmatch(r":?-{3,}:?", c) for c in cells):
            continue
        rows.append(dict(zip(header, cells)))
    return rows


def check_gate():
    code, out = run(sys.executable, "tools/gate.py", "--head")
    return code == 0, out.splitlines()[-1] if out else "no output"


def check_clean():
    code, out = run("git", "status", "--short")
    return code == 0 and out == "", "clean" if out == "" else "%d paths changed or untracked" % len(out.splitlines())


def check_ledger():
    text, gaps = read("MERGE-LEDGER.md"), read("KNOWN-GAPS.md") or ""
    if text is None:
        return False, "docs/MERGE-LEDGER.md is missing"
    rows = [r for r in table_rows(text) if "status" in r and "id" in r]
    if not rows:
        return False, "no ledger rows with an id and a status"
    bad = [r["id"] for r in rows if r["status"].lower() not in LEDGER_OK]
    missing_gap = [r["id"] for r in rows if r["status"].lower() == "gap" and r["id"] not in gaps]
    ok = not bad and not missing_gap
    return ok, "%d rows; undecided %s; gap rows missing from KNOWN-GAPS %s" % (len(rows), bad or "none", missing_gap or "none")


def proof_commit_ok(commit):
    code, _ = run("git", "cat-file", "-e", commit + "^{commit}")
    if code != 0:
        return False
    code, out = run("git", "diff", "--name-only", commit, "HEAD")
    return code == 0 and all(p.startswith("docs/") for p in out.split())


def check_proof(skip_game):
    text, gaps = read("PROOF.md"), read("KNOWN-GAPS.md") or ""
    if text is None:
        return False, "docs/PROOF.md is missing"
    rows = [r for r in table_rows(text) if "item" in r and "status" in r]
    if not rows:
        return False, "no proof rows with an item and a status"
    bad = []
    for r in rows:
        st = r["status"]
        m = re.fullmatch(r"PROVEN at ([0-9a-f]{7,40})", st)
        if m and proof_commit_ok(m.group(1)):
            continue
        g = re.fullmatch(r"gap ([A-Za-z0-9-]+)", st)
        if g and g.group(1) in gaps:
            continue
        bad.append(r["item"][:40])
    if skip_game:
        return False, "%d items, not proven or gapped: %s; game files NOT checked (--skip-game)" % (len(rows), bad or "none")
    code, out = run(sys.executable, "tools/client.py", "verify")
    game_ok = code == 0
    return not bad and game_ok, "%d items, not proven or gapped: %s; game files: %s" % (
        len(rows), bad or "none", out.splitlines()[-1] if out else "no output")


def check_review():
    text = read("REVIEW.md")
    if text is None:
        return False, "docs/REVIEW.md is missing (the final review has not been recorded)"
    rows = [r for r in table_rows(text) if "finding" in r and "status" in r]
    open_ = [r["finding"][:40] for r in rows if not re.match(r"(fixed|refuted|gap)\b", r["status"].lower())]
    return bool(rows) and not open_, "%d findings; open: %s" % (len(rows), open_ or "none")


def check_rules():
    code, out = run(sys.executable, "tools/gate.py", "--head")
    return code == 0, "rules hold on HEAD's tree and every commit message" if code == 0 else out.splitlines()[-1]


def main(argv):
    skip_game = "--skip-game" in argv
    checks = [
        ("the gate passes at HEAD with its line", check_gate),
        ("the working tree is clean", check_clean),
        ("the ledger is decided", check_ledger),
        ("the acceptance list is proven or gapped, the game unchanged", lambda: check_proof(skip_game)),
        ("the final review is closed", check_review),
        ("no tracked file breaks a rule", check_rules),
    ]
    results = [(name,) + fn() for name, fn in checks]
    passed = sum(ok for _, ok, _ in results)
    print("%d of 6 conditions hold -- %s" % (passed, "OPENWATCH READY" if passed == 6 else "NOT READY"))
    for i, (name, ok, detail) in enumerate(results, 1):
        print("%d. [%s] %s: %s" % (i, "pass" if ok else "FAIL", name, detail))
    return 0 if passed == 6 else 1


if __name__ == "__main__":
    sys.exit(main(sys.argv[1:]))

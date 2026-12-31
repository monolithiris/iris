"""Which server code reads a field that can hold a given STU class, and how.

usage: python tools/list_consumers.py CLASS [TREE] [--fields CSV]

  CLASS     a class name or STU_<hash>, e.g. STUConfigVarArray (a config list)
  TREE      the server tree to search (default toolpaths.server_tree())
  --fields  the field table tools/fieldcov.py writes (default coverage/fields.csv of the tools' output folder)

From the field table: every (owner class, field) whose sampled values or example hold CLASS. Then every non-test line under
TREE/internal that names the field (name or hash, quoted) is listed with its read:
  REF   EvaluateRef (whole value/list reference)    ONE   Evaluate (a single value: a list gives its FIRST item)
  OTHER some other access (passed on, Field(), etc.) -- check by hand
Output: one block per field: owner.field (hash), instances, how many sampled values hold CLASS, the server lines.
Needs: the field table (python tools/fieldcov.py).
"""
import argparse
import csv
import os
import re
import sys

sys.path.insert(0, os.path.dirname(os.path.abspath(__file__)))
import toolpaths  # noqa: E402


def main(argv):
    ap = argparse.ArgumentParser(description=__doc__.split("\n")[0])
    ap.add_argument("cls")
    ap.add_argument("tree", nargs="?")
    ap.add_argument("--fields")
    a = ap.parse_args(argv)
    cls, tree = a.cls, a.tree or toolpaths.server_tree()
    table = a.fields or toolpaths.out("coverage", "fields.csv")
    if not os.path.isfile(table):
        sys.exit("list_consumers: no field table at %s: run python tools/fieldcov.py first" % table)
    fields = []
    for r in csv.DictReader(open(table, encoding="utf-8-sig")):
        if cls in r["values"] or cls in r["example"]:
            n = sum(1 for v in r["values"].split() if v.startswith(cls + "#"))
            fields.append((r["class"], r["field"], r["hash"], r["instances"], n))
    print(f"{len(fields)} fields can hold {cls} (owner, field, hash, instances, with {cls} in sample)")
    src = []
    for root, _, files in os.walk(os.path.join(tree, "internal")):
        for f in files:
            if f.endswith(".go") and not f.endswith("_test.go"):
                p = os.path.join(root, f)
                src.append((os.path.relpath(p, tree).replace(os.sep, "/"), open(p, encoding="utf-8", errors="replace").read().split("\n")))
    for owner, name, h, inst, n in fields:
        keys = {name, h} - {""}
        pat = re.compile('"(' + "|".join(map(re.escape, keys)) + ')"')
        hits = []
        for rel, lines in src:
            for i, line in enumerate(lines):
                if pat.search(line):
                    kind = "REF" if "EvaluateRef(" in line else "ONE" if re.search(r"\bEvaluate\(", line) else "OTHER"
                    hits.append(f"    {kind:5} {rel}:{i + 1}  {line.strip()[:110]}")
        print(f"{owner}.{name} ({h}) inst {inst}, {n} hold {cls}: {len(hits)} server lines")
        print("\n".join(hits) if hits else "    (no server reader)")
    return 0


if __name__ == "__main__":
    sys.exit(main(sys.argv[1:]))

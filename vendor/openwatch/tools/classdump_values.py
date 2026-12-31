"""The value distribution of fields over a class's instances (from tools/classdump output), with the graphs that hold them.

usage: python tools/classdump_values.py DUMP.txt FIELD[.SUB] [FIELD ...]

  DUMP.txt  the output of: CLASSDUMP_FULL=1 python tools/go.py run ./tools/classdump CLASS 100000 > DUMP.txt
  FIELD     a field of the instances' JSON (m_XXXXXXXX), SUB a field inside it (m_XXXXXXXX.m_value)
Prints per field the 12 most common values (as JSON, cut at 100 characters; the m_jitPtr key of an inline object left out)
with their count and up to six graphs.
Needs: nothing but the dump.
"""
import json, sys, collections

if len(sys.argv) < 3 or sys.argv[1] in ("-h", "--help"):
    print(__doc__)
    sys.exit(2)
dump, paths = sys.argv[1], sys.argv[2:]
dist = {p: collections.Counter() for p in paths}
where = {p: collections.defaultdict(set) for p in paths}
for line in open(dump, encoding="utf-8", errors="replace"):
    i = line.find("{")
    if i < 0:
        continue
    try:
        obj = json.JSONDecoder().raw_decode(line[i:])[0]
    except ValueError:
        continue
    g = line.split()[0]
    for p in paths:
        v = obj
        for part in p.split("."):
            v = v.get(part) if isinstance(v, dict) else None
        if isinstance(v, dict):
            v = {k: x for k, x in v.items() if k != "m_jitPtr"}
        s = json.dumps(v)[:100]
        dist[p][s] += 1
        if len(where[p][s]) < 6:
            where[p][s].add(g)
for p in paths:
    print("==", p)
    for s, c in dist[p].most_common(12):
        print(f"  {c:4} {s}  graphs {','.join(sorted(where[p][s]))}")

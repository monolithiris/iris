"""Server-vs-client difference finder per node class, from agreement trace pairs.

usage: python tools/vdiff.py HASH | --all | --list FILE  --dir TRACE_DIR [--lag N] [--tol T] [--out DIR] [agree.py options]

Reads every <name>.client.jsonl / <name>.server.jsonl pair of TRACE_DIR (how they are made: tools/agree.py). Per frame it
replays both sides (agree.replay) and attributes
  - a var that differs for more than LAG frames to its writer node (the trace "w" tag: graph, node pos, class; either side),
  - a state on in one side only for more than LAG frames to the state class ("c"),
dropping ClientOnly/ServerOnly writers/states (agree.py's node and state flags: one-sided by design).
An instance is "exercised" when its node wrote a var or its state was on in either side. Output (default folder vdiff/ of
the tools' output folder, see toolpaths.out):
  HASH                     -> <out>/<HASH>.txt: exercised instances, diverging ones with first frame + values; one summary line
  --all / --list FILE      -> <out>/vdiff.csv ranked, diverging instances first (FILE: one class hash per line)
Class names map to hashes through the STU schema (internal/game/stu/schema/types_174.json.gz).
--stock-catalog CSV and --refresh-flags are passed to agree.py (see there).
Not covered: classes never reached by the scenarios (no instance exercised), effects that are not var writes or state
on/off (effects, sounds, physics, UI), writes the trace does not tag with a writer, plug choices that leave no var/state trace.
Needs: the agreement traces; the Go toolchain and graph store for agree.py's flags on first use.
"""
import csv
import gzip
import json
import os
import sys
from collections import defaultdict

sys.path.insert(0, os.path.dirname(os.path.abspath(__file__)))
import agree  # noqa: E402
import toolpaths  # noqa: E402


def cls_hash():
    """{class name: 8-digit hash} of every named class of the STU schema."""
    path = os.path.join(toolpaths.server_tree(), "internal", "game", "stu", "schema", "types_174.json.gz")
    reg = json.loads(gzip.open(path).read())
    return {c["n"]: "%08X" % c["h"] for c in reg["classes"] if not c["n"].startswith("STU_")}


def scan(d, lag, tol):
    # The same EXPECTED filter as agree.compare: one-side-made keys (design or not) are left out (counted in skipped),
    # a state is one-sided when ClientOnly on the client / ServerOnly on the server / server-only of a no-impl class, a var
    # when the missing side's partner writer node is ClientOnly (client-only value) / ServerOnly (server-only value).
    nflags, sflags = agree.load_nodeflags(), agree.load_stateflags()
    no_impl = agree.load_no_impl()
    side_node = lambda w, fl: len((w or "").split()) >= 2 and nflags.get((w.split()[0].upper().replace("0X", ""), w.split()[1])) == fl
    seen = defaultdict(set)      # class -> {(scenario, inst)}
    bad = defaultdict(dict)      # class -> {(scenario, inst): first divergence text}
    skipped = defaultdict(int)
    for f in sorted(os.listdir(d)):
        if not f.endswith(".client.jsonl"):
            continue
        sc = f[: -len(".client.jsonl")]
        sp = os.path.join(d, sc + ".server.jsonl")
        if not os.path.exists(sp):
            continue
        _, cf = agree.load(os.path.join(d, f))
        _, sf = agree.load(sp)
        n = max(list(cf) + list(sf) + [0])
        cv, sv = agree.replay(cf, n), agree.replay(sf, n)
        cw, sw = agree.writers(cf, n), agree.writers(sf, n)
        kc, ks = set().union(*(set(v) for v in cv)), set().union(*(set(v) for v in sv))
        one = (kc ^ ks)
        skipped["one-side-made keys"] += len(one)
        for fr in (cf, sf):
            for lines in fr.values():
                for j in lines:
                    if j.get("k") == "var" and "w" in j:
                        g, pos, c = (j["w"].split() + ["", "", ""])[:3]
                        seen[c].add((sc, f"{g} {pos}"))
                    elif j.get("k") == "on":
                        seen[j["c"]].add((sc, f"{j['g']} s{j['s']}"))

        def differs(fi, key, what, ident):
            a, b = cv[fi].get(key), sv[fi].get(key)
            av, bv = (a or ({}, {})), (b or ({}, {}))
            if what == "var":
                return not agree.same(av[0].get(ident), bv[0].get(ident), tol)
            return (ident in av[1]) != (ident in bv[1])

        for fi in range(n + 1 - lag):
            for key in (set(cv[fi]) | set(sv[fi])) - one:
                for what, ident, a, b in agree.diffs(cv[fi].get(key), sv[fi].get(key), tol):
                    if not all(differs(fi + k, key, what, ident) for k in range(1, lag + 1)):
                        continue
                    if what == "var":
                        wc, ws = cw[fi].get((key[0], key[1], ident)), sw[fi].get((key[0], key[1], ident))
                        if (b is None and side_node(wc, "CO")) or (a is None and side_node(ws, "SO")):
                            skipped["one-sided var"] += 1
                            continue
                        w = wc or ws
                        if not w:
                            continue
                        g, pos, c = (w.split() + ["", "", ""])[:3]
                        inst = f"{g} {pos}"
                        txt = f"f{fi} var {ident} client={a!r:.60} server={b!r:.60} (o={key[1]})"
                    else:
                        c = a if a != "-" else b
                        fl = sflags.get(key[0], {}).get(ident)
                        if (fl == "CO" and b == "-") or (fl == "SO" and a == "-") or (a == "-" and b in no_impl):
                            skipped["one-sided state"] += 1
                            continue
                        inst = f"{key[0]} s{ident}"
                        txt = f"f{fi} state on: client={'yes' if a != '-' else 'no'} server={'yes' if b != '-' else 'no'} (o={key[1]})"
                    bad[c].setdefault((sc, inst), txt)
    print("expected (dropped): " + ", ".join(f"{k} {v}" for k, v in sorted(skipped.items())))
    return seen, bad


def main(a):
    opt = lambda k, dflt: a[a.index(k) + 1] if k in a else dflt
    d = opt("--dir", "")
    if not d:
        print(__doc__)
        return 2
    lag, tol = int(opt("--lag", "3")), float(opt("--tol", "1e-4"))
    agree.STOCK_CSV = opt("--stock-catalog", "")
    agree.REFRESH = "--refresh-flags" in a
    OUT = opt("--out", "") or toolpaths.out("vdiff")
    os.makedirs(OUT, exist_ok=True)
    hmap = cls_hash()
    rev = {v: k for k, v in hmap.items()}
    seen, bad = scan(d, lag, tol)
    hof = lambda c: hmap.get(c) or (c[4:].upper() if c.startswith("STU_") else c)
    nsc = len([f for f in os.listdir(d) if f.endswith(".client.jsonl")])
    if a and not a[0].startswith("--"):
        h = a[0].upper()
        c = rev.get(h, "STU_" + h)
        ex, bd = seen.get(c, set()), bad.get(c, {})
        lines = [f"# vdiff {h} {c}: {len(ex)} instance-scenarios exercised, {len(bd)} diverging ({nsc} scenarios in {d}, lag {lag})"]
        lines += ["## diverging"] + [f"{sc} {i}: {t}" for (sc, i), t in sorted(bd.items())]
        lines += ["## exercised"] + sorted(f"{sc} {i}" for sc, i in ex)
        open(f"{OUT}/{h}.txt", "w", encoding="utf-8").write("\n".join(lines) + "\n")
        print(lines[0] + f" -> {OUT}/{h}.txt")
        return
    want = None
    if "--list" in a:
        want = {l.strip().upper() for l in open(opt("--list", ""), encoding="utf-8") if l.strip()}
    rows = []
    for c in set(seen) | set(bad):
        h = hof(c)
        if want and h not in want:
            continue
        ex, bd = seen.get(c, set()), bad.get(c, {})
        first = next(iter(sorted(bd.items())), (("", ""), ""))
        rows.append([h, c, len(ex), len(bd), f"{first[0][0]} {first[0][1]}: {first[1]}" if bd else ""])
    if want:
        rows += [[h, rev.get(h, ""), 0, 0, "not exercised"] for h in want - {r[0] for r in rows}]
    rows.sort(key=lambda r: (-r[3], -r[2], r[0]))  # hash last: a stable order
    with open(f"{OUT}/vdiff.csv", "w", newline="", encoding="utf-8") as fo:
        w = csv.writer(fo)
        w.writerow(["hash", "class", "exercised", "diverging", "first_divergence"])
        w.writerows(rows)
    print(f"{OUT}/vdiff.csv: {len(rows)} classes, {sum(1 for r in rows if r[3])} with divergences, {sum(1 for r in rows if not r[2])} not exercised ({nsc} scenarios)")


if __name__ == "__main__":
    sys.exit(main(sys.argv[1:]))

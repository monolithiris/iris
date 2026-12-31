"""One row per server gap found in any set of server logs (plus the static hook check): what the server could not answer.

usage: python tools/gapcensus.py [--out DIR] [--hooks hooks.csv] [--no-defaults] [FILE|GLOB|DIR ...]
  defaults (unless --no-defaults): the repository's logs/*.log and local/e2e/*.log, and every openwatch.log and *.err under
  the tools' output folder. A DIR adds every *.log/*.err under it.
  --hooks: CSV from `go run ./cmd/hookcheck` -> rows of kind hook-unimplemented / hook-no-implementer.
  --out:   the folder for census.csv (all rows, ranked) and census_top.md (top 40); default census/ of the tools' output folder.

Kinds: no-answer (a graph reads X: the server has no answer), not-computed (config var X is not computed), no-model (node
class X has no model in this world), engine-order (engine order X ... no engine acts on it), not-handled ([<<<] id ... not
handled), refusal (refused / bad input record / assert). Rate-limited lines carry "(N so far)": per log, match and key the
count is the largest N seen (or the number of lines, if larger); counts are summed over logs and matches.
"""
import argparse
import collections
import csv
import glob
import os
import re
import sys

sys.path.insert(0, os.path.dirname(os.path.abspath(__file__)))
import toolpaths  # noqa: E402


def default_globs():
    """The logs a census reads when no --no-defaults: the server's own, the e2e tees, and tool output logs."""
    out = os.path.dirname(toolpaths.out("x"))
    return [
        os.path.join(toolpaths.ROOT, "logs", "*.log"),
        os.path.join(toolpaths.ROOT, "local", "e2e", "*.log"),
        os.path.join(out, "**", "openwatch*.log"),
        os.path.join(out, "**", "*.err"),
    ]

TS = re.compile(r"^(\d\d:\d\d:\d\d(?:\.\d+)?)\s")
MATCH_ON = re.compile(r"match ([0-9A-F]{4}) on (.+) \(([^()]+)\): (.*)$")
MATCH_ID = re.compile(r"match ([0-9A-F]{4})[: ]")
HERO = re.compile(r"\(([^,()]+?), team \d+\)")
SO_FAR = re.compile(r"\((\d+) so far\)")
AT = re.compile(r"\(at entity ([0-9A-F]+), graph ([0-9A-Fa-f]+)(?:, node (\d+))?\)")
PATTERNS = [
    ("no-answer", re.compile(r"a graph reads (\S+?): the server has no answer")),
    ("not-computed", re.compile(r"config var (\S+) is not computed on the server")),
    ("no-model", re.compile(r"node class (\S+) has no model in this world")),
    ("engine-order", re.compile(r"engine order (\S+) from (\w+) \(kept; no engine acts on it\)")),
    ("not-handled", re.compile(r"\[<<<\] (\S+) \(wire (\d+)\).*not handled")),
    ("refusal", re.compile(r"((?:\w+ ){0,3}refused\b.*|bad input record.*|\bassert(?:ion)?\b.*)", re.I)),
]
# the part of a match line before the gap text that names who asked (mode graph, map object graphs 0E8E, a hero ...)
WHO = re.compile(r"match [0-9A-F]{4}: (.*?): \[script\]")


def norm(s):
    """A refusal's key: its text with numbers and hex ids folded."""
    s = re.sub(r"\b[0-9A-F]{4,}\b", "H", s)
    s = re.sub(r"\d+", "N", s)
    return s[:120].strip()


def source_of(path):
    p = path.replace("\\", "/")
    if "/local/e2e/" in p or "e2e" in os.path.basename(p):
        return "e2e:" + os.path.basename(p)
    if p.endswith(".err") or "/logs/" in p:
        return "live:" + os.path.basename(p)
    return "log:" + "/".join(p.split("/")[-2:])


class Row:
    __slots__ = ("kind", "key", "count", "matches", "modes", "maps", "heroes", "graphs", "entities", "who", "sources",
                 "first", "last", "sample")

    def __init__(self, kind, key):
        self.kind, self.key, self.count = kind, key, 0
        self.matches, self.modes, self.maps, self.heroes = set(), set(), set(), set()
        self.graphs, self.entities, self.who, self.sources = set(), set(), set(), set()
        self.first = self.last = self.sample = ""


def parse_line(line):
    """-> (kind, key, info dict) or None."""
    for kind, rx in PATTERNS:
        m = rx.search(line)
        if not m:
            continue
        info = {}
        if kind == "refusal":
            key = norm(m.group(1))
        else:
            key = m.group(1)
        if kind == "engine-order":
            info["entity"] = m.group(2)
        a = AT.search(line)
        if a:
            info["entity"], info["graph"] = a.group(1), a.group(2)
        w = WHO.search(line)
        if w:
            info["who"] = w.group(1)
        s = SO_FAR.search(line)
        info["so_far"] = int(s.group(1)) if s else 0
        return kind, key, info
    return None


def census(paths):
    rows = {}
    for path in paths:
        src = source_of(path)
        matches = {}  # match id -> (map, mode, heroes)
        cur = None  # the last match a line named (a tee'd e2e log has lines with no match prefix)
        per = collections.defaultdict(lambda: [0, 0])  # (match, kind, key, who, graph) -> [lines, max so_far]
        try:
            f = open(path, encoding="utf-8", errors="replace")
        except OSError:
            continue
        with f:
            for line in f:
                line = line.rstrip("\n")
                mo = MATCH_ON.search(line)
                if mo:
                    cur = mo.group(1)
                    matches[cur] = (mo.group(2), mo.group(3), set(HERO.findall(mo.group(4))))
                    continue
                hit = parse_line(line)
                if not hit:
                    mi = MATCH_ID.search(line)
                    if mi:
                        cur = mi.group(1)
                    continue
                kind, key, info = hit
                mi = MATCH_ID.search(line)
                mid = mi.group(1) if mi else cur
                if mi:
                    cur = mid
                ts = TS.match(line)
                stamp = f"{os.path.basename(path)} {ts.group(1) if ts else ''}".strip()
                r = rows.get((kind, key))
                if r is None:
                    r = rows[(kind, key)] = Row(kind, key)
                    r.first, r.sample = stamp, line.strip()[:300]
                r.last = stamp
                c = per[(mid, kind, key, info.get("who", ""), info.get("graph", ""))]
                c[0] += 1
                c[1] = max(c[1], info["so_far"])
                if mid:
                    r.matches.add((path, mid))
                    if mid in matches:
                        mp, md, hs = matches[mid]
                        r.maps.add(mp)
                        r.modes.add(md)
                        r.heroes |= hs
                for fld, attr in (("graph", "graphs"), ("entity", "entities"), ("who", "who")):
                    if info.get(fld):
                        getattr(r, attr).add(info[fld])
                r.sources.add(src.split(":")[0])
        for (mid, kind, key, _, _), (n, so_far) in per.items():
            rows[(kind, key)].count += max(n, so_far)
    return rows


def add_hooks(rows, path):
    with open(path, newline="", encoding="utf-8") as f:
        for h in csv.DictReader(f):
            key = h["hook"]
            r = rows.get((h["kind"], key))
            if r is None:
                r = rows[(h["kind"], key)] = Row(h["kind"], key)
                r.sample = f"asked for on {h['asked_for']} at {h['sites']}"
                r.sources.add("static")
            if h["world"]:
                r.entities.add(h["world"])  # the worlds/hosts that lack the hook


def joined(s, n=8, sep=" "):
    s = sorted(s)
    return sep.join(s[:n]) + (f" (+{len(s) - n})" if len(s) > n else "")


def write(rows, out):
    os.makedirs(out, exist_ok=True)
    ranked = sorted(rows.values(), key=lambda r: (-r.count, -len(r.matches), r.kind, r.key))
    cols = ["rank", "kind", "class_or_id", "count", "matches", "modes", "maps", "heroes", "graphs", "entities_or_worlds",
            "who", "sources", "first", "last", "sample"]
    with open(os.path.join(out, "census.csv"), "w", newline="", encoding="utf-8") as f:
        w = csv.writer(f)
        w.writerow(cols)
        for i, r in enumerate(ranked, 1):
            w.writerow([i, r.kind, r.key, r.count, len(r.matches), joined(r.modes, 99, "; "), joined(r.maps, 99, "; "),
                        joined(r.heroes, 99, "; "), joined(r.graphs, 99), joined(r.entities, 99), joined(r.who, 20, "; "),
                        joined(r.sources), r.first, r.last, r.sample])
    kinds = collections.Counter(r.kind for r in ranked)
    with open(os.path.join(out, "census_top.md"), "w", encoding="utf-8") as f:
        f.write("# Gap census (top 40)\n\n")
        f.write("Rows per kind: " + ", ".join(f"{k} {n}" for k, n in sorted(kinds.items())) + "\n\n")
        f.write("| # | kind | class/id | count | matches | modes | graphs | who / worlds |\n|---|---|---|---|---|---|---|---|\n")
        for i, r in enumerate(ranked[:40], 1):
            who = joined(r.who, 3, "; ") if r.who else joined(r.entities, 4)
            f.write(f"| {i} | {r.kind} | {r.key} | {r.count} | {len(r.matches)} | {joined(r.modes, 4, "; ")} | "
                    f"{joined(r.graphs, 4)} | {who} |\n")
    return ranked


def expand(args, defaults):
    pats = (default_globs() if defaults else []) + list(args)
    out = []
    for p in pats:
        if os.path.isdir(p):
            for ext in ("*.log", "*.err"):
                out += glob.glob(os.path.join(p, "**", ext), recursive=True)
        else:
            out += glob.glob(p, recursive=True)
    return sorted(set(out))


def main(argv):
    ap = argparse.ArgumentParser()
    ap.add_argument("paths", nargs="*")
    ap.add_argument("--out")
    ap.add_argument("--hooks")
    ap.add_argument("--no-defaults", action="store_true")
    a = ap.parse_args(argv)
    a.out = a.out or os.path.dirname(toolpaths.out("census", "census.csv"))
    files = expand(a.paths, not a.no_defaults)
    rows = census(files)
    if a.hooks:
        add_hooks(rows, a.hooks)
    ranked = write(rows, a.out)
    print(f"gapcensus: {len(files)} logs, {len(ranked)} rows -> {a.out}/census.csv, census_top.md")


if __name__ == "__main__":
    main(sys.argv[1:])

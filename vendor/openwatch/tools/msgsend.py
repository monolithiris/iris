"""Every sender and receiver of a game message (a 024 GUID): the graph nodes that name it, and the server code that names it.

usage: python tools/msgsend.py <024 id hex | all> [--refresh] [--names FILE] [--out CSV]

  <id>       one message: prints its status and up to 60 sender/receiver rows; "all" prints the status counts and the
             messages a graph waits on that nothing server-side sends
  --refresh  remake the node rows (go run ./tools/msgsend all, cached in msgsend/raw.tsv of the tools' cache folder)
  --names    a names file holding "guid:<16-digit GUID>": {"summary": "..."} (or "guid:<GUID>": "...") entries, for the
             name column (optional)
  --out      the CSV to write (default coverage/game_messages.csv in the tools' output folder)

Graph rows (tools/msgsend): recv = a node that waits on the message (a GameMessageEntry state), send = any other node that
names it (apply/send nodes) other than a SetVar, with its ClientOnly/ServerOnly flag. Server code: every 0x0240... literal in
the non-test Go under internal/ of the server tree, and the message.* names of data/statescript_ids_174.json (messages the
server raises through the ids table).
CSV columns: id, name, senders, receivers, server_go, status, n_send, n_recv, note. status is server-go (the Go names it),
server:ids-name (the ids table names it), no-sender, client-only-senders (every sender ClientOnly) or graph-sender. The
note column, and a hand-set "no-sender:<reason>" status, are kept from the previous CSV.
Needs: the Go toolchain and the graph store (see tools/internal/gameload) for the node rows.
"""
import argparse
import collections
import csv
import json
import os
import re
import sys

sys.path.insert(0, os.path.dirname(os.path.abspath(__file__)))
import toolpaths  # noqa: E402

GO_GUID = re.compile(r"0x0240[0-9A-Fa-f]{12}")


def ids_named(tree):
    """{GUID: message.* name} from the server tree's ids table."""
    out = {}

    def find(o):
        if isinstance(o, dict):
            for k, v in o.items():
                if k.startswith("message.") and isinstance(v, dict) and str(v.get("value", "")).startswith("0x024"):
                    out["%016X" % int(v["value"], 16)] = k
                else:
                    find(v)
        elif isinstance(o, list):
            for v in o:
                find(v)
    try:
        with open(os.path.join(tree, "data", "statescript_ids_174.json"), encoding="utf-8") as fh:
            find(json.load(fh))
    except (OSError, ValueError):
        pass
    return out


def go_sites(tree):
    """{GUID: ["path:line", ...]} of every 0x0240... literal in the non-test Go under internal/ (path without internal/game/)."""
    out = collections.defaultdict(list)
    base = os.path.join(tree, "internal")
    for root, dirs, files in os.walk(base):
        dirs.sort()
        for f in sorted(files):
            if not f.endswith(".go") or f.endswith("_test.go"):
                continue
            path = os.path.join(root, f)
            rel = os.path.relpath(path, tree).replace(os.sep, "/").replace("internal/game/", "")
            with open(path, encoding="utf-8", errors="replace") as fh:
                for i, line in enumerate(fh, 1):
                    for m in GO_GUID.finditer(line):
                        out[m.group(0)[2:].upper()].append("%s:%d" % (rel, i))
    return out


def names_of(path):
    """{GUID: summary} from a names file (optional)."""
    names = {}
    if not path:
        return names
    try:
        txt = open(path, encoding="utf-8").read()
    except OSError:
        return names
    for m in re.finditer(r'"guid:(0240[0-9A-F]{12})":\s*(\{.*?"summary":\s*"([^"]*)"|"([^"]*)")', txt, re.S):
        names[m.group(1)] = (m.group(3) or m.group(4) or "")[:160]
    return names


def short(e):
    return "%s/n%s%s" % (e[0], e[1], "" if e[4] == "-" else ":" + e[4])


def status(r, go, k_ids=None):
    s = r["send"]
    if go:
        return "server-go"
    if k_ids:
        return "server:ids-name"
    if not s:
        return "no-sender"
    if all(e[4] == "CO" for e in s):
        return "client-only-senders"
    return "graph-sender"


def main(argv):
    ap = argparse.ArgumentParser(description=__doc__.split("\n")[0])
    ap.add_argument("id")
    ap.add_argument("--refresh", action="store_true")
    ap.add_argument("--names")
    ap.add_argument("--out")
    a = ap.parse_args(argv)
    raw = toolpaths.cache("msgsend", "raw.tsv")
    if a.refresh or not os.path.isfile(raw) or not os.path.getsize(raw):
        text = toolpaths.go_run("./tools/msgsend", "all")
        with open(raw, "w", encoding="utf-8", newline="\n") as fh:
            fh.write(text)
    out = a.out or toolpaths.out("coverage", "game_messages.csv")
    tree = toolpaths.server_tree()
    ids, gos, names = ids_named(tree), go_sites(tree), names_of(a.names)
    old = {}
    try:
        for r in csv.DictReader(open(out, encoding="utf-8")):
            old[r["id"]] = r
    except OSError:
        pass
    rows = collections.defaultdict(lambda: {"send": [], "recv": [], "other": []})
    for line in open(raw, encoding="utf-8", errors="replace"):
        p = line.rstrip("\n").split("\t")
        if len(p) < 9:
            continue
        msg, role, g, n, st, cls, fl, path, types = p
        role = "recv" if "Entry" in cls else ("send" if cls != "STUStatescriptActionSetVar" else "other")
        rows[msg][role].append((g, n, st, cls, fl, path, types))
    keys = sorted(set(rows) | set(gos))
    with open(out, "w", newline="", encoding="utf-8") as f:
        w = csv.writer(f)
        w.writerow(["id", "name", "senders", "receivers", "server_go", "status", "n_send", "n_recv", "note"])
        for k in keys:
            r = rows[k]
            i = "%X" % (int(k, 16) & 0xFFFFFFFFFFFF)
            o = old.get(i, {})
            st = status(r, gos[k], ids.get(k))
            if st == "no-sender" and o.get("status", "").startswith("no-sender:"):
                st = o["status"]
            sg = " ".join(gos[k][:8]) or ("ids:" + ids[k] if k in ids else "")
            w.writerow([i, names.get(k, ""), " ".join(sorted(set(short(e) for e in r["send"])))[:600],
                        " ".join(sorted(set(short(e) for e in r["recv"])))[:600], sg, st, len(r["send"]), len(r["recv"]),
                        o.get("note", "")])
    print("wrote %s (%d messages)" % (out, len(keys)))
    if a.id != "all":
        k = "%016X" % (0x0240000000000000 | int(a.id.replace("0x", ""), 16) & 0xFFFFFFFFFFFF)
        r = rows[k]
        print("== %s  %s" % (k, names.get(k, "")))
        print("status:", status(r, gos[k], ids.get(k)), "| go:", " ".join(gos[k]) or "-")
        n = 0
        for role in ("send", "recv"):
            for e in r[role]:
                if n >= 60:
                    break
                n += 1
                print("%s %s/n%s s%s %s %s %s | %s" % (role, e[0], e[1], e[2], e[3], e[4], e[5], e[6][:200]))
    else:
        c = collections.Counter(status(rows[k], gos[k], ids.get(k)) for k in keys)
        print(dict(c))
        print("no-sender (any class): %d" % sum(v for s, v in c.items() if s.startswith("no-sender")))
        wait = [k for k in keys if rows[k]["recv"] and status(rows[k], gos[k], ids.get(k)) in ("no-sender", "client-only-senders")]
        print("waited on, nothing server-side sends (%d): %s" % (len(wait), " ".join("%X" % (int(k, 16) & 0xFFFFFFFFFFFF) for k in wait[:80])))
    return 0


if __name__ == "__main__":
    sys.exit(main(sys.argv[1:]))

"""Diff a client and a server agreement trace: where the two runs of the same graphs with the same input disagree.

usage: python tools/agree.py CLIENT.jsonl SERVER.jsonl [--graph 0x1A2[,0x..]] [--no-entity] [--tol 1e-4] [--from F]
                             [--max 8] [--lag 3] [--events] [--params] [--insts] [--rvars] [--all-states]
                             [--stock-catalog CSV] [--refresh-flags]
       python tools/agree.py --dir DIR [same options]   (every NAME.client.jsonl of DIR with its NAME.server.jsonl)

       --insts: client machine instance index -> graph GUID (inst+ lines carry "i"/"guid"), with frame
       --params: per instance, the vars set when it is created on each side (creator-passed parameters); differences marked
       --events: response mode, ordered change streams per graph from --from (default 1 there) matched within --lag
       --rvars: the server's "rvar" lines (the enemy's synced entity vars fed to the client half), per var
       --all-states: keep the expected one-sided lines (ClientOnly states on the client, ServerOnly on the server)
       --stock-catalog: a CSV of node classes; a row that says "no impl record" names a state class the stock client
                        never makes, so a server-only run of it is expected (optional)
       --refresh-flags: rebuild the cached side flags and launch sites from the current graph store

Both traces are replayed frame by frame (a line sets a var / turns a state on/off / makes an instance); every frame the two
views are compared per (graph, occurrence). An absent variable equals null. Numbers compare within --tol (relative over 1),
bools as 0/1. For each graph the first divergent frame is printed with the differing vars/states; a difference that the other
side shows within --lag frames is tagged "lag +k/-k". Graphs only one side made are listed, those the data makes on one
side only (every launch site ClientOnly or ServerOnly) apart.

How the traces are made. Both halves run a hero body's graphs with the same scripted command-bit input, one command frame
at a time, and write one JSON line per change (k = var, on, off, inst+, inst-, ...; see agree_test.go):
  server half: go test ./internal/game/script/driver -run 'TestDumpAgreementTrace$' -count=1 with OW_AGREE_IN set to the
               input scripts (';' separated; each {"hero": "0x02E..", "frames": N, "inputs": [{"from", "to", "buttons"}]},
               optional "graph", "map", "spawn") and OW_AGREE_OUT to a folder: it writes NAME.server.jsonl per script.
  client half: a client-side runtime of the same graphs writes NAME.client.jsonl in the same line format from the same
               script (it may read the server half's records, such as the own movement and the enemy's vars).

Side flags: the ClientOnly/ServerOnly flags of state nodes and nodes (go run ./tools/gdump --state-flags / --node-flags) and
the launch sites of every graph (go run ./tools/launchers, plain and foreach) are made on first use and kept in agree/ of
the tools' cache folder (toolpaths.cache). Needs: the Go toolchain and the graph store for those (see tools/internal/gameload).
"""
import csv
import json
import os
import sys

sys.path.insert(0, os.path.dirname(os.path.abspath(__file__)))
import toolpaths  # noqa: E402

# The instance's owner variable (runtime.OwnerVar 0x1B): the client binds it from the instance header and keeps no var for it.
OWNER_VAR = 27
IGNORE_OWNER = True

REFRESH = False  # --refresh-flags: remake the cached flag files once in this run
_made = set()


def flag_file(name, make):
    """The cached file agree/NAME, made with make() (its text) when it is missing or --refresh-flags asks."""
    path = toolpaths.cache("agree", name)
    if not os.path.exists(path) or (REFRESH and name not in _made):
        text = make()
        with open(path, "w", encoding="utf-8", newline="\n") as fh:
            fh.write(text)
        _made.add(name)
    return path


def load_nodeflags(path=None):
    """{(graph hex upper, "n<pos>"): "CO"|"SO"}; made on first use by gdump --node-flags."""
    path = path or flag_file("nodeflags.txt", lambda: toolpaths.go_run("./tools/gdump", "--node-flags"))
    out = {}
    for line in open(path, encoding="utf-8"):
        w = line.split()
        if len(w) == 3 and w[2] in ("CO", "SO"):
            out[(w[0].upper(), w[1])] = w[2]
    return out


STOCK_CSV = ""  # --stock-catalog


def load_no_impl(path=None):
    """Class names ("STU_xxxxxxxx") with no client implementation record in the stock catalog CSV (--stock-catalog)."""
    path = path or STOCK_CSV
    out = set()
    if path and os.path.exists(path):
        for row in csv.DictReader(open(path, encoding="utf-8-sig")):
            if "no impl record" in ",".join(str(v) for v in row.values()):
                out.add(row.get("name") or row.get("class") or "")
    return out


ALL_STATES = False  # --all-states keeps the expected one-sided ClientOnly/ServerOnly state lines in the default report


def load_stateflags(path=None):
    """{(graph "0x..", state): "CO"|"SO"|"both"}; made on first use by gdump --state-flags."""
    path = path or flag_file("stateflags.txt", lambda: toolpaths.go_run("./tools/gdump", "--state-flags"))
    out = {}
    for line in open(path, encoding="utf-8"):
        w = line.split()
        if len(w) == 3 and w[2] in ("CO", "SO", "both"):
            out["0x" + w[0]] = out.get("0x" + w[0], {})
            out["0x" + w[0]][int(w[1])] = w[2]
    return out


def events_of(frames, key, start, flags=None, dropped=None):
    """The change stream of one (g, o) from frame start: [(frame, kind, id, value)] (owner var dropped). Dropped as expected
    one-sided (counted in dropped["co"/"so"/"null"]): state changes of ClientOnly/ServerOnly state nodes (flags), and a null
    write over an absent variable."""
    out = []
    cur = {}
    for f in sorted(frames):
        for j in frames[f]:
            if (j["g"], j["o"]) != key or j["k"] in ("inst+", "inst-"):
                continue
            if j["k"] == "var":
                if j["id"] == OWNER_VAR and IGNORE_OWNER:
                    continue
                absent = j["id"] not in cur
                if j["v"] is None:
                    cur.pop(j["id"], None)
                else:
                    cur[j["id"]] = j["v"]
                if f < start:
                    continue
                if j["v"] is None and absent:
                    if dropped is not None:
                        dropped["null"] = dropped.get("null", 0) + 1
                    continue
                out.append((f, "var", j["id"], j["v"]))
            else:
                if f < start:
                    continue
                fl = (flags or {}).get(key[0], {}).get(j["s"])
                if fl in ("CO", "SO"):
                    if dropped is not None:
                        dropped[fl.lower()] = dropped.get(fl.lower(), 0) + 1
                    continue
                out.append((f, j["k"], j["s"], j.get("c")))
    return out


def match_streams(ce, se, tol, lag):
    """(first unmatched client change or None, first unmatched server change or None) of two change streams."""
    used = [False] * len(se)
    first_c = None
    for e in ce:
        hit = next((i for i, x in enumerate(se) if not used[i] and x[1] == e[1] and x[2] == e[2]
                    and abs(x[0] - e[0]) <= lag and (e[1] != "var" or same(x[3], e[3], tol))), None)
        if hit is None:
            first_c = e
            break
        used[hit] = True
    first_s = next((x for i, x in enumerate(se) if not used[i] and (first_c is None or x[0] <= first_c[0])), None)
    return first_c, first_s


def compare_events(cpath, spath, graphs=None, no_entity=False, tol=1e-4, start=1, most=8, lag=3, out=sys.stdout):
    """Response mode: compare what each graph changed from frame start on (the reaction to the input), as ordered change
    streams; a change matches the other side's same change within lag frames. Prints per graph the first unmatched change,
    and the headline per graph and per state (on/off stream of one state of one graph occurrence)."""
    cm, cf = load(cpath)
    sm, sf = load(spath)
    flags = load_stateflags()
    dc, ds = {}, {}
    keys = set()
    for fr in (cf, sf):
        for f in fr.values():
            keys |= {(j["g"], j["o"]) for j in f}
    if graphs:
        keys = {k for k in keys if k[0] in graphs or (k[0] == "entity" and not no_entity)}
    if no_entity:
        keys = {k for k in keys if k[0] != "entity"}
    name = os.path.basename(cpath).replace(".client.jsonl", "")
    print(f"== {name} (response from frame {start}): hero {cm.get('hero')}", file=out)
    rows = []
    quiet = 0
    st_agree = st_bad = 0
    for key in sorted(keys):
        ce, se = events_of(cf, key, start, flags, dc), events_of(sf, key, start, flags, ds)
        if not ce and not se:
            quiet += 1
            continue
        first_c, first_s = match_streams(ce, se, tol, lag)
        for sid in sorted({e[2] for e in ce + se if e[1] in ("on", "off")}):
            a, b = match_streams([e for e in ce if e[1] in ("on", "off") and e[2] == sid],
                                 [e for e in se if e[1] in ("on", "off") and e[2] == sid], tol, lag)
            if a is None and b is None:
                st_agree += 1
            else:
                st_bad += 1
        if first_c is None and first_s is None:
            rows.append((10**9, key, len(ce), len(se), None, None))
        else:
            f = min(x[0] for x in (first_c, first_s) if x)
            rows.append((f, key, len(ce), len(se), first_c, first_s))
    agree = [r for r in rows if r[4] is None and r[5] is None]
    bad = sorted(r for r in rows if r not in agree)
    print(f"  graphs changing: {len(rows)} (agree {len(agree)}, diverge {len(bad)}); quiet both sides {quiet}", file=out)
    print(f"  states changing: {st_agree + st_bad} (agree {st_agree}, diverge {st_bad})", file=out)
    print(f"  dropped as expected one-sided: ClientOnly states client {dc.get('co', 0)} server {ds.get('co', 0)}, "
          f"ServerOnly states client {dc.get('so', 0)} server {ds.get('so', 0)}, "
          f"null writes over absent vars client {dc.get('null', 0)} server {ds.get('null', 0)}", file=out)
    for f, key, nc, ns, c, s in bad[:most]:
        print(f"  {key[0]}#{key[1]}: first divergence frame {f} (changes client {nc} server {ns})", file=out)
        if c:
            print(f"    client only: f{c[0]} {c[1]} {c[2]} = {json.dumps(c[3])}", file=out)
        if s:
            print(f"    server only: f{s[0]} {s[1]} {s[2]} = {json.dumps(s[3])}", file=out)
    return bad


def load_sites(path=None):
    """Data flags of who makes what: graph -> set of launch-site flags; graph -> element var ids of its ClientOnly for-each.
    From the launchers output (every launch site, then the "foreach" lines), made on first use."""
    path = path or flag_file("sites.txt", lambda: toolpaths.go_run("./tools/launchers") + toolpaths.go_run("./tools/launchers", "foreach"))
    launch, scopes = {}, {}
    for line in open(path, encoding="utf-8"):
        w = line.split()
        if len(w) > 7 and w[1] == "<-":
            launch.setdefault("0x%X" % int(w[0], 16), set()).add(w[7] if w[7] in ("ClientOnly", "ServerOnly") else "both")
        elif w[:1] == ["foreach"] and "co=true" in w[5:6] and "var=map[" in line:
            ident = line.rsplit("m_identifier:", 1)[-1].split("]")[0]
            scopes.setdefault("0x%X" % int(w[2], 16), set()).add(int(ident))
    return launch, scopes


def by_design(keys, frames, side, sites):
    """Keys one side makes by the data alone: graphs every launch site of which is the side's own (ClientOnly on the client,
    ServerOnly on the server), and on the client the element scopes (occurrence > 0) of a ClientOnly for-each, known by its
    element variable."""
    launch, scopes = sites
    own = "ClientOnly" if side == "client" else "ServerOnly"
    found = {k for k in keys if launch.get(k[0]) == {own}}
    if side == "client":
        for line in (x for fr in (frames.values() if isinstance(frames, dict) else frames) for x in fr):
            if isinstance(line, dict) and line.get("k") == "var" and line.get("o", 0) > 0 and line.get("id") in scopes.get(line.get("g"), ()):
                if (line["g"], line["o"]) in keys:
                    found.add((line["g"], line["o"]))
    return found


def load(path):
    meta, frames = None, {}
    for line in open(path, encoding="utf-8"):
        line = line.strip()
        if not line:
            continue
        j = json.loads(line)
        if j.get("k") == "meta":
            meta = j
            continue
        if j.get("k") in ("pos", "pools"):  # pools: own component 51 fed to the client half; pos: the own body's movement record (server half), fed to the client half, not compared
            continue
        if j.get("k") == "rvar":  # the enemy's synced entity vars (server half), fed to the client's enemy, not compared
            RVARS.setdefault(path, []).append(j)
            continue
        frames.setdefault(j["f"], []).append(j)
    return meta, frames


def replay(frames, n):
    """views[f] = {(g, o): (vars dict, states dict)} after frame f (0..n)."""
    cur, views = {}, []
    for f in range(n + 1):
        for j in frames.get(f, []):
            key = (j["g"], j["o"])
            k = j["k"]
            if j.get("h"):  # vr4: a hidden in-frame begin/end cycle (agree.rs "h":1) leaves the visible state as it was
                continue
            if k == "inst+":
                cur[key] = ({}, {})
            elif k == "inst-":
                cur.pop(key, None)
            else:
                vs, st = cur.setdefault(key, ({}, {}))
                if k == "var":
                    if j["v"] is None:
                        vs.pop(j["id"], None)
                    else:
                        vs[j["id"]] = j["v"]
                elif k == "on":
                    st[j["s"]] = j["c"]
                elif k == "off":
                    st.pop(j["s"], None)
        views.append({k: (dict(v[0]), dict(v[1])) for k, v in cur.items()})
    return views


def num(v):
    if isinstance(v, bool):
        return float(v)
    if isinstance(v, (int, float)):
        return float(v)
    return None


def same(a, b, tol):
    if a is None and b is None:
        return True
    na, nb = num(a), num(b)
    if na is not None and nb is not None:
        return abs(na - nb) <= tol * max(1.0, abs(na), abs(nb))
    if (a is None) != (b is None):
        # null equals a zero number / false, as the client's equality does
        other = b if a is None else a
        n = num(other)
        return n is not None and n == 0.0
    if isinstance(a, list) and isinstance(b, list):
        return len(a) == len(b) and all(same(x, y, tol) for x, y in zip(a, b))
    return a == b


def writers(frames, n):
    """ws[f] = {(g, o, id): writer} after frame f: the last "w" (graph, node pos, class of the node that wrote it)."""
    cur, ws = {}, []
    for f in range(n + 1):
        for j in frames.get(f, []):
            if j.get("k") == "var" and "w" in j:
                cur[(j["g"], j["o"], j["id"])] = j["w"]
        ws.append(dict(cur))
    return ws


def wtag(key, ident, f, cw, sw):
    a, b = cw[f].get((key[0], key[1], ident)), sw[f].get((key[0], key[1], ident))
    if a is None and b is None:
        return ""
    return f"[w client {a or '-'} | server {b or '-'}]"


def diffs(cv, sv, tol):
    """Differences of one (g, o) at one frame: list of (what, id, client, server)."""
    out = []
    cvars, cst = cv if cv else ({}, {})
    svars, sst = sv if sv else ({}, {})
    for vid in sorted(set(cvars) | set(svars)):
        if vid == OWNER_VAR and IGNORE_OWNER:
            continue
        a, b = cvars.get(vid), svars.get(vid)
        if not same(a, b, tol):
            out.append(("var", vid, a, b))
    for s in sorted(set(cst) | set(sst)):
        if (s in cst) != (s in sst):
            out.append(("state", s, cst.get(s, "-"), sst.get(s, "-")))
    return out


def lag_of(item, key, f, cviews, sviews, lag, tol):
    what, ident, a, b = item
    for k in range(1, lag + 1):
        for sign in (1, -1):
            g = f + sign * k
            if g < 0 or g >= len(sviews):
                continue
            sv = sviews[g].get(key)
            if sv is None:
                continue
            if what == "var" and same(a, sv[0].get(ident), tol):
                return f"lag {'+' if sign > 0 else '-'}{k} (server)"
            if what == "state" and (ident in sv[1]) == (a != "-"):
                return f"lag {'+' if sign > 0 else '-'}{k} (server)"
    return ""


def hidden_counts(frames):
    """Hidden begin/end cycles (lines with "h":1): {(g, o, s): [frames, one per cycle]}."""
    out = {}
    for f, lines in frames.items():
        for j in lines:
            if j.get("h") and j["k"] == "on":
                out.setdefault((j["g"], j["o"], j["s"]), []).append(f)
    return out


def compare_hidden(cf, sf, keys, lag, most, out):
    """Hidden cycles (a state that began and ended inside one frame, "h":1 lines): per state the cycles each side shows, a
    cycle matching the other side's within lag frames. Prints the states with unmatched cycles."""
    hc, hs = hidden_counts(cf), hidden_counts(sf)
    rows = []
    for k in sorted(set(hc) | set(hs)):
        if (k[0], k[1]) not in keys:
            continue
        c, s = list(hc.get(k, [])), list(hs.get(k, []))
        for f in list(c):
            m = next((x for x in s if abs(x - f) <= lag), None)
            if m is not None:
                c.remove(f)
                s.remove(m)
        if c or s:
            rows.append((min(c + s), k, c, s))
    total = sum(len(v) for v in hc.values()), sum(len(v) for v in hs.values())
    print(f"  hidden cycles: client {total[0]} server {total[1]}; unmatched states {len(rows)}", file=out)
    for f, k, c, s in sorted(rows)[:most]:
        print(f"    {k[0]}#{k[1]} s{k[2]}: client only {c[:6]} server only {s[:6]}", file=out)
    return rows


def compare(cpath, spath, graphs=None, no_entity=False, tol=1e-4, start=0, most=8, lag=3, out=sys.stdout):
    cm, cf = load(cpath)
    sm, sf = load(spath)
    n = min(cm["frames"], sm["frames"])
    cviews, sviews = replay(cf, n), replay(sf, n)
    cw, sw = writers(cf, n), writers(sf, n)
    keys = set()
    for v in cviews + sviews:
        keys |= set(v)
    if graphs:
        keys = {k for k in keys if k[0] in graphs or (k[0] == "entity" and not no_entity)}
    if no_entity:
        keys = {k for k in keys if k[0] != "entity"}
    only_c = sorted({k for k in keys if any(k in v for v in cviews) and not any(k in v for v in sviews)})
    only_s = sorted({k for k in keys if any(k in v for v in sviews) and not any(k in v for v in cviews)})
    name = os.path.basename(cpath).replace(".client.jsonl", "")
    print(f"== {name}: hero {cm.get('hero')} frames {n} keys {len(keys)}", file=out)
    sites = load_sites()
    design_c, design_s = by_design(set(only_c), cf, "client", sites), by_design(set(only_s), sf, "server", sites)
    if design_c or design_s:
        print(f"  by data (side-only launch / ClientOnly for-each scopes): client {len(design_c)}, server {len(design_s)}", file=out)
    only_c, only_s = [k for k in only_c if k not in design_c], [k for k in only_s if k not in design_s]
    keys -= design_c | design_s
    if only_c:
        print(f"  only client made: {', '.join(f'{g}#{o}' for g, o in only_c[:20])}", file=out)
    if only_s:
        print(f"  only server made: {', '.join(f'{g}#{o}' for g, o in only_s[:20])}", file=out)
    first = []
    # A state only the side that runs it shows is EXPECTED by registration side (gdump --state-flags: ClientOnly state on
    # the client with the server "-", ServerOnly on the server with the client "-"); --all-states keeps them.
    flags = {} if ALL_STATES else load_stateflags()
    nflags = {} if ALL_STATES else load_nodeflags()
    # State classes the stock client has no implementation record for (--stock-catalog: "no impl record
    # (class not instantiated by this client)", e.g. STUStatescriptStateClientOnlySharedVars Share a value): the client never makes these states (ours
    # drops them as non-nodes too), so a server-only run of one is EXPECTED.
    no_impl = set() if ALL_STATES else load_no_impl()
    expected = [0]

    def side_node(w, flag):
        # a writer "0xG nP Class" whose node is ClientOnly/ServerOnly (gdump --node-flags)
        p = (w or "").split()
        return len(p) >= 2 and nflags.get((p[0].upper().replace("0X", ""), p[1])) == flag

    def real(key, f, d):
        fl = flags.get(key[0], {})
        keep = []
        for item in d:
            what, ident, a, b = item
            one_sided = what == "state" and ((fl.get(ident) == "CO" and b == "-") or (fl.get(ident) == "SO" and a == "-")
                                             or (a == "-" and b in no_impl))
            if what == "var" and not one_sided:
                wc, ws = cw[f].get((key[0], key[1], ident)), sw[f].get((key[0], key[1], ident))
                one_sided = (b is None and side_node(wc, "CO")) or (a is None and side_node(ws, "SO"))
            if one_sided:
                expected[0] += 1
                continue
            keep.append(item)
        return keep

    for key in sorted(keys - set(only_c) - set(only_s)):
        bad = 0
        firstf = None
        for f in range(start, n + 1):
            d = real(key, f, diffs(cviews[f].get(key), sviews[f].get(key), tol))
            if d:
                bad += 1
                if firstf is None:
                    firstf = (f, d)
        if firstf:
            first.append((firstf[0], key, bad, firstf[1]))
    first.sort()
    agree = len(keys) - len(only_c) - len(only_s) - len(first)
    print(f"  agreeing graphs {agree}, diverging {len(first)} (expected one-sided state-frames dropped: {expected[0]})", file=out)
    for f, key, bad, d in first[:most]:
        print(f"  {key[0]}#{key[1]}: first divergence frame {f} ({bad} frames differ)", file=out)
        for item in d[:6]:
            what, ident, a, b = item
            tag = lag_of(item, key, f, cviews, sviews, lag, tol)
            wt = wtag(key, ident, f, cw, sw) if what == "var" else ""
            print(f"    {what} {ident}: client {json.dumps(a)} server {json.dumps(b)} {tag} {wt}".rstrip(), file=out)
    compare_hidden(cf, sf, keys - set(only_c) - set(only_s), lag, most, out)
    return first


def params_of(frames):
    """{(g, o): (creation frame, {var id: value})}: the vars an instance has when its first state turns on (the
    parameters its creator passed: var lines of the inst+ frame up to the first state line)."""
    out, seen, born = {}, {}, {}
    for f in sorted(frames):
        for j in frames[f]:
            key = (j["g"], j["o"])
            k = j["k"]
            if k == "inst+":
                out[key] = (f, {})
                seen[key] = False
                born[key] = f
            elif key in out and not seen[key] and born[key] == f:
                if k == "var" and j["v"] is not None:
                    out[key][1][j["id"]] = j["v"]
                elif k in ("on", "off"):
                    seen[key] = True
    return out


def compare_params(cpath, spath, graphs=None, tol=1e-4, most=8, **_):
    """--params: per instance, the creation-time vars on each side (client vs server), differing ones marked."""
    cp, sp = params_of(load(cpath)[1]), params_of(load(spath)[1])
    print("== params %s" % os.path.basename(cpath).replace(".client.jsonl", ""))
    for key in sorted(set(cp) | set(sp), key=lambda k: (k[0], k[1])):
        if graphs and key[0] not in graphs:
            continue
        cf, cv = cp.get(key, (None, None))
        sf, sv = sp.get(key, (None, None))
        if cv is None or sv is None:
            print("%s #%s: only %s made it (f%s)" % (key[0], key[1], "client" if sv is None else "server", cf if sv is None else sf))
            continue
        bad = []
        for v in sorted(set(cv) | set(sv)):
            if IGNORE_OWNER and v == OWNER_VAR:
                continue
            a, b = cv.get(v), sv.get(v)
            if not same(a, b, tol):
                bad.append("var%s client=%s server=%s" % (v, "unset" if a is None else a, "unset" if b is None else b))
        print("%s #%s f%s/f%s: %d client params, %d server params%s" % (key[0], key[1], cf, sf, len(cv), len(sv),
              "" if not bad else " | DIFF " + "; ".join(bad[:most]) + (" ..." if len(bad) > most else "")))


def list_insts(c, s, **opts):
    """--insts: every client instance creation: frame, machine index i, graph key, ordinal, full GUID."""
    print("== %s (client instance index -> graph)" % os.path.basename(c).replace(".client.jsonl", ""))
    with open(c, encoding="utf-8") as fh:
        for line in fh:
            j = json.loads(line)
            if j.get("k") == "inst+" and (not opts.get("graphs") or j["g"] in opts["graphs"]):
                print("  f%-4d i%-3s %-8s o%d %s" % (j["f"], j.get("i", "?"), j["g"], j["o"], j.get("guid", "")))


RVARS = {}


def show_rvars(c, s, **opts):
    """--rvars: the server's "rvar" lines (enemy entity vars fed to the client half's enemy), after frame 0: one line
    per var with change count, first/last frame and last value; frame 0 counted only."""
    load(s)
    lines = RVARS.get(s, [])
    print("== %s rvars: %d at f0, %d later" % (os.path.basename(s).replace(".server.jsonl", ""),
          sum(1 for j in lines if j["f"] == 0), sum(1 for j in lines if j["f"] > 0)))
    by = {}
    for j in lines:
        if j["f"] > 0 and j["f"] >= opts.get("start", 0):
            by.setdefault(j["id"], []).append(j)
    for v, js in sorted(by.items()):
        print("  var %-6s x%-4d f%d..f%d last %s" % (v, len(js), js[0]["f"], js[-1]["f"], json.dumps(js[-1]["v"])))


def main(argv):
    rv = "--rvars" in argv
    argv = [a for a in argv if a != "--rvars"]
    insts = "--insts" in argv
    argv = [a for a in argv if a != "--insts"]
    params = "--params" in argv
    argv = [a for a in argv if a != "--params"]
    events = "--events" in argv
    argv = [a for a in argv if a != "--events"]
    opts = {"graphs": None, "no_entity": False, "tol": 1e-4, "start": 0, "most": 8, "lag": 3}
    pos, d = [], None
    i = 0
    while i < len(argv):
        a = argv[i]
        if a == "--graph":
            i += 1
            opts["graphs"] = {("0x%X" % (int(g, 16) & 0xFFFFFFFF)) for g in argv[i].split(",")}
        elif a == "--no-entity":
            opts["no_entity"] = True
        elif a == "--all-states":
            global ALL_STATES
            ALL_STATES = True
        elif a == "--tol":
            i += 1
            opts["tol"] = float(argv[i])
        elif a == "--from":
            i += 1
            opts["start"] = int(argv[i])
        elif a == "--max":
            i += 1
            opts["most"] = int(argv[i])
        elif a == "--lag":
            i += 1
            opts["lag"] = int(argv[i])
        elif a == "--stock-catalog":
            i += 1
            global STOCK_CSV
            STOCK_CSV = argv[i]
        elif a == "--refresh-flags":
            global REFRESH
            REFRESH = True
        elif a == "--dir":
            i += 1
            d = argv[i]
        else:
            pos.append(a)
        i += 1
    if d:
        for f in sorted(os.listdir(d)):
            if f.endswith(".client.jsonl"):
                s = os.path.join(d, f.replace(".client.jsonl", ".server.jsonl"))
                if os.path.exists(s):
                    (show_rvars if rv else list_insts if insts else compare_params if params else compare_events if events else compare)(os.path.join(d, f), s, **opts)
    elif len(pos) == 2:
        (show_rvars if rv else list_insts if insts else compare_params if params else compare_events if events else compare)(pos[0], pos[1], **opts)
    else:
        print(__doc__)
        return 2
    return 0


if __name__ == "__main__":
    sys.exit(main(sys.argv[1:]))

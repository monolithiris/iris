#!/usr/bin/env python3
"""Capacity and soak figures of the game server on this machine, by the load run (internal/game/e2e TestLoadMatches).

  tools/capacity.py run OUT [--matches 1,2,4,8] [--seconds 60] [--rounds 1] [--disturb SECONDS] [--ping 40 --jitter 5 --loss 0.01] [--gogc 400]
  tools/capacity.py report OUT   the table of what OUT holds, again

The test binary is built once into OUT, so each row runs the same code. Set GOTMPDIR, GOCACHE, OW_INSTALL (or OW174_INSTALL) and OPENWATCH_CACHE as a
load run needs them. GOGC and GOMEMLIMIT are the game server's own (internal/app/tuning.go), which a test binary does not set itself.
"""
import argparse
import os
import pathlib
import re
import statistics
import subprocess
import sys

ROOT = pathlib.Path(__file__).resolve().parent.parent
HEAD = re.compile(
    r"^(?P<at>[\d.]+) .*?(?P<ticks>\d+) ticks in (?P<secs>\d+) s: (?P<mean>[\d.]+) ms each, p50 (?P<p50>[\d.]+), p99 (?P<p99>[\d.]+), "
    r"p99\.9 (?P<p999>[\d.]+), slowest (?P<slowest>[\d.]+) ms, (?P<slow>\d+) took longer than a tick, (?P<missed>\d+) skipped; "
    r"began late p99 (?P<latep99>[\d.]+), most (?P<latemost>[\d.]+) ms; datagrams waited p99 (?P<dgp99>[\d.]+), most (?P<dgmost>[\d.]+) ms"
    r".*?\((?P<gcs>\d+) garbage collections, (?P<paused>[\d.]+) ms paused\).*?; "
    r"(?P<label>match [0-9A-F]{4}) (?P<whole>[\d.]+) ms each with its datagrams")
MEM = re.compile(r"^LOADMEM ([\d.]+) heap (\d+) inuse (\d+) sys (\d+) gcs (\d+) pausedms ([\d.]+) worstpausems ([\d.]+) gccpu ([\d.]+) usercpu ([\d.]+) goroutines (\d+)")
MARK = re.compile(r"^LOADMARK ([\d.]+) (.*)")


def parse(path):
    windows, mems, marks = [], [], []
    for line in open(path, encoding="utf8", errors="replace"):
        if m := HEAD.match(line):
            w = {k: (v if k == "label" else float(v)) for k, v in m.groupdict().items()}
            w["begin"] = w["at"] - w["secs"]
            windows.append(w)
        elif m := MEM.match(line):
            mems.append([float(x) for x in m.groups()])
        elif m := MARK.match(line):
            marks.append((float(m[1]), m[2]))
    return windows, mems, marks


def fight_at(marks):
    return next((at for at, what in marks if what == "fight"), None)


def summary(windows):
    """Worst and mean across the windows given."""
    if not windows:
        return None
    ticks = sum(w["ticks"] for w in windows)
    missed = sum(w["missed"] for w in windows)
    return {
        "mean": sum(w["mean"] * w["ticks"] for w in windows) / ticks,
        "p99": max(w["p99"] for w in windows),
        "p999": max(w["p999"] for w in windows),
        "slowest": max(w["slowest"] for w in windows),
        "slow%": 100 * sum(w["slow"] for w in windows) / ticks,
        "missed%": 100 * missed / (ticks + missed),
        "latep99": max(w["latep99"] for w in windows),
        "latemost": max(w["latemost"] for w in windows),
        "dgmost": max(w["dgmost"] for w in windows),
    }


def row(path):
    windows, mems, marks = parse(path)
    fight = fight_at(marks)
    if fight is None:
        return None
    inside = [w for w in windows if w["begin"] >= fight]
    s = summary(inside)
    if not s:
        return None
    labels = {w["label"] for w in inside}
    s["matches"] = len(labels)
    # what each match asks for if it ran every tick, and what its goroutine got: a goroutine holds one core at most
    whole = [w for w in inside]
    ticks = sum(w["ticks"] for w in whole)
    s["whole"] = sum(w["whole"] * w["ticks"] for w in whole) / ticks
    s["demand"] = s["whole"] * 62.5 / 1000
    s["busy"] = sum(w["whole"] * w["ticks"] for w in whole) / 1000 / sum(w["secs"] for w in whole)
    if mems:
        s["paused"] = statistics.mean(m[5] for m in mems)
        s["worstpause"] = max(m[6] for m in mems)
        s["sys"] = mems[-1][3]
        s["heap"] = mems[-1][1]
        if len(mems) > 1:
            span = mems[-1][0] - mems[0][0]
            s["gccores"] = (mems[-1][7] - mems[0][7]) / span
            s["usercores"] = (mems[-1][8] - mems[0][8]) / span
    return s


def report(out):
    print("matches | tick ms: mean p99 p99.9 worst | whole ms | >16ms% skipped% | late ms: p99 most | per match, cores: asked got | process cores: user gc | pause: worst, ms per 10s | MB: heap sys | file")
    files = sorted(pathlib.Path(out).glob("*.log"))
    for f in files:
        s = row(f)
        if not s:
            print(f"{f.name}: no fight windows")
            continue
        print("%2d | %5.2f %5.2f %5.2f %6.1f | %5.2f | %5.2f %5.2f | %6.2f %6.1f | %4.2f %4.2f | %5.2f %4.2f | %5.2f %6.1f | %5d %5d | %s" % (
            s["matches"], s["mean"], s["p99"], s["p999"], s["slowest"], s["whole"], s["slow%"], s["missed%"], s["latep99"], s["latemost"],
            s["demand"], s["busy"], s.get("usercores", 0), s.get("gccores", 0), s.get("worstpause", 0), s.get("paused", 0), s.get("heap", 0), s.get("sys", 0), f.name))
    for f in files:
        disturbance(f)
        memory(f)


def spans(marks):
    opened, out = {}, []
    for at, what in marks:
        word = what.split()
        if len(word) > 1 and word[1] == "begin":
            opened[word[0]] = at
        elif len(word) > 1 and word[1] == "end" and word[0] in opened:
            out.append((word[0], opened.pop(word[0]), at))
    return out


def disturbance(path):
    """The windows overlapping each kind of disturbance, against those overlapping none. The stalled match's are apart."""
    windows, _, marks = parse(path)
    fight = fight_at(marks)
    all_spans = spans(marks)
    if fight is None or not all_spans:
        return
    inside = [w for w in windows if w["begin"] >= fight]
    victim = next((what.split(" ", 1)[1] for _, what in marks if what.startswith("victim ")), "")
    print(f"-- {path.name}: disturbance (stalled match: {victim}; a window counts when it overlaps one; others = the other matches)")

    def overlap(w, kinds):
        return any(kind in kinds and w["begin"] < end and w["at"] > begin for kind, begin, end in all_spans)

    def show(name, ws):
        s = summary(ws)
        if s:
            print("  %-14s windows %4d: tick mean %5.2f p99 %5.2f worst %6.1f, >16ms %5.2f%%, skipped %5.2f%%, late p99 %5.2f most %6.1f" % (
                name, len(ws), s["mean"], s["p99"], s["slowest"], s["slow%"], s["missed%"], s["latep99"], s["latemost"]))

    kinds = {k for k, _, _ in all_spans}
    quiet = [w for w in inside if not overlap(w, kinds)]
    show("quiet others", [w for w in quiet if w["label"] != victim])
    show("quiet victim", [w for w in quiet if w["label"] == victim])
    for k in sorted(kinds):
        show(k + " others", [w for w in inside if overlap(w, {k}) and w["label"] != victim])
    show("stall victim", [w for w in inside if overlap(w, {"stall"}) and w["label"] == victim])


def memory(path):
    _, mems, _ = parse(path)
    if len(mems) < 6:
        return
    tenth = max(len(mems) // 10, 1)
    first, last = mems[tenth], mems[-1]
    hours = (last[0] - first[0]) / 3600
    if hours <= 0:
        return
    print(f"-- {path.name}: memory, from {tenth} windows in to the end: heap {first[1]:.0f} -> {last[1]:.0f} MB, sys {first[3]:.0f} -> {last[3]:.0f} MB "
          f"({(last[3] - first[3]) / hours:.0f} MB/h); goroutines {first[9]:.0f} -> {last[9]:.0f}; worst pause {max(m[6] for m in mems):.2f} ms, "
          f"a window's median worst {statistics.median(m[6] for m in mems):.2f} ms; collections per window {statistics.median(m[4] for m in mems):.0f}")


def run(a):
    out = pathlib.Path(a.out)
    out.mkdir(parents=True, exist_ok=True)
    binary = out / "load.test"
    subprocess.run(["go", "test", "-c", "-o", str(binary), "./internal/game/e2e"], cwd=ROOT, check=True)
    env = dict(os.environ, GOGC=str(a.gogc), GOMEMLIMIT=a.gomemlimit, LOAD_SECONDS=str(a.seconds), LOAD_PING_MS=str(a.ping), LOAD_JITTER_MS=str(a.jitter), LOAD_LOSS=str(a.loss))
    if a.disturb:
        env["LOAD_DISTURB"] = str(a.disturb)
    tag = a.tag or ("s%d" % a.seconds)
    for r in range(a.rounds):
        for m in a.matches.split(","):
            log = out / f"m{int(m):02d}_{tag}_r{r}.log"
            env["LOAD_MATCHES"] = m
            profile = []
            if a.profile:  # what the ticks run and what they wait for, and how much of the process the test's own games take
                stem = str(log.with_suffix("").resolve())
                profile = ["-test.cpuprofile", stem + ".cpu", "-test.mutexprofile", stem + ".mutex", "-test.mutexprofilefraction", "1", "-test.blockprofile", stem + ".block", "-test.blockprofilerate", "1000000"]
            with open(log, "w", encoding="utf8") as f:
                code = subprocess.run([str(binary.resolve()), "-test.run", "^TestLoadMatches$", "-test.v", "-test.count=1", "-test.timeout", "3h"] + profile,
                                      cwd=ROOT / "internal/game/e2e", env=env, stdout=f, stderr=subprocess.STDOUT).returncode
            print(f"{log.name}: exit {code}", flush=True)
    report(out)


def main():
    p = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
    sub = p.add_subparsers(dest="cmd", required=True)
    r = sub.add_parser("run")
    r.add_argument("out")
    r.add_argument("--matches", default="1,2,4,8")
    r.add_argument("--seconds", type=float, default=60)
    r.add_argument("--rounds", type=int, default=1)
    r.add_argument("--disturb", type=float, default=0)
    r.add_argument("--ping", type=float, default=40)
    r.add_argument("--jitter", type=float, default=5)
    r.add_argument("--loss", type=float, default=0.01)
    r.add_argument("--gogc", type=int, default=400)
    r.add_argument("--gomemlimit", default="8GiB")
    r.add_argument("--tag", default="")
    r.add_argument("--profile", action="store_true")
    q = sub.add_parser("report")
    q.add_argument("out")
    a = p.parse_args()
    if a.cmd == "run":
        run(a)
    else:
        report(a.out)


if __name__ == "__main__":
    sys.exit(main())

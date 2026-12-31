"""Rank the slowest Go tests, to show which ones to speed up.

    python tools/slowtests.py PACKAGE... [--timeout 40m] [--out DIR] [--top N] [--min SECONDS] [--pkg REGEX]
    python tools/slowtests.py FILE|- [--top N] [--min SECONDS] [--pkg REGEX]

Given packages, it runs go test -json -count=1 on them through tools/go.py, with GOFLAGS from the environment (-p=6
added when it names no -p), and keeps the events and the report in DIR (default logs/) as slowtests-<time>.jsonl and
slowtests-<time>.txt. Given one file of go test -json lines (a file that exists or any name ending in .jsonl, or - for
stdin), such as the gate's .git/openwatch-gate/tests.jsonl, it only reports.

The report: the slowest top-level tests with their seconds, PASS/FAIL/SKIP, "par" when the test called t.Parallel (its
seconds then overlap other tests') and its slowest subtests under it; the tests still running when the events end (a
timeout, a panic or a run stopped by hand); each package's seconds, result and test count, and their sum; and the
compiler's message for a package that failed its build.
"""
import argparse
import json
import os
import re
import subprocess
import sys
import time
from collections import Counter, defaultdict
from datetime import datetime

HERE = os.path.dirname(os.path.abspath(__file__))
ROOT = os.path.dirname(HERE)
SUBTESTS = 3  # the slowest subtests shown under each test


def parse(lines):
    """(tests, packages) of go test -json lines: dicts by (package, test) and by package of secs, result (PASS, FAIL,
    SKIP; RUNNING when it never ended; PAUSED for a test still waiting in t.Parallel at the end), start (None while
    paused), last (the time of the package's last event), par (the test called t.Parallel), and for a package note
    (timed out, panic, fatal error or build failed) and build (the compiler's message when it failed its build)."""
    tests, packages, builds = {}, {}, defaultdict(str)
    for line in lines:
        try:
            ev = json.loads(line) if line.startswith("{") else {}
        except ValueError:
            ev = {}  # the cut last line of a killed run
        pkg, name, action = ev.get("Package"), ev.get("Test"), ev.get("Action")
        if action == "build-output":
            builds[ev.get("ImportPath")] += ev.get("Output", "")
        if not pkg:
            continue  # build lines name only what was built; the package's own fail follows them
        now = datetime.fromisoformat(ev["Time"]).timestamp()
        fresh = {"secs": 0.0, "result": "RUNNING", "par": False, "start": now}
        p = packages.setdefault(pkg, dict(fresh, note="", build="", last=now))
        p["last"] = max(p["last"], now)
        rec = tests.setdefault((pkg, name), fresh) if name else p
        if action == "output" and ev["Output"].startswith(("panic: ", "fatal error: ")):
            # The latest such line says what ended the test binary; the tests it cut off get no end event.
            # shortcut: a test that prints such a line itself still marks its package when the package fails for
            # another reason; if that shows up, take only a line that a goroutine dump follows.
            p["note"] = "timed out" if "test timed out" in ev["Output"] else ev["Output"].split(":")[0]
        elif action in ("pass", "fail", "skip"):
            rec.update(secs=ev.get("Elapsed", 0.0), result=action.upper())
            if ev.get("FailedBuild"):
                # It names the build that failed, which can be a package this one imports.
                p.update(note="build failed", build=builds[ev["FailedBuild"]])
        elif action == "pause":
            # Like the testing package's own times: a parallel test's waiting is not its time.
            rec.update(secs=rec["secs"] + now - rec["start"], par=True, start=None)
        elif action == "cont":
            rec["start"] = now
    for (pkg, _), t in tests.items():
        if t["result"] == "RUNNING" and t["start"] is None:
            t["result"] = "PAUSED"
        elif t["result"] == "RUNNING":
            t["secs"] += packages[pkg]["last"] - t["start"]
    for p in packages.values():
        if p["result"] == "RUNNING":
            p["secs"] = p["last"] - p["start"]
        elif p["result"] == "PASS":
            p["note"] = ""  # its binary did not die, so its panic line was a test's own text
    return tests, packages


def row(rec, text):
    return "%9.2f  %-7s %-3s  %s" % (rec["secs"], rec["result"], "par" if rec["par"] else "", text)


def report(lines, top=20, least=0.0, pkg=""):
    """The report's text, or None when the lines hold no go test -json event. top is how many tests, least the fewest
    seconds shown, pkg a regex the packages match."""
    tests, packages = parse(lines)
    if not packages:
        return None
    tests = {k: t for k, t in tests.items() if re.search(pkg, k[0])}
    # A SKIP package has no test files.
    packages = {k: p for k, p in packages.items() if re.search(pkg, k) and p["result"] != "SKIP"}
    subs = defaultdict(list)
    for (p, name), t in tests.items():
        if "/" in name:
            subs[p, name.split("/")[0]].append(name)
    out = ["slowest tests (par: it called t.Parallel, so its seconds overlap other tests')",
           "     secs  result  par  test"]
    slow = sorted((k for k in tests if "/" not in k[1] and tests[k]["secs"] >= least), key=lambda k: -tests[k]["secs"])
    for p, name in slow[:top]:
        kids = sorted(subs[p, name], key=lambda n: -tests[p, n]["secs"])
        out.append(row(tests[p, name], "%s.%s%s" % (p, name, " (subtests: %d)" % len(kids) if kids else "")))
        out += [row(tests[p, n], "  " + n[len(name):]) for n in kids[:SUBTESTS] if tests[p, n]["secs"] >= least]
    hung = sorted((k for k in tests if tests[k]["result"] == "RUNNING"), key=lambda k: -tests[k]["secs"])
    paused = sum(t["result"] == "PAUSED" for t in tests.values())
    if hung or paused:
        out.append("still running when the events end (tests waiting in t.Parallel: %d):" % paused)
        out += [row(tests[k], "%s.%s" % k) for k in hung]
    count = Counter(p for p, name in tests if "/" not in name)
    out += ["packages", "     secs  result  tests  package"]
    for name in sorted(packages, key=lambda k: -packages[k]["secs"]):
        p = packages[name]
        note = " (%s)" % p["note"] if p["note"] else ""
        out.append("%9.2f  %-7s %5d  %s%s" % (p["secs"], p["result"], count[name], name, note))
    span = max(p["last"] for p in packages.values()) - min(p["start"] for p in packages.values()) if packages else 0.0
    out.append("%9.2f  sum     %5d  first to last event: %.2f s" % (
        sum(p["secs"] for p in packages.values()), sum(count[k] for k in packages), span))
    # go test -json writes the compiler's message only into its events. Packages that import one broken package share
    # its message, so it is shown once.
    builds = dict.fromkeys(p["build"] for p in packages.values() if p["build"])
    out += ["build output:\n" + b.rstrip("\n") for b in builds]
    return "\n".join(out)


def main(argv):
    ap = argparse.ArgumentParser(description="Rank the slowest Go tests (see the module docstring).")
    ap.add_argument("what", nargs="+", help="packages to test, or a file of go test -json lines (- for stdin)")
    ap.add_argument("--timeout", default="40m", help="go test -timeout (default 40m)")
    ap.add_argument("--out", default=os.path.join(ROOT, "logs"), help="where a run keeps its events and report")
    ap.add_argument("--top", type=int, default=20, help="how many tests to rank (default 20)")
    ap.add_argument("--min", type=float, default=0.0, help="leave out tests and subtests under this many seconds")
    ap.add_argument("--pkg", default="", help="only packages that match this regular expression")
    a = ap.parse_args(argv)
    name = a.what[0]
    # A .jsonl name is always a file to read, so a mistyped one fails here instead of going to go test as a package.
    if len(a.what) == 1 and (name == "-" or name.endswith(".jsonl") or os.path.isfile(name)):
        if name == "-":
            sys.stdin.reconfigure(encoding="utf-8-sig", errors="replace")
            text = report(sys.stdin, a.top, a.min, a.pkg)
        else:
            with open(name, "rb") as fh:
                # Windows PowerShell 5.1's > and Out-File save UTF-16; its Out-File -Encoding utf8 starts with a mark.
                utf16 = fh.read(2) in (b"\xff\xfe", b"\xfe\xff")
            with open(name, encoding="utf-16" if utf16 else "utf-8-sig", errors="replace") as fh:
                text = report(fh, a.top, a.min, a.pkg)
        print(text or "no go test -json events in %s" % name)
        return 0 if text else 1
    env = dict(os.environ)
    if "-p=" not in env.get("GOFLAGS", ""):
        env["GOFLAGS"] = (env.get("GOFLAGS", "") + " -p=6").strip()  # more at once runs this PC out of memory
    os.makedirs(a.out, exist_ok=True)
    base = os.path.join(a.out, time.strftime("slowtests-%Y%m%d-%H%M%S"))
    print("go test events: %s.jsonl" % base, flush=True)
    with open(base + ".jsonl", "wb") as fh:
        try:
            # -count=1: a cached result would replay the times of an older run.
            code = subprocess.run([sys.executable, os.path.join(HERE, "go.py"), "test", "-json", "-count=1",
                                   "-timeout", a.timeout] + a.what, stdout=fh, env=env, cwd=ROOT).returncode
        except KeyboardInterrupt:
            code = 130  # stopped by hand: the report shows what was still running
    with open(base + ".jsonl", encoding="utf-8", errors="replace") as fh:
        text = report(fh, a.top, a.min, a.pkg) or "no go test -json events in %s.jsonl" % base
    with open(base + ".txt", "w", encoding="utf-8") as fh:
        fh.write(text + "\n")
    print(text + "\nreport: %s.txt" % base)
    return code


if __name__ == "__main__":
    sys.exit(main(sys.argv[1:]))

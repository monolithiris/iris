"""What each function a regex matches spends its time on (its callees), from go tool pprof -peek.

    python -I tools/pprof_callees.py BINARY PROFILE REGEX [MINPCT]

Input: a Go test or server binary and a CPU profile of it. Output: per matched function its total and self share of the
samples, then each callee with at least MINPCT percent (default 0.3). Needs: go on PATH.
"""
import re, subprocess, sys
if len(sys.argv) < 4 or sys.argv[1] in ("-h", "--help"):
    print(__doc__)
    sys.exit(0)
b, p, rx = sys.argv[1:4]
minp = float(sys.argv[4]) if len(sys.argv) > 4 else 0.3
res = subprocess.run(["go", "tool", "pprof", "-peek", rx, b, p], capture_output=True, text=True)
out = res.stdout
if "----------" not in out:
    sys.exit((res.stderr or out).strip() or "pprof: no output")
total = re.search(r"Total samples = ([\d.]+)(s|mins)", out)
tot = float(total.group(1)) * (60 if total.group(2) == "mins" else 1)
def sec(t):
    m = re.match(r"([\d.]+)(ms|s|mins)", t)
    return float(m.group(1)) * {"ms": .001, "s": 1, "mins": 60}[m.group(2)] if m else 0
for blk in out.split("----------------------------------------------------------+-------------")[1:]:
    name, kids = None, []
    for l in blk.splitlines():
        h = re.match(r"\s+(\S+)\s+[\d.]+%\s+[\d.]+%\s+(\S+)\s+[\d.]+%\s+\|\s+(\S+)", l)
        m = re.match(r"\s+([\d.]+m?s|[\d.]+mins)\s+[\d.]+% \|\s+(\S+)", l)
        if h:
            name = (h.group(3), sec(h.group(2)), sec(h.group(1)))
        elif m and name:
            kids.append((sec(m.group(1)), m.group(2)))
    if name:
        print("== %s %.1f%% (self %.1f%%)" % (name[0].replace("openwatch/internal/game/", ""), name[1] / tot * 100, name[2] / tot * 100))
        for s, c in sorted(kids, reverse=True):
            if s / tot * 100 >= minp:
                print("  %5.1f%% %s" % (s / tot * 100, c.replace("openwatch/internal/game/", "")))

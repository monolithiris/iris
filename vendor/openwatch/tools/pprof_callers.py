"""The biggest callers of each function a regex matches, from go tool pprof -peek, with seconds.

    python -I tools/pprof_callers.py BINARY PROFILE REGEX [N]

Input: a Go test or server binary and a CPU profile of it. Output: per matched function its flat and cumulative
time, then its N biggest callers (default 12) with their seconds. Needs: go on PATH.
"""
import re, subprocess, sys
if len(sys.argv) < 4 or sys.argv[1] in ("-h", "--help"):
    print(__doc__)
    sys.exit(0)
b, p, rx = sys.argv[1:4]
n = int(sys.argv[4]) if len(sys.argv) > 4 else 12
res = subprocess.run(["go", "tool", "pprof", "-peek", rx, b, p], capture_output=True, text=True)
out = res.stdout
if "----------" not in out:
    sys.exit((res.stderr or out).strip() or "pprof: no output")
blocks = out.split("----------------------------------------------------------+-------------")
def sec(t):
    m = re.match(r"([\d.]+)(ms|s|mins)", t)
    return float(m.group(1)) * {"ms": .001, "s": 1, "mins": 60}[m.group(2)] if m else 0
for b in blocks[1:]:
    callers, name = [], None
    for l in b.splitlines():
        m = re.match(r"\s+([\d.]+m?s|[\d.]+mins)\s+[\d.]+% \|\s+(\S+)", l)
        h = re.match(r"\s+\S+\s+[\d.]+%\s+[\d.]+%\s+(\S+)\s+[\d.]+%\s+\|\s+(\S+)", l)
        if h:
            name = (h.group(2), h.group(1))
        elif m and name is None:
            callers.append((sec(m.group(1)), m.group(2)))
    if name:
        print("==", name[0], name[1])
        for s, c in sorted(callers, reverse=True)[:n]:
            print("  %7.2f %s" % (s, c.replace("openwatch/internal/game/", "")))

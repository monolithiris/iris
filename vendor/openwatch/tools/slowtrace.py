"""How a goroutine spent each slow tick, from a Go execution trace dumped as text.

    go tool trace -d=parsed TRACE > TRACE.txt
    python -I tools/slowtrace.py TRACE.txt

Input: the parsed dump of a trace of a program that calls trace.Log(ctx, "slowtick", "<ms>ms") at the end of each slow
tick (the server has no such call: add it to the build being traced). Output: per slow tick the goroutine's time per state (running, runnable, waiting...)
with its largest stretches, the GC ranges in the window, and the busiest goroutines with the cores they used.
Needs: go on PATH (for go tool trace).
"""
import re, sys
if len(sys.argv) < 2 or sys.argv[1] in ('-h', '--help'):
    print(__doc__)
    sys.exit(0)
logs = []
lines = open(sys.argv[1], errors='replace')
ev = []
gcs = []
for l in lines:
    if 'Metric' in l[:60] or ' Metric ' in l[:50]:
        continue
    m = re.search(r' Time=(\d+)', l)
    if not m:
        continue
    t = int(m.group(1))
    if 'Category="slowtick"' in l:
        g = int(re.search(r' G=(-?\d+)', l).group(1))
        d = re.search(r'Message="([\d.]+)(ms|s)"', l)
        logs.append((t, g, float(d.group(1)) * (1000 if d.group(2) == 's' else 1)))
    elif 'StateTransition' in l and ' GoID=' in l:
        r = re.search(r'GoID=(\d+) (\w+)->(\w+) Reason="([^"]*)"', l)
        if r:
            ev.append((t, int(r.group(1)), r.group(4), r.group(2), r.group(3)))
    elif ('RangeBegin' in l or 'RangeEnd' in l or 'RangeActive' in l):
        n = re.search(r'Name="([^"]*)"', l)
        g = re.search(r' G=(-?\d+)', l)
        gcs.append((t, l.split()[3], n.group(1) if n else '', int(g.group(1)) if g else -1))
ev.sort()
gcs.sort()
for t, g, ms in logs:
    start = t - ms * 1e6
    print('slow tick G%d %.1f ms' % (g, ms))
    states = {}
    state, since = None, start
    for e in ev:
        if e[1] != g or e[0] > t:
            continue
        if e[0] <= start:
            state = e[4]
            continue
        if state:
            states.setdefault(state, []).append((e[0] - since, e[2]))
        state, since = e[4], e[0]
    if state:
        states.setdefault(state, []).append((t - since, ''))
    for s, v in states.items():
        total = sum(x[0] for x in v) / 1e6
        big = sorted(v, reverse=True)[:4]
        print('  %-10s %7.1f ms in %3d, largest %s' % (s, total, len(v), ['%.1f %s' % (x[0] / 1e6, x[1]) for x in big]))
    open_ = {}
    tot = {}
    for x in gcs:
        if not (start <= x[0] <= t):
            continue
        name = x[2]
        if x[1] == 'RangeBegin':
            open_[(name, x[3])] = x[0]
        elif x[1] == 'RangeEnd' and (name, x[3]) in open_:
            d = x[0] - open_.pop((name, x[3]))
            k = name + (' (this G)' if x[3] == g else ' (others)')
            c = tot.setdefault(k, [0, 0])
            c[0] += d
            c[1] += 1
    for k, c in sorted(tot.items()):
        print('    %-45s %7.1f ms in %d' % (k, c[0] / 1e6, c[1]))
    for x in gcs:
        if start - 3e6 <= x[0] <= t and x[1] == 'RangeBegin' and ('mark phase' in x[2] or 'stop-the-world' in x[2]):
            print('    %+8.1f ms %s' % ((x[0] - start) / 1e6, x[2]))
    # what else ran: running goroutine count over the window
    run = {}
    last = {}
    for e in ev:
        if e[0] < start or e[0] > t:
            continue
        if e[4] == 'Running':
            last[e[1]] = e[0]
        elif e[3] == 'Running' and e[1] in last:
            run[e[1]] = run.get(e[1], 0) + e[0] - last.pop(e[1])
    top = sorted(run.items(), key=lambda kv: -kv[1])[:8]
    print('    busiest: %s; total ran %.0f ms = %.1f cores' % (['G%d %.0f' % (k, v / 1e6) for k, v in top], sum(run.values()) / 1e6, sum(run.values()) / 1e6 / ms))

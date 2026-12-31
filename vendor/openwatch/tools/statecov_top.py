"""The state coverage's biggest holes: unreached plausible state classes by hero count, and graphs never entered.

    python -I tools/statecov_top.py STATECOV.csv

Input: the CSV go run ./cmd/statecov writes (hero, graph, graph_heroes, node, class, title, reached, begins, reach, path).
Only a hero's own graphs count (graph_heroes < 4), CLIENT-ONLY states are left out. Output: the 15 PLAUSIBLE state
classes unreached on the most heroes (heroes, unreached/total, title), then per hero its graphs with at least 3 states
of which none was reached. Needs nothing else.
"""
import csv, collections, sys
if len(sys.argv) < 2 or sys.argv[1] in ("-h", "--help"):
    print(__doc__)
    sys.exit(0)
rows = list(csv.DictReader(open(sys.argv[1], encoding='utf-8')))
own = [r for r in rows if int(r['graph_heroes']) < 4 and r['reach'] != 'CLIENT-ONLY']
# top unreached plausible state classes by hero count (own graphs)
by = collections.defaultdict(set); cnt = collections.Counter(); tot = collections.Counter()
for r in own:
    t = r['title'] or r['class']
    if r['reach'] == 'PLAUSIBLE':
        tot[t] += 1
        if r['reached'] == 'no':
            by[t].add(r['hero']); cnt[t] += 1
print('== top unreached PLAUSIBLE state classes (heroes, unreached/total)')
for t, hs in sorted(by.items(), key=lambda kv: -len(kv[1]))[:15]:
    print(f'{len(hs):3d} {cnt[t]:4d}/{tot[t]:<4d} {t}')
# per graph unreached ratio, own graphs: graphs with 0 states reached
g = collections.defaultdict(lambda: [0, 0, set()])
for r in own:
    k = (r['hero'], r['graph']); g[k][0] += 1; g[k][1] += r['reached'] == 'yes'
print('== own graphs never entered (hero graph states)')
dead = collections.defaultdict(list)
for (h, gr), (n, y, _) in g.items():
    if y == 0 and n >= 3:
        dead[h].append(f'{gr}({n})')
for h in sorted(dead):
    print(h, len(dead[h]), ' '.join(dead[h][:8]))

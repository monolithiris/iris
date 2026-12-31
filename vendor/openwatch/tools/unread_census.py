"""Data fields the graph data sets and no server code reads, ranked: the census of unread fields.

Extends tools/fieldcov.py (same literal reader, imported): the data source is the server's own graph data (every graph
with its hero / pet / mode / map owners, not an install walk from hero bodies only), the reads are tiered per class, and
whole-class readers count.

usage: python tools/unread_census.py [--wt TREE] [--pack graphs.json.gz] [--out CSV] [--present TSV] [--names FILE]
                                     [--docs DIR] [--check m_XXX ...]
  --wt       the server tree whose reads count (default toolpaths.server_tree())
  --pack     the graph data (default toolpaths.graph_data(): the newest file for the tree's DecoderVersion)
  --out      the CSV to write (default coverage/unread_fields.csv of the tools' output folder)
  --present  the install walk of tools/fieldcov.py, for fields the graph data does not carry (default: fieldcov/present.tsv
             of the tools' cache folder when it is there)
  --names    a names file with a "steps" list: the title column (optional)
  --docs     a folder of markdown notes: the first two lines naming a field hash fill the docs column (optional)
  --check    prints the row(s) of those fields (the false-negative check: run with a --wt of an older commit)

read column:
  no         no literal anywhere in non-test Go (name, m_HASH, 0xHASH, a role field the code asks for)
  whole      the class is handled by a function that takes all its fields (range node.Fields / fieldValues)
  plug       an output plug (only "plug-dead" in plug_note when no Go names it: nothing follows those links by name)
  elsewhere  the literal exists, but only in files that name neither this class nor one of its roles: a shared name (m_radius,
             or a helper like query/search.go). A LOWER-CONFIDENCE list: often a real read through a shared helper.
  class      the literal is in a file that also names the class or a role of it
LIMITS: reads are static (a literal does not prove the code path runs for this class); `elsewhere` both hides real misses and
contains real reads, so read it per field. Values come from the pack: defaults by the schema's default, else null/0/""/[].
Sets: rows with `live`=0 are only in client_only nodes."""
import argparse, collections, csv, gzip, json, os, re, sys

sys.path.insert(0, os.path.dirname(os.path.abspath(__file__)))
import fieldcov  # noqa: E402
import toolpaths  # noqa: E402

TOOLS = os.path.dirname(os.path.abspath(__file__))
ATTACH = re.compile(r'hard.?point|bone|origin|cent(re|er)|offset|facing|attach|position|anchor|pivot|socket|muzzle|forward|direction|orient|local|relative|aim|eye', re.I)
ATTACH_VALUE = re.compile(r'HardPoint|Vec|Position|Offset|Facing|Forward|Rotation|Transform')


def go_sources(wt):
    for top in ('internal', 'cmd'):
        for root, _, files in os.walk(os.path.join(wt, top)):
            if 'fieldcov' in root:
                continue
            for f in files:
                if f.endswith('.go'):
                    p = os.path.join(root, f)
                    yield os.path.relpath(p, wt).replace(os.sep, '/'), open(p, encoding='utf-8', errors='replace').read()


def scan_server(wt):
    """field token -> files with it (non-test); quoted class names -> files; whole-class handled classes; test-only tokens."""
    files_of, class_files, tests = collections.defaultdict(set), collections.defaultdict(set), set()
    quoted_all, whole, dynamic = set(), {}, []
    for rel, text in go_sources(wt):
        toks = set(re.findall(r'm_[A-Za-z0-9_]+', text)) | {'m_' + x.upper() for x in re.findall(r'\b0x([0-9A-Fa-f]{8})\b', text)}
        if rel.endswith('_test.go'):
            tests |= toks
            continue
        for t in toks:
            files_of[t].add(rel)
        q = set(re.findall(r'"([A-Za-z0-9_.]+)"', text))
        quoted_all |= q
        for c in q:
            class_files[c].add(rel)
        if re.search(r'"m_"\s*\+', text):
            dynamic.append(rel)
        # a handler registered in this file whose function takes every field of the node
        funcs = re.split(r'\n(?=func )', text)
        takes = set()
        for fn in funcs:
            m = re.match(r'func (?:\([^)]*\) )?(\w+)\(', fn)
            if m and re.search(r'fieldValues\(|range (node|n|a\.Node|state\.Node)\.Fields\b', fn):
                takes.add(m.group(1))
        for name in takes:
            for reg in re.findall(r'Handler\(' + name + r'\b[^\n]*', text):
                names = re.findall(r'"(STU\w+)"', reg)
                for var in re.findall(r',\s*(\w+)(?:\.\.\.)?', reg):  # a registration through a variable: its slice or const in this file
                    m = re.search(r'\b' + var + r'\s*=\s*(\[\]string\{.*?\}|"\w+")', text, re.S)
                    if m:
                        names += re.findall(r'"(STU\w+)"', m.group(1))
                for c in names:
                    whole[c] = f'{rel}:{name}'
    return files_of, class_files, tests, quoted_all, whole, dynamic


def nondefault(v, d=None):
    if isinstance(v, dict):
        if 'links' in v:
            return bool(v['links'])
        return any(nondefault(x) for k, x in v.items() if k != '$')
    if isinstance(v, list):
        return bool(v)
    if v is None or v == 0 or v == '' or v is False:
        return False
    if d is not None and not isinstance(d, str) and isinstance(v, (int, float)) and abs(float(v) - float(d)) < 1e-6:
        return False
    if isinstance(d, str) and isinstance(v, str) and v.lower() == d.lower():
        return False
    return True


def short(v):
    if isinstance(v, dict):
        c = v.get('$', '')
        inner = [f'{k}={short(x)}' for k, x in v.items() if k != '$' and nondefault(x)]
        return f"{c}({','.join(inner)[:70]})"
    if isinstance(v, list):
        return f'[{len(v)}]' + (short(v[0]) if v else '')
    return str(v)


def value_marks(v, out):
    if isinstance(v, dict):
        if '$' in v:
            out.add(str(v['$']))
        for x in v.values():
            value_marks(x, out)
    elif isinstance(v, list):
        for x in v:
            value_marks(x, out)
    elif isinstance(v, str) and v.startswith('0x088'):
        out.add('bone-guid')


class Owners:
    """graph list position -> owner tags (hero:NAME, mode:GUID, map:GUID) and whether reached through an entity (pet/shot)."""

    def __init__(s, d):
        s.d, s.pos = d, {}
        for i, g in enumerate(d['graphs']):
            s.pos[g['index']] = i
        s.tags = collections.defaultdict(set)
        s.pet = collections.defaultdict(set)
        s.bodies = set(d['bodies'])
        hero_rules = d['rulesets'].get('heroes', {})
        for guid, b in d['bodies'].items():
            tag = 'hero:' + b.get('name', guid)
            s.walk_entity(guid, b, tag, guid, {guid})
            s.walk_refs([hero_rules.get(b.get('hero'), [])], tag, guid, {guid}, numeric=True)
        for guid, m in d['modes'].items():
            tag = 'mode:' + guid[-5:]
            s.walk_refs([m.get('graph')], tag, None, set(), numeric=True)
            for t in m.get('teams', []):
                s.walk_refs([t.get('controller'), t.get('body')], tag, None, set(), numeric=True)
        for gs in d['rulesets'].get('modes', {}).values():
            s.walk_refs([gs], 'mode:rules', None, set(), numeric=True)
        for guid, objs in d['maps'].items():
            for o in objs if isinstance(objs, list) else []:
                s.walk_refs([[x.get('graph') for x in o.get('graphs', [])]], 'map:' + guid[-5:], None, set(), numeric=True)

    def walk_entity(s, guid, e, tag, own, seen):
        ints = [e.get('graphs'), e.get('weapons'), e.get('manager'), e.get('graph')]
        s.walk_refs(ints, tag, own, seen, numeric=True)
        s.walk_refs([e.get('children'), e.get('ai'), e.get('componentFields')], tag, own, seen, numeric=False)

    def walk_refs(s, v, tag, own, seen, numeric):
        if isinstance(v, bool) or v is None:
            return
        if isinstance(v, int):
            if numeric and v in s.pos:
                s.graph(v, tag, own, seen)
        elif isinstance(v, list):
            for x in v:
                s.walk_refs(x, tag, own, seen, numeric)
        elif isinstance(v, dict):
            if numeric and 'graph' in v:
                s.walk_refs(v['graph'], tag, own, seen, True)
            for k, x in v.items():
                if k != '$':
                    s.walk_refs(x, tag, own, seen, False)
        elif isinstance(v, str) and v.startswith('0x'):
            kind = v[2:5].upper()
            low = int(v, 16) & 0xFFFFFFFF
            if kind == '058' and low in s.pos:
                s.graph(low, tag, own, seen)
            elif kind == '040':
                if v in s.bodies and v != own or v in seen:
                    return
                seen.add(v)
                e = s.d['entities'].get(v)
                if e:
                    s.pet_depth = True
                    s.walk_entity(v, e, tag, own, seen)
            elif kind == '04A':
                a = s.d['auras'].get(v)
                if a and a.get('graph') in s.pos:
                    s.graph(a['graph'], tag, own, seen)

    def graph(s, idx, tag, own, seen):
        key = ('g', idx)
        if key in seen:
            return
        seen.add(key)
        s.tags[idx].add(tag)
        for n in s.d['graphs'][s.pos[idx]]['nodes']:
            s.walk_refs(n.get('fields'), tag, own, seen, False)


def main():
    ap = argparse.ArgumentParser()
    ap.add_argument('--wt')
    ap.add_argument('--pack')
    ap.add_argument('--out')
    ap.add_argument('--check', nargs='*', default=[])
    ap.add_argument('--present', help='the fieldcov.py install walk, for fields the graph data does not carry')
    ap.add_argument('--names')
    ap.add_argument('--docs')
    a = ap.parse_args()
    a.wt = a.wt or toolpaths.server_tree()
    a.out = a.out or toolpaths.out('coverage', 'unread_fields.csv')
    a.present = a.present or toolpaths.cache('fieldcov', 'present.tsv')
    pack = a.pack or toolpaths.graph_data()
    d = json.load(gzip.open(pack))
    reg = json.loads(gzip.open(f'{a.wt}/internal/game/stu/schema/types_174.json.gz').read())
    ftype = {(c['n'], f['n']): f for c in reg['classes'] for f in c.get('f') or []}
    parent = {c['n']: c.get('p') for c in reg['classes']}

    def field_of(cls, name):
        while cls:
            if (cls, name) in ftype:
                return ftype[(cls, name)]
            cls = parent.get(cls)
        return {}

    lits = fieldcov.server_literals(a.wt)  # the fieldcov.py reader: literals, 0xHASH, role fields the code asks for
    files_of, class_files, tests, quoted, whole, dynamic = scan_server(a.wt)
    roles = json.load(open(f'{a.wt}/data/statescript_roles_174.json', encoding='utf-8'))['roles']
    role_of = collections.defaultdict(set)
    role_key = {}
    for role, spec in roles.items():
        if isinstance(spec, dict) and spec.get('class'):
            role_of[spec['class']].add(role)
            for key, f in (spec.get('fields') or {}).items():
                if isinstance(f, dict) and f.get('name'):
                    role_key[(spec['class'], f['name'])] = f'{role}.{key}'
    titles = fieldcov.step_titles(a.names)
    docs = collections.defaultdict(list)
    for root, _, fs in (os.walk(a.docs) if a.docs else ()):
        for f in fs:
            if f.endswith('.md'):
                for i, line in enumerate(open(os.path.join(root, f), encoding='utf-8', errors='replace')):
                    for t in re.findall(r'm_[0-9A-Fa-f]{8}|\b[0-9A-F]{8}\b', line):
                        t = 'm_' + t[-8:].upper()
                        if len(docs[t]) < 2:
                            docs[t].append(f'{f}:{i + 1} {line.strip()[:100]}')

    owners = Owners(d)
    S = collections.defaultdict(lambda: dict(inst=0, live=0, graphs=set(), tags=set(), example='', values=collections.Counter(), marks=set(), kinds=set()))

    def visit(cls, fields, tags, live, example, kind):
        for k, v in fields.items():
            if k == '$':
                continue
            f = field_of(cls, k)
            if nondefault(v, f.get('d')) and not cls.startswith('te'):  # teVec3.X and the like are parts of a value, not fields
                st = S[(cls, k)]
                st['inst'] += 1
                st['live'] += live
                st['tags'] |= tags
                st['graphs'].add(example.split(' ')[0])
                st['kinds'].add(kind)
                st['example'] = st['example'] or example
                if len(st['values']) < 12:
                    st['values'][short(v)[:80]] += 1
                value_marks(v, st['marks'])
                if isinstance(v, dict) and 'links' in v:
                    st['marks'].add('Plug')
            nested(v, tags, live, example)

    def nested(v, tags, live, example):
        if isinstance(v, dict):
            if v.get('$') and 'links' not in v:
                visit(v['$'], v, tags, live, example, 'nested')
            else:
                for k, x in v.items():
                    if k != '$':
                        nested(x, tags, live, example)
        elif isinstance(v, list):
            for x in v:
                nested(x, tags, live, example)

    for g in d['graphs']:
        tags = owners.tags.get(g['index'], set())
        for n in g['nodes']:
            visit(n['class'], n.get('fields') or {}, tags, 0 if n.get('client_only') else 1, f"058:{g['index']:X} n{n.get('rid', n.get('pos'))}", 'node')
    for table, label in ((d['entities'], 'entity'), (d['bodies'], 'body')):
        for guid, e in table.items():
            tag = {'hero:' + e['name']} if e.get('name') else set()
            for cls, fields in (e.get('componentFields') or {}).items():
                visit(cls, fields or {}, tag, 1, f'{label}:{guid[-5:]}', 'component')

    rows = []
    for (cls, k), st in S.items():
        f = field_of(cls, k)
        rs = role_of.get(cls, set())
        handled = cls in quoted or any(r in quoted or r.split('.')[0] in quoted for r in rs)
        here = class_files.get(cls, set()).union(*[class_files.get(r, set()) | class_files.get(r.split('.')[0], set()) for r in rs]) if rs else class_files.get(cls, set())
        where = files_of.get(k, set())
        plug = any('Plug' in m for m in st['marks']) and k not in lits
        if k in lits and (where & here):
            read = 'class'
        elif cls in whole or role_key.get((cls, k), '').startswith('ai.'):
            read = 'whole'  # the ai.* roles: nodes/ai.go reads each spec.Ins / spec.Outs by name, m_"+field
        elif plug:
            read = 'plug'
        elif k in lits:
            read = 'elsewhere'
        else:
            read = 'no'
        heroes = sorted(t[5:] for t in st['tags'] if t.startswith('hero:'))
        modes = [t for t in st['tags'] if t.startswith('mode:')]
        maps = [t for t in st['tags'] if t.startswith('map:')]
        attach = bool(ATTACH.search(k)) or bool(st['marks'] & {'bone-guid'}) or any(ATTACH_VALUE.search(m) for m in st['marks'])
        rows.append({'read': read, 'class': cls, 'title': titles.get(cls, ''), 'field': k, 'hash': k, 'type': f.get('t', ''), 'offset': hex(f.get('o', 0)),
                     'role': role_key.get((cls, k), '') or ('(class: ' + sorted(rs)[0].split('.')[0] + ')' if rs else ''), 'instances': st['inst'], 'live': st['live'], 'heroes_n': len(heroes), 'modes_n': len(modes), 'maps_n': len(maps),
                     'graphs_n': len(st['graphs']), 'handled': int(handled), 'attach': int(attach), 'whole_reader': whole.get(cls, ''),
                     'read_files': ' '.join(sorted(where))[:120], 'test_only': int(k in tests and k not in lits),
                     'example': st['example'], 'values': ' ; '.join(v for v, _ in st['values'].most_common(4)), 'marks': ' '.join(sorted(st['marks'] - {cls}))[:100],
                     'docs': ' || '.join(docs.get(k, [])), 'heroes': ';'.join(heroes),
                     'distinct_values': len(st['values']), 'read_by_server': 'no' if read in ('no', 'plug') else 'yes', 'of': st['inst']})
    # fields the graph data does not carry at all (m_hitVolumeOverride: a model field, not in any graph): the install walk of fieldcov.py, read column 'nopack-*'
    known = {(r['class'], r['field']) for r in rows}
    if os.path.exists(a.present):
        for r in csv.DictReader(open(a.present, encoding='utf-8'), delimiter='\t'):
            name = r['field'].partition('@')[0].rpartition('|')[0] or r['field'].partition('@')[0].rpartition('|')[2]
            mh = r['field'].partition('@')[0].rpartition('|')[2]
            nd = r.get('nondefault') or r['present']
            if int(nd or 0) and (r['class'], name) not in known and not r['class'].startswith('te'):
                un = name not in lits and mh not in lits
                heroes = [x for x in r['heroes'].split(';') if x and not x.startswith('0x')]
                rows.append({'read': 'nopack-no' if un else 'nopack-read', 'class': r['class'], 'title': titles.get(r['class'], ''), 'field': name, 'hash': mh, 'type': field_of(r['class'], name).get('t', ''), 'offset': '', 'role': '', 'instances': int(nd), 'live': int(nd),
                             'heroes_n': len(heroes), 'modes_n': 0, 'maps_n': 0, 'graphs_n': 0, 'handled': int(r['class'] in quoted), 'attach': int(bool(ATTACH.search(name))), 'whole_reader': '', 'read_files': '', 'test_only': 0,
                             'example': r['example'], 'values': '', 'marks': '', 'docs': ' || '.join(docs.get(mh, [])), 'heroes': ';'.join(heroes), 'distinct_values': 0, 'read_by_server': 'no' if un else 'yes', 'of': r['total']})
    order = {'no': 0, 'plug': 1, 'nopack-no': 2, 'elsewhere': 3, 'whole': 4, 'nopack-read': 5, 'class': 6}
    for r in rows:
        r['score'] = r['live'] * (1 + r['heroes_n'] + r['modes_n'])
    rows.sort(key=lambda r: (order[r['read']], not r['handled'], -r['score'], -r['instances']))
    cols = ['read', 'handled', 'attach', 'class', 'title', 'field', 'type', 'offset', 'role', 'score', 'instances', 'live', 'heroes_n', 'modes_n', 'maps_n', 'graphs_n', 'example', 'values', 'marks', 'docs', 'read_files', 'whole_reader', 'test_only', 'heroes']
    with open(a.out, 'w', newline='', encoding='utf-8') as h:
        w = csv.DictWriter(h, fieldnames=cols, extrasaction='ignore'); w.writeheader(); w.writerows(rows)
    c = collections.Counter(r['read'] for r in rows)
    print('pack', os.path.basename(pack), 'owned graphs', len(owners.tags), 'of', len(d['graphs']), '| fields', len(rows), dict(c))
    print('whole-class', sorted(whole.items())[:12], '| dynamic "m_"+ sites', dynamic)
    un = [r for r in rows if r['read'] == 'no' and r['handled'] and r['live']]
    print('unread, handled class, live:', len(un), '; attach-class:', sum(r['attach'] for r in un))
    for chk in a.check:
        for r in rows:
            if r['field'] == chk:
                print('CHECK', chk, r['class'], 'read=' + r['read'], 'inst', r['instances'], 'heroes', r['heroes_n'], r['read_files'])
    print('->', a.out)


if __name__ == '__main__':
    main()

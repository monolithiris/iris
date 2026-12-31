"""Field-level coverage: which data fields the heroes' assets set, and whether the server's code reads them.

usage: python tools/fieldcov.py [--present TSV] [--wt TREE] [--nodes CSV] [--out CSV] [--refresh]

Joins the data presence walk (cmd/fieldcov: every field of every STU instance a hero reaches from its body and hero asset,
entity component maps included) with the server's reads (static: the field's name or m_HASH literal, or its role field
key, appears in non-test Go under internal/ and cmd/ of the server tree) -> fields.csv, weapon classes
(projectile/hitscan/throwable/impact...) first.
  --present  the walk's output (default: fieldcov/present.tsv of the tools' cache folder, made when missing or with
             --refresh by go run ./cmd/fieldcov over roots.tsv: every hero body and hero asset of the graph data's bodies)
  --wt       the server tree whose reads count (default toolpaths.server_tree())
  --nodes    optional node class table (CSV with name, hash, title, server) for the title and server note columns
  --out      the CSV to write (default coverage/fields.csv of the tools' output folder; tools/list_consumers.py
             reads it)
A field counts as present when an instance holds a value other than the schema default (constant config vars unwrapped).
Plug fields of the graph data (output plugs) are marked read_by_server=generic-plug.
LIMITS: a read is a literal match (shared names like m_radius count for every class: over-counts reads); no runtime
instrumentation.
Needs: the graph data (toolpaths.graph_data) and, to make present.tsv, an install (OW_INSTALL or OW174_INSTALL) and the Go toolchain.
"""
import argparse
import csv
import gzip
import json
import os
import re
import sys

sys.path.insert(0, os.path.dirname(os.path.abspath(__file__)))
import toolpaths  # noqa: E402

WEAPON = re.compile(r'projectile|weapon|volley|hitscan|bullet|beam|explo|impact|damage|pierce|stick|attach|fuse|charge|'
                    r'ammo|spread|falloff|throw|grenade|shot|fire|missile|bounce|hit|chain|area|knock|reload|clip', re.I)


def server_literals(wt):
    lits, quoted = set(), set()
    for top in ('internal', 'cmd'):
        for root, _, files in os.walk(os.path.join(wt, top)):
            if 'fieldcov' in root:
                continue
            for f in files:
                if f.endswith('.go') and not f.endswith('_test.go'):
                    with open(os.path.join(root, f), encoding='utf-8', errors='replace') as h:
                        text = h.read()
                        lits.update(re.findall(r'm_[A-Za-z0-9_]+', text))
                        quoted.update(re.findall(r'"([A-Za-z0-9_.]+)"', text))
                        # field hashes used as numeric keys (inst.Fields[0x48BED081 (m_affectsShields)], Field(cls, 0x...)) count
                        # as reads of m_<HASH> (8-digit hex literals only; may over-count on hash collisions)
                        lits.update('m_' + x.upper() for x in re.findall(r'\b0x([0-9A-Fa-f]{8})\b', text))
    # the role table (data/statescript_roles_174.json) maps role field keys to m_HASH names; Go reads them by key
    # (e.g. mover/config.go moverSetters via Roles.Field("mover_component", key)). A role field counts as read when the
    # role (or its family prefix, for Members) and the field key are both quoted literals in non-test Go.
    rp = os.path.join(wt, 'data', 'statescript_roles_174.json')
    if os.path.exists(rp):
        with open(rp, encoding='utf-8') as h:
            roles = json.load(h).get('roles', {})
        for role, spec in roles.items():
            if not isinstance(spec, dict) or not (role in quoted or role.split('.')[0] in quoted):
                continue
            for key, f in (spec.get('fields') or {}).items():
                if key in quoted and isinstance(f, dict) and f.get('name'):
                    lits.add(f['name'])
    return lits


def step_titles(path):
    """{class: title} from a names file's "steps" list ({"class", "title", ...} entries); {} without a file."""
    if not path:
        return {}
    with open(path, encoding='utf-8') as fh:
        return {x['class']: x.get('title', '') for x in json.load(fh).get('steps') or [] if x.get('class')}


NESTED_WEAPON = set()


def plug_fields(cache=None):
    d = json.load(gzip.open(cache or toolpaths.graph_data()))
    out = set()
    global NESTED_WEAPON
    def nest(v):
        if isinstance(v, dict):
            if '$' in v and 'ConfigVar' not in str(v['$']):
                NESTED_WEAPON.add(v['$'])
            for x in v.values():
                nest(x)
        elif isinstance(v, list):
            for x in v:
                nest(x)
    for g in d['graphs']:
        for n in g.get('nodes', []):
            if re.search(r'Volley|Projectile|Hitscan|Explosion|Deflect', n['class']):
                nest(n.get('fields'))
            for k, v in (n.get('fields') or {}).items():
                if isinstance(v, dict) and 'Plug' in str(v.get('$', '')):
                    out.add((n['class'], k))
    return out


def make_present(refresh):
    """fieldcov/present.tsv of the cache folder: go run ./cmd/fieldcov over every hero body and hero asset of the graph data."""
    present = toolpaths.cache('fieldcov', 'present.tsv')
    if os.path.isfile(present) and not refresh:
        return present
    roots = toolpaths.cache('fieldcov', 'roots.tsv')
    bodies = json.load(gzip.open(toolpaths.graph_data()))['bodies']
    with open(roots, 'w', encoding='utf-8', newline='\n') as h:
        for guid, b in bodies.items():
            h.write('%s\t%s\n' % (b.get('name'), guid))
            h.write('%s\t%s\n' % (b.get('name'), b.get('hero')))
    env = dict(os.environ)
    if toolpaths.install():
        env['OW174_INSTALL'] = toolpaths.install()
    toolpaths.go_run('./cmd/fieldcov', roots, present, env=env)
    return present


def main():
    ap = argparse.ArgumentParser(description=__doc__.split('\n')[0])
    ap.add_argument('--present')
    ap.add_argument('--wt')
    ap.add_argument('--nodes')
    ap.add_argument('--out')
    ap.add_argument('--refresh', action='store_true')
    a = ap.parse_args()
    wt = a.wt or toolpaths.server_tree()
    present = a.present or make_present(a.refresh)
    out = a.out or toolpaths.out('coverage', 'fields.csv')
    lits = server_literals(wt)
    plugs = plug_fields()
    nodes = {}
    if a.nodes:
        with open(a.nodes, encoding='utf-8') as h:
            for r in csv.DictReader(h):
                nodes[r['name']] = r
                nodes['STU_' + r['hash']] = r
    rows = []
    with open(present, encoding='utf-8') as h:
        for r in csv.DictReader(h, delimiter='\t'):
            # with the nondefault column of the walk, 'present' = instances whose value differs from the schema
            # default / zero, constant config vars unwrapped (STUConfigVarBool{m_value:0} is default)
            nd = r.get('nondefault')
            if nd is not None and nd != '':
                r['present_any'], r['present'] = r['present'], nd
            if int(r['present']) == 0:
                continue
            fld, _, soff = r['field'].partition('@')
            name, _, mhash = fld.rpartition('|')
            if not name:
                name = mhash
            read = name in lits or mhash in lits
            generic = (r['class'], mhash) in plugs or (r['class'], name) in plugs
            n = nodes.get(r['class'], {})
            title = n.get('title', '')
            heroes = [x for x in r['heroes'].split(';') if x and not x.startswith('0x')]
            weapon = r['class'] in NESTED_WEAPON or bool(WEAPON.search(r['class'] + ' ' + title + ' ' + name))
            rows.append({'weapon': int(weapon), 'class': r['class'], 'title': title, 'field': name, 'hash': mhash,
                         'instances': r['present'], 'of': r['total'],
                         'nondefault_instances': r.get('nondefault', ''), 'distinct_values': r.get('distinct', ''),
                         'values': r.get('values', ''), 'read_by_server': 'yes' if read else ('generic-plug' if generic else 'no'),
                         'heroes_n': len(heroes), 'heroes': ';'.join(heroes), 'example': r['example'],
                         'server_note': n.get('server', '')})
    rows.sort(key=lambda x: (-x['weapon'], x['read_by_server'] != 'no', -x['heroes_n'], -int(x['instances'])))
    with open(out, 'w', newline='', encoding='utf-8') as h:
        w = csv.DictWriter(h, fieldnames=list(rows[0].keys()))
        w.writeheader()
        w.writerows(rows)
    rows_all = rows; rows = [r for r in rows if r['read_by_server'] != 'generic-plug']
    tot = len(rows); rd = sum(r['read_by_server'] == 'yes' for r in rows)
    wp = [r for r in rows if r['weapon']]; wrd = sum(r['read_by_server'] == 'yes' for r in wp)
    inst = sum(int(r["instances"]) for r in rows)
    irs = sum(int(r['instances']) for r in rows if r['read_by_server'] == 'yes')
    print(f'present fields {tot}, read by server {rd} ({100*rd/tot:.1f}%); by instances {100*irs/inst:.1f}%')
    print(f'weapon classes: present {len(wp)}, read {wrd} ({100*wrd/max(1,len(wp)):.1f}%)')
    comp = [r for r in rows if r['class'].endswith('Component')]
    print(f'entity components: present {len(comp)}, read {sum(r["read_by_server"]=="yes" for r in comp)}')
    print('-> ' + out)


if __name__ == '__main__':
    main()

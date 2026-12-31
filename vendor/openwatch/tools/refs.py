"""Who references a GUID across the install: the assets that name it, from the reference index cmd/refsidx builds.

usage: python tools/refs.py <guid-hex | TTT:IDX> [--out] [--raw] [--index FILE] [--build]

  <guid>    a 16-digit hex GUID (0x optional) or TTT:IDX: the file type and index in hex (01B:2D1, 003:12E0)
  --out     also list the GUIDs the asset itself names
  --raw     also count the unaligned raw hits (kind "raw": a u64 that equals the GUID at an odd offset, a coincidence,
            never a referencer; hidden by default)
  --index   the index file (default refs/refs.csv in the tools' cache folder, see toolpaths.cache)
  --build   build the index first: go run ./cmd/refsidx -install INSTALL -out <index folder> -rebuild (a scan of the
            whole install, minutes)

The index holds one "target,source,kind" row per reference (kind stu = a decoded STU reference, a8 = a raw u64 at an
8-byte aligned offset, raw = unaligned only); its targets are every statescript graph (01B) and entity definition (003).
Output: the referencing assets as "TTT:IDX  GUID", sorted, at most 40 per list, then the total.
Needs: the index, or an install (OW_INSTALL, OW174_INSTALL, or private/local.json) and the Go toolchain to build it.
"""
import argparse
import os
import subprocess
import sys

sys.path.insert(0, os.path.dirname(os.path.abspath(__file__)))
import toolpaths  # noqa: E402

CAP = 40


def guid_of(arg):
    """The 16-digit GUID an argument names (hex GUID or TTT:IDX)."""
    if ":" in arg:
        t, i = arg.split(":")
        t, i = int(t, 16), int(i, 16)
        packed = int(format(t - 1, "016b")[::-1], 2) >> 4  # the type field is stored bit-reversed
        return "%016X" % (packed << 48 | i)
    return "%016X" % int(arg.replace("0x", "").replace("0X", ""), 16)


def type_index(guid):
    """'TTT:IDX  GUID' for a 16-digit GUID."""
    v = int(guid, 16)
    t = int(format((v >> 48) & 0xFFF, "016b")[::-1], 2) >> 4
    return "%03X:%X  %s" % (t + 1, v & 0xFFFFFFFFFFFF, guid)


def build(index):
    install = toolpaths.install()
    if not install:
        sys.exit("refs: no install: set OW_INSTALL (or OW174_INSTALL) or game_root in private/local.json")
    folder = os.path.dirname(index)
    cmd = [sys.executable, os.path.join(toolpaths.TOOLS, "go.py"), "-C", toolpaths.server_tree(), "run", "./cmd/refsidx",
           "-install", install, "-out", folder, "-rebuild"]
    if subprocess.run(cmd).returncode:
        sys.exit("refs: building the index failed")


def main(argv):
    ap = argparse.ArgumentParser(description=__doc__.split("\n")[0])
    ap.add_argument("guid")
    ap.add_argument("--out", action="store_true")
    ap.add_argument("--raw", action="store_true")
    ap.add_argument("--index")
    ap.add_argument("--build", action="store_true")
    a = ap.parse_args(argv)
    index = a.index or toolpaths.cache("refs", "refs.csv")
    if a.build:
        build(index)
    if not os.path.isfile(index):
        sys.exit("refs: no index at %s: run with --build (or go run ./cmd/refsidx -install INSTALL -out FOLDER)" % index)
    g = guid_of(a.guid)
    by, names = [], []
    with open(index, encoding="utf-8") as fh:
        for line in fh:
            parts = line.rstrip("\n").split(",")
            if len(parts) < 2 or (not a.raw and parts[2:3] == ["raw"]):
                continue
            if parts[0] == g:
                by.append(parts[1])
            elif a.out and parts[1] == g:
                names.append(parts[0])
    print("== %s referenced by:" % g)
    for line in sorted(type_index(x) for x in by)[:CAP]:
        print(line)
    print("   (%d total)" % len(by))
    if a.out:
        print("== %s names:" % g)
        for line in sorted(type_index(x) for x in names)[:CAP]:
            print(line)
    return 0


if __name__ == "__main__":
    sys.exit(main(sys.argv[1:]))

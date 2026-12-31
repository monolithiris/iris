"""The user's own game files, checked against the local compatible client manifest.

    python tools/client.py verify

Every file the manifest names must have its size and SHA-256, and no file may exist under the game's folder that the
manifest does not name. The client owns the runtime CASC cache. Executables in the cache are checked.
The two shmem files are compared with the
baseline recorded before the first launch and reported, not judged. Paths come from private/local.json:
game_root, manifest and shmem_baseline (path to SHA-256). Without manifest the one that the install's record holds is
used (install-manifest.txt; InstallRecordDir in internal/app/installrecord.go); it is made once, by the first full check
for an install add-on, ahead of all changes. With an add-on applied, some files differ from it on purpose; the result
line tells this from the record's journal.
"""
import hashlib
import json
import os
import sys

ROOT = os.path.dirname(os.path.dirname(os.path.abspath(__file__)))
SHMEM = ("_retail_/cache/casc/shmem", "data/casc/data/shmem")


def go_lower(text):
    """Lower case as Go's strings.ToLower makes it: each code point alone."""
    out = []
    for c in text:
        low = "i" if c == "\u0130" else c.lower()
        out.append(low if len(low) == 1 else c)
    return "".join(out)


def plain_path(path):
    """The path without the long-path prefix, as Go's EvalSymlinks gives it."""
    b = chr(92)
    if path.startswith(b + b + "?" + b + "UNC" + b):
        return b + b + path[8:]
    if path.startswith(b + b + "?" + b):
        return path[4:]
    return path


def record_dir(root):
    """The install's record folder; the hashed path must equal casc.InstallPath."""
    base = os.environ.get("OPENWATCH_INSTALL_RECORD") or os.path.join(
        os.environ.get("LOCALAPPDATA", ""), "OpenWatch", "install-record")
    path = os.path.normpath(os.path.realpath(os.path.abspath(root)))
    if os.name == "nt":
        path = go_lower(plain_path(path))
    return os.path.join(base, hashlib.sha256(path.encode("utf-8")).hexdigest())


def manifest_of(cfg):
    """(manifest path, journal); the journal is None with a configured manifest."""
    if cfg.get("manifest"):
        return cfg["manifest"], None
    record = record_dir(cfg["game_root"])
    path = os.path.join(record, "install-manifest.txt")
    if not os.path.isfile(path):
        sys.exit("client: no manifest configured and no %s; run openwatch addons verify first" % path)
    try:
        with open(os.path.join(record, "journal.json"), encoding="utf-8") as fh:
            return path, json.load(fh)
    except (OSError, ValueError):
        return path, {}


def sha256_file(path):
    h = hashlib.sha256()
    with open(path, "rb") as fh:
        for chunk in iter(lambda: fh.read(1 << 22), b""):
            h.update(chunk)
    return h.hexdigest()


def verify(cfg):
    root = cfg["game_root"]
    manifest, journal = manifest_of(cfg)
    named, problems, matched, left = set(), [], 0, []
    print("manifest: " + manifest)
    recorded = {}
    if journal is not None:
        state = journal.get("state", "off")
        if state == "applied":
            for rel, now in (journal.get("after") or {}).get("files", {}).items():
                if now.get("sha256"):
                    recorded[rel.lower()] = now["sha256"]
            print("add-on %s is applied: its files count when they are as it left them" % journal.get("addon"))
        elif state != "off":
            print("add-on %s is in state %s: its files are changing" % (journal.get("addon"), state))

    def unlike(rel, path, why):
        have = recorded.get(rel.lower())
        if have and sha256_file(path) == have:
            left.append(rel)
        else:
            problems.append(why + ": " + rel)

    with open(manifest, encoding="utf-8") as fh:
        entries = [l.split(None, 2) for l in fh if l.strip()]
    def mutable_casc(rel):
        rel = rel.lower()
        return rel in SHMEM or (
            rel.startswith("_retail_/cache/casc/") and "\\" not in rel
            and all(part not in ("", ".", "..") for part in rel.split("/"))
            and not rel.endswith((".exe", ".dll"))
        )

    judged = 0
    for want, size, rel in entries:
        rel = rel.strip()
        named.add(rel.lower())
        if mutable_casc(rel):
            continue
        judged += 1
        p = os.path.join(root, *rel.split("/"))
        if not os.path.isfile(p):
            problems.append("missing: " + rel)
        elif os.path.getsize(p) != int(size):
            unlike(rel, p, "size differs")
        elif sha256_file(p) != want.lower():
            unlike(rel, p, "content differs")
        else:
            matched += 1
    for d, _, files in os.walk(root):
        for f in files:
            rel = os.path.relpath(os.path.join(d, f), root).replace("\\", "/")
            if rel.lower() not in named and not mutable_casc(rel):
                unlike(rel, os.path.join(d, f), "not in the manifest")
    base = cfg.get("shmem_baseline", {})
    shmem = []
    for rel in SHMEM:
        p = os.path.join(root, *rel.split("/"))
        state = "absent" if not os.path.isfile(p) else ("as baseline" if sha256_file(p) == base.get(rel) else "rewritten by the client")
        shmem.append("%s %s" % (rel.rsplit("/", 2)[-3] if rel.count("/") >= 2 else rel, state))
    for p in problems[:20]:
        print("  " + p)
    print("client: %d of %d files match, %d as the add-on left them, %d problems; %s (not judged)"
          % (matched, judged, len(left), len(problems), ", ".join(shmem)))
    return 1 if problems else 0


def main(argv):
    with open(os.path.join(ROOT, "private", "local.json"), encoding="utf-8") as fh:
        cfg = json.load(fh)
    if argv[:1] == ["verify"]:
        return verify(cfg)
    print(__doc__)
    return 2


if __name__ == "__main__":
    sys.exit(main(sys.argv[1:]))

"""The gate. Hooks and CI call it; done.py runs it on HEAD.

    python tools/gate.py --quick      content rules on the index (pre-commit)
    python tools/gate.py --msg FILE  check a commit message (commit-msg)
    python tools/gate.py --staged    full check on the index
    python tools/gate.py --head      full check on HEAD and every commit message
    python tools/gate.py rules|records|dll|test   one CI stage (OPENWATCH_GATE_CHECKOUT=1 uses the checkout)

Checks: the content rules (rules.py) on every file and message: private pointers and forbidden phrases, trailers, files
too large or binary, no hero in generic code (a file's result is reused while its path, its blob and
the rules are the same); the records: each file under cmd/, internal/,
pkg/, dll/ and data/ has its origin in docs/MERGE-LEDGER.md, NOTICE has a section for every source a file came from,
and REUSE.toml/SPDX covers every tracked file;
and, on an export of the tree being checked (or the checkout in CI): gofmt, go vet, go build, go mod tidy -diff,
staticcheck (built by tools/get_staticcheck.py), go test, the DLL's build and the DLL's native tests.

Tests on game data use the install that OW_CLIENT_EXE names, or the one of private/local.json, and skip
without one; the graph data made from it is built once before the tests (see test_checks).

The tree goes to a place that all worktrees of the clone share, .git/openwatch-gate/places/N, one for each gate that runs
at the time. Only changed files are written, and Go's cache goes by path, so unchanged packages are not tested again in
any worktree; OPENWATCH_GATE_FULL=1 tests all. All packages run at once, with TEST_TIMEOUT for a binary and RUN_TIMEOUT
for the run, so a test that
hangs fails the gate with its stacks instead of keeping it waiting. The largest package runs in several processes on a
computer with the cores and the free memory for them, and in one on any other (split_for). A test that measures real time calls
testutil.Alone: it skips in the common run and then runs by itself, because in company it gets too little CPU and fails.
The cache can answer for it too.

Quarantine (tools/gate_quarantine.txt): named tests still run; a fail is reported and does not fail the gate; a
passing quarantined test fails the gate until its line is removed. Entries are test function names (stable if a
package moves).
"""

import atexit
import collections
import concurrent.futures
import ctypes
import fnmatch
import hashlib
import itertools
import json
import os
import re
import shutil
import subprocess
import sys
import tempfile
import time

try:
    import tomllib  # Python 3.11+
except ModuleNotFoundError:  # pragma: no cover
    tomllib = None

sys.path.insert(0, os.path.dirname(os.path.abspath(__file__)))
import build  # noqa: E402
import get_staticcheck  # noqa: E402
import go  # noqa: E402
import machine  # noqa: E402
import rules  # noqa: E402

ROOT = os.path.dirname(os.path.dirname(os.path.abspath(__file__)))
CODE_DIRS = ("cmd/", "internal/", "pkg/", "dll/", "data/")


def checkout_mode():
    return os.environ.get("OPENWATCH_GATE_CHECKOUT") == "1"


def work_treeish():
    return "HEAD" if checkout_mode() else None


def dll_env_path():
    return os.path.join(common_dir(), "openwatch-gate", "dll.env")


def read_dll_env():
    env = {}
    try:
        with open(dll_env_path(), encoding="utf-8") as fh:
            for line in fh:
                line = line.strip()
                if not line or line.startswith("#") or "=" not in line:
                    continue
                key, val = line.split("=", 1)
                env[key] = val
    except OSError:
        pass
    return env


def write_dll_env(test_env):
    keys = {k: test_env[k] for k in ("OW_TEST_DLL", "OW_TEST_STANDIN") if k in test_env}
    path = dll_env_path()
    os.makedirs(os.path.dirname(path), exist_ok=True)
    with open(path, "w", encoding="utf-8", newline="\n") as fh:
        for key in sorted(keys):
            fh.write("%s=%s\n" % (key, keys[key]))


def fail(problems):
    print("gate: FAILED", *problems, sep="\n  ")
    return 1


def ok(summary):
    print("gate: pass %s" % summary)
    return 0


def git(*args, data=None, env=None):
    r = subprocess.run(["git", "-C", ROOT] + list(args), input=data, capture_output=True, env=env)
    if r.returncode != 0:
        sys.exit("git %s: %s" % (" ".join(args), r.stderr.decode("utf-8", "replace").strip()))
    return r.stdout


def git_dir():
    return os.path.join(ROOT, git("rev-parse", "--git-dir").decode().strip())


def common_dir():
    """The .git folder that all worktrees share."""
    return os.path.join(ROOT, git("rev-parse", "--git-common-dir").decode().strip())


def alive(pid):
    """Whether the process pid runs."""
    if os.name != "nt":
        try:
            os.kill(pid, 0)
            return True
        except ProcessLookupError:
            return False
        except PermissionError:
            return True
    kernel = ctypes.WinDLL("kernel32", use_last_error=True)
    kernel.OpenProcess.restype = ctypes.c_void_p
    handle = kernel.OpenProcess(0x00100000 | 0x1000, False, pid)  # SYNCHRONIZE, PROCESS_QUERY_LIMITED_INFORMATION
    if not handle:
        return ctypes.get_last_error() == 5  # access denied: another user's
    handle = ctypes.c_void_p(handle)
    try:
        return kernel.WaitForSingleObject(handle, 0) == 0x102  # WAIT_TIMEOUT
    finally:
        kernel.CloseHandle(handle)


def take_place():
    """A folder to export into, held until this process ends.

    The places are reused because both Go caches go by absolute path. Measured on 2026-10-15: 120 s for a tree at a used
    path; the same tree at a new one 470 s, with 3,950 s of CPU."""
    places = os.path.join(common_dir(), "openwatch-gate", "places")
    os.makedirs(places, exist_ok=True)
    mine = os.path.join(git_dir(), "openwatch-gate-place")
    try:
        with open(mine, encoding="utf-8") as fh:
            last = int(fh.read())
    except (OSError, ValueError):
        last = 1
    for n in itertools.chain([last], (n for n in itertools.count(1) if n != last)):
        lock = os.path.join(places, "%d.lock" % n)
        while True:
            try:
                with open(lock, "x", encoding="utf-8") as fh:
                    fh.write("%d\n" % os.getpid())
            except FileExistsError:
                try:
                    with open(lock, encoding="utf-8") as fh:
                        holder = fh.read().strip()
                    age = time.time() - os.path.getmtime(lock)
                except OSError:
                    continue  # its holder is letting go of it
                if (holder.isdigit() and not alive(int(holder))) or (not holder and age > 60):
                    try:
                        os.remove(lock)
                    except OSError:
                        pass
                    continue
                break  # held: the next place
            atexit.register(os.remove, lock)
            with open(mine, "w", encoding="utf-8") as fh:
                fh.write("%d\n" % n)
            place = os.path.join(places, str(n))
            os.makedirs(place, exist_ok=True)
            return place


def entries(treeish):
    """(mode, sha, path) for every file of the index (treeish None) or of a tree."""
    out = []
    if treeish is None:
        for line in git("ls-files", "-s", "-z").split(b"\0"):
            if line:
                meta, path = line.split(b"\t", 1)
                mode, sha, _ = meta.split()
                out.append((mode.decode(), sha.decode(), path.decode("utf-8")))
    else:
        for line in git("ls-tree", "-r", "-z", treeish).split(b"\0"):
            if line:
                meta, path = line.split(b"\t", 1)
                mode, _, sha = meta.split()
                out.append((mode.decode(), sha.decode(), path.decode("utf-8")))
    return out


def blobs(shas):
    """Contents of the given blobs, read in one git process."""
    if not shas:
        return {}
    proc = subprocess.run(["git", "-C", ROOT, "cat-file", "--batch"], input=("\n".join(shas) + "\n").encode(),
                          capture_output=True, check=True)
    out, buf, i = {}, proc.stdout, 0
    for sha in shas:
        nl = buf.index(b"\n", i)
        size = int(buf[i:nl].split()[2])
        out[sha] = buf[nl + 1:nl + 1 + size]
        i = nl + 1 + size + 1
    return out


def table_rows(text, need):
    """Rows (dicts by lower-case header) of every Markdown table in text whose header has all of `need`."""
    rows, header = [], None
    for line in text.splitlines():
        if not line.startswith("|"):
            header = None
            continue
        cells = [c.replace("\\|", "|").strip() for c in re.split(r"(?<!\\)\|", line.strip().strip("|"))]
        if header is None:
            header = [c.lower() for c in cells]
            continue
        if all(re.fullmatch(r":?-{3,}:?", c) for c in cells):
            continue
        row = dict(zip(header, cells))
        if all(k in row for k in need):
            rows.append(row)
    return rows


_SPDX_CR_RE = re.compile(r"^\s*(?://|#|<!--|\*|rem)?\s*SPDX-FileCopyright" r"Text:\s*(.+?)\s*(?:-->|\*/)?\s*$", re.IGNORECASE)
_SPDX_LIC_RE = re.compile(r"^\s*(?://|#|<!--|\*|rem)?\s*SPDX-License-" r"Identifier:\s*(.+?)\s*(?:-->|\*/)?\s*$", re.IGNORECASE)
_LIC_TOKEN_RE = re.compile(r"[A-Za-z0-9.\-+]+")


def _parse_reuse_toml_fallback(text):
    """Minimal fallback parser for REUSE.toml on Python < 3.11 without tomllib."""
    anns, cur, cur_key, in_list = [], None, None, False
    for raw in text.splitlines():
        s = raw.split("#", 1)[0].strip()
        if not s:
            continue
        if in_list:
            if s.startswith("]"):
                in_list = False
                cur_key = None
            else:
                cur[cur_key].append(s.rstrip(",").strip().strip('"'))
            continue
        if s == "[[annotations]]":
            if cur is not None:
                anns.append(cur)
            cur = {}
            continue
        if "=" in s and cur is not None:
            k, v = [p.strip() for p in s.split("=", 1)]
            if v.startswith("["):
                if v.endswith("]"):
                    inner = v[1:-1].strip()
                    cur[k] = [x.strip().strip('"') for x in inner.split(",") if x.strip()] if inner else []
                else:
                    cur[k] = []
                    cur_key = k
                    in_list = True
            else:
                cur[k] = v.strip('"')
    if cur is not None:
        anns.append(cur)
    return {"version": 1, "annotations": anns}


def _reuse_match(pattern, rel):
    """Match a REUSE.toml path glob against a repo-relative POSIX path."""
    if fnmatch.fnmatch(rel, pattern):
        return True
    if pattern.endswith("/**") and rel.startswith(pattern[:-2]):
        return True
    if pattern.startswith("**/") and fnmatch.fnmatch(rel, pattern[3:]):
        return True
    if "/**/" in pattern:
        a, b = pattern.split("/**/", 1)
        if fnmatch.fnmatch(rel, a + "/" + b):
            return True
    return False


def _license_ids(expr):
    """Extract individual SPDX license identifiers from a license expression."""
    ids = []
    for tok in _LIC_TOKEN_RE.findall(expr):
        if tok in ("AND", "OR", "WITH"):
            continue
        ids.append(tok)
    return ids


def reuse_check(ents, data):
    """Verify FSFE REUSE 3.3 metadata coverage and LICENSES/ consistency for all tracked files."""
    by_path = {path: data.get(sha, b"") for _, sha, path in ents}
    problems = []

    raw_toml = by_path.get("REUSE.toml")
    if not raw_toml:
        return ["REUSE.toml: missing FSFE REUSE 3.3 specification file"]
    toml_text = raw_toml.decode("utf-8", "replace")
    try:
        cfg = tomllib.loads(toml_text) if tomllib else _parse_reuse_toml_fallback(toml_text)
    except Exception as exc:
        return ["REUSE.toml: parse error: %s" % exc]

    if cfg.get("version") != 1:
        problems.append("REUSE.toml: version must be 1")

    lic_files = {p[len("LICENSES/"):-4] for p in by_path if p.startswith("LICENSES/") and p.endswith(".txt")}
    if "LicenseRef-OpenWatch-Snapshot-1.0" not in lic_files:
        problems.append("LICENSES/LicenseRef-OpenWatch-Snapshot-1.0.txt: missing")
    elif by_path.get("LICENSE") != by_path.get("LICENSES/LicenseRef-OpenWatch-Snapshot-1.0.txt"):
        problems.append("LICENSE does not match LICENSES/LicenseRef-OpenWatch-Snapshot-1.0.txt")

    annotations = cfg.get("annotations", [])
    for path, raw in by_path.items():
        if path.startswith("LICENSES/"):
            continue
        inline_cr, inline_lic = [], []
        if b"\0" not in raw[:8000]:
            ignoring = False
            for line in raw.decode("utf-8", "replace").splitlines():
                if "REUSE-IgnoreStart" in line:
                    ignoring = True
                    continue
                if "REUSE-IgnoreEnd" in line:
                    ignoring = False
                    continue
                if ignoring:
                    continue
                m = _SPDX_CR_RE.match(line)
                if m:
                    inline_cr.append(m.group(1))
                m = _SPDX_LIC_RE.match(line)
                if m:
                    inline_lic.append(m.group(1))

        # FSFE REUSE 3.3: when multiple [[annotations]] tables in a single REUSE.toml match a file,
        # exclusively the LAST matching table in the file applies to that file.
        matched_ann = None
        for ann in annotations:
            pats = ann.get("path", [])
            if isinstance(pats, str):
                pats = [pats]
            if any(_reuse_match(pat, path) for pat in pats):
                matched_ann = ann

        toml_cr, toml_lic, prec = [], [], "closest"
        if matched_ann is not None:
            prec = matched_ann.get("precedence", "closest")
            cr_val = matched_ann.get("SPDX-FileCopyrightText", [])
            toml_cr = [cr_val] if isinstance(cr_val, str) else list(cr_val)
            lic_val = matched_ann.get("SPDX-License-Identifier", [])
            toml_lic = [lic_val] if isinstance(lic_val, str) else list(lic_val)

        if matched_ann is not None and prec == "override":
            eff_cr, eff_lic = toml_cr, toml_lic
        elif matched_ann is not None and prec == "aggregate":
            eff_cr = inline_cr + toml_cr
            eff_lic = inline_lic + toml_lic
        elif inline_cr or inline_lic:
            eff_cr = inline_cr
            eff_lic = inline_lic
        else:
            eff_cr, eff_lic = toml_cr, toml_lic

        if not eff_cr:
            problems.append("%s: missing SPDX-FileCopyrightText (inline or REUSE.toml)" % path)
        if not eff_lic:
            problems.append("%s: missing SPDX-License-Identifier (inline or REUSE.toml)" % path)
        for expr in eff_lic:
            for lic_id in _license_ids(expr):
                if lic_id in ("NONE", "NOASSERTION") or lic_id not in lic_files:
                    problems.append("%s: SPDX license %r has no matching LICENSES/%s.txt" % (path, lic_id, lic_id))
    return problems


def records_check(ents, data):
    """Every code file has its origin in the ledger; NOTICE has every source; REUSE 3.3 covers every tracked file."""
    by_path = {path: data.get(sha, b"") for _, sha, path in ents}
    code = [p for p in by_path if p.startswith(CODE_DIRS)]
    ledger = by_path.get("docs/MERGE-LEDGER.md", b"").decode("utf-8", "replace")
    notice = by_path.get("NOTICE", b"").decode("utf-8", "replace")
    files = table_rows(ledger, ("path", "origin", "licence"))
    patterns = []
    for r in files:
        for part in r["path"].split(","):
            pat = part.strip().strip("`")
            if pat and " " not in pat:
                patterns.append(pat)
    problems = []
    for p in code:
        if not any(fnmatch.fnmatch(p, pat) for pat in patterns):
            problems.append("%s: no origin row in docs/MERGE-LEDGER.md (Files)" % p)
    sources = {r["origin"].split("@")[0].strip("` ") for r in files if "@" in r["origin"]}
    for s in sorted(sources):
        if not re.search(r"^## %s\s*$" % re.escape(s), notice, re.M):
            problems.append("NOTICE: no section for %s, which files are taken from" % s)
    if "Copyright (C) 2026 OpenWatch Team" not in notice:
        problems.append("NOTICE: missing top-level OpenWatch Team copyright notice")
    problems.extend(reuse_check(ents, data))
    return problems, len(code)


def export_tree(treeish, dest):
    """Makes dest hold the files of the index (treeish None) or of a tree, writing only those that changed: Go's cache
    relies on unchanged files keeping their time."""
    wanted = {path: [mode, sha] for mode, sha, path in entries(treeish)}
    manifest = dest + ".manifest.json"
    last = {}
    if os.path.isdir(dest):
        try:
            with open(manifest, encoding="utf-8") as fh:
                last = json.load(fh)
        except (OSError, ValueError):
            pass
    env = dict(os.environ)
    if treeish is not None:
        env["GIT_INDEX_FILE"] = os.path.join(git_dir(), "openwatch-gate-index")
        git("read-tree", treeish, env=env)
    # without the manifest a broken export writes everything next time
    if os.path.exists(manifest):
        os.remove(manifest)
    os.makedirs(dest, exist_ok=True)
    for folder, _, files in os.walk(dest):
        for name in files:
            full = os.path.join(folder, name)
            rel = os.path.relpath(full, dest).replace(os.sep, "/")
            if last.get(rel) != wanted.get(rel):
                os.remove(full)
    changed = [p for p in wanted if not os.path.exists(os.path.join(dest, *p.split("/")))]
    if changed:
        prefix = os.path.abspath(dest).replace("\\", "/") + "/"
        git("checkout-index", "-f", "-z", "--stdin", "--prefix=" + prefix,
            data="".join(p + "\0" for p in changed).encode("utf-8"), env=env)
    with open(manifest, "w", encoding="utf-8") as fh:
        json.dump(wanted, fh)


TEST_TIMEOUT = "8m"  # a package's test binary at most (go test -timeout); multi-minute match tests use testutil.Alone
RUN_TIMEOUT = 20 * 60  # seconds, for a whole run


def load_quarantine(tree):
    """Test function name → issue number (or "") from tools/gate_quarantine.txt in the tree."""
    try:
        with open(os.path.join(tree, "tools", "gate_quarantine.txt"), encoding="utf-8") as fh:
            text = fh.read()
    except OSError:
        return {}
    names = {}
    for line in text.splitlines():
        s = line.strip()
        if not s or s.startswith("#"):
            continue
        # TestFoo  #N  -- reason
        m = re.match(r"^(\S+)(?:\s+#(\d+))?(?:\s+--\s+.*)?$", s)
        if m:
            names[m.group(1)] = m.group(2) or ""
    return names


def quarantine_issue(name, quarantine):
    """Issue number string if the test function name is quarantined, else None."""
    return quarantine.get(name.rsplit(".", 1)[-1])


WAS_STOPPED = "and was stopped"  # run_tests' note of a run past RUN_TIMEOUT


def run_tests(args, tree, env):
    """go test with args in tree: a finished process with its text output."""
    # Files, not pipes: a pipe's reader thread died of a MemoryError on a loaded PC (2026-10-15), and with the pipe full
    # all test binaries hung and could not report their own limits.
    command = [go.tool("go"), "test", *args]
    with tempfile.TemporaryDirectory(ignore_cleanup_errors=True) as folder:
        paths = [os.path.join(folder, name) for name in ("stdout", "stderr")]
        with open(paths[0], "wb") as out, open(paths[1], "wb") as err:
            running = subprocess.Popen(command, cwd=tree, env=env, stdin=subprocess.DEVNULL, stdout=out, stderr=err)
            note = ""
            try:
                code = running.wait(RUN_TIMEOUT)
            except subprocess.TimeoutExpired:
                end_tree(running)
                code, note = 1, "\ngo test ran past %d s %s" % (RUN_TIMEOUT, WAS_STOPPED)
        texts = []
        for path in paths:
            with open(path, encoding="utf-8", errors="replace", newline="") as fh:
                texts.append(fh.read())
    return subprocess.CompletedProcess(command, code, texts[0], texts[1] + note)


SPLIT_PACKAGE = "openwatch/internal/game/match"  # most of a run's time: hundreds of its tests run one after another

# The groups of SPLIT_PACKAGE's tests by the last letter of the name, of about the same time each (measured 2026-12-21).
# The last group takes every other letter, so each test is in exactly one.
SPLIT_GROUPS = {
    1: [],
    2: ["[^stymoGD5A4]$", "[stymoGD5A4]$"],
    4: ["s$", "[tymoGD5A4]$", "[ekrhawiIx]$", "[^stymoGD5A4ekrhawiIx]$"],
}


def split_for(cpus, free_gb):
    """(processes for SPLIT_PACKAGE, the gate's memory cap in GB) on a computer with that many cores and that much free
    memory. Each process loads the game's data again (4 took 5.7 GB, 1 took 2.4), so the cap grows with them, and 8 GB
    stay free for everything else. A computer without the room runs one process under the cap of 8 GB."""
    if cpus >= 16 and free_gb >= 24:
        return 4, 16
    if cpus >= 8 and free_gb >= 20:
        return 2, 12
    return 1, 8


def cores():
    """The cores this process may use (its affinity counts from Python 3.13 on)."""
    return getattr(os, "process_cpu_count", os.cpu_count)() or 1


def hold_machine():
    """Waits for free memory, caps this process tree, and returns how many processes SPLIT_PACKAGE gets."""
    free = machine.wait_free(4, "gate")
    # CI: its container may have less than the host's memory and cores, which are what a process there sees
    split, cap = (1, 8) if checkout_mode() else split_for(cores(), free)
    machine.cap_self(cap)
    return split


def run_all_tests(args, tree, env, split):
    """go test with args on every package, SPLIT_PACKAGE in split processes beside the others: one finished process with
    the output of all of them, a failed one's last."""
    if split == 1:
        return run_tests(args + ["./..."], tree, env)
    listed = subprocess.run([go.tool("go"), "list", "./..."], cwd=tree, env=env, capture_output=True, text=True, encoding="utf-8")
    others = [p for p in listed.stdout.split() if p != SPLIT_PACKAGE]
    if listed.returncode != 0 or SPLIT_PACKAGE not in listed.stdout.split():
        return run_tests(args + ["./..."], tree, env)

    def split_run():
        # builds the package's tests once: the processes below then only link them
        run_tests(["-run", "^$", SPLIT_PACKAGE], tree, env)
        each = ["-parallel", str(max(2, cores() // split))]
        with concurrent.futures.ThreadPoolExecutor(split) as pool:
            return list(pool.map(lambda group: run_tests(args + each + ["-run", group, SPLIT_PACKAGE], tree, env), SPLIT_GROUPS[split]))

    with concurrent.futures.ThreadPoolExecutor(1) as pool:
        part = pool.submit(split_run)
        runs = [run_tests(args + others, tree, env)] + part.result()
    runs.sort(key=lambda r: r.returncode != 0)
    return subprocess.CompletedProcess(runs[0].args, runs[-1].returncode, "".join(r.stdout for r in runs), "".join(r.stderr for r in runs))


def end_tree(proc):
    """Ends proc and all it started: the test binaries are children of go."""
    if os.name == "nt":
        subprocess.run(["taskkill", "/T", "/F", "/PID", str(proc.pid)], capture_output=True)
    else:
        proc.kill()
    proc.wait()


def content_treeish():
    """Index locally; HEAD in CI (checkout matches HEAD)."""
    return "HEAD" if checkout_mode() else None


def resolve_tree(treeish):
    """Checkout root in CI; exported place tree otherwise."""
    if checkout_mode():
        return ROOT
    tree = os.path.join(take_place(), "tree")
    export_tree(treeish, tree)
    return tree


def base_test_env():
    env = dict(go.go_env())
    env.update(go.client_env())
    if os.environ.get("OPENWATCH_GATE_INJECTION") == "1":
        env["OW_INJECT_TESTS"] = "1"
    return env


def style_checks(tree):
    """gofmt, vet, build, tidy, staticcheck: problems list."""
    if not os.path.exists(os.path.join(tree, "go.mod")):
        return []
    env = go.go_env()
    problems = []

    def run(args):
        return subprocess.run(args, cwd=tree, env=env, capture_output=True, text=True, encoding="utf-8", errors="replace")

    r = run([go.tool("gofmt"), "-l", "."])
    if r.stdout.strip():
        problems.append("gofmt: not formatted: " + ", ".join(r.stdout.split()))
    for args in (["vet", "./..."], ["build", "./..."], ["mod", "tidy", "-diff"]):
        r = run([go.tool("go")] + args)
        if r.returncode != 0:
            problems.append("go %s:\n%s" % (" ".join(args[:2]), (r.stdout + r.stderr).strip()[-3000:]))
    checker = get_staticcheck.binary()
    if not os.path.exists(checker):
        problems.append("staticcheck is not installed: run python tools/get_staticcheck.py")
    else:
        r = run([checker, "./..."])
        if r.returncode != 0:
            problems.append("staticcheck:\n%s" % (r.stdout + r.stderr).strip()[-3000:])
    return problems


def dll_checks(tree, test_env):
    """Build the DLL (and native tests on Windows). Updates test_env. Returns (problems, summary)."""
    problems = []
    dll = "none"
    if not os.path.isdir(os.path.join(tree, "dll")):
        return problems, dll
    out = os.path.join(ROOT, "build", "gate") if checkout_mode() else os.path.join(tree, "..", "gate-build")
    if sys.platform == "win32":
        code, text, dll_file = build.build_dll(tree, out, "gate")
    else:
        code, text, dll_file = build.build_dll_mingw(tree, out, "gate")
    dll = "built"
    if code != 0:
        problems.append("dll build:\n" + text[-3000:])
    elif sys.platform != "win32":
        dll = "built (MinGW)"
        test_env["OW_TEST_DLL"] = dll_file
    else:
        scode, stext, standin = build.build_standin(tree, out, "gate")
        if scode != 0:
            problems.append("stand-in build:\n" + stext[-3000:])
        else:
            test_env["OW_TEST_DLL"] = dll_file
            if standin:
                test_env["OW_TEST_STANDIN"] = standin
        code, text, exe = build.build_dll_tests(tree, out, "gate")
        if code != 0:
            problems.append("dll tests build:\n" + text[-3000:])
        elif exe:
            code, text = build.run_dll_tests(exe, test_env)
            found = re.search(r"dll tests: (\d+) run, (\d+) failed, (\d+) checks", text)
            if code != 0 or not found:
                problems.append("dll tests:\n" + text[-3000:])
            else:
                dll = "built, %s native tests" % found.group(1)
    write_dll_env(test_env)
    return problems, dll


def test_checks(tree, test_env, split):
    """go test with quarantine and alone runs: (problems, summary fragment)."""
    problems = []
    injection = "OW_INJECT_TESTS" in test_env
    if "OW_CLIENT_EXE" in test_env:
        # Makes the graph data once in the shared cache: else each cold binary would, at 1.2 GB and about 7 s each.
        r = run_tests(["-count=1", "-timeout", TEST_TIMEOUT, "-run",
                       "^TestTheGraphsAreMadeFromTheInstallAndKept$", "./internal/game/gamedata/"], tree, test_env)
        if r.returncode != 0:
            problems.append("graph data:\n%s" % (r.stdout + r.stderr).strip()[-3000:])
    # Go's cache answers while the code, the files a test opened and the environment variables it read are the same.
    fresh = ["-count=1"] if os.environ.get("OPENWATCH_GATE_FULL") == "1" else []
    r = run_all_tests(fresh + ["-json", "-timeout", TEST_TIMEOUT], tree, test_env, split)
    record = os.path.join(git_dir(), "openwatch-gate", "tests.jsonl")
    os.makedirs(os.path.dirname(record), exist_ok=True)
    with open(record, "w", encoding="utf-8", newline="\n") as fh:
        fh.write(r.stdout)
    quarantine = load_quarantine(tree)
    passed = skipped = 0
    hard_failed = []  # fails that block the gate
    quarantined = []  # fails listed in gate_quarantine.txt
    left_quarantine = []  # quarantined names that passed (must leave the list)
    failed_in = {}  # package → top-level test names that failed
    output = {}  # per package, what its tests printed
    said = {}  # (package, test) → what it printed
    alone = []  # (package, test) to run by itself afterwards
    mark = "runs alone:"  # AloneSkip in internal/testutil/alone.go
    broken_build = []  # packages that would not build
    broken_fail = []  # packages that failed as a whole (may be only quarantined tests)
    running = set()  # (package, test) that began and did not end: their process died
    panicked = set()  # (package, test) that printed a panic or a signal and did not pass: the tests after it did not run
    said_pass = set()  # (package, test) whose "--- PASS" line came: go writes the pass itself later, after what else its process prints
    started = collections.Counter()  # package → its processes (split) that began and did not end
    for line in r.stdout.splitlines():
        if line.startswith("{"):
            ev = json.loads(line)
            package = ev.get("Package") or ev.get("ImportPath") or ""
            if ev.get("Output"):
                output.setdefault(package, []).append(ev["Output"])
                if ev["Output"].startswith(("panic: ", "fatal error: ", "signal: ")):
                    # after its test's PASS line it is a goroutine left behind, or the process: no pass takes it back
                    panicked.add((package, None if (package, ev.get("Test")) in said_pass else ev.get("Test")))
                elif ev["Output"].lstrip().startswith("--- PASS: "):
                    said_pass.add((package, ev.get("Test")))
            if not ev.get("Test") and ev.get("Action") == "start":
                started[package] += 1
            elif not ev.get("Test") and ev.get("Action") in ("pass", "fail", "skip"):
                started[package] -= 1
            if ev.get("Test") and ev.get("Action") == "run":
                running.add((package, ev["Test"]))
            elif ev.get("Test") and ev.get("Action") in ("pass", "fail", "skip"):
                running.discard((package, ev["Test"]))
                if ev["Action"] == "pass":
                    panicked.discard((package, ev["Test"]))  # it only printed the word
            if ev.get("Output") and ev.get("Test") and "/" not in ev["Test"]:
                said.setdefault((package, ev["Test"]), []).append(ev["Output"])
            if ev.get("Test") and "/" not in ev["Test"]:
                name = "%s.%s" % (package, ev["Test"])
                if ev.get("Action") == "skip" and mark in "".join(said.get((package, ev["Test"]), [])):
                    alone.append((package, ev["Test"]))
                elif ev.get("Action") == "pass":
                    passed += 1
                    if quarantine_issue(name, quarantine) is not None:
                        left_quarantine.append(name)
                elif ev.get("Action") == "skip":
                    skipped += 1
                elif ev.get("Action") == "fail":
                    failed_in.setdefault(package, []).append(ev["Test"])
                    if quarantine_issue(name, quarantine) is not None:
                        quarantined.append(name)
                    else:
                        hard_failed.append(name)
            elif not ev.get("Test") and ev.get("Action") == "build-fail":
                broken_build.append(package)
            elif not ev.get("Test") and ev.get("Action") == "fail":
                broken_fail.append(package)
    for package, test in alone:
        name = "%s.%s" % (package, test)
        one = run_tests(fresh + ["-timeout", TEST_TIMEOUT, "-run", "^%s$" % test, package], tree,
                        dict(test_env, OPENWATCH_ALONE="1"))
        if one.returncode == 0:
            passed += 1
            if quarantine_issue(name, quarantine) is not None:
                left_quarantine.append(name)
        elif quarantine_issue(name, quarantine) is not None:
            quarantined.append(name)
        else:
            hard_failed.append("%s (alone)" % name)
            problems.append("%s %s alone:\n%s" % (package, test, (one.stdout + one.stderr).strip()[-3000:]))
    # A package Action=fail with only quarantined test fails is not a gate failure; build-fail and bare fails (timeouts)
    # still are.
    died = {package for package, _ in panicked}
    broken = list(broken_build)
    for package in dict.fromkeys(broken_fail):  # a split package fails once per process
        names = ["%s.%s" % (package, t) for t in failed_in.get(package, [])]
        if names and package not in died and all(quarantine_issue(n, quarantine) is not None for n in names):
            continue
        broken.append(package)
    broken += sorted(({package for package, _ in running} | {p for p, n in started.items() if n > 0}) - set(broken))
    if WAS_STOPPED in r.stderr or r.returncode != 0 and not (hard_failed or broken or broken_fail):
        # no test says so: the run was stopped, or go or a test process was killed
        problems.append("go test ended with code %d before its tests did:\n%s\n(every test's output: %s)" % (
            r.returncode, r.stderr.strip()[-2000:], record))
    for name in left_quarantine:
        issue = quarantine_issue(name, quarantine) or "?"
        problems.append("quarantine: %s is passing; remove it from tools/gate_quarantine.txt (#%s)" % (name, issue))
    if hard_failed or broken:
        detail = "".join("\n%s:\n%s" % (package, "".join(output.get(package, [])[-25:])) for package in broken[:3])
        problems.append("go test: %d failed: %s; packages that failed as a whole: %s%s\n%s\n(every test's output: %s)" % (
            len(hard_failed), ", ".join(hard_failed[:20]) or "none", ", ".join(broken[:10]) or "none",
            detail[-3000:], r.stderr.strip()[-2000:], record))
    elif quarantined:
        # Still failing, but allowed: surface them on a passing gate.
        print("gate: quarantined %d fail(s): %s" % (
            len(quarantined),
            ", ".join("%s (#%s)" % (n, quarantine_issue(n, quarantine) or "?") for n in quarantined[:20])))
    q = (", %d quarantined" % len(quarantined)) if quarantined else ""
    return problems, "tests: %d passed, %d skipped%s; injection tests: %s" % (
        passed, skipped, q, "on" if injection else "off (D28)")


def code_checks(tree, split):
    """gofmt, vet, build, tests and the DLL's build on an exported tree: (problems, summary)."""
    if not os.path.exists(os.path.join(tree, "go.mod")):
        return [], "no code"
    problems = style_checks(tree)
    test_env = base_test_env()
    dll_problems, dll = dll_checks(tree, test_env)
    problems += dll_problems
    test_problems, test_summary = test_checks(tree, test_env, split)
    problems += test_problems
    return problems, "gofmt, vet, build, tidy, staticcheck: ok; dll: %s; %s" % (dll, test_summary)


def rules_check(r, ents, data):
    """The content rules' problems of all files; a file's result is kept while its path, its blob and the rules are the
    same."""
    # Without this, 1,664 files gave 10.4 million word sequences to hash, 12 to 18 s a gate (2026-10-15).
    digest = hashlib.sha256()
    for name in ("rules.py", "rules_hashes.txt", "rules_allow.txt",
                 "../data/game_heroes_174.json"):
        try:
            with open(os.path.join(os.path.dirname(rules.__file__), name), "rb") as fh:
                content = hashlib.sha256(fh.read()).hexdigest()
        except OSError:
            content = "missing"
        digest.update(("%s %s\n" % (name, content)).encode())
    digest.update(repr(sorted(r.local)).encode())
    key = digest.hexdigest()
    cache = os.path.join(common_dir(), "openwatch-gate", "rules.json")
    old = {}
    try:
        with open(cache, encoding="utf-8") as fh:
            saved = json.load(fh)
        if saved["key"] == key:
            old = dict(saved["files"])
    except (OSError, ValueError, KeyError, TypeError):
        pass
    new, problems = {}, []
    for mode, sha, path in ents:
        if sha in data:
            name = "%s %s" % (sha, path)
            found = old.get(name)
            if found is None:
                found = r.check_file(path, data[sha])
            new[name] = found
            problems += found
    os.makedirs(os.path.dirname(cache), exist_ok=True)
    part = "%s.%d" % (cache, os.getpid())
    with open(part, "w", encoding="utf-8") as fh:
        json.dump({"key": key, "files": new}, fh)
    try:
        os.replace(part, cache)
    except OSError:
        os.remove(part)
    return problems


def _walk_worktree_ents():
    """Fallback entry loader when gate.py rules/records/--quick runs inside an extracted source archive without .git."""
    skip_dirs = {".git", "scratch", "build", ".toolchain", "__pycache__", "dist"}
    ents, data = [], {}
    for dirpath, dirnames, filenames in os.walk(ROOT):
        dirnames[:] = sorted(d for d in dirnames if d not in skip_dirs)
        for name in sorted(filenames):
            full = os.path.join(dirpath, name)
            rel = os.path.relpath(full, ROOT).replace("\\", "/")
            if rel.startswith("data/launcherpayload/"):
                continue
            if os.path.islink(full):
                ents.append(("120000", rel, rel))
                continue
            with open(full, "rb") as fh:
                raw = fh.read()
            mode = "100755" if (os.stat(full).st_mode & 0o111) else "100644"
            ents.append((mode, rel, rel))
            data[rel] = raw
    return ents, data


def load_ents(treeish):
    if not os.path.exists(os.path.join(ROOT, ".git")):
        ents, data = _walk_worktree_ents()
        problems = ["%s: mode %s (symbolic links and submodules are not allowed)" % (p, m)
                    for m, _, p in ents if m not in ("100644", "100755")]
        return ents, data, problems
    ents = entries(treeish)
    problems = ["%s: mode %s (symbolic links and submodules are not allowed)" % (p, m)
                for m, _, p in ents if m not in ("100644", "100755")]
    data = blobs([sha for mode, sha, _ in ents if mode in ("100644", "100755")])
    return ents, data, problems


def check_rules(treeish):
    r = rules.Rules()
    ents, data, problems = load_ents(treeish)
    if not os.path.exists(os.path.join(ROOT, ".git")):
        for mode, sha, path in ents:
            if sha in data:
                problems += r.check_file(path, data[sha])
        return problems
    return problems + rules_check(r, ents, data)


def check_records(treeish):
    ents, data, _ = load_ents(treeish)
    problems, n_code = records_check(ents, data)
    return problems, n_code


def check(treeish):
    """All checks on the index (treeish None) or a tree: (entries, problems, summary)."""
    ents, data, problems = load_ents(treeish)
    r = rules.Rules()
    problems += rules_check(r, ents, data)
    rec_problems, n_code = records_check(ents, data)
    problems += rec_problems
    if problems:
        return ents, problems, ""
    split = hold_machine()
    tree = resolve_tree(treeish)
    code_problems, code_summary = code_checks(tree, split)
    return ents, code_problems, "rules: %d files; records: %d code files with origins; %s" % (len(ents), n_code, code_summary)


def main(argv):
    if argv[:1] == ["--quick"]:
        treeish = content_treeish()
        problems = check_rules(treeish)
        rec, _ = check_records(treeish)
        problems += rec
        if problems:
            return fail(problems)
        print("gate: pass (rules, records)")
        return 0
    if argv[:1] == ["rules"]:
        problems = check_rules(content_treeish())
        if problems:
            return fail(problems)
        print("gate: pass (rules)")
        return 0
    if argv[:1] == ["records"]:
        problems, n = check_records(content_treeish())
        if problems:
            return fail(problems)
        print("gate: pass (records: %d code files)" % n)
        return 0
    if argv[:1] == ["dll"]:
        machine.wait_free(4, "gate")
        machine.cap_self(8)
        tree = resolve_tree(content_treeish())
        test_env = base_test_env()
        problems, dll = dll_checks(tree, test_env)
        if problems:
            return fail(problems)
        print("gate: pass (dll: %s)" % dll)
        return 0
    if argv[:1] == ["test"]:
        split = hold_machine()
        tree = resolve_tree(content_treeish())
        test_env = base_test_env()
        test_env.update(read_dll_env())
        problems, summary = test_checks(tree, test_env, split)
        if problems:
            return fail(problems)
        print("gate: pass (%s)" % summary)
        return 0
    if argv[:1] == ["--staged"]:
        ents, problems, summary = check(None)
        if problems:
            return fail(problems)
        print("gate: pass at index (%s)" % summary)
        return 0
    if argv[:1] == ["--msg"] and len(argv) == 2:
        with open(argv[1], encoding="utf-8") as fh:
            text = fh.read()
        problems = rules.Rules().check_message(text)
        if problems:
            return fail(problems)
        print("gate: pass (message)")
        return 0
    if argv[:1] == ["--head"]:
        ents, problems, summary = check("HEAD")
        r = rules.Rules()
        for sha in git("rev-list", "HEAD").decode().split():
            msg = git("log", "-1", "--format=%B", sha).decode("utf-8", "replace")
            problems += ["%s: %s" % (sha[:12], p) for p in r.check_message(msg)]
        if problems:
            return fail(problems)
        print("gate: pass at HEAD (%s)" % summary)
        return 0
    print(__doc__)
    return 2


if __name__ == "__main__":
    sys.exit(main(sys.argv[1:]))

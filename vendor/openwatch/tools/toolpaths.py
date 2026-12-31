"""Where the tools find the local install, the server tree and their caches. Every tool takes its paths from here.

Each path is, in order: an environment variable, a key of private/local.json (not tracked; the checkout's own, else the
main checkout's), then a default inside the repository. Nothing here names a machine.

    OW_INSTALL         "game_root"    the local game install (the folder that holds _retail_; falls back to OW174_INSTALL)
    OW_SERVER_WT       -              the server tree the Go helpers build in (default: this repository)
    OW_TOOLS_CACHE     -              the tools' caches (default scratch/tools-cache, ignored by git)
    OW_TOOLS_OUT       -              the tools' outputs: runs, reports (default scratch/tools-out, ignored by git)
    OPENWATCH_CACHE    -              the graph data made from the install (default local/cache of the main checkout)
"""
import glob
import json
import os
import re
import subprocess
import sys

TOOLS = os.path.dirname(os.path.abspath(__file__))
ROOT = os.path.dirname(TOOLS)


def _main_checkout(root):
    """The main checkout of a linked worktree (its .git is a file naming <main>/.git/worktrees/<name>), else root."""
    dot_git = os.path.join(root, ".git")
    if os.path.isfile(dot_git):
        with open(dot_git, encoding="utf-8") as fh:
            line = fh.read().strip()
        if line.startswith("gitdir:"):
            gitdir = os.path.normpath(os.path.join(root, line[len("gitdir:"):].strip()))
            return os.path.dirname(os.path.dirname(os.path.dirname(gitdir)))
    return root


def local_config():
    """private/local.json of this checkout, else of the main checkout; {} when there is none."""
    for base in (ROOT, _main_checkout(ROOT)):
        path = os.path.join(base, "private", "local.json")
        if os.path.isfile(path):
            with open(path, encoding="utf-8") as fh:
                return json.load(fh)
    return {}


def _pick(envs, key, default):
    if isinstance(envs, str):
        envs = (envs,)
    for env in envs:
        value = os.environ.get(env)
        if value:
            return value
    if key:
        value = local_config().get(key)
        if value:
            return value
    return default


def install():
    """The local game install, the folder holding _retail_ ('' when none is configured)."""
    return _pick(("OW_INSTALL", "OW174_INSTALL"), "game_root", "")


def server_tree():
    """The server tree the Go helpers build in: this repository unless OW_SERVER_WT names another worktree."""
    return os.environ.get("OW_SERVER_WT") or ROOT


def cache(*parts):
    """A path under the tools' cache folder, its parent folder made."""
    path = os.path.join(os.environ.get("OW_TOOLS_CACHE") or os.path.join(ROOT, "scratch", "tools-cache"), *parts)
    os.makedirs(os.path.dirname(path) if parts else path, exist_ok=True)
    return path


def out(*parts):
    """A path under the tools' output folder, its parent folder made."""
    path = os.path.join(os.environ.get("OW_TOOLS_OUT") or os.path.join(ROOT, "scratch", "tools-out"), *parts)
    os.makedirs(os.path.dirname(path) if parts else path, exist_ok=True)
    return path


def go_run(package, *args, **kwargs):
    """Runs a Go helper of the server tree (go run PACKAGE ARGS through tools/go.py, in server_tree()) and returns its
    standard output as text; kwargs go to subprocess.run. Exits with the helper's error output when it fails."""
    cmd = [sys.executable, os.path.join(TOOLS, "go.py"), "-C", server_tree(), "run", package] + [str(a) for a in args]
    r = subprocess.run(cmd, capture_output=True, text=True, encoding="utf-8", errors="replace", **kwargs)
    if r.returncode:
        raise SystemExit("go run %s failed:\n%s" % (package, r.stderr[-2000:]))
    return r.stdout


def graph_data():
    """The newest graph data file the server tree's decoder reads (graphs-<build>-d<DecoderVersion>-<inputs>.json.gz, made
    from the install by the server or any Go helper that loads the graph store) in OPENWATCH_CACHE, else local/cache of
    the main checkout; the newest of any decoder version when none matches."""
    folder = os.environ.get("OPENWATCH_CACHE") or os.path.join(_main_checkout(ROOT), "local", "cache")
    ver = "*"
    try:
        with open(os.path.join(server_tree(), "internal", "game", "gamedata", "gamedata.go"), encoding="utf-8") as fh:
            m = re.search(r"DecoderVersion = (\d+)", fh.read())
            ver = m.group(1) if m else "*"
    except OSError:
        pass
    found = glob.glob(os.path.join(folder, "graphs-*-d%s-*.json.gz" % ver)) or glob.glob(os.path.join(folder, "graphs-*.json.gz"))
    if not found:
        raise SystemExit("no graph data in %s: run any helper that loads the graph store (go run ./tools/soflags) or set OPENWATCH_CACHE" % folder)
    return max(found, key=os.path.getmtime)

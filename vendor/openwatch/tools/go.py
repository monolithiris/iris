"""Run the Go toolchain kept under .toolchain/: python tools/go.py [-C DIR] ARGS...

Its caches, settings and telemetry live under .toolchain/state; modules live in scratch/gomodcache. Data built by
tests from a local install lives in local/cache of the main checkout (OPENWATCH_CACHE), shared by its worktrees and
the gate's exported tree. The install itself is configured by private/local.json (client_env), unless OW_CLIENT_EXE is set.
It never fetches another toolchain (GOTOOLCHAIN=local). Modules come from proxy.golang.org and are checked against
sum.golang.org (go.sum).
It waits for OW_GO_FREE_GB of free memory (default 4) and holds itself and all it starts to OW_GO_CAP_GB
(default 8). CGO_ENABLED is 0 unless the environment sets it.
"""
import json
import os
import shutil
import subprocess
import sys

sys.path.insert(0, os.path.dirname(os.path.abspath(__file__)))
import machine  # noqa: E402

ROOT = os.path.dirname(os.path.dirname(os.path.abspath(__file__)))


def main_checkout(root):
    """The checkout whose .toolchain/ and scratch/ serve root: root itself, or the main checkout for a linked worktree
    that lacks its own .toolchain/."""
    dot_git = os.path.join(root, ".git")
    if os.path.isdir(os.path.join(root, ".toolchain")) or not os.path.isfile(dot_git):
        return root
    with open(dot_git, encoding="utf-8") as fh:
        line = fh.read().strip()
    if not line.startswith("gitdir:"):
        return root
    # MAIN/.git/worktrees/NAME
    gitdir = os.path.normpath(os.path.join(root, line[len("gitdir:"):].strip()))
    return os.path.dirname(os.path.dirname(os.path.dirname(gitdir)))


HOME = main_checkout(ROOT)
TOOLCHAIN = os.path.join(HOME, ".toolchain")


def goroot():
    """The toolchain under .toolchain/ when there is one, else the Go found on PATH."""
    current = os.path.join(TOOLCHAIN, "current.txt")
    if os.path.exists(current):
        with open(current) as fh:
            return os.path.join(TOOLCHAIN, fh.read().strip(), "go")
    found = shutil.which("go")
    if not found:
        sys.exit("go: no toolchain under .toolchain/ and no go on PATH")
    return subprocess.run([found, "env", "GOROOT"], capture_output=True, text=True).stdout.strip()


def _find_client_exe(cfg):
    """Locate the configured client executable from private/local.json without hardcoding a product binary name."""
    explicit = cfg.get("client_exe", "")
    if explicit and os.path.isfile(explicit):
        return explicit
    retail = os.path.join(cfg.get("game_root", ""), "_retail_")
    if os.path.isdir(retail):
        best, best_size = "", 0
        try:
            for name in os.listdir(retail):
                if not name.lower().endswith(".exe"):
                    continue
                candidate = os.path.join(retail, name)
                if os.path.isfile(candidate):
                    size = os.path.getsize(candidate)
                    if size > 10 * 1024 * 1024 and size > best_size:
                        best, best_size = candidate, size
        except OSError:
            pass
        if best:
            return best
    return ""


def client_env():
    """OW_CLIENT_EXE and OW_MANIFEST for tests that read a local compatible client install, and OW_REPLAY_RECORDING
    (key "replay_recording", a played match's recording directory) for replay tests, when this machine's
    private/local.json names them (not tracked; the checkout's own, else the main checkout's, so a worktree finds it);
    otherwise nothing, and those tests skip."""
    for base in (ROOT, HOME):
        path = os.path.join(base, "private", "local.json")
        if os.path.exists(path):
            with open(path, encoding="utf-8") as fh:
                cfg = json.load(fh)
            exe = _find_client_exe(cfg)
            env = {}
            if exe:
                env["OW_CLIENT_EXE"] = exe
            if os.path.isfile(cfg.get("manifest", "")):
                env["OW_MANIFEST"] = cfg["manifest"]
            if os.path.isdir(cfg.get("replay_recording", "")):
                env["OW_REPLAY_RECORDING"] = cfg["replay_recording"]
            return env
    return {}


def go_env():
    """The environment the contained toolchain runs in."""
    root = goroot()
    state = os.path.join(TOOLCHAIN, "state")
    env = dict(os.environ)
    for key, value in client_env().items():
        env.setdefault(key, value)
    env.update({
        "GOROOT": root,
        "GOPATH": os.path.join(state, "gopath"),
        "GOCACHE": os.path.join(state, "cache"),
        "GOENV": os.path.join(state, "env"),
        "APPDATA": os.path.join(state, "appdata"),
        "GOMODCACHE": os.path.join(HOME, "scratch", "gomodcache"),
        "OPENWATCH_CACHE": env.get("OPENWATCH_CACHE", os.path.join(HOME, "local", "cache")),
        "GOTOOLCHAIN": "local",
        "CGO_ENABLED": env.get("CGO_ENABLED", "0"),
        "PATH": os.path.join(root, "bin") + os.pathsep + env.get("PATH", ""),
        "GOPROXY": "https://proxy.golang.org",
        "GOSUMDB": "sum.golang.org",
        "GONOSUMDB": "",
        "GOPRIVATE": "",
    })
    for d in ("gopath", "cache", "appdata"):
        os.makedirs(os.path.join(state, d), exist_ok=True)
    return env


def tool(name):
    """The path of a program of the contained toolchain (go, gofmt)."""
    return os.path.join(goroot(), "bin", name + (".exe" if sys.platform == "win32" else ""))


def main(argv):
    cwd = None
    while argv[:1] == ["-C"]:
        cwd, argv = argv[1], argv[2:]
    env = go_env()
    machine.wait_free(float(env.get("OW_GO_FREE_GB", "4")), "go")
    machine.cap_self(float(env.get("OW_GO_CAP_GB", "8")))
    try:
        return subprocess.run([tool("go")] + argv, env=env, cwd=cwd).returncode
    except KeyboardInterrupt:
        return 130


if __name__ == "__main__":
    sys.exit(main(sys.argv[1:]))

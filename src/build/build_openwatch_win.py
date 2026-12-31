"""Build the Windows OpenWatch outputs into vendor/openwatch/build.

Builds only what iris needs:
  - build/OpenWatchServer.exe (native Windows server, tags owgcclock)
  - build/openwatch.exe       (copy of OpenWatchServer.exe)
  - build/openwatch.dll       (MSVC DLL via vcvars64)

Skips the Linux server and the Gio GUI launcher.
Requires on PATH: Go (tools/go/bin), git (tools/git/cmd); VS 2022 BuildTools for vcvars64.
Usage: python src/build/build_openwatch_win.py [--root PATH_TO_IRIS]
"""
import os
import sys
import time

HERE = os.path.dirname(os.path.abspath(__file__))
ROOT = os.path.dirname(os.path.dirname(HERE))
if "--root" in sys.argv:
    ROOT = os.path.abspath(sys.argv[sys.argv.index("--root") + 1])

SRC = os.path.join(ROOT, "vendor", "openwatch")
OUT = os.path.join(SRC, "build")
sys.path.insert(0, os.path.join(SRC, "tools"))
import build  # noqa: E402


def timed(name, fn):
    t0 = time.time()
    code, text, path = fn()
    dt = time.time() - t0
    ok = build.emit(name, code, text, path, COMMIT)
    print("build: %s elapsed %.2fs" % (name, dt))
    return ok


COMMIT = build.commit_of(SRC)
print("build: commit=%s out=%s" % (COMMIT, OUT))
os.makedirs(OUT, exist_ok=True)
ok = True
ok &= timed("server-windows", lambda: build.build_server(SRC, OUT, COMMIT, "windows"))
ok &= timed("server-compat", lambda: build.copy_server_compat(OUT))
ok &= timed("dll-msvc", lambda: build.build_dll(SRC, OUT, COMMIT))
sys.exit(0 if ok else 1)

"""Build OpenWatch: python tools/build.py [--src DIR] [--out DIR] [--commit ID] [--test-dll]

Writes six files into --out. The programs are OpenWatchServer (Linux server), OpenWatchServer.exe (Windows server),
OpenWatchLauncher.exe (Windows GUI launcher, DLL embedded), OpenWatchLauncher (Linux Proton launcher), and openwatch.exe.
openwatch.exe is a copy of OpenWatchServer.exe. The sixth file is openwatch.dll.

The host's server is native. The other server is a cross build (CGO off). On Windows the DLL uses MSVC; on other hosts
it uses MinGW-w64. Both always build the single clean DLL (network policy, crashdump, settings redirect, and relay).
Defaults: --src is this repository, --out is build/ in it, --commit is HEAD's, with "+changes" added when tracked files
differ from it. With --test-dll the DLL's native tests (dll/tests) are built into dll_tests.exe and run (Windows/MSVC
only).
"""
import argparse
import hashlib
import os
import shutil
import subprocess
import sys

sys.path.insert(0, os.path.dirname(os.path.abspath(__file__)))
import go  # noqa: E402
import winicon  # noqa: E402

ROOT = os.path.dirname(os.path.dirname(os.path.abspath(__file__)))
SERVER_LINUX = "OpenWatchServer"
SERVER_WINDOWS = "OpenWatchServer.exe"
SERVER_COMPAT = "openwatch.exe"
LAUNCHER_WINDOWS = "OpenWatchLauncher.exe"
LAUNCHER_LINUX = "OpenWatchLauncher"
DLL_NAME = "openwatch.dll"
VSWHERE = os.path.join(os.environ.get("ProgramFiles(x86)", r"C:\Program Files (x86)"),
                       "Microsoft Visual Studio", "Installer", "vswhere.exe")

CPP_FLAGS = ["/std:c++17", "/O2", "/W4", "/WX", "/EHsc", "/MT", "/GS", "/DUNICODE", "/D_UNICODE",
             "/DWIN32_LEAN_AND_MEAN", "/DNOMINMAX", "/D_WIN32_WINNT=0x0A00", "/MP"]  # /MP: one call's files at once
C_FLAGS = ["/O2", "/W3", "/MT", "/GS", "/MP"]
ENTRY = "openwatch.cpp"  # DllMain and the exports; the native tests leave it out
MINGW_CXX = "x86_64-w64-mingw32-g++"
MINGW_CC = "x86_64-w64-mingw32-gcc"
MINGW_CPP = ["-std=c++17", "-O2", "-Wall", "-DUNICODE", "-D_UNICODE", "-DWIN32_LEAN_AND_MEAN", "-DNOMINMAX",
             "-D_WIN32_WINNT=0x0A00"]
MINGW_C = ["-O2", "-Wall", "-DWIN32_LEAN_AND_MEAN", "-D_WIN32_WINNT=0x0A00"]


def windows_server(directory):
    """The Windows server in directory: OpenWatchServer.exe, or openwatch.exe when that is the file present."""
    primary = os.path.join(directory, SERVER_WINDOWS)
    if os.path.isfile(primary):
        return primary
    return os.path.join(directory, SERVER_COMPAT)


def commit_of(src):
    def git(*args):
        return subprocess.run(["git", "-C", src] + list(args), capture_output=True, text=True).stdout.strip()
    head = git("rev-parse", "--short=12", "HEAD") or "uncommitted"
    return head + ("+changes" if git("status", "--porcelain", "--untracked-files=no") else "")


def vcvars():
    developer = os.environ.get("VSINSTALLDIR")
    if developer:
        path = os.path.join(developer, "VC", "Auxiliary", "Build", "vcvars64.bat")
        if not os.path.isfile(path):
            raise SystemExit("build: VSINSTALLDIR has no x64 C++ compiler environment")
        return path
    found = subprocess.run([VSWHERE, "-latest", "-products", "*", "-requires",
                            "Microsoft.VisualStudio.Component.VC.Tools.x86.x64", "-property", "installationPath"],
                           capture_output=True, text=True).stdout.strip() if os.path.exists(VSWHERE) else ""
    path = os.path.join(found, "VC", "Auxiliary", "Build", "vcvars64.bat") if found else ""
    if not path or not os.path.exists(path):
        raise SystemExit("build: no Visual Studio with the x64 C++ tools was found")
    return path


def build_server(src, out, commit, goos):
    """Builds the server for goos (linux or windows)."""
    name = SERVER_WINDOWS if goos == "windows" else SERVER_LINUX
    exe = os.path.join(out, name)
    env = dict(go.go_env())
    native = (goos == "windows" and sys.platform == "win32") or (goos == "linux" and sys.platform != "win32")
    if not native:
        env["GOOS"], env["GOARCH"], env["CGO_ENABLED"] = goos, "amd64", "0"
    # the tag and -checklinkname=0 go together: internal/game/server/gcclock.go
    ldflags = "-checklinkname=0 -X openwatch/internal/version.Commit=" + commit
    if os.environ.get("OW_RELEASE"):
        ldflags += " -X openwatch/internal/version.Release=" + os.environ["OW_RELEASE"]
    r = subprocess.run([go.tool("go"), "build", "-trimpath", "-tags", "owgcclock", "-ldflags", ldflags,
                        "-o", exe, "./cmd/openwatch"], cwd=src, env=env, capture_output=True, text=True)
    return r.returncode, (r.stdout + r.stderr).strip(), exe


def copy_server_compat(out):
    """Copies OpenWatchServer.exe onto openwatch.exe."""
    src = os.path.join(out, SERVER_WINDOWS)
    dest = os.path.join(out, SERVER_COMPAT)
    try:
        shutil.copy2(src, dest)
    except OSError as err:
        return 1, "build: copy %s failed: %s" % (SERVER_COMPAT, err), None
    return 0, "", dest


def drop_legacy_linux_name(out):
    """Removes the old unsuffixed Linux server name after OpenWatchServer is written."""
    legacy = os.path.join(out, "openwatch")
    if os.path.isfile(legacy):
        os.remove(legacy)


def prepare_launcher_payload(src, dll):
    """Copies the DLL and the license texts (LICENSE, NOTICE, LICENSES/*.txt) into data/launcherpayload for the launcher embed."""
    payload = os.path.join(src, "data", "launcherpayload")
    os.makedirs(payload, exist_ok=True)
    shutil.copyfile(dll, os.path.join(payload, DLL_NAME))
    parts = []
    for name in ("LICENSE", "NOTICE"):
        with open(os.path.join(src, name), "rb") as fh:
            parts.append(fh.read())
    lic_dir = os.path.join(src, "LICENSES")
    if os.path.isdir(lic_dir):
        for fname in sorted(os.listdir(lic_dir)):
            if not fname.endswith(".txt"):
                continue
            with open(os.path.join(lic_dir, fname), "rb") as fh:
                parts.append(("--- LICENSES/" + fname + " ---\n").encode("utf-8") + fh.read())
    with open(os.path.join(payload, "LICENSE.txt"), "wb") as fh:
        fh.write(b"\r\n\r\n".join(parts).replace(b"\r\n", b"\n").replace(b"\n", b"\r\n"))


def build_launcher(src, out, commit, dll):
    """Builds OpenWatchLauncher.exe with the DLL and Windows app icon embedded (tags owclient, owportable)."""
    if not dll or not os.path.isfile(dll):
        return 1, "build: missing %s" % DLL_NAME, None
    prepare_launcher_payload(src, dll)
    exe = os.path.join(out, LAUNCHER_WINDOWS)
    env = dict(go.go_env())
    env["CGO_ENABLED"] = "1"
    if sys.platform != "win32":
        env["GOOS"], env["GOARCH"] = "windows", "amd64"
        env["CC"] = os.environ.get("CC", MINGW_CC)
        env["CXX"] = os.environ.get("CXX", MINGW_CXX)
        if not shutil.which(env["CC"]):
            return 1, "build: %s not found (install gcc-mingw-w64-x86-64)" % env["CC"], None
    ldflags = "-H=windowsgui -s -w -X openwatch/internal/version.Commit=%s+launcher" % commit
    # A release's version, and where and with which key it updates itself (docs/CI.md); without them it never updates.
    for env_name, name in (("OW_RELEASE", "version.Release"), ("OW_UPDATE_URL", "selfupdate.URL"),
                           ("OW_UPDATE_KEY", "selfupdate.Key")):
        if os.environ.get(env_name):
            ldflags += " -X openwatch/internal/%s=%s" % (name, os.environ[env_name])
    icon_syso = os.path.join(src, "cmd", "openwatch", "zz_openwatch_icon_windows_amd64.syso")
    try:
        winicon.write_launcher_syso(icon_syso, env=env)
        r = subprocess.run([go.tool("go"), "build", "-trimpath", "-tags", "owclient,owportable", "-ldflags", ldflags,
                            "-o", exe, "./cmd/openwatch"], cwd=src, env=env, capture_output=True, text=True)
        return r.returncode, (r.stdout + r.stderr).strip(), exe
    finally:
        if os.path.exists(icon_syso):
            try:
                os.remove(icon_syso)
            except OSError:
                pass


def install_linux_launcher(src, out):
    """Installs tools/OpenWatchLauncher as OpenWatchLauncher in the output folder."""
    src_script = os.path.join(src, "tools", LAUNCHER_LINUX)
    dest = os.path.join(out, LAUNCHER_LINUX)
    if not os.path.isfile(src_script):
        return 1, "build: missing %s" % src_script, None
    try:
        shutil.copyfile(src_script, dest)
        os.chmod(dest, 0o755)
    except OSError as err:
        return 1, "build: install %s failed: %s" % (LAUNCHER_LINUX, err), None
    return 0, "", dest


def dll_sources(dll_dir):
    """(cpp, c, tests, standin): the DLL's own C++ files, the vendored C files, the native tests' C++ files and the
    stand-in program's (dll/tests/standin)."""
    cpp, c, tests, standin = [], [], [], []
    for base, dirs, files in os.walk(dll_dir):
        dirs.sort()
        rel = os.path.relpath(base, dll_dir)
        in_standin = rel == os.path.join("tests", "standin")
        in_tests = rel == "tests" or rel.startswith("tests" + os.sep)
        for name in sorted(files):
            path = os.path.join(base, name)
            if name.endswith(".cpp"):
                (standin if in_standin else tests if in_tests else cpp).append(path)
            elif name.endswith(".c") and not in_tests:
                c.append(path)
    stems = [os.path.splitext(os.path.basename(p))[0] for p in cpp + c]
    if len(set(stems)) != len(stems):
        raise SystemExit("build: two DLL sources share a file name: " + ", ".join(sorted(stems)))
    return cpp, c, tests, standin


def include_dirs(dll_dir):
    dirs = [dll_dir]
    third = os.path.join(dll_dir, "third_party")
    if os.path.isdir(third):
        for name in sorted(os.listdir(third)):
            inc = os.path.join(third, name, "include")
            if os.path.isdir(inc):
                dirs.append(inc)
    return dirs


def obj_name(path):
    return os.path.splitext(os.path.basename(path))[0] + ".obj"


_vs_env = None


def vs_env(obj):
    """The environment after vcvars64.bat, made once in a process: it cost 1.6 s a call, and a gate made three."""
    global _vs_env
    if _vs_env is None:
        bat = os.path.join(obj, "vs_env.bat")
        with open(bat, "w", encoding="ascii") as fh:
            fh.write('@echo off\r\ncall "%s" >nul\r\nif errorlevel 1 exit /b 1\r\nset\r\n' % vcvars())
        env = dict(os.environ)
        env["PATH"] = os.path.dirname(VSWHERE) + os.pathsep + env.get("PATH", "")
        r = subprocess.run(["cmd", "/d", "/c", bat], cwd=obj, env=env, capture_output=True, text=True)
        if r.returncode != 0:
            raise SystemExit("build: the compiler environment failed:\n" + (r.stdout + r.stderr).strip())
        _vs_env = dict(line.split("=", 1) for line in r.stdout.splitlines()
                       if "=" in line and not line.startswith("="))
    return _vs_env


def run_vs(obj, lines):
    """Runs command lines in a Visual Studio x64 environment, in obj; stops at the first that fails."""
    bat = os.path.join(obj, "build_step.bat")
    with open(bat, "w", encoding="ascii") as fh:
        fh.write("@echo off\r\n")
        for line in lines:
            fh.write(line + "\r\nif errorlevel 1 exit /b 1\r\n")
    r = subprocess.run(["cmd", "/d", "/c", bat], cwd=obj, env=vs_env(obj), capture_output=True, text=True)
    return r.returncode, (r.stdout + r.stderr).strip()


def quoted(paths):
    return " ".join('"%s"' % p for p in paths)


def build_dll(src, out, commit):
    dll_dir = os.path.join(src, "dll")
    cpp, c, _, _ = dll_sources(dll_dir)
    obj = os.path.join(out, "obj")
    os.makedirs(obj, exist_ok=True)
    stamp = os.path.join(obj, "ow_commit.h")
    with open(stamp, "w", encoding="ascii") as fh:
        fh.write('#define OW_COMMIT "%s"\n' % commit)
    dll = os.path.join(out, DLL_NAME)
    incs = " ".join('/I"%s"' % d for d in include_dirs(dll_dir))
    lines = []
    if c:
        lines.append('cl /nologo /c %s %s /Fo"%s\\\\" %s' % (" ".join(C_FLAGS), incs, obj, quoted(c)))
    lines.append('cl /nologo /c %s %s /FI"%s" /Fo"%s\\\\" %s' % (" ".join(CPP_FLAGS), incs, stamp, obj, quoted(cpp)))
    objs = [os.path.join(obj, obj_name(p)) for p in c + cpp]
    lines.append('link /nologo /DLL /OUT:"%s" /OPT:REF /OPT:ICF %s ws2_32.lib' % (dll, quoted(objs)))
    code, text = run_vs(obj, lines)
    return code, text, dll


def build_dll_mingw(src, out, commit):
    """Builds the DLL with MinGW-w64."""
    for tool in (MINGW_CXX, MINGW_CC):
        if not shutil.which(tool):
            return 1, "build: %s not found (install gcc-mingw-w64-x86-64 g++-mingw-w64-x86-64)" % tool, None
    dll_dir = os.path.join(src, "dll")
    cpp, c, _, _ = dll_sources(dll_dir)
    obj = os.path.join(out, "obj_mingw")
    os.makedirs(obj, exist_ok=True)
    stamp = os.path.join(obj, "ow_commit.h")
    with open(stamp, "w", encoding="ascii") as fh:
        fh.write('#define OW_COMMIT "%s"\n' % commit)
    dll = os.path.join(out, DLL_NAME)
    incs = []
    for d in include_dirs(dll_dir):
        incs.extend(["-I", d])
    objs = []
    for src_c in c:
        o = os.path.join(obj, os.path.splitext(os.path.basename(src_c))[0] + ".o")
        r = subprocess.run([MINGW_CC, "-c", *MINGW_C, *incs, "-o", o, src_c], capture_output=True, text=True)
        if r.returncode != 0:
            return r.returncode, (r.stdout + r.stderr).strip(), None
        objs.append(o)
    for src_cpp in cpp:
        o = os.path.join(obj, os.path.splitext(os.path.basename(src_cpp))[0] + ".o")
        compat = os.path.join(dll_dir, "mingw_compat.h")
        r = subprocess.run([MINGW_CXX, "-c", *MINGW_CPP, *incs, "-include", compat, "-include", stamp, "-o", o, src_cpp],
                           capture_output=True, text=True)
        if r.returncode != 0:
            return r.returncode, (r.stdout + r.stderr).strip(), None
        objs.append(o)
    r = subprocess.run([MINGW_CXX, "-shared", "-o", dll, *objs, "-lws2_32", "-luser32", "-ldbghelp",
                        "-static-libgcc", "-static-libstdc++", "-Wl,-Bstatic", "-lwinpthread", "-Wl,-Bdynamic"],
                       capture_output=True, text=True)
    return r.returncode, (r.stdout + r.stderr).strip(), dll


def build_dll_tests(src, out, commit):
    """Builds dll_tests.exe from dll/tests and the DLL's objects, which build_dll left in out/obj."""
    dll_dir = os.path.join(src, "dll")
    cpp, c, tests, _ = dll_sources(dll_dir)
    if not tests:
        return 0, "no native tests", None
    obj = os.path.join(out, "obj_tests")
    os.makedirs(obj, exist_ok=True)
    exe = os.path.join(out, "dll_tests.exe")
    incs = " ".join('/I"%s"' % d for d in include_dirs(dll_dir))
    stamp = os.path.join(out, "obj", "ow_commit.h")
    lines = ['cl /nologo /c %s %s /FI"%s" /Fo"%s\\\\" %s' % (" ".join(CPP_FLAGS), incs, stamp, obj, quoted(tests))]
    objs = [os.path.join(obj, obj_name(p)) for p in tests]
    objs += [os.path.join(out, "obj", obj_name(p)) for p in c + cpp if os.path.basename(p) != ENTRY]
    lines.append('link /nologo /OUT:"%s" %s ws2_32.lib' % (exe, quoted(objs)))
    code, text = run_vs(obj, lines)
    return code, text, exe


def build_standin(src, out, commit):
    """Builds standin.exe, the stand-in for the game in the launcher's tests, from dll/tests/standin."""
    dll_dir = os.path.join(src, "dll")
    _, _, _, standin = dll_sources(dll_dir)
    if not standin:
        return 0, "no stand-in", None
    obj = os.path.join(out, "obj_standin")
    os.makedirs(obj, exist_ok=True)
    exe = os.path.join(out, "standin.exe")
    lines = ['cl /nologo /c %s /Fo"%s\\\\" %s' % (" ".join(CPP_FLAGS), obj, quoted(standin))]
    objs = [os.path.join(obj, obj_name(p)) for p in standin]
    lines.append('link /nologo /OUT:"%s" %s ws2_32.lib' % (exe, quoted(objs)))
    code, text = run_vs(obj, lines)
    return code, text, exe


def run_dll_tests(exe, env=None):
    """Runs the native tests: (exit code, their output)."""
    r = subprocess.run([exe], capture_output=True, text=True, timeout=600, env=env)
    return r.returncode, (r.stdout + r.stderr).strip()


def sha256(path):
    with open(path, "rb") as fh:
        return hashlib.sha256(fh.read()).hexdigest()


def emit(name, code, text, path, commit):
    if code != 0 or not path or not os.path.isfile(path):
        print("build: %s FAILED\n%s" % (name, text))
        return False
    print("build: %s %s sha256 %s (commit %s)" % (name, path, sha256(path), commit))
    return True


def main(argv):
    ap = argparse.ArgumentParser()
    ap.add_argument("--src", default=ROOT)
    ap.add_argument("--out", default=os.path.join(ROOT, "build"))
    ap.add_argument("--commit")
    ap.add_argument("--test-dll", action="store_true")
    a = ap.parse_args(argv)
    if a.test_dll and sys.platform != "win32":
        raise SystemExit("build: --test-dll needs Windows/MSVC")
    a.src, a.out = os.path.abspath(a.src), os.path.abspath(a.out)
    os.makedirs(a.out, exist_ok=True)
    commit = a.commit or commit_of(a.src)
    ok = True
    host = "windows" if sys.platform == "win32" else "linux"
    other = "linux" if host == "windows" else "windows"
    code, text, path = build_server(a.src, a.out, commit, host)
    if emit("server", code, text, path, commit):
        if host == "linux":
            drop_legacy_linux_name(a.out)
    else:
        ok = False
    code, text, path = build_server(a.src, a.out, commit, other)
    if emit("server-" + other, code, text, path, commit):
        if other == "linux":
            drop_legacy_linux_name(a.out)
    else:
        ok = False
    if os.path.isfile(os.path.join(a.out, SERVER_WINDOWS)):
        code, text, path = copy_server_compat(a.out)
        if not emit("server-compat", code, text, path, commit):
            ok = False
    else:
        ok = False
    if sys.platform == "win32":
        code, text, dll = build_dll(a.src, a.out, commit)
    else:
        code, text, dll = build_dll_mingw(a.src, a.out, commit)
    if emit("dll", code, text, dll, commit):
        code, text, path = build_launcher(a.src, a.out, commit, dll)
        if not emit("launcher", code, text, path, commit):
            ok = False
    else:
        ok = False
    code, text, path = install_linux_launcher(a.src, a.out)
    if not emit("launcher", code, text, path, commit):
        ok = False
    if ok and a.test_dll:
        code, text, exe = build_standin(a.src, a.out, commit)
        if code != 0:
            ok = False
            print("build: stand-in FAILED\n%s" % text)
        code, text, exe = build_dll_tests(a.src, a.out, commit)
        if code != 0:
            ok = False
            print("build: dll tests FAILED\n%s" % text)
        elif exe:
            code, text = run_dll_tests(exe)
            print(text)
            if code != 0:
                ok = False
                print("build: dll tests FAILED (exit %d)" % code)
    return 0 if ok else 1


if __name__ == "__main__":
    sys.exit(main(sys.argv[1:]))

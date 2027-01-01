#!/usr/bin/env python3
"""Build iris release artifacts: payload staging, Inno Setup installer, portable zip,
payload manifest and checksums.

This script lives at ``<repo>\\release\\build_installer.py``. Everything is resolved
relative to the repo root discovered from this file's location, so it works in any
checkout (local or CI).

What it does
------------
1. Payload: uses ``--payload-dir`` if given; otherwise runs
   ``src/release/prepare_payload.py`` (if present) to assemble ``release/staging/payload``
   (passing ``--game-exe`` when given so config.json carries an absolute ``game_path``);
   otherwise assembles the payload itself from:
     bin/iris.exe                       -> payload/iris.exe
     vendor/openwatch/build/openwatch.exe      -> payload/openwatch/openwatch.exe
     vendor/openwatch/build/openwatch.dll      -> payload/openwatch/openwatch.dll
     vendor/openwatch/data/*.{json,csv,pb}     -> payload/openwatch/data/
     vendor/openwatch/addons/*                 -> payload/openwatch/addons/
     vendor/openwatch/{LICENSE,NOTICE,CREDITS.md} + LICENSES/ -> payload/openwatch/
     overlay/ow2_overlay.dll (+ NOTICE.txt)    -> payload/overlay/
   Runtime state (state/, data/, logs/) and any Python runtime are rejected; an optional
   payload-root config.json (default config template from --game-exe) is allowed.
2. License page: writes ``release/staging/LICENSE.txt`` (iris notice + the full
   OpenWatch Snapshot License 1.0 from ``vendor/openwatch/LICENSE``).
3. Installer: compiles ``release/iris.iss`` with Inno Setup 6 (ISCC.exe) into
   ``release/dist/iris-Setup-<version>.exe``. ISCC is located in
   ``--iscc``/``CT_ISCC``, ``<repo>/tools/innosetup/ISCC.exe``, PATH, or the standard
   Inno Setup 6 install folders. If it is missing and ``--no-download-inno`` is not given,
   Inno Setup 6.7.4 is downloaded from the official jrsoftware GitHub release and installed
   silently per-user into ``<repo>/tools/innosetup`` (no admin required).
4. Portable zip: ``release/dist/iris-Portable-<version>.zip`` (payload at zip root).
5. Metadata: ``release/dist/payload-manifest.json`` (path/size/sha256 of every payload file),
   ``release/dist/SHA256SUMS.txt`` (installer, portable zip, manifest) and
   ``release/dist/RELEASE_NOTES.md``.

Usage
-----
    python release\\build_installer.py                  # version from VERSION or release/VERSION
    python release\\build_installer.py --version 1.4.0-dev.3
    python release\\build_installer.py --payload-dir path\\to\\payload
    python release\\build_installer.py --game-exe "C:\\Overwatch\\_retail_\\Overwatch.exe"
    python release\\build_installer.py --ensure-inno    # only install/locate ISCC, then exit

Version scheme (see release/README.md): ``VERSION`` holds the base version (e.g. 1.0.0).
Release tags are ``v<version>`` for a versioned release and ``v<version>-<shortsha>`` for
follow-up builds on main; both are valid ``--version`` values here.
"""
from __future__ import annotations

import argparse
import datetime
import hashlib
import json
import os
import re
import shutil
import subprocess
import sys
import tempfile
import urllib.request
import zipfile
from pathlib import Path

INNO_VERSION = "6.7.4"
INNO_URL = "https://github.com/jrsoftware/issrc/releases/download/is-6_7_4/innosetup-6.7.4.exe"

# Payload entries that must never be shipped (runtime state / bundled interpreter).
# config.json is allowed at the payload root as a default-config template (from --game-exe).
FORBIDDEN_ROOT_NAMES = {"state", "data", "logs"}
# Top-level entries allowed in a release payload (plus optional config.json).
ALLOWED_ROOT_NAMES = {"iris.exe", "payload-manifest.json", "config.json", "openwatch", "overlay"}
OVERLAY_ALLOWED_FILES = {
    "ow2_overlay.dll", "notice.txt",
    "msvcp140.dll", "vcruntime140.dll", "vcruntime140_1.dll",
}

# Names that indicate a bundled Python runtime rather than a small helper script.
PYTHON_RUNTIME_PATTERNS = [
    re.compile(r"^python(\d+(\.\d+)?)?\.(exe|dll)$", re.I),
    re.compile(r"^python3\d*\.dll$", re.I),
    re.compile(r"^pythonw\.exe$", re.I),
]

EXCLUDE_DIR_NAMES = {"__pycache__", ".git", ".pytest_cache", "obj"}
EXCLUDE_FILE_SUFFIXES = (".pyc", ".pyo", ".obj", ".pdb", ".tmp", ".temp", ".log")


# --------------------------------------------------------------------------------------
# small helpers
# --------------------------------------------------------------------------------------

def eprint(*a):
    print(*a, file=sys.stderr)


def sha256_file(path: Path) -> str:
    h = hashlib.sha256()
    with open(path, "rb") as f:
        for chunk in iter(lambda: f.read(1024 * 1024), b""):
            h.update(chunk)
    return h.hexdigest()


def human_size(n: int) -> str:
    x = float(n)
    for unit in ("B", "KB", "MB", "GB"):
        if x < 1024.0 or unit == "GB":
            return f"{x:.1f} {unit}" if unit != "B" else f"{int(x)} B"
        x /= 1024.0
    return f"{n} B"


def find_repo_root(start: Path) -> Path:
    """Find the iris repo root from this script's directory (works for private + public)."""
    for p in [start, *start.parents]:
        if (p / "vendor" / "openwatch" / "go.mod").is_file() and (p / "src" / "launcher").is_dir():
            return p
    if start.name.lower() == "release":
        return start.parent
    raise SystemExit(f"build_installer: cannot find iris repo root above {start}")


def sanitize_version(raw: str) -> str:
    v = (raw or "").strip()
    if v[:1] in ("v", "V"):
        v = v[1:]
    v = re.sub(r"[^0-9A-Za-z.+-]", "-", v)
    v = re.sub(r"-{2,}", "-", v).strip(".-")
    if not v or not re.match(r"^\d", v):
        raise SystemExit(f"build_installer: invalid version {raw!r}")
    return v


def numeric_version(v: str) -> str:
    """Windows file version: up to four numeric components (x.x.x.x, each 0..65535)."""
    m = re.match(r"^(\d+)(?:\.(\d+))?(?:\.(\d+))?(?:\.(\d+))?", v)
    if not m:
        raise SystemExit(f"build_installer: version {v!r} has no numeric prefix")
    parts = [int(x) if x is not None else 0 for x in m.groups()]
    if any(p > 65535 for p in parts):
        raise SystemExit(f"build_installer: version {v!r} component exceeds 65535")
    return ".".join(str(p) for p in parts)


def read_version(root: Path, override: str | None) -> str:
    if override:
        return sanitize_version(override)
    for rel in ("VERSION", "release/VERSION", "src/release/VERSION"):
        p = root / rel
        if p.is_file():
            text = p.read_text(encoding="utf-8-sig").strip()
            if text:
                return sanitize_version(text)
    raise SystemExit("build_installer: no version given and no VERSION file found "
                     "(looked for VERSION and release/VERSION); pass --version")


def copy_file(src: Path, dst: Path) -> None:
    dst.parent.mkdir(parents=True, exist_ok=True)
    shutil.copy2(src, dst)


def copy_tree_filtered(src: Path, dst: Path, skip_names=(), skip_suffixes=(), skip_dir_names=()) -> int:
    """Copy src tree to dst, skipping given file names/suffixes and directory names. Returns file count."""
    if not src.is_dir():
        return 0
    skip_names = {s.casefold() for s in skip_names}
    skip_dir_names = {s.casefold() for s in skip_dir_names}
    n = 0
    for dirpath, dirnames, filenames in os.walk(src):
        dirnames[:] = sorted(d for d in dirnames
                             if d.casefold() not in EXCLUDE_DIR_NAMES and d.casefold() not in skip_dir_names)
        rel = Path(dirpath).relative_to(src)
        for fn in sorted(filenames):
            low = fn.casefold()
            if low in skip_names or low.endswith(tuple(s.casefold() for s in skip_suffixes)):
                continue
            if fn.endswith(EXCLUDE_FILE_SUFFIXES):
                continue
            copy_file(Path(dirpath) / fn, dst / rel / fn)
            n += 1
    return n


# --------------------------------------------------------------------------------------
# Inno Setup discovery / download
# --------------------------------------------------------------------------------------

def iscc_candidates(root: Path, inno_dir: Path | None, explicit: str | None) -> list[Path]:
    cands: list[Path] = []
    if explicit:
        cands.append(Path(explicit))
    env_iscc = os.environ.get("CT_ISCC")
    if env_iscc:
        cands.append(Path(env_iscc))
    if inno_dir is not None:
        cands.append(inno_dir / "ISCC.exe")
    cands.append(root / "tools" / "innosetup" / "ISCC.exe")
    for name in ("ISCC.exe", "iscc.exe", "iscc"):
        w = shutil.which(name)
        if w:
            cands.append(Path(w))
    for base in (os.environ.get("ProgramFiles(x86)"), os.environ.get("ProgramFiles"),
                 os.environ.get("LOCALAPPDATA")):
        if not base:
            continue
        cands.append(Path(base) / "Inno Setup 6" / "ISCC.exe")
        if base == os.environ.get("LOCALAPPDATA"):
            cands.append(Path(base) / "Programs" / "Inno Setup 6" / "ISCC.exe")
    seen = set()
    out = []
    for c in cands:
        try:
            key = str(c.resolve()).casefold()
        except OSError:
            key = str(c).casefold()
        if key in seen:
            continue
        seen.add(key)
        if c.is_file():
            out.append(c)
    return out


def find_iscc(root: Path, inno_dir: Path | None, explicit: str | None) -> Path | None:
    c = iscc_candidates(root, inno_dir, explicit)
    return c[0] if c else None


def download_file(url: str, dest: Path, timeout: int = 300) -> None:
    req = urllib.request.Request(url, headers={"User-Agent": "iris-build-installer/1.0"})
    tmp = dest.with_suffix(dest.suffix + ".part")
    with urllib.request.urlopen(req, timeout=timeout) as r, open(tmp, "wb") as f:
        shutil.copyfileobj(r, f, length=1024 * 1024)
    tmp.replace(dest)


def ensure_iscc(root: Path, explicit: str | None, inno_dir_arg: str | None,
                allow_download: bool = True) -> Path:
    inno_dir = Path(inno_dir_arg).resolve() if inno_dir_arg else (root / "tools" / "innosetup")
    found = find_iscc(root, inno_dir, explicit)
    if found:
        return found
    if not allow_download:
        raise SystemExit(
            "build_installer: ISCC.exe (Inno Setup 6) not found.\n"
            "  Install Inno Setup 6 (https://jrsoftware.org/isdl.php) or let this script download it\n"
            "  (omit --no-download-inno), or pass --iscc PATH / set CT_ISCC."
        )
    if explicit:
        raise SystemExit(f"build_installer: --iscc {explicit!r} does not exist")
    inno_dir.mkdir(parents=True, exist_ok=True)
    setup = Path(tempfile.gettempdir()) / f"innosetup-{INNO_VERSION}.exe"
    url = os.environ.get("CT_INNO_URL", INNO_URL)
    print(f"[inno] ISCC.exe not found; downloading Inno Setup {INNO_VERSION} from {url}")
    try:
        download_file(url, setup)
    except Exception as e:  # noqa: BLE001
        raise SystemExit(f"build_installer: failed to download Inno Setup {INNO_VERSION}: {e}")
    size = setup.stat().st_size
    if size < 5 * 1024 * 1024:
        raise SystemExit(f"build_installer: downloaded Inno Setup installer looks truncated ({size} bytes)")
    print(f"[inno] installing silently into {inno_dir}")
    cmd = [str(setup), "/VERYSILENT", "/SUPPRESSMSGBOXES", "/NORESTART", "/SP-", "/NOICONS",
           "/CURRENTUSER", f"/DIR={inno_dir}"]
    p = subprocess.run(cmd)
    if p.returncode != 0:
        raise SystemExit(f"build_installer: Inno Setup installer failed with exit code {p.returncode}")
    iscc = inno_dir / "ISCC.exe"
    if not iscc.is_file():
        raise SystemExit(f"build_installer: Inno Setup installed but {iscc} is missing")
    print(f"[inno] using {iscc}")
    return iscc


# --------------------------------------------------------------------------------------
# payload assembly
# --------------------------------------------------------------------------------------

def clean_dir(path: Path) -> None:
    if path.exists():
        shutil.rmtree(path)
    path.mkdir(parents=True, exist_ok=True)


def prepare_script_help(script: Path, root: Path) -> str:
    try:
        p = subprocess.run([sys.executable, str(script), "--help"], cwd=str(root),
                           capture_output=True, text=True, timeout=60)
        return (p.stdout or "") + "\n" + (p.stderr or "")
    except Exception:  # noqa: BLE001
        try:
            return script.read_text(encoding="utf-8", errors="ignore")
        except OSError:
            return ""


def normalize_game_exe(raw: str) -> str:
    """Validate/normalize a game executable path to an absolute path (file need not exist)."""
    text = (raw or "").strip()
    if len(text) >= 2 and text[0] == '"' and text[-1] == '"':
        text = text[1:-1].strip()
    if not text:
        raise SystemExit("build_installer: --game-exe must not be empty")
    if any(ord(c) < 32 for c in text):
        raise SystemExit("build_installer: --game-exe contains control characters")
    p = Path(text).expanduser()
    try:
        p = p.resolve(strict=False)
    except OSError:
        p = Path(os.path.abspath(str(p)))
    if p.exists() and p.is_dir():
        raise SystemExit(f"build_installer: --game-exe is a directory, not an executable: {p}")
    return str(p)


def write_payload_config(root: Path, payload: Path, game_exe: str) -> None:
    """Write payload/config.json for fallback assembly (mirrors prepare_payload.py defaults)."""
    cfg = {
        "game_path": game_exe,
        "account": "Player",
        "replay_root": "http://127.0.0.1:13728/",
        "export_dir": "data\\replays",
        "repo_dir": "",
        "editor_exe": "",
        "auto_monitor": False,
        "poll_ms": 1000,
        "http_timeout_s": 15,
        "http_retries": 3,
        "http_retry_delay_s": 1.0,
        "openwatch_exe": "",
        "openwatch_dir": "",
        "openwatch_ports": {
            "bnet": 1119,
            "signon": 23726,
            "relay": 21119,
            "lobby": 23724,
            "game": 23730,
            "replays": 23728,
            "ingest": 23727,
        },
        "log_dir": "logs\\openwatch-dll",
        "harvest_local_auto": True,
        "overlay_enabled": True,
        "overlay_dll": "overlay\\ow2_overlay.dll",
        "overlay_wait_ms": 60000,
    }
    # Prefer the canonical DEFAULT_CONFIG from prepare_payload.py when it is present.
    script = root / "src" / "release" / "prepare_payload.py"
    if script.is_file():
        try:
            import importlib.util
            spec = importlib.util.spec_from_file_location("_ct_prepare_payload", script)
            mod = importlib.util.module_from_spec(spec)
            spec.loader.exec_module(mod)
            cfg = json.loads(json.dumps(mod.DEFAULT_CONFIG))
            cfg["game_path"] = game_exe
        except Exception as e:  # noqa: BLE001
            print(f"[payload] note: could not import DEFAULT_CONFIG ({e}); using built-in defaults")
    (payload / "config.json").write_text(json.dumps(cfg, indent=1) + "\n", encoding="utf-8")
    print(f"[payload] wrote config.json with game_path={game_exe}")


def run_prepare_payload(script: Path, root: Path, dest: Path, version: str,
                        game_exe: str | None = None) -> None:
    """Invoke src/release/prepare_payload.py with its documented CLI.

    Known iris prepare_payload.py interface:
        prepare_payload.py --repo <repo> --out <payload-dir> [--force] [--no-self-test]
                           [--game-exe PATH]
    --repo must be passed explicitly because the script's default is the private C:\\iris
    path, which does not exist on a CI runner. If a different script is supplied via
    --prepare-script, fall back to conventions advertised in its --help.
    """
    if not script.is_file():
        raise SystemExit(f"build_installer: prepare script not found: {script}")
    help_text = prepare_script_help(script, root)
    lowered = help_text.lower()

    def has(flag: str) -> bool:
        return re.search(r"(?<![\w-])" + re.escape(flag) + r"(?![\w-])", lowered) is not None

    if game_exe and not has("--game-exe"):
        raise SystemExit(f"build_installer: {script.name} does not support --game-exe; "
                         "cannot record the build-time game executable in the payload")

    attempts: list[list[str]] = []
    base = [sys.executable, str(script)]
    if has("--out") and has("--repo"):
        cmd = base + ["--repo", str(root), "--out", str(dest)]
        if has("--force"):
            cmd.append("--force")
        if game_exe:
            cmd += ["--game-exe", game_exe]
        attempts.append(cmd)
    elif has("--out"):
        cmd = base + ["--out", str(dest)]
        if has("--force"):
            cmd.append("--force")
        if has("--root"):
            cmd += ["--root", str(root)]
        if game_exe:
            cmd += ["--game-exe", game_exe]
        attempts.append(cmd)
    else:
        for flag in ("--out-dir", "--payload-dir", "--output-dir", "--output", "--dest", "--dir"):
            if has(flag):
                attempts.append(base + [flag, str(dest)])
                break
        attempts.append(base + [str(dest)])

    last_rc: int | None = None
    for i, cmd in enumerate(attempts):
        dest.mkdir(parents=True, exist_ok=True)
        print(f"[payload] {script.name} {subprocess.list2cmdline(cmd[1:])}")
        p = subprocess.run(cmd, cwd=str(root))
        last_rc = p.returncode
        if p.returncode == 0:
            if dest.is_dir() and any(dest.iterdir()):
                return
            raise SystemExit(f"build_installer: {script.name} succeeded but produced an empty payload at {dest}")
        # argparse usage errors exit with code 2; only then try another interface.
        if i == len(attempts) - 1 or p.returncode != 2:
            break
    raise SystemExit(f"build_installer: {script.name} failed (exit {last_rc})")


def assemble_payload_fallback(root: Path, dest: Path, version: str) -> None:
    """Built-in payload assembly used when src/release/prepare_payload.py is absent."""
    clean_dir(dest)
    launcher = root / "bin" / "iris.exe"
    if not launcher.is_file():
        raise SystemExit(f"build_installer: missing {launcher}; build it first with "
                         "'cmd /c src\\launcher\\build.bat'")
    ow = root / "vendor" / "openwatch"
    ow_build = ow / "build"
    ow_exe = ow_build / "openwatch.exe"
    ow_dll = ow_build / "openwatch.dll"
    for need in (ow_exe, ow_dll):
        if not need.is_file():
            raise SystemExit(f"build_installer: missing {need}; build it first with "
                             "'python src\\build\\build_openwatch_win.py'")
    for need in (ow / "LICENSE", ow / "NOTICE"):
        if not need.is_file():
            raise SystemExit(f"build_installer: missing license file {need}")

    copy_file(launcher, dest / "iris.exe")

    ow_dst = dest / "openwatch"
    ow_dst.mkdir(parents=True, exist_ok=True)
    copy_file(ow_exe, ow_dst / "openwatch.exe")
    copy_file(ow_dll, ow_dst / "openwatch.dll")

    data_src = ow / "data"
    data_dst = ow_dst / "data"
    data_dst.mkdir(parents=True, exist_ok=True)
    n_data = 0
    for f in sorted(data_src.iterdir()):
        if f.is_file() and f.suffix.lower() in (".json", ".csv", ".pb"):
            copy_file(f, data_dst / f.name)
            n_data += 1
    if n_data == 0 or not (data_dst / "schemas_174.json").is_file():
        raise SystemExit(f"build_installer: OpenWatch data files missing under {data_src}")

    copy_tree_filtered(ow / "addons", ow_dst / "addons")

    overlay = root / "overlay" / "ow2_overlay.dll"
    if not overlay.is_file():
        raise SystemExit(f"build_installer: missing bundled overlay {overlay}; "
                         "copy ow2_overlay.dll into overlay\\ow2_overlay.dll")
    copy_file(overlay, dest / "overlay" / "ow2_overlay.dll")
    for ov_name in ("NOTICE.txt", "msvcp140.dll", "vcruntime140.dll", "vcruntime140_1.dll"):
        ov_src = root / "overlay" / ov_name
        if ov_src.is_file():
            copy_file(ov_src, dest / "overlay" / ov_name)
        elif ov_name != "NOTICE.txt":
            raise SystemExit(f"build_installer: missing bundled overlay runtime {ov_src}")

    for name in ("LICENSE", "NOTICE", "CREDITS.md"):
        p = ow / name
        if p.is_file():
            copy_file(p, ow_dst / name)
    if not (ow / "LICENSES").is_dir():
        raise SystemExit(f"build_installer: missing {ow / 'LICENSES'}")
    copy_tree_filtered(ow / "LICENSES", ow_dst / "LICENSES")

    print(f"[payload] assembled built-in payload at {dest}")


def validate_payload(payload: Path) -> None:
    """Fail if required files are missing or runtime state / Python runtime was bundled."""
    errors: list[str] = []
    required_files = [
        "iris.exe",
        "openwatch/openwatch.exe",
        "openwatch/openwatch.dll",
        "openwatch/LICENSE",
        "openwatch/NOTICE",
        "overlay/ow2_overlay.dll",
    ]
    required_dirs = ["openwatch/data", "openwatch/LICENSES", "overlay"]
    for rel in required_files:
        if not (payload / rel).is_file():
            errors.append(f"missing required file: {rel}")
    for rel in required_dirs:
        d = payload / rel
        if not d.is_dir() or not any(d.iterdir()):
            errors.append(f"missing or empty required directory: {rel}")

    for name in FORBIDDEN_ROOT_NAMES:
        if (payload / name).exists():
            errors.append(f"payload root must not contain runtime state: {name}")
    for entry in sorted(payload.iterdir()):
        if entry.name.casefold() not in ALLOWED_ROOT_NAMES:
            errors.append(f"unexpected payload root entry: {entry.name}")
    overlay_dir = payload / "overlay"
    if overlay_dir.is_dir():
        for entry in sorted(overlay_dir.iterdir()):
            if entry.is_dir() or entry.name.casefold() not in OVERLAY_ALLOWED_FILES:
                errors.append(f"unexpected file in payload overlay folder: overlay/{entry.name}")
    cfg_file = payload / "config.json"
    if cfg_file.is_file():
        try:
            cfg = json.loads(cfg_file.read_text(encoding="utf-8-sig"))
            if not isinstance(cfg, dict):
                errors.append("payload config.json must be a JSON object")
        except (OSError, ValueError) as exc:
            errors.append(f"payload config.json is not valid JSON: {exc}")
    for p in payload.rglob("*"):
        low = p.name.lower()
        if p.is_file():
            for pat in PYTHON_RUNTIME_PATTERNS:
                if pat.match(low):
                    errors.append(f"payload must not bundle a Python runtime: {p.relative_to(payload)}")
            if p.suffix.lower() in (".pyc", ".pyo"):
                errors.append(f"payload must not contain bytecode: {p.relative_to(payload)}")
        if p.is_dir() and low == "__pycache__":
            errors.append(f"payload must not contain __pycache__: {p.relative_to(payload)}")
        if p.is_file() and p.suffix.lower() == ".prp" and p.parent.name.lower() == "data":
            # A stray replay at payload/data/... would be user runtime data.
            errors.append(f"payload must not contain runtime replays: {p.relative_to(payload)}")

    if errors:
        raise SystemExit("build_installer: payload validation failed:\n  - " + "\n  - ".join(errors))
    top = sorted(p.name + ("/" if p.is_dir() else "") for p in payload.iterdir())
    print(f"[payload] validated {payload} ({', '.join(top)})")


def payload_files(payload: Path) -> list[Path]:
    return sorted((p for p in payload.rglob("*") if p.is_file()),
                  key=lambda p: p.relative_to(payload).as_posix().lower())


# --------------------------------------------------------------------------------------
# license text for the installer's license page
# --------------------------------------------------------------------------------------

IRIS_NOTICE = """iris - License and Notices
=================================

iris is an independent community launcher and replay-capture tool for
Overwatch 1.74 (build 104319). It is not affiliated with, endorsed by, or
sponsored by Blizzard Entertainment, Inc. Overwatch, Battle.net and Blizzard
are trademarks or registered trademarks of Blizzard Entertainment, Inc.
iris contains no Blizzard game files, assets, audio or artwork; you must
provide your own lawfully obtained game installation.

iris' own source code is in the iris repository (src\\, docs\\).
This installer redistributes compiled OpenWatch binaries and runtime data
(openwatch\\openwatch.exe, openwatch\\openwatch.dll and openwatch\\data\\) with
the OpenWatch license notices under openwatch\\ (LICENSE, NOTICE and
LICENSES\\). The same notices are installed into the application folder.

iris 1.4.0 also bundles the replay editor overlay
overlay\\ow2_overlay.dll. The launcher auto-injects it into the game launched
by Play Offline; press Insert in game to open or close the camera/replay
editor controls. Manual injection into an already-running/live game is
available through the Live Game tab's warning modal (Inject iris Full Suite
(Live Game): accepts the experimental/unsupported and possible anti-cheat,
ban, crash, and server-rule risks on your own account) or the
--inject-full-suite ... --accept-injection-risk / --inject-overlay CLI. The
overlay is iris code and includes Dear ImGui (MIT License, Copyright
(c) 2014-2025 Omar Cornut) and MinHook / Hacker Disassembler Engine
(BSD 2-Clause); full notices are installed as overlay\\NOTICE.txt.

OpenWatch is source-available (non-commercial) software licensed under the
OpenWatch Snapshot License, Version 1.0. It is provided AS IS, WITHOUT WARRANTY
OF ANY KIND. Public hosting/serving of OpenWatch may carry source-availability
obligations under that license; see the full text below.

The installer does not bundle any Python runtime. Replay import into the offline
server uses iris' built-in native importer; no Python installation is
required.

-------------------------------------------------------------------------------
OpenWatch Snapshot License, Version 1.0
-------------------------------------------------------------------------------

"""


def write_license_file(root: Path, staging: Path) -> Path:
    lic = root / "vendor" / "openwatch" / "LICENSE"
    if not lic.is_file():
        raise SystemExit(f"build_installer: missing OpenWatch license: {lic}")
    text = lic.read_text(encoding="utf-8-sig", errors="replace")
    staging.mkdir(parents=True, exist_ok=True)
    out = staging / "LICENSE.txt"
    combined = IRIS_NOTICE + text.replace("\r\n", "\n").replace("\r", "\n")
    combined = combined.replace("\n", "\r\n")
    if not combined.endswith("\r\n"):
        combined += "\r\n"
    # UTF-8 with BOM so Inno Setup's license memo decodes the non-ASCII characters.
    out.write_bytes(b"\xef\xbb\xbf" + combined.encode("utf-8"))
    return out


# --------------------------------------------------------------------------------------
# artifacts
# --------------------------------------------------------------------------------------

def compile_installer(root: Path, iscc: Path, iss: Path, version: str, numeric: str,
                      payload: Path, license_file: Path, dist: Path, staging: Path) -> Path:
    env = os.environ.copy()
    env["CT_APP_VERSION"] = version
    env["CT_NUMERIC_VERSION"] = numeric
    env["CT_PAYLOAD_DIR"] = str(payload.resolve())
    env["CT_LICENSE_FILE"] = str(license_file.resolve())
    env["CT_OUTPUT_DIR"] = str(dist.resolve())
    expected = dist / f"iris-Setup-{version}.exe"
    if expected.exists():
        expected.unlink()
    cmd = [str(iscc), "/Qp", str(iss)]
    print(f"[inno] {iscc} /Qp {iss}  (version={version}, numeric={numeric})")
    p = subprocess.run(cmd, cwd=str(iss.parent), env=env, capture_output=True, text=True)
    out = ((p.stdout or "") + (p.stderr or "")).strip()
    if out:
        print(out)
    if p.returncode != 0:
        raise SystemExit(f"build_installer: ISCC failed with exit code {p.returncode}")
    if not expected.is_file():
        # ISCC may adjust the name only if the script changed; report what exists.
        matches = sorted(dist.glob("iris-Setup-*.exe"), key=lambda x: x.stat().st_mtime)
        if not matches:
            raise SystemExit(f"build_installer: ISCC succeeded but {expected.name} was not produced")
        expected = matches[-1]
    return expected


def build_portable_zip(payload: Path, zip_path: Path) -> None:
    print(f"[zip] {zip_path.name}")
    if zip_path.exists():
        zip_path.unlink()
    files = payload_files(payload)
    with zipfile.ZipFile(zip_path, "w", compression=zipfile.ZIP_DEFLATED, compresslevel=9) as zf:
        for f in files:
            arc = f.relative_to(payload).as_posix()
            zi = zipfile.ZipInfo(arc, date_time=(2026, 1, 1, 0, 0, 0))
            zi.compress_type = zipfile.ZIP_DEFLATED
            zi.external_attr = (0o644 & 0xFFFF) << 16
            with open(f, "rb") as src, zf.open(zi, "w") as dst:
                shutil.copyfileobj(src, dst, length=1024 * 1024)


def write_manifest(payload: Path, dist: Path, version: str, numeric: str, root: Path) -> Path:
    entries = []
    total = 0
    for f in payload_files(payload):
        size = f.stat().st_size
        total += size
        entries.append({
            "path": f.relative_to(payload).as_posix(),
            "size": size,
            "sha256": sha256_file(f),
        })
    manifest = {
        "name": "iris",
        "version": version,
        "numeric_version": numeric,
        "generated_utc": datetime.datetime.now(datetime.timezone.utc).strftime("%Y-%m-%dT%H:%M:%SZ"),
        "file_count": len(entries),
        "total_bytes": total,
        "files": entries,
    }
    out = dist / "payload-manifest.json"
    out.write_text(json.dumps(manifest, indent=2) + "\n", encoding="utf-8", newline="\n")
    return out


def write_checksums_and_notes(dist: Path, version: str, numeric: str, root: Path,
                              setup: Path | None, portable: Path | None, manifest: Path,
                              payload: Path) -> None:
    assets = [p for p in (setup, portable, manifest) if p is not None and p.is_file()]
    lines = [f"{sha256_file(p)}  {p.name}" for p in sorted(assets, key=lambda p: p.name.lower())]
    sums = dist / "SHA256SUMS.txt"
    sums.write_text("\n".join(lines) + "\n", encoding="utf-8", newline="\n")

    notes = []
    notes.append(f"# iris v{version}")
    notes.append("")
    notes.append(f"Windows x64 installer and portable build of iris `{version}` "
                 f"(file version `{numeric}`).")
    notes.append("")
    if version.split("-", 1)[0] == "1.4.0":
        notes.append("## What's new in 1.4.0")
        notes.append("")
        notes.append("- **Tag rename: `OFFLINE` -> `IMPORTED`, `LIVE + OFFLINE` -> `LIVE + IMPORTED`** "
                     "- primary tags are now `LIVE` (purple = live server only), `IMPORTED` (green = "
                     "saved locally in your iris library / usable offline), and `LIVE + IMPORTED` "
                     "(split purple `LIVE` + green `IMPORTED` = both); `PARTIAL` / `EXPIRED` stay "
                     "warning/red. No filter chips or helper line; list cards show only the display "
                     "name + tag pills, and all metadata stays in the Details pane. CLI "
                     "`--list-replays` tags/JSON use the new names (`tags[]`/`primary_tag` are "
                     "`LIVE`/`IMPORTED`/`LIVE + IMPORTED`; `availability` adds `imported` and keeps "
                     "`offline` as a legacy alias).")
        notes.append("- **White focus outline fixed** - the sloppy white focus-ring strokes on "
                     "buttons, checkboxes, and sidebar tabs are removed; Tab/Enter keyboard "
                     "navigation still works, with no visual white outline.")
        notes.append("- **Overlay camera/UI (bundled `overlay\\ow2_overlay.dll` rebuilt for 1.4.0)** "
                     "- Camera FOV slider minimum lowered 20 -> 10 (top Camera FOV slider and "
                     "keyframe/node FOV clamps 10..180); new **H** hotkey toggles/hides the bottom "
                     "seeking bar (scorebar/timeline) while transport hotkeys keep working (key "
                     "hints/controls list updated); Visuals tab reworked into collapsible "
                     "ReShade-style effect menus whose header checkboxes stay visible/clickable even "
                     "when collapsed (Post-processing `post_enabled`, SSAO `post_ssao`, SSR/ray "
                     "tracing `post_ssr`, Depth of Field `post_dof`; Looks presets and Engine render "
                     "options collapsible; per-value reset buttons and `looks.json` preserved); "
                     "autofocus controls & visual cue (Show autofocus point `post_dof_show_af` "
                     "default true draws a ring + center dot; Auto-focus point X/Y `post_dof_af_x` / "
                     "`post_dof_af_y` 0..1 default 0.5; AF circle radius `post_dof_af_radius` "
                     "0.01..0.35 default 0.06; Focus change time (s) `post_dof_af_time` 0.05..2.0 "
                     "default 0.35; Natural refocus `post_dof_af_natural` default true; Autofocus "
                     "exaggeration `post_dof_af_exaggeration` 0-100% default 30 with randomized "
                     "organic micro-blips from 0% stable up to 100% exaggerated hunting; 0%/natural-"
                     "off bypass); **LOG MODE (flat log-like)** checkbox in Looks / Visual Presets - "
                     "session-only toggle that snapshots the current post grade + `post_enabled`, turns "
                     "Post-processing on, and applies a flat LOG-like stylized grade (exposure 0.35 EV, "
                     "contrast 0.72, saturation 0.55, temperature -0.08, tint 0.04, shadows 0.18, "
                     "highlights -0.22, sharpen/vignette/grain/CA 0). Sliders stay tweakable; "
                     "unchecking restores the exact previous post settings including `post_enabled`. "
                     "Loading a look, Default, Reset All, Reset Post, or switching preset clears the "
                     "Log Mode flag without restoring the old snapshot; `looks.json` stores the values "
                     "normally (no log flag persisted). It is a stylized grade on the 8-bit SDR "
                     "backbuffer, not true log dynamic range; SSAO **Protect bright FX from AO** "
                     "(`post_ssao_protect_fx`, default "
                     "ON, reset x) masks overlay AO on bright/additive muzzle flashes and gun glows "
                     "(perceptual peak smoothstep 0.65..0.92; AO blended to 1 on bright pixels, "
                     "dark/mid geometry unchanged, off restores exact legacy AO; engine FX ordering "
                     "unchanged); per-keyframe **Influence** slider 25-200% default 125% (`\"influence\"` "
                     "in path JSON, old missing key defaults to 1.25, clamped 0.25..2.0; higher = "
                     "tighter hold/turn with less overshoot, lower = looser wider curve, 100% = legacy "
                     "exact; 3-node Bezier auto handles scaled 1/influence, 4+-node influenced cubic "
                     "Hermite C1, 1/2-node linear unchanged); Dolly completion pose release - by "
                     "default completing a Dolly now pauses the replay AND releases the external Dolly "
                     "pose/FOV/roll, returning to the normal player camera so the hero model and "
                     "first-person weapon are visible (status `Dolly complete: paused at last node "
                     "%.2f s (pose released - normal camera)`; fixes the missing-gun cause). Optional "
                     "Preferences checkbox **Hold last pose after Dolly completes** (default OFF) "
                     "restores the old pinned pose; console `dolly_hold_last_pose=0|1` (alias "
                     "`dolly_hold=0|1`). New fifth top tab **WORLD** (`WORLD / Environment`, 5 tabs fit "
                     "1024x576): status line (scanning/attached/not attached; mock in preview) + note "
                     "that OW 1.74 has no weather table/state and changes restore automatically when "
                     "the overlay hides or the replay exits (lighting settles ~1-2 s). Collapsible "
                     "sections: **Sun** (`Sun rotation (azimuth delta)` -180..180 deg, `Sun elevation "
                     "delta` -55..55 deg, **Reset Sun**); **Sky / Ambient colour** (`Ambient / sky "
                     "R/G/B` 0..8); **Lighting / Exposure** (behavioural labels: `Exposure / lighting "
                     "A` 0.03..0.50, `Exposure / lighting B` 0.03..1.00, `Brightness` 0.05..1.00, "
                     "`Exposure boost (strong)` 0.02..0.50, `Tone bias` -0.50..0.50, `Shade / tint "
                     "A/B` 0..1.5); **Fog** (`Fog enabled`, `Compute fog` shared with Visuals -> Engine "
                     "render options, `Local fog detail` 1..4 whose visible effect is unverified) + "
                     "per-row reset x and **Reset World**. Backend: `LIGHTINGDATA` object (vtable RVA "
                     "`0x27a7e70`): `+0x60` sun direction (confirmed rendered sun), `+0x34` ambient, 7 "
                     "lighting scalars at `+0x90/+0x94/+0xcc/+0xd0/+0xf0/+0x100/+0x104`; single-field "
                     "writes with readback and exact originals; async ~2.7 s attach scan on a "
                     "background thread (never blocks Present); auto-restore on overlay hide/replay "
                     "exit. OW 1.74 has no weather table/state (only `MAP_PLACEABLE_FOG`/"
                     "`POSTPROCESSING` type-name strings; no engine Exposure/Tonemap/Weather strings); "
                     "`LocalFogDetail` value RVA `0x3228f48`. Caveat: WORLD live host path "
                     "compile-verified + backend live-probed separately; full overlay attach/apply "
                     "live not yet exercised. The overlay's **REPLAYS - Demo Library** iris selector "
                     "(`[Iris] <name>`, `source = Iris`, optional **Iris Library** filter, "
                     "`IRIS_LIBRARY_DIR` roots) is unchanged from 1.3.3.")
        notes.append("- **Verified tests** - engine/core `camera_test` **242/242** pass (includes the "
                     "5 new per-keyframe influence tests), `adapter_test` **42/42** pass, and the "
                     "DOF/autofocus + SSAO-FX synthetic harness passes **67/67** (Dolly completion and "
                     "looks/world round-trip harnesses also pass).")
        notes.append("- **Unchanged** - installer behavior, launcher config keys, OpenWatch runtime "
                     "(40 files, 50,342,008 bytes / 48.01 MiB), `overlay\\NOTICE.txt`, and the overlay "
                     "MSVC runtime DLLs are unchanged. The payload stays **46 files, 64,148,885 bytes "
                     "(61.18 MiB)** + 7,639-byte `payload-manifest.json` (`files: 46`, `total_bytes: "
                     "64,148,885`; dist manifest 47 files = 64,156,524 bytes), with `iris.exe` "
                     "**1,713,664 bytes** (SHA-256 "
                     "`3422e6999d24ec7605ec37d7fb7297532abccf393527b532540297e7622851aa`) and "
                     "`overlay\\ow2_overlay.dll` **11,356,160 bytes** (SHA-256 "
                     "`5b3cfafcce39538284bb1022c7c3b8ca30335ad8f81d0b0b90cc344d05f44a77`; overlay group "
                     "5 files 12,093,213 bytes / 11.53 MiB) rebuilt. Offline selftest: **104 checks**; "
                     "the final launcher passed **96/104** in the dev run while the user's live "
                     "`openwatch.exe` was running because the 8 sync/delete checks are process-gated "
                     "on no running OpenWatch - run with Play Offline/OpenWatch stopped for the full "
                     "pass (the 1.3.3 launcher passed 104/104).")
        notes.append("")
    elif version.split("-", 1)[0] == "1.3.3":
        notes.append("## What's new in 1.3.3")
        notes.append("")
        notes.append("- **Tag pill colors** - `OFFLINE` pills are green (available/saved locally in your "
                     "iris library), `LIVE` pills are purple (live server), and `LIVE + OFFLINE` shows "
                     "both a purple `LIVE` and a green `OFFLINE` pill. `PARTIAL` and `EXPIRED` stay "
                     "warning/red. Tag semantics, strings, and CLI output are unchanged.")
        notes.append("- **Cleaner Replays tab** - the tag filter/sort chips (**All - Live - Offline - "
                     "Live + Offline**) and the helper line are removed; the list always shows all rows. "
                     "Library is just the title/Replays + Library/Settings sub-tabs + right-aligned "
                     "**Add Demo...** + clean list/details. List cards show only the display name + tag "
                     "pills (no date/duration/size/match-id sub-line); all metadata (Name, Date, source, "
                     "duration, size, partial, library path, offline status, live origin; live-only "
                     "duration/chunks) is in the Details pane.")
        notes.append("- **Overlay replay selector shows iris library demos** - the in-game overlay's "
                     "**REPLAYS - Demo Library** selector now scans the iris Replay Library "
                     "(`<library>\\<match-id>\\replay.prp` + `meta.json` top-level `name`) and lists "
                     "entries with `source = Iris` and a friendly `[Iris] <name>` label, plus an optional "
                     "**Iris Library** source filter. Library root comes from `IRIS_LIBRARY_DIR` (passed by "
                     "the launcher into the game/overlay environment), else `IRIS_HOME\\data\\replays`, "
                     "else `%USERPROFILE%\\Documents\\Overwatch\\iris\\data\\replays` (fallback "
                     "iris). The scan is read-only and skips partials/missing meta gracefully; the "
                     "old `Documents\\demos` / `ReplayArchive` scanning remains.")
        notes.append("- **Unchanged** - installer behavior, config keys, tag/CLI semantics, and OpenWatch "
                     "runtime are unchanged. The payload stays 46 files with both `iris.exe` and "
                     "`overlay\\ow2_overlay.dll` rebuilt (launcher 1,715,200 bytes, overlay 11,292,672 "
                     "bytes, payload 64,086,933 bytes; see docs\\PAYLOAD.md). "
                     "Offline selftest passes **104/104** checks.")
        notes.append("")
    elif version.split("-", 1)[0] == "1.2.1":
        notes.append("## What's new in 1.2.1")
        notes.append("")
        notes.append("- **Simpler tags and filters** - rows now show just primary tags `LIVE`, `OFFLINE`, "
                     "`LIVE + OFFLINE` plus warnings `PARTIAL` and `EXPIRED`. `OFFLINE` means saved locally "
                     "in your iris library (including `LIVE + OFFLINE`). Filters are **All - Live - Offline "
                     "- Live + Offline** (the old secondary store badges and the extra store filter are "
                     "gone). Behind the scenes replays still have three places (live server, iris library, "
                     "offline OpenWatch store), but you only see Live/Offline tags.")
        notes.append("- **Automatic offline sync** - complete library demos are copied into the Play "
                     "Offline store (`state\\local\\replays\\index.json`) automatically before **Play "
                     "Offline** starts and when the server is stopped after Add Demo/harvest, so they show "
                     "up in Career > Replays without extra clicks. Partials are skipped and existing store "
                     "entries not in the library are preserved. The old Add/Remove Offline Game buttons are "
                     "removed; **Replays > Settings > Sync Library to Offline Game Now** runs the sync on "
                     "demand (close Play Offline first).")
        notes.append("- **Decluttered Replays tab** - two sub-tabs: **Library** (helper line, filter chips, "
                     "**Add Demo...**, clean list/details: Name/Date, **Save Details**, **Export Bundle...**, "
                     "**Delete Library Copy** / **Delete Partial**, **Check Live** / **Harvest Replay** for "
                     "live rows) and **Settings** (**Automation & Capture**: Auto-harvest local replays, "
                     "Auto-monitor live capture, Capture Replay, Harvest Local; **Play & Tools**: Open "
                     "Replays Folder, Play in Editor, Sync Library to Offline Game Now; sync note; "
                     "**Status & Log**). **Delete Library Copy** also removes the offline-store copy "
                     "(when Play Offline/server is stopped; otherwise it refuses and asks you to close "
                     "Play Offline first); **Delete Partial** keeps your complete copy. The Live Game tab "
                     "is simplified (no Open Replays Folder) and the Play tab notes the local offline vs "
                     "Live Game remote-server difference.")
        notes.append("- **Modern Explorer-style dialogs** - **Export Bundle...** and **Add Demo** now use "
                     "Windows Common Item Dialogs (`IFileOpenDialog` / `IFileDialog`: `FOS_PICKFOLDERS` "
                     "folder picker and multi-select `.prp` files) instead of legacy tree-only pickers. "
                     "Add Demo still supports drag/drop of `.prp` files or demo folders; complete demos "
                     "auto-sync to the offline store.")
        notes.append("- **Unchanged** - installer behavior, config keys, OpenWatch runtime and bundled "
                     "overlay are unchanged from 1.2.0; the payload stays 46 files with only "
                     "`iris.exe` rebuilt (1,712,640 bytes; payload 64,057,749 bytes; see "
                     "docs\\PAYLOAD.md). Offline selftest passes **103/103** checks.")
        notes.append("")
    elif version.split("-", 1)[0] == "1.2.0":
        notes.append("## What's new in 1.2.0")
        notes.append("")
        notes.append("- **Replay Library** - one folder per demo in "
                     "`data\\replays\\<match-id>\\`: `replay.prp`, `manifest.json` (when available), "
                     "`meta.json`, optional `raw\\` chunks; partials are `replay.partial.prp` + "
                     "`meta.partial.json` + optional `manifest.partial.json` and never clobber a complete "
                     "replay. Legacy flat exports auto-migrate on first library scan (idempotent, no data "
                     "loss, display name preserved; conflicts left in place and logged to `migration.log`). "
                     "Internal ids stay stable; readable names are used only in **Export Bundle...** "
                     "(`<Sanitized Name>\\<Sanitized Name>.prp` + `meta.json`; bundle meta clears "
                     "`live_origin`; partials/live-only rows refused).")
        notes.append("- **Live origins and tags** - primary tags `LIVE`, `OFFLINE`, `LIVE + OFFLINE` plus "
                     "`PARTIAL` and `EXPIRED` warnings; meta gains `live_origin: {root, match_id, "
                     "last_seen_utc, status}` (`live` / `expired`; probe errors keep the last known status) "
                     "for replays sourced from live HTTP. The list merges library entries with verified "
                     "live-only rows from the current Live Game scan (virtual rows tagged `LIVE`; nothing "
                     "on disk until harvested, no remote disk cache; Share codes remain same-server only); "
                     "the scan also syncs verified/expired live origins into library meta.")
        notes.append("- **Manual Add Demo** - **Add Demo...** + drag/drop of `.prp` files/folders accepts "
                     "a loose `.prp` or a demo folder (`replay.prp` + `meta.json`/`manifest.json`, "
                     "`<Name>.prp` + `<Name>.meta.json`, or an exported bundle). Name defaults: override -> "
                     "meta -> folder -> filename stem -> `Replay <id8>`; match id: meta/manifest -> header "
                     "`instance_id` -> filename (if a match id) -> deterministic SHA-256 local id for "
                     "zero-ID native files (first 16 bytes as `<16hex>-<16hex>`); date: override -> meta -> "
                     "manifest generated -> file mtime. Strict validation rejects partial/invalid files; "
                     "copies into the library as `OFFLINE` (`source: manual`); identical duplicate content "
                     "is not recopied (explicit name/date override updates existing meta, `live_origin` "
                     "preserved); different content for an existing match id is refused without "
                     "overwriting.")
        notes.append("- **CLI updates** - `--list-replays [--out DIR] [--state-dir DIR] [--json]` includes "
                     "tags/availability/`live_origin`/offline presence/library paths; `--set-replay-meta` "
                     "and `--delete-replay` are folder-aware; new `--add-demo <file.prp|folder> [--out DIR] "
                     "[--name NAME] [--date DATE] [--import] [--account NAME] [--state-dir DIR] "
                     "[--allow-running] [--json]`, `--export-bundle <match> --dest DIR [--out DIR] "
                     "[--json]`, `--check-live <match> [--root URL] [--out DIR] [--timeout MS] [--json]`, "
                     "`--add-to-offline <match> [--state-dir DIR] [--account NAME] [--allow-running] "
                     "[--replace] [--json]`, `--remove-from-offline <match> [--state-dir DIR] "
                     "[--allow-running] [--json]`. Existing `--harvest-*`, `--import`, `--scan-live`, "
                     "`--inject-full-suite ... --accept-injection-risk`, strict all-or-nothing cleanup, and "
                     "adaptive live-harvest timeouts are preserved.")
        notes.append("- **Config and payload** - 1.2.0 adds no new required config keys (the library uses "
                     "`export_dir` default `data\\replays`) and installer behavior is unchanged. The payload "
                     "is 46 files / 64,026,517 bytes (61.06 MiB): updated `ow2_overlay.dll` plus new "
                     "app-local MSVC runtime DLLs `msvcp140.dll`, `vcruntime140.dll`, `vcruntime140_1.dll` "
                     "under `overlay\\`; OpenWatch runtime unchanged. Offline selftest passes **93/93** "
                     "checks.")
        notes.append("")
    elif version.split("-", 1)[0] == "1.1.0":
        notes.append("## What's new in 1.1.0")
        notes.append("")
        notes.append("- **Redesigned GUI** - compact dark OpenWatch-launcher-inspired window (dark title bar, sidebar, "
                     "cards) with a purple accent, custom-drawn rounded buttons/cards/selectable lists, custom title-bar "
                     "minimize/maximize/close, and sidebar tabs **Play** (offline), **Live Game**, and **Replays**.")
        notes.append("- **Live Game tab (official/remote OpenWatch servers)** - play on OpenWatch, open Career > Replays "
                     "in game (Share optional), then in iris open **Live Game** and click **Scan Live Game** "
                     "(read-only, user-triggered scan of game memory for `r/<matchid>/` rows, replay root URLs such as "
                     "`http://<server>:13728/`, and the ReplayController source; verifies manifests over HTTP). Select a "
                     "replay and click **Harvest Replay** for a headless HTTP fetch of the manifest + all chunks, "
                     "SHA-256 verification, raw-block zstd decode, and assembly of `<match>.prp` + sidecar + meta into "
                     "`data\\replays`. No background memory scan runs while playing.")
        notes.append("- **Live Game full-suite injection with risk warnings** - warning-styled **Inject iris Full Suite "
                     "(Live Game)** opens a modal with the experimental/unsupported warnings (may not work fully, may "
                     "crash/destabilize the game, may cause false-positive anti-cheat/automated bans or violate server "
                     "rules; own account/risk); **Inject Anyway** is enabled only after ticking **I understand the risks "
                     "and accept full responsibility** (Cancel/Esc closes without injecting). Confirmed attempts show a "
                     "Risk row/note and log `risk=accepted`. Auto-injection remains Play Offline only, never into an "
                     "already-running game. CLI: `--inject-full-suite [--pid N] [--game PATH] [--overlay PATH] "
                     "--accept-injection-risk` (refuses without the flag, exit 2 + warnings); `--inject-overlay` remains "
                     "explicit automation (live use unsupported/risky).")
        notes.append("- **Replay Manager + metadata** - **Replays** tab split view: exported list (display name, local "
                     "date, duration, size, partial tag) + details pane with editable **Name** and **Happened (local "
                     "time)** fields (inline editing, Ctrl+A/C/X/V, Enter/Tab/click-elsewhere/Save Details save, Esc "
                     "revert, validation), **Save Details**, **Delete Replay** (dark confirm modal; removes `.prp`, "
                     "`.manifest.json`, `.meta.json` and raw `<match>\\` folder; deleting a partial keeps the complete "
                     "sibling), **Open Folder**, **Play in Editor**, **Import to Offline Server**. Metadata sidecars "
                     "`<match>.meta.json` / `<match>.partial.meta.json` (`version`, `match_id`, `name`, `happened_at` "
                     "UTC, `source`, `duration_s`, optional `map`/`mode`, `updated_utc`), defaults `Replay <id8>`, "
                     "re-harvest never overwrites existing meta. CLI: `--list-replays [--out DIR] [--json]`, "
                     "`--set-replay-meta <match> [--out DIR] --name NAME --date DATE [--json]`, "
                     "`--delete-replay <match> [--out DIR]`.")
        notes.append("- **Strict live harvest** - live/HTTP harvest requires all chunks; any 404, timeout, hash/size or "
                     "decode error, incomplete stream, or cancel aborts the harvest, deletes temporary/partial files "
                     "(including `.partial.prp`), and shows a clear error. It never leaves a partial live export behind. "
                     "`--harvest-match` / `--harvest-live` are strict.")
        notes.append("- **Timeouts** - per-request/per-chunk timeout 10 s; overall timeout is adaptive by default "
                     "(`live_harvest_timeout_s` default `0` = auto: `max(10 s, ceil(total_wire_bytes / 1.5 MiB/s) + 10 s)`: "
                     "1.35 MB -> 11 s, 30 MB -> 30 s, 128 MiB -> 96 s) or configurable via `live_harvest_timeout_s` / "
                     "`--timeout SEC` (`--deadline SEC` on `--harvest-match`), since the remote 2 MiB/s download pacer "
                     "gives a 30 MB replay a 14.5 s pace floor (measured official 1.35 MB harvest 0.81-0.97 s; local "
                     "loopback 30 MB 0.34 s) and makes a fixed 10 s overall limit too short for large replays.")
        notes.append("- **New CLI** - `iris.exe --scan-live [--pid N] [--game PATH] [--root URL] [--json]`, "
                     "`iris.exe --harvest-live [--match ID] [--root URL] [--pid N] [--game PATH] [--out DIR] "
                     "[--timeout SEC]`, `--harvest-match ... [--deadline S]` (strict), `--list-replays [--out DIR] "
                     "[--json]`, `--set-replay-meta <match> [--out DIR] [--name NAME] [--date DATE] [--json]`, "
                     "`--delete-replay <match> [--out DIR]`, and `--inject-full-suite ... --accept-injection-risk`. "
                     "Scan is user-triggered only; there is no background memory scan while playing.")
        notes.append("- **Existing config auto-upgrade** - older/minimal `config.json` files are rewritten in place on "
                     "load, adding `live_harvest_timeout_s: 0` (auto). Offline selftest runs 64/64 checks (strict "
                     "harvest, Replay Manager metadata, deletion/partial handling).")
        notes.append("")
    elif version.split("-", 1)[0] == "1.0.1":
        notes.append("## What's new in 1.0.1")
        notes.append("")
        notes.append("- **Bundled replay editor overlay** - `overlay\\ow2_overlay.dll` is installed with the "
                     "app and auto-injected into the game after **Play Offline** (disable with "
                     "`overlay_enabled: false`, override `overlay_dll`, or tune `overlay_wait_ms`, default 60000). "
                     "Press **Insert** in game to open/close "
                     "the camera/replay editor controls. Manual injection: "
                     "`iris.exe --inject-overlay [--pid N] [--game PATH] [--overlay PATH]`; log at "
                     "`logs\\overlay-inject.log`.")
        notes.append("- **Headless replay harvest/export** - no game, memory scan, or replay viewer needed. "
                     "CLI: `iris.exe --harvest-local [--state-dir DIR] [--out DIR] [--force]` exports finished "
                     "matches from the OpenWatch local replay store (`state\\local\\replays\\index.json` + `.prp`) to "
                     "`data\\replays\\<match>.prp` plus sidecar; `--harvest-match <matchid> [--root URL] [--out DIR]` "
                     "fetches manifest + chunks over HTTP. GUI adds the **Harvest Local Replays** button and "
                     "**Auto-harvest local replays** checkbox (`harvest_local_auto`, default `true`). "
                     "`--capture-once` / viewer capture remain for live server-streamed replays.")
        notes.append("- **Fast local replay loading** - OpenWatch's replay HTTP route no longer applies the shared "
                     "2 MiB/s throttle to loopback, so local replay chunks load near-instantly.")
        notes.append("- **Replay list refresh fix** - OpenWatch replay rows now refresh when returning to the menu "
                     "or opening Career > Replays instead of requiring another custom game to be created.")
        notes.append("")
    notes.append("## New machine: what you need")
    notes.append("")
    notes.append("To play or capture replays on a fresh PC, download the installer "
                 f"`{setup.name if setup is not None else 'iris-Setup-' + version + '.exe'}` from this release. "
                 "It already contains the launcher and the complete bundled OpenWatch runtime "
                 "(`openwatch.exe`, `openwatch.dll`, `data\\`, licenses).")
    notes.append("")
    notes.append("- Requirements: Windows 10 x64 or newer and a lawfully obtained Overwatch 1.74 (build 104319) install. "
                 "The launcher auto-detects the game executable under `C:\\Overwatch\\_retail_` "
                 "(`mygame.exe` or `Overwatch.exe`); a different compatible executable can be set with "
                 "`iris.exe --set-game PATH` or via `game_path` in `config.json`. The bundled overlay "
                 "uses the standard Microsoft Visual C++ 2015-2022 x64 runtime and Direct3D 11 / "
                 "D3DCompiler_47 components (normally already present on Windows 10+ with the game).")
    notes.append("- No Python, Go, Git, Visual Studio, or separate OpenWatch download/build is needed to run it.")
    notes.append("- Run the installer, launch **iris**, click **Play Offline**. On first use it prepares "
                 "the OpenWatch data cache/collision from your game install (a few minutes, ~1 GB, one-time), then starts the game.")
    notes.append("- **Play Offline** plays offline; **Live Game** scans a running official/remote OpenWatch session and "
                 "harvests its replays over HTTP (**Scan Live Game** -> select replay -> **Harvest Replay**), or opens "
                 "the risk-warning modal for manual live injection (**Inject iris Full Suite (Live Game)**; experimental "
                 "and risky - use on your own account at your own risk). **Replays** is the Replay Library with two "
                 "sub-tabs: **Library** (LIVE / IMPORTED / LIVE + IMPORTED tags plus PARTIAL/EXPIRED warnings, no "
                 "filter chips or helper line - list cards show name + tag pills with metadata in Details - "
                 "rename/date details + **Save Details**, **Add Demo...** + drag/drop "
                 "with modern Explorer-style dialogs, **Export Bundle...** with a modern folder picker, **Check Live**, "
                 "strict **Harvest Replay**, **Delete Library Copy** / **Delete Partial** with confirmation) and "
                 "**Settings** (**Automation & Capture**: Auto-harvest local replays, Auto-monitor live capture, Capture Replay, Harvest "
                 "Local; **Play & Tools**: Open Replays Folder, Play in Editor, **Sync Library to Offline Game Now**). "
                 "Complete library demos auto-sync into the Play Offline store so they appear in Career -> Replays; "
                 "**Delete Library Copy** also removes the store copy when Play Offline is stopped (otherwise it asks "
                 "you to close Play Offline first). **Export Bundle...** writes readable-named "
                 "`<Sanitized Name>\\<Sanitized Name>.prp` + `meta.json` bundles.")
    notes.append("- The portable zip is an alternative if you do not want an installer (unzip anywhere and run `iris.exe`).")
    notes.append("- Building from source requires the repo plus Visual Studio 2022 C++ Build Tools, Python 3.12+, "
                 "Go 1.27.2+ and Git; see `docs/INSTALL.md` in the repository.")
    notes.append("")
    notes.append("## Game executable selection")
    notes.append("")
    notes.append("- Silent/scripted install: pass `/GAMEEXE=<path>` (alias `/GAME_EXE=<path>`, "
                 "case-insensitive), e.g. `iris-Setup-" + version + ".exe /VERYSILENT "
                 "/SUPPRESSMSGBOXES /NOICONS /GAMEEXE=\"C:\\Overwatch\\_retail_\\Overwatch.exe\"`. "
                 "When `config.json` does not exist yet, setup writes a minimal "
                 "`{\"game_path\": \"<path>\"}`; an existing `config.json` is preserved untouched.")
    notes.append("- Installer UI: there is no custom game-executable wizard page and setup never launches "
                 "the app. After install, use `iris.exe --set-game \"C:\\Overwatch\\_retail_\\Overwatch.exe\"` "
                 "(or edit `config.json`) to change the game path; leave it unset to auto-detect.")
    notes.append("- Build-time default: `python release\\build_installer.py --game-exe "
                 "\"C:\\Overwatch\\_retail_\\Overwatch.exe\"` records `game_path` in the payload/portable "
                 "`config.json`; the installer copies that template to `config.json` only when none exists yet.")
    notes.append("- Installer safety: per-user install (no admin), non-solid `zip` compression for low "
                 "memory use, no application auto-close or relaunch, no helper processes, and no post-install "
                 "launch.")
    notes.append("")
    notes.append("## Assets")
    notes.append("")
    if setup is not None:
        notes.append(f"- `{setup.name}` - per-user installer (no admin required; minimal Inno Setup "
                     "script, no post-install launch). Installs to `Documents\\Overwatch\\iris`; optional "
                     "Desktop shortcut; Start Menu entry; uninstaller keeps your `config.json`, `state\\`, "
                     "`data\\` (captured replays) and `logs\\`.")
    if portable is not None:
        notes.append(f"- `{portable.name}` - portable zip with the same payload at the archive root "
                     "(unzip anywhere and run `iris.exe`; runtime data still lives in "
                     "`Documents\\Overwatch\\iris` unless `IRIS_HOME` is set).")
    notes.append(f"- `{manifest.name}` - SHA-256 of every file in the payload.")
    notes.append(f"- `{sums.name}` - SHA-256 checksums for the release assets.")
    notes.append("")
    notes.append("## What's inside")
    notes.append("")
    files = [p.relative_to(payload).as_posix() for p in payload_files(payload)]
    fset = set(files)
    if "iris.exe" in fset:
        notes.append("- `iris.exe` - native C++17 Win32 launcher and replay-capture tool.")
    if "openwatch/openwatch.exe" in fset or "openwatch/openwatch.dll" in fset:
        notes.append("- `openwatch\\openwatch.exe`, `openwatch\\openwatch.dll` - OpenWatch server and game-client DLL.")
    if any(f.startswith("openwatch/data/") for f in files):
        notes.append("- `openwatch\\data\\` - OpenWatch runtime data files.")
    if any(f.startswith("openwatch/addons/") for f in files):
        notes.append("- `openwatch\\addons\\` - OpenWatch addons.")
    if "overlay/ow2_overlay.dll" in fset:
        notes.append("- `overlay\\ow2_overlay.dll` - bundled replay editor overlay (camera/replay editor controls; "
                     "press **Insert** in game to toggle the menu; auto-injected only after **Play Offline**; manual "
                     "live-game injection uses the Live Game risk-warning modal or `--inject-full-suite ... "
                     "--accept-injection-risk` / explicit `--inject-overlay`). Third-party notices: `overlay\\NOTICE.txt` "
                     "(Dear ImGui MIT, MinHook BSD-2); app-local MSVC runtime DLLs (`msvcp140.dll`, "
                     "`vcruntime140.dll`, `vcruntime140_1.dll`) ship beside it under `overlay\\`.")
    lic = [n for n in ("openwatch/LICENSE", "openwatch/NOTICE", "openwatch/CREDITS.md") if n in fset]
    if any(f.startswith("openwatch/LICENSES/") for f in files):
        lic.append("openwatch/LICENSES/")
    if lic:
        notes.append("- " + ", ".join(f"`{p}`" for p in lic) + " - OpenWatch Snapshot License 1.0 notices.")
    extra_dirs = sorted({f.split("/", 1)[0] for f in files if "/" in f} - {"openwatch", "overlay"})
    for d in extra_dirs:
        notes.append(f"- `{d}\\` - bundled files.")
    if "config.json" in fset:
        notes.append("- `config.json` - optional default configuration template preseeded with the "
                     "build-time `game_path` (installed only when no config.json exists yet; never "
                     "overwritten on upgrade).")
    notes.append("- No Python runtime and no user runtime state (state, replays, logs; config.json is only a "
                 "default template when listed above) are bundled.")
    notes.append("")
    notes.append("## Checksums")
    notes.append("")
    notes.append("```")
    notes.extend(lines)
    notes.append("```")
    notes.append("")
    (dist / "RELEASE_NOTES.md").write_text("\n".join(notes) + "\n", encoding="utf-8", newline="\n")


# --------------------------------------------------------------------------------------
# main
# --------------------------------------------------------------------------------------

def main(argv: list[str] | None = None) -> int:
    ap = argparse.ArgumentParser(
        description="Build iris installer, portable zip, manifest and checksums.",
        formatter_class=argparse.RawDescriptionHelpFormatter,
        epilog=__doc__.split("Usage\n-----", 1)[1] if "Usage\n-----" in __doc__ else None,
    )
    ap.add_argument("--version", default=os.environ.get("CT_VERSION") or None,
                    help="Version string (default: read VERSION or release/VERSION)")
    ap.add_argument("--repo-root", default=None, help="iris repo root (default: auto-detected)")
    ap.add_argument("--payload-dir", default=None,
                    help="Use an already assembled payload directory instead of building one")
    ap.add_argument("--prepare-script", default=None,
                    help="Path to prepare_payload.py (default: <root>/src/release/prepare_payload.py)")
    ap.add_argument("--game-exe", default=None, metavar="PATH",
                    help="Record an absolute game executable path (e.g. "
                         "\"C:\\Overwatch\\_retail_\\Overwatch.exe\") in payload config.json "
                         "(installed as config.json only when none exists yet)")
    ap.add_argument("--skip-prepare", action="store_true",
                    help="Ignore prepare_payload.py and use the built-in payload assembly")
    ap.add_argument("--staging-dir", default=None, help="Staging root (default: <root>/release/staging)")
    ap.add_argument("--dist-dir", default=None, help="Output directory (default: <root>/release/dist)")
    ap.add_argument("--keep-staging", action="store_true", help="Do not wipe the staging payload before assembling")
    ap.add_argument("--no-portable", action="store_true", help="Do not build the portable zip")
    ap.add_argument("--no-installer", action="store_true", help="Do not compile the Inno Setup installer")
    ap.add_argument("--iscc", default=None, help="Path to ISCC.exe (default: auto-detect)")
    ap.add_argument("--inno-dir", default=None, help="Where to look for/install Inno Setup (default: <root>/tools/innosetup)")
    ap.add_argument("--ensure-inno", action="store_true",
                    help="Only locate or install Inno Setup (ISCC.exe), then exit")
    ap.add_argument("--no-download-inno", action="store_true",
                    help="Fail instead of downloading Inno Setup when ISCC.exe is missing")
    args = ap.parse_args(argv)

    here = Path(__file__).resolve().parent
    root = Path(args.repo_root).resolve() if args.repo_root else find_repo_root(here)
    staging = Path(args.staging_dir).resolve() if args.staging_dir else (root / "release" / "staging")
    dist = Path(args.dist_dir).resolve() if args.dist_dir else (root / "release" / "dist")
    iss = root / "release" / "iris.iss"
    if not iss.is_file():
        raise SystemExit(f"build_installer: missing {iss}")
    allow_download = not args.no_download_inno

    if args.ensure_inno:
        iscc = ensure_iscc(root, args.iscc, args.inno_dir, allow_download)
        print(iscc)
        return 0

    version = read_version(root, args.version)
    numeric = numeric_version(version)
    game_exe = normalize_game_exe(args.game_exe) if args.game_exe is not None else None
    print(f"[build] root={root}")
    print(f"[build] version={version} numeric={numeric}")
    if game_exe:
        print(f"[build] game-exe={game_exe}")

    # ---- 1. payload
    if args.payload_dir:
        payload = Path(args.payload_dir).resolve()
        if not payload.is_dir():
            raise SystemExit(f"build_installer: --payload-dir {payload} is not a directory")
        print(f"[payload] using external payload {payload}")
        if game_exe and not (payload / "config.json").is_file():
            print("[payload] note: external payload has no config.json; pass /GAMEEXE=<path> at "
                  "install time to create config.json, or add config.json to the payload")
    else:
        payload = staging / "payload"
        if not args.keep_staging:
            clean_dir(payload)
        else:
            payload.mkdir(parents=True, exist_ok=True)
        script = Path(args.prepare_script).resolve() if args.prepare_script else (root / "src" / "release" / "prepare_payload.py")
        if script.is_file() and not args.skip_prepare:
            run_prepare_payload(script, root, payload, version, game_exe)
        else:
            if not script.is_file():
                print(f"[payload] {script} not found; using built-in payload assembly")
            assemble_payload_fallback(root, payload, version)
            if game_exe:
                write_payload_config(root, payload, game_exe)
    validate_payload(payload)

    # ---- 2. license page
    license_file = write_license_file(root, staging)
    print(f"[license] {license_file}")

    # ---- 3. installer
    dist.mkdir(parents=True, exist_ok=True)
    setup: Path | None = None
    iscc: Path | None = None
    if not args.no_installer:
        iscc = ensure_iscc(root, args.iscc, args.inno_dir, allow_download)
        setup = compile_installer(root, iscc, iss, version, numeric, payload, license_file, dist, staging)

    # ---- 4. portable zip
    portable: Path | None = None
    if not args.no_portable:
        portable = dist / f"iris-Portable-{version}.zip"
        build_portable_zip(payload, portable)

    # ---- 5. manifest / checksums / notes
    manifest = write_manifest(payload, dist, version, numeric, root)
    write_checksums_and_notes(dist, version, numeric, root, setup, portable, manifest, payload)

    print("")
    print("[done] artifacts:")
    for p in [setup, portable, manifest, dist / "SHA256SUMS.txt", dist / "RELEASE_NOTES.md"]:
        if p is not None and p.is_file():
            print(f"  {p}  ({human_size(p.stat().st_size)}, sha256 {sha256_file(p)})")
    return 0


if __name__ == "__main__":
    sys.exit(main())

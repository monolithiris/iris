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
     overlay/ow2_overlay.dll (+ NOTICE.txt + MSVC runtime DLLs) -> payload/overlay/
   Runtime state (state/, data/, logs/) and any Python runtime are rejected; an optional
   payload-root config.json (default config template from --game-exe) is allowed.
2. License page: writes ``release/staging/LICENSE.txt`` (dynamic project notice + root
   ``LICENSE`` when present + the full OpenWatch Snapshot License 1.0 from
   ``vendor/openwatch/LICENSE``).
3. Installer: compiles ``release/iris.iss`` with Inno Setup 6.7.4 (ISCC.exe) into
   ``release/dist/iris-Setup-<version>.exe``. ISCC is located in
   ``--iscc``/``CT_ISCC``, ``<repo>/tools/innosetup/ISCC.exe``, PATH, or the standard
   Inno Setup 6 install folders. If it is missing and ``--no-download-inno`` is not given,
   Inno Setup 6.7.4 is downloaded from the official jrsoftware GitHub release, verified
   against the pinned SHA-256, and installed silently per-user into
   ``<repo>/tools/innosetup`` (no admin required).
4. Portable zip: ``release/dist/iris-Portable-<version>.zip`` (payload at zip root,
   fixed timestamps and sorted entries so identical inputs give identical bytes).
5. Metadata: ``release/dist/payload-manifest.json`` (deterministic path/size/sha256 of every
   payload file, no timestamp), ``release/dist/RELEASE_NOTES.md`` (computed from the actual
   payload and artifacts), ``release/dist/fingerprints.json`` (machine-readable fingerprints
   of the final artifacts/components) and ``release/dist/SHA256SUMS.txt`` (installer,
   portable zip, manifest, release notes and fingerprints).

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
INNO_SHA256 = "a549929319f9120716677c685535ca4671e4b937b5fdc87e2585f32d8eb30e8c"
# Deterministic build env passed to Inno Setup when supported.
SOURCE_DATE_EPOCH = "1767225600"  # 2026-01-01T00:00:00Z

# Payload entries that must never be shipped (runtime state / bundled interpreter).
# config.json is allowed at the payload root as a default-config template (from --game-exe).
FORBIDDEN_ROOT_NAMES = {"state", "data", "logs"}
# Top-level entries allowed in a release payload (plus optional config.json).
ALLOWED_ROOT_NAMES = {"iris.exe", "payload-manifest.json", "config.json", "openwatch", "overlay"}
OVERLAY_ALLOWED_FILES = {
    "ow2_overlay.dll", "notice.txt",
    "msvcp140.dll", "vcruntime140.dll", "vcruntime140_1.dll",
}
REQUIRED_OVERLAY_FILES = (
    "ow2_overlay.dll", "NOTICE.txt",
    "msvcp140.dll", "vcruntime140.dll", "vcruntime140_1.dll",
)
REQUIRED_OPENWATCH_LICENSES = (
    "BSD-2-Clause.txt", "BSD-3-Clause.txt",
    "LicenseRef-OpenWatch-Snapshot-1.0.txt", "MIT.txt",
)
REQUIRED_OPENWATCH_DATA = ("schemas_174.json",)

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
    """Find the iris repo root from this script's directory (works for any checkout)."""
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
    actual_sha = sha256_file(setup)
    if actual_sha.lower() != INNO_SHA256.lower():
        try:
            setup.unlink()
        except OSError:
            pass
        raise SystemExit(
            f"build_installer: Inno Setup {INNO_VERSION} SHA-256 mismatch "
            f"(expected {INNO_SHA256}, got {actual_sha}); refusing to install untrusted file"
        )
    print(f"[inno] verified SHA-256 {actual_sha}")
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


def reset_dist(dist: Path, root: Path) -> None:
    """Clean the output dist folder so stale assets from older builds/versions never linger."""
    dist = dist.resolve()
    root = root.resolve()
    if dist.parent == dist:
        raise SystemExit(f"build_installer: refusing to clean a drive root: {dist}")
    if dist == root or dist in root.parents:
        raise SystemExit(f"build_installer: refusing to clean dist folder containing the repo: {dist}")
    removed: list[str] = []
    if dist.exists():
        if not dist.is_dir():
            raise SystemExit(f"build_installer: --dist-dir exists and is not a directory: {dist}")
        removed = sorted(p.name for p in dist.iterdir())
        shutil.rmtree(dist)
    dist.mkdir(parents=True, exist_ok=True)
    if removed:
        print(f"[dist] cleaned stale artifacts from {dist}: {', '.join(removed)}")


def next_keep_backup(staging: Path) -> Path:
    """Unique sibling path used to preserve an existing staging payload under --keep-staging."""
    cand = staging / "payload.keep"
    n = 2
    while cand.exists():
        cand = staging / f"payload.keep-{n}"
        n += 1
    return cand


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
                        game_exe: str | None = None, force: bool = True) -> None:
    """Invoke src/release/prepare_payload.py with its documented CLI.

    Known iris prepare_payload.py interface:
        prepare_payload.py --repo <repo> --out <payload-dir> [--force] [--no-self-test]
                           [--game-exe PATH]
    --repo is passed explicitly so the payload is always assembled from the requested
    repository root (the script's default is its own repository). If a different script is
    supplied via --prepare-script, fall back to conventions advertised in its --help.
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
        if force and has("--force"):
            cmd.append("--force")
        if game_exe:
            cmd += ["--game-exe", game_exe]
        attempts.append(cmd)
    elif has("--out"):
        cmd = base + ["--out", str(dest)]
        if force and has("--force"):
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
    for need in (ow / "LICENSE", ow / "NOTICE", ow / "CREDITS.md"):
        if not need.is_file():
            raise SystemExit(f"build_installer: missing license file {need}")
    for need_lic in REQUIRED_OPENWATCH_LICENSES:
        lic_p = ow / "LICENSES" / need_lic
        if not lic_p.is_file():
            raise SystemExit(f"build_installer: missing OpenWatch license file {lic_p}")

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
        if not ov_src.is_file():
            raise SystemExit(f"build_installer: missing bundled overlay file {ov_src}")
        copy_file(ov_src, dest / "overlay" / ov_name)

    for name in ("LICENSE", "NOTICE", "CREDITS.md"):
        p = ow / name
        if not p.is_file():
            raise SystemExit(f"build_installer: missing license file {p}")
        copy_file(p, ow_dst / name)
    if not (ow / "LICENSES").is_dir():
        raise SystemExit(f"build_installer: missing {ow / 'LICENSES'}")
    for need_lic in REQUIRED_OPENWATCH_LICENSES:
        if not (ow / "LICENSES" / need_lic).is_file():
            raise SystemExit(f"build_installer: missing OpenWatch license file {ow / 'LICENSES' / need_lic}")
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
        "openwatch/CREDITS.md",
    ] + [f"openwatch/data/{name}" for name in REQUIRED_OPENWATCH_DATA] \
      + [f"overlay/{name}" for name in REQUIRED_OVERLAY_FILES]
    required_dirs = ["openwatch/data", "openwatch/LICENSES", "overlay"]
    for rel in required_files:
        p = payload / rel
        if not p.is_file():
            errors.append(f"missing required file: {rel}")
        elif p.stat().st_size == 0:
            errors.append(f"required file is empty: {rel}")
    for rel in required_dirs:
        d = payload / rel
        if not d.is_dir() or not any(d.iterdir()):
            errors.append(f"missing or empty required directory: {rel}")
    lic_dir = payload / "openwatch" / "LICENSES"
    if lic_dir.is_dir():
        for req_name in REQUIRED_OPENWATCH_LICENSES:
            lp = lic_dir / req_name
            if not lp.is_file():
                errors.append(f"missing required OpenWatch license file: openwatch/LICENSES/{req_name}")
            elif lp.stat().st_size == 0:
                errors.append(f"required OpenWatch license file is empty: openwatch/LICENSES/{req_name}")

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

IRIS_NOTICE_TEMPLATE = """iris - License and Notices
=================================

iris {version} is an independent community launcher and replay-capture
tool for Overwatch 1.74 (build 104319). It is not affiliated with, endorsed by,
or sponsored by Blizzard Entertainment, Inc. Overwatch, Battle.net and Blizzard
are trademarks or registered trademarks of Blizzard Entertainment, Inc.
iris contains no Blizzard game files, assets, audio or artwork; you must
provide your own lawfully obtained game installation.

iris' own source code and project works are covered by the project
LICENSE included in the source repository (src\\, docs\\, release\\, overlay).
This installer redistributes compiled OpenWatch binaries and runtime data
(openwatch\\openwatch.exe, openwatch\\openwatch.dll and openwatch\\data\\) with
the OpenWatch license notices under openwatch\\ (LICENSE, NOTICE, CREDITS.md
and LICENSES\\). The same notices are installed into the application folder.

iris {version} also bundles the replay editor overlay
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

The Microsoft Visual C++ 2015-2022 x64 runtime DLLs redistributed app-locally
under overlay\\ (msvcp140.dll, vcruntime140.dll, vcruntime140_1.dll) are
Microsoft redistributable components subject to Microsoft's Visual Studio
redistributable license terms; they are not part of the iris project
code.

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


def build_project_notice(version: str) -> str:
    """Project notice for the installer license page; version is always dynamic."""
    return IRIS_NOTICE_TEMPLATE.replace("{version}", version)


def write_license_file(root: Path, staging: Path, version: str) -> Path:
    lic = root / "vendor" / "openwatch" / "LICENSE"
    if not lic.is_file():
        raise SystemExit(f"build_installer: missing OpenWatch license: {lic}")
    text = lic.read_text(encoding="utf-8-sig", errors="replace")
    staging.mkdir(parents=True, exist_ok=True)
    out = staging / "LICENSE.txt"
    parts = [build_project_notice(version)]
    project_lic = root / "LICENSE"
    if project_lic.is_file():
        parts.append(
            "-------------------------------------------------------------------------------\n"
            "Project License and Notices\n"
            "-------------------------------------------------------------------------------\n\n"
            + project_lic.read_text(encoding="utf-8-sig", errors="replace")
            + "\n"
        )
    parts.append(text)
    combined = "\n".join(parts).replace("\r\n", "\n").replace("\r", "\n")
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
    env["SOURCE_DATE_EPOCH"] = SOURCE_DATE_EPOCH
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
    # Deterministic: no generation timestamp, files sorted by relative path.
    manifest = {
        "name": "iris",
        "version": version,
        "numeric_version": numeric,
        "file_count": len(entries),
        "total_bytes": total,
        "files": entries,
    }
    out = dist / "payload-manifest.json"
    out.write_text(json.dumps(manifest, indent=2) + "\n", encoding="utf-8", newline="\n")
    return out


WHATS_NEW = {
    "1.7.0": [
        "- **qUINT post-processing suite + RTGI Diffuse** - the overlay Visuals post stack now "
        "runs standalone D3D11 ports of qUINT Lightroom, Bloom, Deband, MXAO, Sharp, SSR and "
        "ADoF plus a clean-room RTGI Diffuse pass. Existing `looks.json` presets and console "
        "commands remain compatible, and third-party qUINT notices are included in "
        "`overlay\\NOTICE.txt`.",
        "- **Muzzle-flash/light-FX protection and ADoF fixes** - bright in-engine FX sprites are "
        "snapshotted before the depth effects and restored above MXAO/SSR/RTGI/Sharp while ADoF "
        "remains the final layer; ADoF eye-depth scaling, manual focus and combine depth handling "
        "were fixed, and `looks.json` now persists every visual toggle including engine options.",
        "- **Seek bar and recording UI polish** - F1 toggles only the bottom seek bar (H remains "
        "the alias) without hiding the overlay or resetting FOV/roll/Dolly/visual settings; "
        "Record Settings shows timeline capture range markers at the top, and the key-hint row "
        "aligns with the seek bar.",
        "- **21:9 Hor+ and launcher compatibility flow** - automatic 21:9 Hor+ overlay view-model "
        "FOV hook matches 16:9 framing; Play Offline forces 200% render scale during play and "
        "restores the original value on exit; the Play tab adds a **Compatibility tips** hover "
        "chip with max-settings/60 FPS/100% or 200% render-scale guidance and a smaller pill label.",
    ],
    "1.6.2": [
        "- **Recording overview and settings** - the overlay RECORD tab is split into **Recorder** "
        "(status, progress, Start/Stop/Resume/Cancel, Open session folder) and **Record Settings** "
        "(output root, session name saved in `settings.json`, desired FPS up to 600 including tick-stepped "
        "Accurate FPS capture, pass selection with hover preview, gun/depth thresholds and camera export).",
        "- **Six capture passes, aligned at any aspect ratio** - Main, No post processing, Greenscreen sky, "
        "Greenscreen gun POV (POV only), Normals and Depth can be recorded together. Passes are listed "
        "line-by-line (descriptions are tooltips) and hovering a pass previews it live in the main view. "
        "Accurate-FPS stepping polls the replay clock at ~250 us, freezes the replay tick while paused, and "
        "derived passes map the depth scene rectangle through the configured Video aspect ratio, so "
        "pillarboxed and letterboxed scenes line up at any resolution.",
        "- **Overlay-owned SPACE and F1** - while Iris is injected, SPACE and F1 are consumed before the "
        "game sees them regardless of overlay visibility: F1 hides/shows the overlay, SPACE controls Iris "
        "playback and paused recordings; the game's Space POV toggle and F1 player-1 shortcut no longer "
        "fire. Player switching stays available from the on-screen player list. Open-folder requests from "
        "inside the injected game are handled by the launcher.",
        "- **Map - Mode names by default** - new imports, Live Game rows and store-only recordings default "
        "to `Map - Mode` (for example `Oasis - Control`). Old auto-generated `Replay <id>` names upgrade "
        "in memory without rewriting `meta.json`; custom names are kept.",
    ],
    "1.6.1": [
        "- **Live Game replay identification** - scanned live rows now show the replay's map and mode "
        "names (for example `Oasis - Control`) resolved from OpenWatch's bundled map list, plus a short "
        "match id, duration in mm:ss, chunk count, size and server. Unknown ids fall back to numeric labels.",
        "- **mm:ss durations** - replay durations in the Live Game list and Library/Details now use "
        "`mm:ss` instead of seconds, matching the in-game display.",
        "- **Documentation** - README rewritten around a simple setup-first, live-harvest-to-offline "
        "pipeline guide and a high-level replay-tool walkthrough.",
    ],
    "1.6.0": [
        "- **Refined, simpler Replay Library** - iris returns to a focused three-tab launcher: "
        "Play, Live Game, Replays. The library stays clean and fast: display name + availability "
        "pills, all metadata and actions in Details, import/export/sync without extra toolbars, "
        "batch-processing panels, staged-import review or metadata bloat.",
        "- **One consistent replay inventory** - the launcher and in-game overlay now merge the "
        "Iris library with the Play Offline (Career) store by match id. Store-only server "
        "recordings appear as `RECORDED` rows with read-only details and **Extract to Library**; "
        "library rows show `Offline: in Play Offline store` and `Career: visible` (or why a "
        "recording is hidden, e.g. outside the newest 10 for the account).",
        "- **Cleaner in-game replay library** - the overlay REPLAYS panel lists only the canonical "
        "Iris library plus healthy store-only recordings (`[Recording] ... - Career only`), shows "
        "`Offline ready` / `Not synced` status, and blocks loading recordings that are not "
        "registered in the Play Offline store. Legacy `Documents\\demos` duplicate mirroring and "
        "the old import/export buttons were removed; unique legacy recordings under "
        "`Documents\\demos` are adopted safely into the library on launcher start.",
        "- **Replay loading reliability** - fixed the mode-3 HTTP preflight inside `mygame.exe` "
        "with a direct loopback fallback, so library replays load and seek through the local "
        "OpenWatch manifest route instead of the black-on-seek direct file fallback. Local "
        "Offline roots are no longer mislabelled `LIVE`, and live harvest no longer overwrites "
        "differing library copies or pollutes identical ones.",
        "- **Overwatch.exe support** - the launcher prefers `Overwatch.exe` on detection and the "
        "overlay accepts both `Overwatch.exe` and `mygame.exe` as the game host module.",
    ],
    "1.5.0": [
        "- **Replay Library workflow** - search (Ctrl+F) across display names, match ids, maps/modes, "
        "tags, notes, ratings and collections; filter chips with live counts; seven sort modes; "
        "reliable map/mode names with IDs (embedded fallback); resizable list/Details splitter; "
        "optional Date line metadata; clear empty states; and remembered search/filter/sort/"
        "splitter/date-line/export-import directory preferences.",
        "- **Multi-select and batch actions** - Ctrl/Shift/Ctrl+A selection with visible and hidden "
        "selection counts; bulk Export, Rename, Date, Metadata, Delete and Check Live actions with "
        "previews and confirmations; staged import review with duplicate/conflict/invalid/partial "
        "preflight, name/date correction, include/exclude/reselect and strict commit (sources never "
        "modified).",
        "- **Background jobs, creator metadata, undo and activity** - launcher job queue with progress, "
        "safe cancel between items, per-item outcomes and Retry Failed that survives automatic "
        "refreshes; optional tags/notes/rating/collection metadata across metadata files, CLI, JSON "
        "and Export Bundles; session-only undo/redo with external-change conflict refusal; activity "
        "history drawer; Settings Paths & Tools browse/verify; and keyboard shortcuts "
        "(Ctrl+F/F2/Delete/F5/Ctrl+A/Esc). Overlay title/version updated to 1.5.0 (no behaviour "
        "change).",
    ],
    "1.4.2": [
        "- **Launcher modules, preferences and settings** - reorganized launcher modules with a "
        "Preferences/Settings surface and persistent settings across restarts.",
        "- **Deterministic autofocus and film grain** - autofocus and film-grain behavior is now "
        "deterministic for repeatable captures and previews.",
        "- **Reliability fixes** - replay library, settings persistence, capture/overlay stability "
        "and release-packaging fixes (staging preservation, stricter external payload validation, "
        "and custom-install game-path handling).",
    ],
    "1.4.1": [
        "- **Release integrity and reproducible packaging** - `payload-manifest.json` no longer embeds a "
        "timestamp, so identical inputs produce identical manifests, fingerprints and portable zips; "
        "`.gitattributes` normalizes text to LF and marks binaries; release notes and fingerprints are "
        "generated from the actual built assets instead of hardcoded numbers.",
        "- **Verifiable release assets** - `SHA256SUMS.txt` covers the installer, portable zip, payload "
        "manifest, `fingerprints.json` and `RELEASE_NOTES.md`; `RELEASE_NOTES.md` is attached to GitHub "
        "releases again; a pre/post-upload verifier checks checksums, the payload manifest, the portable "
        "zip contents and the generated notes.",
        "- **Deterministic, gated CI** - GitHub Actions packages the reviewed committed launcher binary "
        "instead of rebuilding it with a different toolchain; OpenWatch is built with the pinned Go "
        "toolchain; version/VERSION/tag consistency, prerelease detection, tag-keyed concurrency, "
        "stale-asset cleanup and a protected publish job are enforced.",
        "- **Licensing, notices and docs** - `overlay\\NOTICE.txt` accurately describes the app-local "
        "MSVC runtime DLLs; `openwatch\\CREDITS.md` is included in the payload; the installer license "
        "page uses the actual release version and includes the project `LICENSE`; stale hardcoded "
        "fingerprints and internal development notes were removed from public notes and templates.",
    ],
    "1.4.0": [
        "- **Tag rename** - `OFFLINE` -> `IMPORTED`, `LIVE + OFFLINE` -> `LIVE + IMPORTED`; list cards "
        "show display name + tag pills only and metadata is in the Details pane; CLI `--list-replays` "
        "uses the new tag names.",
        "- **Launcher** - removed the white focus-outline strokes while keeping Tab/Enter navigation.",
        "- **Overlay** - FOV minimum 10, **H** seek-bar toggle, collapsible Visuals groups with header "
        "checkboxes, LOG MODE (flat log-like), SSAO bright-FX protection, autofocus controls and AF "
        "cue, per-keyframe Influence (25-200%, default 125%), Dolly completion pose release, and the "
        "five-tab **WORLD** (`WORLD / Environment`) map-lighting tab.",
    ],
    "1.3.3": [
        "- **Tag pill colors** - green `OFFLINE`, purple `LIVE`, split `LIVE + OFFLINE`; warning/red "
        "`PARTIAL` and `EXPIRED`.",
        "- **Cleaner Replays tab** and **overlay replay selector** listing iris library demos with "
        "`[Iris] <name>` labels and an optional **Iris Library** source filter.",
    ],
    "1.2.1": [
        "- **Simpler tags** (`LIVE`, `OFFLINE`, `LIVE + OFFLINE`), automatic library-to-offline-store "
        "sync, Replays Library/Settings sub-tabs, and modern Explorer-style file/folder dialogs.",
    ],
    "1.2.0": [
        "- **Replay Library** - one folder per demo under `data\\replays\\<match-id>\\`, legacy migration, "
        "live origins and tags, manual Add Demo + drag/drop, Export Bundle, and library CLI commands.",
    ],
    "1.1.0": [
        "- **Redesigned purple GUI**, Live Game scan + strict HTTP harvest, full-suite injection risk "
        "modal, Replay Manager metadata editing, and adaptive live-harvest timeouts.",
    ],
    "1.0.1": [
        "- **Bundled replay editor overlay** auto-injected after Play Offline, headless local/HTTP "
        "replay harvest, fast local replay loading and replay list refresh fixes.",
    ],
}


def write_release_notes(dist: Path, version: str, numeric: str, root: Path,
                        setup: Path | None, portable: Path | None, manifest: Path,
                        payload: Path) -> Path:
    """Write RELEASE_NOTES.md using only values computed from the actual build outputs."""
    m = re.match(r"^(\d+\.\d+\.\d+)", version)
    base = m.group(1) if m else version
    is_prerelease = "-" in version

    lines: list[str] = []
    for p in (setup, portable, manifest):
        if p is not None and p.is_file():
            lines.append(f"{sha256_file(p)}  {p.name}")
    lines.sort(key=lambda s: s.split("  ", 1)[1].lower())

    notes: list[str] = []
    notes.append(f"# iris v{version}")
    notes.append("")
    if is_prerelease:
        notes.append(f"> **Pre-release** `{version}` - this build is not the final `{base}` release.")
        notes.append("")
    notes.append(f"Windows x64 installer and portable build of iris `{version}` "
                 f"(file version `{numeric}`).")
    notes.append("")

    if base in WHATS_NEW:
        heading = f"## What's new in {base}" + (f" (pre-release {version})" if is_prerelease else "")
        bullets = WHATS_NEW[base]
    else:
        heading = f"## What's new in {version}"
        bullets = [f"- Maintenance and release-integrity updates for `{version}`; see the repository "
                   "history for the full list of changes."]
    notes.append(heading)
    notes.append("")
    notes.extend(bullets)
    notes.append("")

    notes.append("## New machine: what you need")
    notes.append("")
    notes.append("To play or capture replays on a fresh PC, download the installer " +
                 (f"`{setup.name}`" if setup is not None else f"`iris-Setup-{version}.exe`") +
                 " from this release. It already contains the launcher and the complete bundled "
                 "OpenWatch runtime (`openwatch.exe`, `openwatch.dll`, `data\\`, licenses).")
    notes.append("")
    notes.append("- Requirements: Windows 10 x64 or newer and a lawfully obtained Overwatch 1.74 "
                 "(build 104319) install. The launcher auto-detects the game executable under "
                 "`C:\\Overwatch\\_retail_` (`mygame.exe` or `Overwatch.exe`); a different compatible "
                 "executable can be set with `iris.exe --set-game PATH` or via `game_path` in "
                 "`config.json`. The bundled overlay uses the Microsoft Visual C++ 2015-2022 x64 runtime "
                 "(runtime DLLs ship app-locally under `overlay\\`) and Windows Direct3D 11 / "
                 "D3DCompiler_47 components.")
    notes.append("- No Python, Go, Git, Visual Studio, or separate OpenWatch download/build is needed "
                 "to run it.")
    notes.append("- Run the installer, launch **iris**, click **Play Offline**. On first use it "
                 "prepares the OpenWatch data cache/collision from your game install (a few minutes, "
                 "~1 GB, one-time), then starts the game.")
    notes.append("- **Play Offline** plays offline; **Live Game** scans a running official/remote "
                 "OpenWatch session and harvests replays over HTTP, or opens the risk-warning modal for "
                 "manual live injection (experimental and risky - use on your own account at your own "
                 "risk). **Replays** is the Replay Library (`LIVE` / `IMPORTED` / `LIVE + IMPORTED` / "
                 "`RECORDED` tags plus `PARTIAL` / `EXPIRED` warnings; Save Details, Add Demo, Export "
                 "Bundle, Check Live, Harvest Replay, Extract to Library, Delete Library Copy / Delete Partial; "
                 "clear Offline/Career availability in Details).")
    notes.append("- The portable zip is an alternative if you do not want an installer (unzip anywhere "
                 "and run `iris.exe`).")
    notes.append("- Building from source requires the repository plus Visual Studio 2022 C++ Build "
                 "Tools, Python 3.12+, Go 1.27.5 and Git; see `docs/INSTALL.md` in the repository.")
    notes.append("")

    notes.append("## Game executable selection")
    notes.append("")
    notes.append("- Silent/scripted install: pass `/GAMEEXE=<path>` (alias `/GAME_EXE=<path>`, "
                 "case-insensitive), e.g. `iris-Setup-" + version + ".exe /VERYSILENT "
                 "/SUPPRESSMSGBOXES /NOICONS /GAMEEXE=\"C:\\Overwatch\\_retail_\\Overwatch.exe\"`. "
                 "When `config.json` does not exist yet, setup writes a minimal "
                 "`{\"game_path\": \"<path>\"}`; an existing `config.json` is preserved untouched.")
    notes.append("- Installer UI: there is no custom game-executable wizard page and setup never "
                 "launches the app. After install, use `iris.exe --set-game "
                 "\"C:\\Overwatch\\_retail_\\Overwatch.exe\"` (or edit `config.json`) to change the "
                 "game path; leave it unset to auto-detect.")
    notes.append("- Build-time default: `python release\\build_installer.py --game-exe "
                 "\"C:\\Overwatch\\_retail_\\Overwatch.exe\"` records `game_path` in the "
                 "payload/portable `config.json`; the installer copies that template to `config.json` "
                 "only when none exists yet.")
    notes.append("- Installer safety: per-user install (no admin), non-solid `zip` compression for low "
                 "memory use, no application auto-close or relaunch, no helper processes, and no "
                 "post-install launch.")
    notes.append("")

    notes.append("## Assets")
    notes.append("")
    if setup is not None:
        notes.append(f"- `{setup.name}` - per-user installer (no admin required; minimal Inno Setup "
                     "script, no post-install launch). Installs to `Documents\\Overwatch\\iris`; "
                     "optional Desktop shortcut; Start Menu entry; uninstaller keeps your `config.json`, "
                     "`state\\`, `data\\` (captured replays) and `logs\\`.")
    if portable is not None:
        notes.append(f"- `{portable.name}` - portable zip with the same payload at the archive root "
                     "(unzip anywhere and run `iris.exe`; runtime data still lives in "
                     "`Documents\\Overwatch\\iris` unless `IRIS_HOME` is set).")
    notes.append("- `payload-manifest.json` - deterministic SHA-256 and size of every file in the "
                 "payload (no embedded timestamp).")
    notes.append("- `fingerprints.json` - machine-readable sizes and SHA-256 of the final payload "
                 "components and release artifacts.")
    notes.append("- `RELEASE_NOTES.md` - this file (attached to the release and covered by "
                 "`SHA256SUMS.txt`).")
    notes.append("- `SHA256SUMS.txt` - SHA-256 checksums for the installer, portable zip, payload "
                 "manifest, `fingerprints.json` and `RELEASE_NOTES.md`.")
    notes.append("")

    notes.append("## What's inside")
    notes.append("")
    files = [p.relative_to(payload).as_posix() for p in payload_files(payload)]
    fset = set(files)
    if "iris.exe" in fset:
        notes.append("- `iris.exe` - native C++17 Win32 launcher and replay-capture tool.")
    if "openwatch/openwatch.exe" in fset or "openwatch/openwatch.dll" in fset:
        notes.append("- `openwatch\\openwatch.exe`, `openwatch\\openwatch.dll` - OpenWatch server and "
                     "game-client DLL.")
    if any(f.startswith("openwatch/data/") for f in files):
        notes.append("- `openwatch\\data\\` - OpenWatch runtime data files.")
    if any(f.startswith("openwatch/addons/") for f in files):
        notes.append("- `openwatch\\addons\\` - OpenWatch addons.")
    if "overlay/ow2_overlay.dll" in fset:
        notes.append("- `overlay\\ow2_overlay.dll` - bundled replay editor overlay (camera/replay editor "
                     "controls; press **Insert** in game to toggle the menu; auto-injected only after "
                     "**Play Offline**; manual live-game injection uses the Live Game risk-warning modal "
                     "or `--inject-full-suite ... --accept-injection-risk` / explicit `--inject-overlay`). "
                     "Third-party notices: `overlay\\NOTICE.txt` (Dear ImGui MIT, MinHook BSD-2); "
                     "app-local MSVC runtime DLLs (`msvcp140.dll`, `vcruntime140.dll`, "
                     "`vcruntime140_1.dll`) ship beside it under `overlay\\` under Microsoft's "
                     "redistributable license terms.")
    lic = [n for n in ("openwatch/LICENSE", "openwatch/NOTICE", "openwatch/CREDITS.md") if n in fset]
    if any(f.startswith("openwatch/LICENSES/") for f in files):
        lic.append("openwatch/LICENSES/")
    if lic:
        notes.append("- " + ", ".join(f"`{p}`" for p in lic) + " - OpenWatch Snapshot License 1.0 "
                     "notices and credits.")
    extra_dirs = sorted({f.split("/", 1)[0] for f in files if "/" in f} - {"openwatch", "overlay"})
    for d in extra_dirs:
        notes.append(f"- `{d}\\` - bundled files.")
    if "config.json" in fset:
        notes.append("- `config.json` - optional default configuration template preseeded with the "
                     "build-time `game_path` (installed only when no config.json exists yet; never "
                     "overwritten on upgrade).")
    notes.append("- No Python runtime and no user runtime state (state, replays, logs; config.json is "
                 "only a default template when listed above) are bundled.")
    notes.append("")

    # ---- Build summary computed from the actual generated manifest and payload.
    mdata = json.loads(manifest.read_text(encoding="utf-8"))
    entries = {e["path"]: e for e in mdata["files"]}
    manifest_bytes = manifest.stat().st_size
    dist_files = int(mdata["file_count"])
    dist_total = int(mdata["total_bytes"])
    payload_files_n = dist_files - (1 if "payload-manifest.json" in entries else 0)
    payload_bytes_n = dist_total - manifest_bytes if "payload-manifest.json" in entries else dist_total

    def group(prefixes: tuple[str, ...]) -> tuple[int, int]:
        sel = [e for p, e in entries.items()
               if any(p == x or p.startswith(x + "/") or p.startswith(x) and x.endswith("/")
                      for x in prefixes)]
        return len(sel), sum(int(e["size"]) for e in sel)

    ow_n, ow_b = group(("openwatch/",))
    ov_n, ov_b = group(("overlay/",))
    launcher_e = entries.get("iris.exe")
    overlay_e = entries.get("overlay/ow2_overlay.dll")

    def mib(n: int) -> str:
        return f"{n / (1024 * 1024):.2f} MiB"

    notes.append("## Build summary (generated from actual payload)")
    notes.append("")
    notes.append(f"- Payload: **{payload_files_n} files, {payload_bytes_n:,} bytes ({mib(payload_bytes_n)})**; "
                 f"`payload-manifest.json` is {manifest_bytes:,} bytes; dist manifest counts "
                 f"{dist_files} files / {dist_total:,} bytes including the nested manifest.")
    if launcher_e:
        notes.append(f"- Launcher `iris.exe`: **{int(launcher_e['size']):,} bytes**, SHA-256 "
                     f"`{launcher_e['sha256']}`.")
    if overlay_e:
        notes.append(f"- Overlay `overlay\\ow2_overlay.dll`: **{int(overlay_e['size']):,} bytes**, "
                     f"SHA-256 `{overlay_e['sha256']}` (overlay group: {ov_n} files, {ov_b:,} bytes, "
                     f"{mib(ov_b)}).")
    notes.append(f"- OpenWatch runtime: {ow_n} files, {ow_b:,} bytes ({mib(ow_b)}).")
    notes.append("")
    notes.append("## Checksums")
    notes.append("")
    notes.append("```")
    notes.extend(lines)
    notes.append("```")
    notes.append("")
    notes.append("`SHA256SUMS.txt` additionally lists `fingerprints.json` and this `RELEASE_NOTES.md`.")
    notes.append("")
    out = dist / "RELEASE_NOTES.md"
    out.write_text("\n".join(notes) + "\n", encoding="utf-8", newline="\n")
    return out


def write_fingerprints(dist: Path, version: str, numeric: str, setup: Path | None,
                       portable: Path | None, manifest: Path, notes: Path,
                       payload: Path) -> Path:
    """Emit deterministic machine-readable fingerprints computed from the final build outputs."""
    mdata = json.loads(manifest.read_text(encoding="utf-8"))
    entries = {e["path"]: e for e in mdata["files"]}

    def comp(path: str) -> dict | None:
        e = entries.get(path)
        if not e:
            return None
        return {"path": path, "size": int(e["size"]), "sha256": e["sha256"]}

    def group_bytes(prefix: str) -> dict:
        sel = [e for p, e in entries.items() if p.startswith(prefix)]
        return {"files": len(sel), "bytes": sum(int(e["size"]) for e in sel)}

    artifacts: dict[str, dict] = {
        "payload-manifest.json": {
            "name": manifest.name, "size": manifest.stat().st_size, "sha256": sha256_file(manifest),
        },
        "RELEASE_NOTES.md": {
            "name": notes.name, "size": notes.stat().st_size, "sha256": sha256_file(notes),
        },
    }
    if setup is not None and setup.is_file():
        artifacts["installer"] = {"name": setup.name, "size": setup.stat().st_size,
                                  "sha256": sha256_file(setup)}
    if portable is not None and portable.is_file():
        artifacts["portable"] = {"name": portable.name, "size": portable.stat().st_size,
                                 "sha256": sha256_file(portable)}

    manifest_bytes = manifest.stat().st_size
    dist_files = int(mdata["file_count"])
    dist_total = int(mdata["total_bytes"])
    has_nested = "payload-manifest.json" in entries
    data = {
        "schema": 1,
        "name": "iris",
        "version": version,
        "numeric_version": numeric,
        "payload": {
            "files": dist_files - (1 if has_nested else 0),
            "bytes": dist_total - manifest_bytes if has_nested else dist_total,
            "manifest": {
                "name": "payload-manifest.json",
                "size": manifest_bytes,
                "sha256": sha256_file(manifest),
                "file_count": dist_files,
                "total_bytes": dist_total,
            },
            "launcher": comp("iris.exe"),
            "overlay": comp("overlay/ow2_overlay.dll"),
            "overlay_group": group_bytes("overlay/"),
            "openwatch_group": group_bytes("openwatch/"),
        },
        "artifacts": artifacts,
        "checksums": "SHA256SUMS.txt",
    }
    out = dist / "fingerprints.json"
    out.write_text(json.dumps(data, indent=2) + "\n", encoding="utf-8", newline="\n")
    return out


def write_checksums(dist: Path, files: list[Path]) -> Path:
    """Write SHA256SUMS.txt for the final assets (sorted by file name)."""
    assets = [p for p in files if p is not None and p.is_file()]
    lines = [f"{sha256_file(p)}  {p.name}" for p in sorted(assets, key=lambda p: p.name.lower())]
    sums = dist / "SHA256SUMS.txt"
    sums.write_text("\n".join(lines) + "\n", encoding="utf-8", newline="\n")
    return sums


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
    ap.add_argument("--keep-staging", action="store_true",
                    help="Preserve an existing staging payload as payload.keep* and stage a fresh payload "
                         "(never deletes the kept tree; failed builds leave the existing payload untouched)")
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

    # Start from a clean dist folder: stale versioned assets or old checksums never carry over.
    reset_dist(dist, root)

    # ---- 1. payload
    if args.payload_dir:
        payload = Path(args.payload_dir).resolve()
        if not payload.is_dir():
            raise SystemExit(f"build_installer: --payload-dir {payload} is not a directory")
        print(f"[payload] using external payload {payload}")
        if game_exe and not (payload / "config.json").is_file():
            print("[payload] note: external payload has no config.json; pass /GAMEEXE=<path> at "
                  "install time to create config.json, or add config.json to the payload")
        validate_payload(payload)
    else:
        script = Path(args.prepare_script).resolve() if args.prepare_script else (root / "src" / "release" / "prepare_payload.py")
        use_prepare = script.is_file() and not args.skip_prepare
        if args.keep_staging:
            # Never build in-place over an existing kept staging tree. Build in a fresh sibling,
            # validate it, then preserve any existing payload as payload.keep* before swapping.
            staging.mkdir(parents=True, exist_ok=True)
            build_dir = Path(tempfile.mkdtemp(prefix=".payload.build-", dir=str(staging)))
            try:
                if use_prepare:
                    run_prepare_payload(script, root, build_dir, version, game_exe, force=False)
                else:
                    if not script.is_file():
                        print(f"[payload] {script} not found; using built-in payload assembly")
                    assemble_payload_fallback(root, build_dir, version)
                    if game_exe:
                        write_payload_config(root, build_dir, game_exe)
                validate_payload(build_dir)
                payload = staging / "payload"
                if payload.exists():
                    backup = next_keep_backup(staging)
                    os.replace(payload, backup)
                    print(f"[payload] --keep-staging preserved previous payload at {backup}")
                    try:
                        os.replace(build_dir, payload)
                    except BaseException:
                        if not payload.exists() and backup.exists():
                            os.replace(backup, payload)
                        raise
                else:
                    os.replace(build_dir, payload)
                print(f"[payload] --keep-staging staged fresh payload at {payload}")
            finally:
                if build_dir.exists():
                    shutil.rmtree(build_dir, ignore_errors=True)
        else:
            payload = staging / "payload"
            clean_dir(payload)
            if use_prepare:
                run_prepare_payload(script, root, payload, version, game_exe)
            else:
                if not script.is_file():
                    print(f"[payload] {script} not found; using built-in payload assembly")
                assemble_payload_fallback(root, payload, version)
                if game_exe:
                    write_payload_config(root, payload, game_exe)
            validate_payload(payload)

    # ---- 2. license page
    license_file = write_license_file(root, staging, version)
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

    # ---- 5. manifest / notes / fingerprints / checksums
    manifest = write_manifest(payload, dist, version, numeric, root)
    notes = write_release_notes(dist, version, numeric, root, setup, portable, manifest, payload)
    fingerprints = write_fingerprints(dist, version, numeric, setup, portable, manifest, notes, payload)
    sums = write_checksums(dist, [p for p in (setup, portable, manifest, notes, fingerprints) if p is not None])

    print("")
    print("[done] artifacts:")
    for p in [setup, portable, manifest, notes, fingerprints, sums]:
        if p is not None and p.is_file():
            print(f"  {p}  ({human_size(p.stat().st_size)}, sha256 {sha256_file(p)})")
    return 0


if __name__ == "__main__":
    sys.exit(main())

#!/usr/bin/env python3
"""Assemble a self-contained iris runtime payload (stdlib only).

Output layout (runtime base = install folder, e.g.
%USERPROFILE%\\Documents\\Overwatch\\iris, or any --out folder):

    iris.exe
    payload-manifest.json            installer metadata (safe to delete from runtime)
    config.json                      with --write-config and/or --game-exe
    openwatch\\
        openwatch.exe
        openwatch.dll
        LICENSE, NOTICE, CREDITS.md, LICENSES\\...
        data\\*.json, data\\*.csv, data\\bnet_descriptors.pb (if present)
    overlay\\
        ow2_overlay.dll              bundled replay editor overlay (required)
        NOTICE.txt                   third-party notices for the overlay (if present)

OpenWatch discovers its repository root by walking upward from its working
directory and from its own executable folder looking for data\\schemas_174.json,
so the installed openwatch\\ folder is self-sufficient. Writable OpenWatch state
(local\\cache, local\\collision, profiles, logs, addons) is never bundled: pass
OPENWATCH_CONFIG_DIR=<base>\\state and let the first run create/rebuild it from
the user's game install.

Nothing from the source repo (src\\, tools\\, build\\, docs\\, vendor sources,
state\\, logs, Python scripts, Go files) is copied.

payload-manifest.json is deterministic: entries are sorted by relative path
and no timestamp is embedded, so identical inputs produce identical bytes.
"""

from __future__ import annotations

import argparse
import hashlib
import json
import os
import shutil
import subprocess
import sys
import tempfile
from pathlib import Path

SCHEMA_VERSION = 1
MANIFEST_NAME = "payload-manifest.json"

DATA_ALLOWED_SUFFIXES = {".json", ".csv", ".pb"}
FORBIDDEN_SUFFIXES = {
    ".go", ".py", ".pyc", ".c", ".cc", ".cpp", ".h", ".hpp", ".obj", ".lib",
    ".exp", ".pdb", ".log", ".prp", ".md",
}
FORBIDDEN_DIR_NAMES = {
    "state", "logs", "src", "vendor", "tools", "profiles", "local", "addons",
    "build", "docs", "tests", "testdata",
}
# Only the bundled replay editor overlay and its notice may sit under overlay\\.
OVERLAY_ALLOWED_FILES = {
    "ow2_overlay.dll", "NOTICE.txt",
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

DEFAULT_CONFIG = {
    # Empty means auto-detect under C:\Overwatch\_retail_ (mygame.exe / Overwatch.exe);
    # --game-exe records an explicit absolute path.
    "game_path": "",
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
    "live_harvest_timeout_s": 0,
    "overlay_enabled": True,
    "overlay_dll": "overlay\\ow2_overlay.dll",
    "overlay_wait_ms": 60000,
}


class PayloadError(Exception):
    pass


def sha256_file(path: Path) -> str:
    h = hashlib.sha256()
    with path.open("rb") as f:
        for chunk in iter(lambda: f.read(1024 * 1024), b""):
            h.update(chunk)
    return h.hexdigest()


def copy_file(src: Path, dst: Path, expected_min: int = 1) -> None:
    if not src.is_file():
        raise PayloadError(f"required source file missing: {src}")
    if src.stat().st_size < expected_min:
        raise PayloadError(f"source file is empty/too small ({src.stat().st_size} bytes): {src}")
    dst.parent.mkdir(parents=True, exist_ok=True)
    shutil.copy2(src, dst)
    if dst.stat().st_size != src.stat().st_size:
        raise PayloadError(f"copy size mismatch: {dst}")


def prepare_out_dir(out: Path, force: bool) -> None:
    out = out.resolve()
    if out.parent == out:
        raise PayloadError(f"refusing to use a drive root as --out: {out}")
    if out.exists():
        if not out.is_dir():
            raise PayloadError(f"--out exists and is not a directory: {out}")
        if any(out.iterdir()):
            if not force:
                raise PayloadError(f"--out is not empty: {out} (use --force to replace its contents)")
            for child in out.iterdir():
                if child.is_symlink() or child.is_file():
                    child.unlink()
                else:
                    shutil.rmtree(child)
    out.mkdir(parents=True, exist_ok=True)


def normalize_game_exe(raw: str) -> str:
    """Validate and normalize a game executable path to an absolute path.

    The file is not required to exist at build time (the installer can be built on
    a machine without Overwatch installed). Spaces, quotes and any extension are
    accepted; only empty paths, control characters and directories are rejected.
    """
    text = (raw or "").strip()
    if len(text) >= 2 and text[0] == '"' and text[-1] == '"':
        text = text[1:-1].strip()
    if not text:
        raise PayloadError("--game-exe must not be empty")
    if any(ord(c) < 32 for c in text):
        raise PayloadError("--game-exe contains control characters")
    p = Path(text).expanduser()
    try:
        p = p.resolve(strict=False)
    except OSError:
        p = Path(os.path.abspath(str(p)))
    if p.exists() and p.is_dir():
        raise PayloadError(f"--game-exe is a directory, not an executable: {p}")
    return str(p)


def write_config(out: Path, config_base: str | None, game_exe: str | None = None) -> None:
    cfg = json.loads(json.dumps(DEFAULT_CONFIG))
    if config_base:
        base = config_base.rstrip("\\/")
        cfg["openwatch_exe"] = f"{base}\\openwatch\\openwatch.exe"
        cfg["openwatch_dir"] = f"{base}\\openwatch"
    if game_exe:
        cfg["game_path"] = game_exe
    (out / "config.json").write_text(json.dumps(cfg, indent=1) + "\n", encoding="utf-8")


def build_payload(repo: Path, out: Path, launcher_exe: Path, force: bool,
                  write_config_flag: bool, config_base: str | None,
                  game_exe: str | None = None) -> list[dict]:
    repo = repo.resolve()
    ow_src = repo / "vendor" / "openwatch"
    ow_build = ow_src / "build"
    ow_data_src = ow_src / "data"

    for p in (ow_build / "openwatch.exe", ow_build / "openwatch.dll",
              ow_data_src / "schemas_174.json", ow_src / "LICENSE", ow_src / "NOTICE",
              ow_src / "CREDITS.md"):
        if not p.is_file():
            raise PayloadError(f"required source file missing: {p}")
    overlay_src = repo / "overlay" / "ow2_overlay.dll"
    if not overlay_src.is_file():
        raise PayloadError(
            f"required bundled overlay missing: {overlay_src} "
            "(copy ow2_overlay.dll into <repo>\\overlay\\ow2_overlay.dll)"
        )
    if not launcher_exe.is_file():
        raise PayloadError(f"launcher executable missing: {launcher_exe} (pass --launcher-exe)")

    prepare_out_dir(out, force)
    out = out.resolve()
    ow_out = out / "openwatch"

    # 1. Launcher
    copy_file(launcher_exe, out / "iris.exe")

    # 2. OpenWatch binaries at the root of openwatch\ (not build\, so the
    #    installed folder is directly the OpenWatch root).
    copy_file(ow_build / "openwatch.exe", ow_out / "openwatch.exe")
    copy_file(ow_build / "openwatch.dll", ow_out / "openwatch.dll")

    # 3. Read-only data assets (JSON/CSV/PB only; never the .go embed sources).
    data_files = sorted(
        p for p in ow_data_src.iterdir()
        if p.is_file() and p.suffix.lower() in DATA_ALLOWED_SUFFIXES
    )
    if not any(p.name == "schemas_174.json" for p in data_files):
        raise PayloadError("schemas_174.json missing from openwatch data folder")
    for src in data_files:
        copy_file(src, ow_out / "data" / src.name)

    # 4. Licensing/notice files (required by the OpenWatch Snapshot License).
    copy_file(ow_src / "LICENSE", ow_out / "LICENSE")
    copy_file(ow_src / "NOTICE", ow_out / "NOTICE")
    copy_file(ow_src / "CREDITS.md", ow_out / "CREDITS.md")
    lic_src = ow_src / "LICENSES"
    if not lic_src.is_dir():
        raise PayloadError(f"LICENSES folder missing: {lic_src}")
    lic_files = sorted(p for p in lic_src.rglob("*") if p.is_file())
    if not lic_files:
        raise PayloadError(f"LICENSES folder has no files: {lic_src}")
    for req_lic in REQUIRED_OPENWATCH_LICENSES:
        if not (lic_src / req_lic).is_file():
            raise PayloadError(f"required OpenWatch license file missing: {lic_src / req_lic}")
    for src in lic_files:
        rel = src.relative_to(lic_src)
        copy_file(src, ow_out / "LICENSES" / rel)

    # 5. Bundled replay editor overlay (required) + its third-party notice.
    overlay_out = out / "overlay"
    copy_file(overlay_src, overlay_out / "ow2_overlay.dll", expected_min=1024 * 1024)
    for extra_name in ("NOTICE.txt", "msvcp140.dll", "vcruntime140.dll", "vcruntime140_1.dll"):
        extra_src = repo / "overlay" / extra_name
        if not extra_src.is_file():
            raise PayloadError(f"required overlay file missing: {extra_src}")
        copy_file(extra_src, overlay_out / extra_name,
                  expected_min=1024 if extra_name.lower().endswith(".dll") else 1)

    # 6. Optional config template (also written when --game-exe records a path).
    if write_config_flag or game_exe:
        write_config(out, config_base, game_exe)

    return verify_and_manifest(out)


def verify_and_manifest(out: Path) -> list[dict]:
    required = [
        "iris.exe",
        "openwatch/openwatch.exe",
        "openwatch/openwatch.dll",
        "openwatch/LICENSE",
        "openwatch/NOTICE",
        "openwatch/CREDITS.md",
    ] + [f"openwatch/data/{name}" for name in REQUIRED_OPENWATCH_DATA] \
      + [f"overlay/{name}" for name in REQUIRED_OVERLAY_FILES]
    for rel in required:
        p = out / rel
        if not p.is_file() or p.stat().st_size == 0:
            raise PayloadError(f"verification failed: missing/empty {rel}")
    lic_dir = out / "openwatch" / "LICENSES"
    if not any(lic_dir.glob("*")):
        raise PayloadError("verification failed: openwatch/LICENSES has no files")
    for req_lic in REQUIRED_OPENWATCH_LICENSES:
        lp = lic_dir / req_lic
        if not lp.is_file() or lp.stat().st_size == 0:
            raise PayloadError(f"verification failed: missing/empty openwatch/LICENSES/{req_lic}")

    entries: list[dict] = []
    problems: list[str] = []
    # Explicitly allowed documentation files that would otherwise match FORBIDDEN_SUFFIXES.
    allowed_docs = {"openwatch/CREDITS.md"}
    all_paths = [p for p in out.rglob("*") if p.is_file() or p.is_symlink()]
    for p in sorted(all_paths, key=lambda q: q.relative_to(out).as_posix()):
        rel = p.relative_to(out).as_posix()
        if rel == MANIFEST_NAME:
            continue
        if p.is_symlink():
            problems.append(f"unexpected symlink: {rel}")
            continue
        parts = set(p.relative_to(out).parts[:-1])
        bad_dirs = parts & FORBIDDEN_DIR_NAMES
        if bad_dirs:
            problems.append(f"forbidden directory in payload: {rel} ({sorted(bad_dirs)})")
        if p.suffix.lower() in FORBIDDEN_SUFFIXES and rel not in allowed_docs:
            problems.append(f"forbidden file type in payload: {rel}")
        if rel.startswith("openwatch/data/") and p.suffix.lower() not in DATA_ALLOWED_SUFFIXES:
            problems.append(f"unexpected file in openwatch/data: {rel}")
        if rel.startswith("overlay/"):
            if len(p.relative_to(out).parts) != 2 or p.name not in OVERLAY_ALLOWED_FILES:
                problems.append(f"unexpected file in overlay: {rel}")
        entries.append({
            "path": rel,
            "size": p.stat().st_size,
            "sha256": sha256_file(p),
        })
    if problems:
        raise PayloadError("verification failed:\n  " + "\n  ".join(problems))

    # Deterministic: no generation timestamp, entries sorted by relative path.
    manifest = {
        "schema": SCHEMA_VERSION,
        "tool": "iris",
        "note": "Installer metadata; safe to delete from the runtime folder.",
        "total_files": len(entries),
        "total_bytes": sum(e["size"] for e in entries),
        "files": entries,
    }
    (out / MANIFEST_NAME).write_text(json.dumps(manifest, indent=1) + "\n",
                                     encoding="utf-8", newline="\n")
    return entries


def self_test(out: Path) -> None:
    """Smoke-test the bundled OpenWatch executable without starting a server.

    `version` checks the binary; `addons` exercises paths.FindRoot() (root
    discovery from cwd/exe) and exits without binding ports. State goes to a
    throwaway OPENWATCH_CONFIG_DIR.
    """
    ow_exe = out / "openwatch" / "openwatch.exe"
    with tempfile.TemporaryDirectory(prefix="ct_payload_selftest_") as state:
        env = dict(os.environ)
        env["OPENWATCH_CONFIG_DIR"] = state
        for args, expect in ((["version"], "openwatch "), (["addons"], "")):
            try:
                r = subprocess.run(
                    [str(ow_exe), *args],
                    cwd=str(out / "openwatch"),
                    env=env,
                    capture_output=True,
                    text=True,
                    timeout=30,
                )
            except (OSError, subprocess.TimeoutExpired) as exc:
                raise PayloadError(f"self-test `openwatch {' '.join(args)}` failed to run: {exc}")
            combined = (r.stdout or "") + (r.stderr or "")
            if r.returncode != 0:
                raise PayloadError(
                    f"self-test `openwatch {' '.join(args)}` exited {r.returncode}: {combined.strip()}"
                )
            if expect and expect not in combined:
                raise PayloadError(
                    f"self-test `openwatch {' '.join(args)}` unexpected output: {combined.strip()}"
                )


def main(argv: list[str] | None = None) -> int:
    ap = argparse.ArgumentParser(description="Assemble the self-contained iris runtime payload.")
    ap.add_argument("--repo", default=str(Path(__file__).resolve().parents[2]),
                    help="repository root (default: the repository containing this script)")
    ap.add_argument("--out", required=True, help="output payload folder (becomes the runtime base)")
    ap.add_argument("--launcher-exe", default=None,
                    help="iris.exe to bundle (default: <repo>\\bin\\iris.exe)")
    ap.add_argument("--force", action="store_true", help="replace existing contents of --out")
    ap.add_argument("--write-config", action="store_true",
                    help="also write config.json (game_path empty = auto-detect; relative openwatch "
                         "paths unless --config-base is given)")
    ap.add_argument("--config-base", default=None,
                    help="with --write-config: installed runtime base path used for absolute openwatch paths")
    ap.add_argument("--game-exe", default=None, metavar="PATH",
                    help="record an absolute game executable path (e.g. Overwatch.exe or mygame.exe) as "
                         "game_path in payload config.json (implies writing config.json; overrides the "
                         "default empty auto-detect game_path)")
    ap.add_argument("--no-self-test", action="store_true",
                    help="skip running `openwatch.exe version` / `addons` from the payload")
    args = ap.parse_args(argv)

    repo = Path(args.repo)
    out = Path(args.out)
    launcher_exe = Path(args.launcher_exe) if args.launcher_exe else repo / "bin" / "iris.exe"

    try:
        game_exe = normalize_game_exe(args.game_exe) if args.game_exe is not None else None
        entries = build_payload(repo, out, launcher_exe, args.force,
                                args.write_config, args.config_base, game_exe)
        if not args.no_self_test:
            self_test(out.resolve())
    except PayloadError as exc:
        print(f"prepare_payload: error: {exc}", file=sys.stderr)
        return 1

    total = sum(e["size"] for e in entries)
    print(f"payload: {out.resolve()}")
    print(f"files:   {len(entries)}  (+ {MANIFEST_NAME})")
    print(f"bytes:   {total} ({total / (1024 * 1024):.2f} MiB)")
    top: dict[str, list[int]] = {}
    for e in entries:
        key = e["path"].split("/", 1)[0] if "/" in e["path"] else "(root) " + e["path"]
        if e["path"].startswith("openwatch/data/"):
            key = "openwatch/data"
        elif e["path"].startswith("openwatch/LICENSES/"):
            key = "openwatch/LICENSES"
        elif e["path"].startswith("openwatch/") and "/" not in e["path"][len("openwatch/"):]:
            key = "openwatch/(bin+license)"
        elif e["path"].startswith("overlay/"):
            key = "overlay"
        slot = top.setdefault(key, [0, 0])
        slot[0] += 1
        slot[1] += e["size"]
    for key in sorted(top):
        n, b = top[key]
        print(f"  {key:<28} {n:>3} files  {b / (1024 * 1024):7.2f} MiB")
    if args.write_config or game_exe:
        if args.config_base:
            where = f"absolute openwatch paths rooted at {args.config_base}"
        else:
            where = "relative openwatch paths (launcher must resolve them against the runtime base)"
        print(f"config:  {out.resolve() / 'config.json'} ({where})")
        if game_exe:
            print(f"game:    {game_exe}")
    else:
        print("config:  not written (launcher creates/auto-detects <base>\\openwatch\\openwatch.exe)")
    if not args.no_self_test:
        print("selftest: openwatch.exe version + addons (root discovery) OK")
    return 0


if __name__ == "__main__":
    raise SystemExit(main())

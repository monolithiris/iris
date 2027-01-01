#!/usr/bin/env python3
"""CI smoke check for the launcher binary using an isolated temporary home.

Runs `--help`, `--status` and `--print-play-command` with IRIS_HOME and
IRIS_HOME pointing at a temporary directory, so no user runtime state or
installed app is touched. Exits non-zero on any failure.

Usage:
    python src/release/smoke_check.py --launcher bin/iris.exe [--version 1.4.1]
"""
from __future__ import annotations

import argparse
import json
import os
import shutil
import subprocess
import sys
import tempfile
from pathlib import Path


def run_launcher(exe: Path, args: list[str], env: dict, timeout: int) -> subprocess.CompletedProcess:
    return subprocess.run([str(exe), *args], capture_output=True, text=True,
                          encoding="utf-8", errors="replace", timeout=timeout, env=env)


def parse_json_output(text: str, what: str) -> dict:
    raw = (text or "").strip()
    try:
        obj = json.loads(raw)
    except ValueError:
        start = raw.find("{")
        end = raw.rfind("}")
        if start < 0 or end <= start:
            raise SystemExit(f"smoke_check: {what} did not print JSON: {raw[:300]!r}")
        try:
            obj = json.loads(raw[start:end + 1])
        except ValueError as exc:
            raise SystemExit(f"smoke_check: {what} printed invalid JSON: {exc}")
    if not isinstance(obj, dict):
        raise SystemExit(f"smoke_check: {what} JSON is not an object")
    return obj


def norm(path: str) -> str:
    try:
        return os.path.normcase(os.path.abspath(path))
    except OSError:
        return os.path.normcase(path)


def main(argv: list[str] | None = None) -> int:
    ap = argparse.ArgumentParser(description="Smoke-test a launcher binary with an isolated temp home.")
    ap.add_argument("--launcher", required=True, help="Path to the launcher executable")
    ap.add_argument("--version", default=None, help="Expected launcher version reported by --status")
    ap.add_argument("--home", default=None, help="Use this isolated home directory instead of a temp dir")
    ap.add_argument("--keep-home", action="store_true", help="Do not delete a temporary home afterwards")
    ap.add_argument("--expect-openwatch-present", action="store_true",
                    help="Fail unless --status reports openwatch_present=true")
    ap.add_argument("--timeout", type=int, default=60)
    ap.add_argument("--json", action="store_true")
    args = ap.parse_args(argv)

    exe = Path(args.launcher).resolve()
    if not exe.is_file():
        raise SystemExit(f"smoke_check: launcher not found: {exe}")

    temp_home = None
    if args.home:
        home = Path(args.home).resolve()
        home.mkdir(parents=True, exist_ok=True)
    else:
        temp_home = Path(tempfile.mkdtemp(prefix="ct_smoke_home_"))
        home = temp_home

    env = dict(os.environ)
    env["IRIS_HOME"] = str(home)
    env["IRIS_HOME"] = str(home)
    result: dict = {"launcher": str(exe), "home": str(home)}
    try:
        # 1. --help
        r = run_launcher(exe, ["--help"], env, args.timeout)
        if r.returncode != 0:
            raise SystemExit(f"smoke_check: --help exited {r.returncode}: {(r.stdout + r.stderr)[:400]}")
        help_text = (r.stdout or "") + (r.stderr or "")
        for flag in ("--status", "--print-play-command", "--selftest", "--set-game"):
            if flag not in help_text:
                raise SystemExit(f"smoke_check: --help does not mention {flag}")
        result["help"] = "ok"

        # 2. --status (creates config only under the temp home)
        r = run_launcher(exe, ["--status"], env, args.timeout)
        if r.returncode != 0:
            raise SystemExit(f"smoke_check: --status exited {r.returncode}: {(r.stdout + r.stderr)[:400]}")
        status = parse_json_output(r.stdout, "--status")
        base_dir = status.get("base_dir")
        if not isinstance(base_dir, str) or norm(base_dir) != norm(str(home)):
            raise SystemExit(f"smoke_check: --status base_dir {base_dir!r} is not the temp home {str(home)!r}")
        if args.version and str(status.get("version")) != args.version:
            raise SystemExit(f"smoke_check: --status version {status.get('version')!r} != expected {args.version!r}")
        if args.expect_openwatch_present and not status.get("openwatch_present"):
            raise SystemExit("smoke_check: --status reports openwatch_present=false")
        result["status"] = {
            "version": status.get("version"),
            "base_dir": base_dir,
            "openwatch_present": status.get("openwatch_present"),
            "game_path": status.get("game_path"),
        }

        # 3. --print-play-command
        r = run_launcher(exe, ["--print-play-command"], env, args.timeout)
        if r.returncode != 0:
            raise SystemExit(f"smoke_check: --print-play-command exited {r.returncode}: "
                             f"{(r.stdout + r.stderr)[:400]}")
        play = parse_json_output(r.stdout, "--print-play-command")
        if not isinstance(play.get("base_dir"), str) or norm(play["base_dir"]) != norm(str(home)):
            raise SystemExit(f"smoke_check: --print-play-command base_dir {play.get('base_dir')!r} "
                             f"is not the temp home")
        state_dir = play.get("state_dir")
        if not isinstance(state_dir, str) or not norm(state_dir).startswith(norm(str(home))):
            raise SystemExit(f"smoke_check: --print-play-command state_dir {state_dir!r} is outside temp home")
        env_val = str(play.get("env", ""))
        if "OPENWATCH_CONFIG_DIR=" not in env_val or norm(str(home)) not in norm(env_val):
            raise SystemExit(f"smoke_check: --print-play-command env is not isolated: {env_val!r}")
        cmd = str(play.get("play_command", ""))
        if "openwatch" not in cmd.lower() or " play " not in cmd.lower():
            raise SystemExit(f"smoke_check: unexpected play_command: {cmd!r}")
        result["print_play_command"] = {
            "state_dir": state_dir,
            "export_dir": play.get("export_dir") or (play.get("config") or {}).get("export_dir"),
        }
        result["ok"] = True
    finally:
        if temp_home is not None and not args.keep_home:
            shutil.rmtree(temp_home, ignore_errors=True)

    if args.json:
        print(json.dumps(result, indent=2))
    else:
        print(f"smoke_check OK: {exe.name} v{result['status']['version']} "
              f"(isolated home, openwatch_present={result['status']['openwatch_present']})")
    return 0


if __name__ == "__main__":
    sys.exit(main())

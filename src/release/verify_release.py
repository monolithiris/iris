#!/usr/bin/env python3
"""Pre/post-upload release verification for iris/iris.

Verifies a local release dist folder and/or a published GitHub release against
SHA256SUMS.txt, payload-manifest.json, fingerprints.json, RELEASE_NOTES.md and
the portable zip contents. Read-only: never modifies the local dist or remote
release (remote verification downloads into a temporary directory).

Usage:
    python src/release/verify_release.py --dist release/dist --version 1.4.1
    python src/release/verify_release.py --tag v1.4.1 --repo owner/name \\
        --version 1.4.1 --compare-dist release/dist

Exit codes: 0 verification passed; 1 verification failed or remote unavailable.
"""
from __future__ import annotations

import argparse
import hashlib
import json
import re
import shutil
import subprocess
import sys
import tempfile
import zipfile
from pathlib import Path

BRAND = "iris"
SUMS_NAME = "SHA256SUMS.txt"
MANIFEST_NAME = "payload-manifest.json"
NOTES_NAME = "RELEASE_NOTES.md"
FINGERPRINTS_NAME = "fingerprints.json"
FORBIDDEN_NOTE_PATTERNS = (
    "96/104",
    "user's live",
    "final dev run",
    "while the user",
)
REQUIRED_PAYLOAD = (
    "{brand}.exe",
    "openwatch/openwatch.exe",
    "openwatch/openwatch.dll",
    "openwatch/LICENSE",
    "openwatch/NOTICE",
    "openwatch/CREDITS.md",
    "openwatch/data/schemas_174.json",
    "overlay/ow2_overlay.dll",
    "overlay/NOTICE.txt",
    "overlay/msvcp140.dll",
    "overlay/vcruntime140.dll",
    "overlay/vcruntime140_1.dll",
)
ALLOWED_ROOT = {"{brand}.exe", MANIFEST_NAME, "config.json", "openwatch", "overlay"}
ALLOWED_OVERLAY = {
    "ow2_overlay.dll", "notice.txt",
    "msvcp140.dll", "vcruntime140.dll", "vcruntime140_1.dll",
}


class VerifyError(Exception):
    pass


def sha256_bytes(data: bytes) -> str:
    return hashlib.sha256(data).hexdigest()


def sha256_file(path: Path) -> str:
    h = hashlib.sha256()
    with path.open("rb") as f:
        for chunk in iter(lambda: f.read(1024 * 1024), b""):
            h.update(chunk)
    return h.hexdigest()


def detect_brand(dist: Path, version: str) -> str:
    """Detect the product brand used by a dist folder (public iris vs private iris)."""
    if dist.is_dir():
        for p in dist.iterdir():
            m = re.match(r"^(.+)-Setup-" + re.escape(version) + r"\.exe$", p.name, re.I)
            if m:
                return m.group(1)
        mf = dist / MANIFEST_NAME
        if mf.is_file():
            try:
                name = json.loads(mf.read_text(encoding="utf-8")).get("name")
                if isinstance(name, str) and name:
                    return name
            except (OSError, ValueError):
                pass
    return BRAND


def expected_assets(version: str, brand: str = BRAND) -> list[str]:
    return [
        f"{brand}-Setup-{version}.exe",
        f"{brand}-Portable-{version}.zip",
        MANIFEST_NAME,
        NOTES_NAME,
        FINGERPRINTS_NAME,
        SUMS_NAME,
    ]


def parse_sums(path: Path) -> dict[str, str]:
    result: dict[str, str] = {}
    for lineno, raw in enumerate(path.read_text(encoding="utf-8").splitlines(), 1):
        if not raw.strip():
            continue
        m = re.match(r"^([0-9a-fA-F]{64})  (.+)$", raw)
        if not m:
            raise VerifyError(f"{path.name}:{lineno}: malformed checksum line: {raw!r}")
        digest, name = m.group(1).lower(), m.group(2)
        if "/" in name or "\\" in name or name in (".", ".."):
            raise VerifyError(f"{path.name}:{lineno}: unsafe asset name {name!r}")
        if name in result:
            raise VerifyError(f"{path.name}:{lineno}: duplicate entry for {name}")
        result[name] = digest
    return result


def require(cond: bool, msg: str, errors: list[str]) -> None:
    if not cond:
        errors.append(msg)


def verify_dist(dist: Path, version: str, strict_extra: bool = True,
                brand: str | None = None) -> list[str]:
    errors: list[str] = []
    dist = dist.resolve()
    if not dist.is_dir():
        return [f"dist directory not found: {dist}"]
    brand = brand or detect_brand(dist, version)
    expected = expected_assets(version, brand)
    present = sorted(p.name for p in dist.iterdir() if p.is_file())
    for name in expected:
        require((dist / name).is_file(), f"missing release asset: {name}", errors)
    extras = sorted(set(present) - set(expected))
    if strict_extra and extras:
        errors.append(f"unexpected/stale files in dist: {', '.join(extras)}")

    # ---- SHA256SUMS.txt
    sums_path = dist / SUMS_NAME
    if sums_path.is_file():
        try:
            sums = parse_sums(sums_path)
        except VerifyError as exc:
            errors.append(str(exc))
            sums = {}
        want_listed = set(expected) - {SUMS_NAME}
        require(set(sums) == want_listed,
                f"{SUMS_NAME}: entry set mismatch (missing={sorted(want_listed - set(sums))}, "
                f"extra={sorted(set(sums) - want_listed)})", errors)
        for name, digest in sorted(sums.items()):
            p = dist / name
            if p.is_file():
                actual = sha256_file(p)
                require(actual == digest,
                        f"{SUMS_NAME}: {name} hash mismatch (listed {digest}, actual {actual})", errors)

    # ---- payload-manifest.json + portable zip consistency
    manifest_path = dist / MANIFEST_NAME
    portable_path = dist / f"{brand}-Portable-{version}.zip"
    manifest = None
    if manifest_path.is_file():
        try:
            manifest = json.loads(manifest_path.read_text(encoding="utf-8"))
        except (OSError, ValueError) as exc:
            errors.append(f"{MANIFEST_NAME}: invalid JSON: {exc}")
    if isinstance(manifest, dict):
        require(manifest.get("version") == version,
                f"{MANIFEST_NAME}: version {manifest.get('version')!r} != {version!r}", errors)
        files = manifest.get("files")
        if not isinstance(files, list):
            errors.append(f"{MANIFEST_NAME}: missing files list")
            files = []
        entry_map: dict[str, dict] = {}
        for e in files:
            if not isinstance(e, dict) or not isinstance(e.get("path"), str):
                errors.append(f"{MANIFEST_NAME}: malformed entry {e!r}")
                continue
            path = e["path"]
            if path.startswith("/") or ".." in Path(path).parts or "\\" in path:
                errors.append(f"{MANIFEST_NAME}: unsafe path {path!r}")
            if path in entry_map:
                errors.append(f"{MANIFEST_NAME}: duplicate entry {path!r}")
            entry_map[path] = e
        require(manifest.get("file_count") == len(files),
                f"{MANIFEST_NAME}: file_count {manifest.get('file_count')} != {len(files)}", errors)
        total = sum(int(e.get("size", 0)) for e in files if isinstance(e, dict))
        require(manifest.get("total_bytes") == total,
                f"{MANIFEST_NAME}: total_bytes {manifest.get('total_bytes')} != {total}", errors)
        required_payload = [x.replace("{brand}", brand) for x in REQUIRED_PAYLOAD]
        for path in required_payload:
            require(path in entry_map, f"{MANIFEST_NAME}: missing required payload file {path}", errors)
        allowed_root = {x.replace("{brand}", brand.lower()) for x in ALLOWED_ROOT}
        roots = {p.split("/", 1)[0].lower() for p in entry_map}
        bad_roots = sorted(roots - allowed_root)
        require(not bad_roots, f"{MANIFEST_NAME}: unexpected payload root entries: {bad_roots}", errors)
        for p in entry_map:
            if p.startswith("overlay/"):
                parts = p.split("/")
                require(len(parts) == 2 and parts[1].lower() in ALLOWED_OVERLAY,
                        f"{MANIFEST_NAME}: unexpected overlay file {p}", errors)
        nested_entry = entry_map.get(MANIFEST_NAME)
        require(nested_entry is not None, f"{MANIFEST_NAME}: nested manifest entry missing", errors)

        if portable_path.is_file():
            try:
                with zipfile.ZipFile(portable_path, "r") as zf:
                    names = zf.namelist()
                    if len(names) != len(set(names)):
                        errors.append("portable zip: duplicate entry names")
                    zip_set = set(names)
                    require(zip_set == set(entry_map),
                            "portable zip: entries differ from manifest "
                            f"(missing={sorted(set(entry_map) - zip_set)}, "
                            f"extra={sorted(zip_set - set(entry_map))})", errors)
                    for name in sorted(set(names) & set(entry_map)):
                        data = zf.read(name)
                        e = entry_map[name]
                        if len(data) != int(e.get("size", -1)):
                            errors.append(f"portable zip: size mismatch for {name}")
                        if sha256_bytes(data) != e.get("sha256"):
                            errors.append(f"portable zip: sha256 mismatch for {name}")
                    if MANIFEST_NAME in zip_set:
                        nested_bytes = zf.read(MANIFEST_NAME)
                        if nested_entry:
                            if len(nested_bytes) != int(nested_entry.get("size", -1)) or \
                                    sha256_bytes(nested_bytes) != nested_entry.get("sha256"):
                                errors.append("portable zip: nested payload-manifest.json does not match manifest entry")
                        try:
                            nested = json.loads(nested_bytes.decode("utf-8"))
                        except ValueError as exc:
                            errors.append(f"portable zip: nested manifest invalid JSON: {exc}")
                            nested = None
                        if isinstance(nested, dict):
                            nfiles = nested.get("files") or []
                            npaths = [e.get("path") for e in nfiles if isinstance(e, dict)]
                            require(nested.get("total_files") == len(nfiles),
                                    "nested manifest: total_files mismatch", errors)
                            require(sum(int(e.get("size", 0)) for e in nfiles) == nested.get("total_bytes"),
                                    "nested manifest: total_bytes mismatch", errors)
                            require("generated_utc" not in nested,
                                    "nested manifest: embeds non-deterministic generated_utc", errors)
                            require(npaths == sorted(npaths),
                                    "nested manifest: files are not sorted by path", errors)
                            require(set(npaths) == zip_set - {MANIFEST_NAME},
                                    "nested manifest: entry set differs from portable zip", errors)
                            for e in nfiles:
                                if not isinstance(e, dict):
                                    continue
                                p = e.get("path")
                                if p in entry_map:
                                    require(e.get("size") == entry_map[p].get("size") and
                                            e.get("sha256") == entry_map[p].get("sha256"),
                                            f"nested manifest: entry {p} differs from dist manifest", errors)
            except zipfile.BadZipFile as exc:
                errors.append(f"portable zip is invalid: {exc}")

    # ---- RELEASE_NOTES.md
    notes_path = dist / NOTES_NAME
    if notes_path.is_file():
        notes_text = notes_path.read_text(encoding="utf-8", errors="replace")
        require(notes_text.startswith(f"# {brand} v{version}"),
                f"{NOTES_NAME}: does not start with '# {brand} v{version}'", errors)
        for bad in FORBIDDEN_NOTE_PATTERNS:
            require(bad.casefold() not in notes_text.casefold(),
                    f"{NOTES_NAME}: contains internal development narrative {bad!r}", errors)
        m = re.search(r"## Checksums\s*\n+```\s*\n(.*?)```", notes_text, re.S)
        if not m:
            errors.append(f"{NOTES_NAME}: missing Checksums block")
        else:
            listed: dict[str, str] = {}
            for raw in m.group(1).splitlines():
                if not raw.strip():
                    continue
                mm = re.match(r"^([0-9a-fA-F]{64})  (.+)$", raw.strip())
                if not mm:
                    errors.append(f"{NOTES_NAME}: malformed checksum line {raw!r}")
                    continue
                listed[mm.group(2)] = mm.group(1).lower()
            for name, digest in listed.items():
                p = dist / name
                if not p.is_file():
                    errors.append(f"{NOTES_NAME}: lists missing file {name}")
                elif sha256_file(p) != digest:
                    errors.append(f"{NOTES_NAME}: checksum mismatch for {name}")
            for name in expected:
                if name in (NOTES_NAME, FINGERPRINTS_NAME, SUMS_NAME):
                    continue
                if (dist / name).is_file():
                    require(name in listed, f"{NOTES_NAME}: checksum block missing {name}", errors)
        require("fingerprints.json" in notes_text and "RELEASE_NOTES.md" in notes_text,
                f"{NOTES_NAME}: must mention fingerprints.json and RELEASE_NOTES.md", errors)

    # ---- fingerprints.json
    fp_path = dist / FINGERPRINTS_NAME
    if fp_path.is_file():
        try:
            fp = json.loads(fp_path.read_text(encoding="utf-8"))
        except (OSError, ValueError) as exc:
            errors.append(f"{FINGERPRINTS_NAME}: invalid JSON: {exc}")
            fp = None
        if isinstance(fp, dict):
            require(fp.get("version") == version,
                    f"{FINGERPRINTS_NAME}: version mismatch", errors)
            artifacts = fp.get("artifacts") if isinstance(fp.get("artifacts"), dict) else {}
            art_by_name = {v.get("name"): v for v in artifacts.values() if isinstance(v, dict)}
            for key in ("payload-manifest.json", "RELEASE_NOTES.md"):
                require(key in art_by_name,
                        f"{FINGERPRINTS_NAME}: missing artifact {key}", errors)
            for p in (manifest_path, notes_path):
                if p.is_file():
                    rec = art_by_name.get(p.name)
                    if rec:
                        require(rec.get("size") == p.stat().st_size and
                                rec.get("sha256") == sha256_file(p),
                                f"{FINGERPRINTS_NAME}: fingerprint mismatch for {p.name}", errors)
            for p in (dist / f"{brand}-Setup-{version}.exe", portable_path):
                if p.is_file():
                    rec = art_by_name.get(p.name)
                    require(rec is not None, f"{FINGERPRINTS_NAME}: missing artifact {p.name}", errors)
                    if rec:
                        require(rec.get("size") == p.stat().st_size and
                                rec.get("sha256") == sha256_file(p),
                                f"{FINGERPRINTS_NAME}: fingerprint mismatch for {p.name}", errors)
            payload_fp = fp.get("payload") if isinstance(fp.get("payload"), dict) else {}
            if isinstance(manifest, dict):
                entries = {e.get("path"): e for e in manifest.get("files", []) if isinstance(e, dict)}
                if manifest_path.is_file():
                    mp = payload_fp.get("manifest") if isinstance(payload_fp.get("manifest"), dict) else {}
                    require(mp.get("size") == manifest_path.stat().st_size and
                            mp.get("sha256") == sha256_file(manifest_path),
                            f"{FINGERPRINTS_NAME}: payload manifest fingerprint mismatch", errors)
                    require(mp.get("file_count") == manifest.get("file_count") and
                            mp.get("total_bytes") == manifest.get("total_bytes"),
                            f"{FINGERPRINTS_NAME}: payload manifest totals mismatch", errors)
                launcher = entries.get(f"{BRAND}.exe")
                if launcher and isinstance(payload_fp.get("launcher"), dict):
                    require(payload_fp["launcher"].get("size") == launcher.get("size") and
                            payload_fp["launcher"].get("sha256") == launcher.get("sha256"),
                            f"{FINGERPRINTS_NAME}: launcher fingerprint mismatch", errors)
                overlay = entries.get("overlay/ow2_overlay.dll")
                if overlay and isinstance(payload_fp.get("overlay"), dict):
                    require(payload_fp["overlay"].get("size") == overlay.get("size") and
                            payload_fp["overlay"].get("sha256") == overlay.get("sha256"),
                            f"{FINGERPRINTS_NAME}: overlay fingerprint mismatch", errors)
    return errors


def run(cmd: list[str], cwd: Path | None = None) -> subprocess.CompletedProcess:
    return subprocess.run(cmd, cwd=str(cwd) if cwd else None, capture_output=True,
                          text=True, encoding="utf-8", errors="replace")


def verify_remote(tag: str, repo: str, version: str, gh: str,
                  compare_dist: Path | None, brand: str | None = None) -> tuple[list[str], dict]:
    errors: list[str] = []
    info: dict = {"tag": tag, "repo": repo, "version": version}
    view = run([gh, "release", "view", tag, "--repo", repo,
                "--json", "tagName,isPrerelease,isDraft,isLatest,assets,url"])
    if view.returncode != 0:
        return [f"gh release view {tag} failed: {(view.stderr or view.stdout).strip()}"], info
    try:
        meta = json.loads(view.stdout)
    except ValueError as exc:
        return [f"gh release view returned invalid JSON: {exc}"], info
    info["release"] = {k: meta.get(k) for k in ("tagName", "isPrerelease", "isDraft", "isLatest", "url")}
    require(meta.get("tagName") == tag, f"remote tagName {meta.get('tagName')!r} != {tag!r}", errors)
    require(not meta.get("isDraft"), "remote release is still a draft", errors)
    require(bool(meta.get("isPrerelease")) == ("-" in version),
            f"remote prerelease={meta.get('isPrerelease')} does not match version suffix "
            f"({'-' in version})", errors)
    asset_names = sorted(a.get("name", "") for a in meta.get("assets", []))
    expected = expected_assets(version, brand or BRAND)
    require(asset_names == sorted(expected),
            f"remote asset set mismatch (missing={sorted(set(expected) - set(asset_names))}, "
            f"stale/extra={sorted(set(asset_names) - set(expected))})", errors)
    with tempfile.TemporaryDirectory(prefix="ct_verify_release_") as tmp:
        tmpdir = Path(tmp)
        dl = run([gh, "release", "download", tag, "--repo", repo, "--dir", str(tmpdir), "--clobber"])
        if dl.returncode != 0:
            errors.append(f"gh release download failed: {(dl.stderr or dl.stdout).strip()}")
            return errors, info
        errors.extend(f"remote: {e}" for e in verify_dist(tmpdir, version, brand=brand))
        if compare_dist is not None:
            for name in expected:
                local = compare_dist / name
                remote = tmpdir / name
                if not local.is_file() or not remote.is_file():
                    continue
                if sha256_file(local) != sha256_file(remote):
                    errors.append(f"local/remote drift: {name} differs "
                                  f"(local {sha256_file(local)}, remote {sha256_file(remote)})")
    return errors, info


def main(argv: list[str] | None = None) -> int:
    ap = argparse.ArgumentParser(description="Verify iris release artifacts (local dist and/or GitHub release).")
    ap.add_argument("--dist", default=None, help="Local release dist folder to verify")
    ap.add_argument("--version", required=True, help="Release version (e.g. 1.4.1)")
    ap.add_argument("--tag", default=None, help="GitHub release tag to verify (e.g. v1.4.1)")
    ap.add_argument("--repo", default=None, help="GitHub repository (owner/name) for --tag")
    ap.add_argument("--gh", default="gh", help="gh CLI executable (default: gh)")
    ap.add_argument("--compare-dist", default=None,
                    help="With --tag: compare downloaded remote assets against this local dist folder")
    ap.add_argument("--brand", default=None,
                    help="Product brand (default: auto-detect from dist; remote default iris)")
    ap.add_argument("--json", action="store_true", help="Print machine-readable result")
    args = ap.parse_args(argv)

    errors: list[str] = []
    result: dict = {"version": args.version}
    if args.dist:
        dist = Path(args.dist)
        local_errors = verify_dist(dist, args.version, brand=args.brand)
        result["dist"] = str(dist.resolve())
        result["local_errors"] = local_errors
        errors.extend(f"local: {e}" for e in local_errors)
    if args.tag:
        if not args.repo:
            ap.error("--repo is required with --tag")
        remote_errors, info = verify_remote(args.tag, args.repo, args.version, args.gh,
                                            Path(args.compare_dist) if args.compare_dist else None,
                                            args.brand)
        result["remote"] = info
        result["remote_errors"] = remote_errors
        errors.extend(remote_errors)
    if not args.dist and not args.tag:
        ap.error("pass --dist and/or --tag")

    result["ok"] = not errors
    result["errors"] = errors
    if args.json:
        print(json.dumps(result, indent=2))
    else:
        if errors:
            print("RELEASE VERIFICATION FAILED:")
            for e in errors:
                print(f"  - {e}")
        else:
            print(f"release verification OK (version {args.version}"
                  + (f", dist {args.dist}" if args.dist else "")
                  + (f", remote {args.tag}" if args.tag else "") + ")")
    return 0 if not errors else 1


if __name__ == "__main__":
    sys.exit(main())

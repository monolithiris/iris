#!/usr/bin/env bash
# Pack SemVer launcher zip: windows-gui/.
# Usage: TAG=v0.0.1 tools/pack-launcher.sh
# Needs build/OpenWatchLauncher.exe (run tools/build.py first).
# Writes dist/openwatch-launcher-${TAG}.zip and dist/SHA256SUMS.txt.
set -euo pipefail

ROOT="$(cd "$(dirname "$0")/.." && pwd)"
cd "$ROOT"

raw="${TAG:-}"
[[ -n "$raw" ]] || { echo "pack-launcher.sh: set TAG (e.g. v0.0.1)" >&2; exit 2; }
semver_re='^(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)(-[0-9A-Za-z-]+(\.[0-9A-Za-z-]+)*)?(\+[0-9A-Za-z-]+(\.[0-9A-Za-z-]+)*)?$'
ver="${raw#v}"
[[ "$ver" =~ $semver_re ]] || { echo "pack-launcher.sh: TAG must be SemVer (got $raw)" >&2; exit 2; }
TAG="v${ver}"

LAUNCHER="$ROOT/build/OpenWatchLauncher.exe"
SCHEMA="$ROOT/data/schemas_174.json"

[[ -f "$LAUNCHER" ]] || { echo "pack-launcher.sh: missing $LAUNCHER (run tools/build.py)" >&2; exit 1; }
[[ -f "$SCHEMA" ]] || { echo "pack-launcher.sh: missing $SCHEMA" >&2; exit 1; }

STAGE="$ROOT/dist/launcher-stage"
DIST="$ROOT/dist"
rm -rf "$STAGE"
mkdir -p "$DIST"

# One launcher folder: schemas under data/, other files at the folder root.
stage() {
	local name=$1
	shift
	mkdir -p "$STAGE/$name/data" "$STAGE/$name/LICENSES"
	cp -f "$SCHEMA" "$STAGE/$name/data/"
	cp -f "$ROOT/LICENSE" "$ROOT/NOTICE" "$@" "$STAGE/$name/"
	if [[ -d "$ROOT/LICENSES" ]]; then
		for f in "$ROOT/LICENSES/"*.txt; do
			cp -f "$f" "$STAGE/$name/LICENSES/"
		done
	fi
}

stage windows-gui "$LAUNCHER"
chmod +x "$STAGE/windows-gui/OpenWatchLauncher.exe"

cat >"$STAGE/README.txt" <<EOF
OpenWatch launcher pack ${TAG}
==============================

  windows-gui/   OpenWatchLauncher.exe (Windows; DLL embedded)

The folder has JOIN.txt. Requires a compatible local game client installation
and a server account (or the host's sign-up code).

License & Notice:
  Copyright (C) 2026 OpenWatch Team.
  Licensed under OpenWatch Snapshot License v1.0 (LicenseRef-OpenWatch-Snapshot-1.0;
  source-available, non-commercial; see LICENSE, NOTICE, and LICENSES/). Third-party
  components retain their original licenses as recorded in NOTICE and LICENSES/.
  Provided AS IS, WITHOUT WARRANTY OF ANY KIND. Set --source-url to the Corresponding
  Source for any public server (LICENSE Section 2). No monetization or paywalls
  (LICENSE Section 3).
  OpenWatch is an independent interoperability server project and is not affiliated with,
  endorsed by, or associated with Blizzard Entertainment, Inc. or any third-party
  game publisher or trademark holder.
EOF

cat >"$STAGE/windows-gui/JOIN.txt" <<EOF
OpenWatch Windows GUI - ${TAG}
==============================

Run OpenWatchLauncher.exe. Enter host:13726, account and password (or the
host's sign-up code), choose the compatible game client executable, then Play.

Keep this folder together. Outbound TCP 13726/13724 and UDP 13730.
Licensed under OpenWatch Snapshot License v1.0 (NO WARRANTY; see LICENSE,
NOTICE, and LICENSES/). Not affiliated with Blizzard Entertainment, Inc.
EOF

VERSIONED="openwatch-launcher-${TAG}.zip"
rm -f "$DIST/$VERSIONED" "$DIST/SHA256SUMS.txt"

python3 - "$STAGE" "$DIST/$VERSIONED" <<'PY'
import sys, zipfile
from pathlib import Path
stage, out = Path(sys.argv[1]), Path(sys.argv[2])
with zipfile.ZipFile(out, "w", compression=zipfile.ZIP_DEFLATED) as zf:
	for path in sorted(stage.rglob("*")):
		if path.is_file():
			zf.write(path, path.relative_to(stage).as_posix())
PY

(cd "$DIST" && sha256sum "$VERSIONED" >SHA256SUMS.txt)
rm -rf "$STAGE"
echo "pack-launcher.sh: wrote $DIST/$VERSIONED"
echo "pack-launcher.sh: wrote $DIST/SHA256SUMS.txt"
cat "$DIST/SHA256SUMS.txt"

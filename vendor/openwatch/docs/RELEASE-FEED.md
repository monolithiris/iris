<!--
SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0
-->

# Signed Release & Server-List Feed

`OpenWatchLauncher.exe` can poll a static HTTPS (or HTTP) folder on your own server (for example, a Linode VPS behind Nginx/Caddy, or any static host/CDN) for **both**:

1. **Launcher self-updates** (Ed25519-signed release metadata + SHA-256-verified `.zip` replacement), and
2. **Community server-list updates** (Ed25519-signed `servers` entries merged into the launcher while preserving player renames, custom servers, and hidden servers), plus
3. **Signed host migration (`feed_url`)** so you can move off your original VPS later with a single signed `latest.json` push — without ever hardcoding a server address or public key in the public repository.

## 1. Generate an Ed25519 Signing Keypair

Keep `feed.key` private and **never** commit it to git:

```bash
go run ./tools/feedgen keygen --out feed.key
```

The command prints `OW_UPDATE_KEY=<base64-ed25519-public-key>`.

## 2. Build `OpenWatchLauncher.exe` Stamped with Your Feed

The public source leaves `selfupdate.URL` and `selfupdate.Key` empty so zero operator infrastructure is hardcoded in the repository. Stamp your feed URL and public key at release build time via environment variables:

```powershell
$env:OW_RELEASE    = "v1.0.0"
$env:OW_UPDATE_URL = "https://updates.example.org/openwatch"
$env:OW_UPDATE_KEY = "<base64-public-key-from-keygen>"
python tools/build.py --out build
```

When built with `OW_UPDATE_URL` and `OW_UPDATE_KEY`, the launcher:
- Polls `<OW_UPDATE_URL>/latest.json` at startup, every 60 seconds while open (across all tabs), when restored from minimized, and whenever the player clicks **Refresh**.
- Automatically installs newer launcher versions while open as soon as the launcher is idle (including immediately after a game exits), and shows a one-click **Update now** footer action if a newer version arrives while signed in.
- Verifies the Ed25519 signature before trusting any release, server list, or `feed_url` redirect.
- Caches verified servers locally (`synced-servers.json`, signature-checked on startup) so offline launches still show the last verified list.
- Refuses HTTPS-to-HTTP downgrade redirects.

## 3. Publish a Server List and/or Launcher Update

Create a standard `servers.json` (or pass `--server addr=Label` flags):

```json
{
  "version": 1,
  "servers": [
    { "address": "na-east.example.org:13726", "label": "NA East Community" },
    { "address": "eu.example.org:13726", "label": "EU Central" }
  ]
}
```

Sign a **server-list-only** manifest (updates community servers immediately without bumping launcher version):

```bash
go run ./tools/feedgen sign --key feed.key --servers servers.json --out latest.json
```

Sign a **combined launcher release + server list** manifest:

```bash
go run ./tools/feedgen sign \
  --key feed.key \
  --version v1.0.1 \
  --zip dist/OpenWatch-v1.0.1.zip \
  --zip-url v1.0.1/OpenWatch-v1.0.1.zip \
  --servers servers.json \
  --out latest.json
```

Verify the signature locally before uploading to your VPS:

```bash
go run ./tools/feedgen verify --pub "$OW_UPDATE_KEY" --in latest.json
```

Upload `latest.json` (and the release `.zip` when publishing a new launcher) to the static web root served at `OW_UPDATE_URL`. No server-side application code or database is needed.

## 4. Migrating Off Your VPS Later

To move all deployed launchers to a new host or CDN permanently:

1. Host your new `latest.json` (signed with the same `feed.key`) at `https://new-host.example.org/openwatch/latest.json`.
2. Sign and upload one redirect manifest on the old VPS:
   ```bash
   go run ./tools/feedgen sign \
     --key feed.key \
     --feed-url https://new-host.example.org/openwatch \
     --out latest.json
   ```
3. On their next check, launchers verify the signature, persist the signed redirect in `update-feed.json`, and immediately follow it to the new host. Once clients have checked in, the old VPS can be retired.

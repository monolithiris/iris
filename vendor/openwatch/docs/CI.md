# Continuous integration

CI runs the same checks as a local gate build on every pull-request
push and again on push to `main`.

## What the workflow runs

Workflow: [`.gitea/workflows/ci.yml`](../.gitea/workflows/ci.yml). Check name: **ci** / job **linux**
(status context like `ci / linux (pull_request)`).

1. `python3 tools/get_staticcheck.py` — build the pinned checker into `.toolchain/bin` (needs the network; same step as [README](../README.md) Development)
2. `python3 tools/build.py`
3. One stage per check. `gofmt`, `go vet`, `go build`, `go mod tidy -diff`, and `.toolchain/bin/staticcheck.exe` on the checkout. `tools/gate.py` for rules, records, dll, and test (`OPENWATCH_GATE_CHECKOUT=1`).

Server container images are published on **Release** only (not on PR/`main` CI); see [docker/](../docker/).

After checkout, the working tree matches HEAD. Go steps use the image's Go (`GOTOOLCHAIN=local`, `CGO_ENABLED=0`).
The workflow cancels an older run for the same ref when a new push arrives (`concurrency.cancel-in-progress`).

Do not bake staticcheck into the job image. The pin lives in `tools/get_staticcheck.py`
and must track the Go export-data format; the workflow step keeps one source of truth.

## Local hooks vs CI

| Place | Role |
|---|---|
| `.githooks` + `gate.py` | Content rules on pre-commit (`--quick`); message rules on commit-msg |
| CI workflow | Advisory merge bar: toolchain, build, and one stage per check on a Linux job |

Do not use `gate.py --head` in CI. That mode is for `done.py` and local full checks.

## Runner

A Linux CI runner must start each job in a container image that already has Python 3, Go 1.27.2+, MinGW-w64,
and Node 20+ (for `actions/checkout`).
The release packer uses Python's zipfile (no `zip` binary required).

The image does not include the static checker or game files.

MSVC native DLL tests stay Windows-local.

## Install-backed tests (deferred)

Without `OW_CLIENT_EXE`, tests that need a local game install skip. That is enough for the
default CI merge bar.

To enable them later (follow-up, not required to merge this workflow):

1. On the runner host only: bind the install into the job container (for example at `/game`).
   Keep the host path in private runner config (`valid_volumes` / job volumes). Do not put
   personal paths or game files in this repository.
2. In the workflow: set `OW_CLIENT_EXE` to the container path (for example
   `/game/<client executable>`).

## Merge protection

`main` requires one pull-request approval. Do **not** require the **ci** status check on
`main` when using an optional self-hosted runner, so a missing
or pending `ci / linux` does not block merges. Treat a green **ci** run as advisory when
it exists.

## Release launcher pack

Workflow: [`.gitea/workflows/release.yml`](../.gitea/workflows/release.yml). Jobs: **launcher**, **server-image**.

On each **published** Release whose tag is [SemVer](https://semver.org/) (`vMAJOR.MINOR.PATCH`, optional
pre-release such as `v0.0.1-alpha.1`):

1. `python3 tools/build.py` — `OpenWatchServer`, `OpenWatchServer.exe`, `openwatch.exe`, `OpenWatchLauncher`, `OpenWatchLauncher.exe`, and `openwatch.dll` (MinGW on Linux)
2. `TAG=… bash tools/pack-launcher.sh` — packs `windows-gui/`,
   writes `dist/openwatch-launcher-v….zip` and `dist/SHA256SUMS.txt`
3. Attach the versioned zip and `SHA256SUMS.txt` to the Release (canonical)
4. **server-image**: builds [`docker/Dockerfile`](../docker/Dockerfile)
   and pushes `<registry>/openwatch/openwatch:<tag>`, `:sha-<commit>`, `:latest`, and `:main`.
5. **image-tags**: fails the Release when those four names do not share one digest. A red
   **image-tags** (or a failed attach) leaves a public Release that is not a ship.

Windows players use `windows-gui/OpenWatchLauncher.exe`. Linux join from a
checkout is in [LINUX.md](LINUX.md). The packer cross-compiles the GUI on Linux
with MinGW (`CGO_ENABLED=1`).

For a pre-merge check, run **Run workflow** (`workflow_dispatch`) on a branch with a SemVer
`tag` input. That run builds and packs while skipping Release attach. **server-image**
pushes only `:<tag>` and `:sha-<commit>` (not `:latest` or `:main`).

### Launcher updates

The Windows launcher of a release asks for `latest.json` at each start. When it names a newer version, the
launcher downloads that zip, checks its size and SHA-256, replaces its own files and starts again. It waits
while the player is signed in, in a game or typing a password. If anything fails, the old files stay and the
launcher says why. It never installs an older version or a pre-release.

`latest.json` is signed with an Ed25519 key (`cmd/updatesign`), and the launcher has the public key built in
(`internal/selfupdate`). So whoever can write to the downloads share cannot give players a program. To turn
updates on:

1. Run `python3 tools/go.py run ./cmd/updatesign keygen` and store the output as `UPDATE_SIGNING_KEY`. Keep
   a copy in a safe place: launchers trust this key alone, so with a new key every player downloads by hand once.
2. Set `UPDATE_URL` to the public `https://` address of the share's root. `<UPDATE_URL>/latest.json` must
   download with no login. Do not use the WebDAV address with the share token: every launcher would
   hold that token, and it can write.

Without both secrets a release is built as before and its launcher does not update. A launcher that is older
than the first release with updates needs one last download by hand.

### Cut a release

1. Merge the bits you want to `main` (one approval). CI may or may not have run.
2. Prefer a SHA with a green `ci / linux` run when available.
3. Tag SemVer on that commit (`v0.0.1`) and publish a Release for that tag.
4. Wait for **release / launcher**, **release / server-image**, and **release / image-tags**. A red **image-tags** or a failed attach leaves a
   public Release that is not a ship.
5. Pull on the live host (`update.sh`, or `docker compose -f docker/compose.yml pull &&
   docker compose -f docker/compose.yml up -d`).
6. Prove the running container matches the tag, then tell players:

```bash
python3 tools/check_image_digest.py --tag v0.0.1 --container openwatch
```

Confirm the container name with `docker ps` if it is not `openwatch`. Exit 0 means the
host matches. Do not tell players to download until then. Manual image push remains
a fallback in [`docker/README.md`](../docker/README.md).

An empty Release body is filled by job **notes** from commit subjects since the previous
SemVer tag. A written body is kept.

Local pack (no upload):

```bash
python3 tools/build.py
TAG=v0.0.1 bash tools/pack-launcher.sh
```

### Actions secrets

Set these on the repository (Settings → Actions → Secrets). Do not put
host URLs or credentials in git.

| Secret | Example meaning |
|---|---|
| `UPDATE_URL` | Public `https://` address of the update host root, read only, for launcher updates (optional) |
| `UPDATE_SIGNING_KEY` | Private key of `updatesign keygen`, which signs `latest.json` (optional) |
| `REGISTRY_USER` | Container registry username with push access to `openwatch/openwatch` |
| `REGISTRY_TOKEN` | Personal access token or registry password for that user |

`GITHUB_TOKEN` attaches Release assets. Image push uses `REGISTRY_USER` / `REGISTRY_TOKEN`.

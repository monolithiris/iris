# OpenWatch server image

The registry names below are placeholders. This source snapshot does not contain a prebuilt image. Before deployment, see [the pack and private profile requirements](../docs/GUIDE.md#the-data-pack) and [the public source link requirement](../README.md#sharing-this-snapshot). Publishing a container does not publish its source automatically.

Linux **server** only (`host` / `serve`). Join stays on Windows or Proton.

- Image: `<registry>/openwatch/openwatch`
- Publish: SemVer Release runs **release / server-image** (Kaniko; no host Docker socket) and pushes `$TAG`, `:latest`, `:sha-<commit>`, and `:main`. `workflow_dispatch` pushes `$TAG` + `:sha-…` only.
- Digests: job **image-tags** fails the Release when those tags do not share one digest (`workflow_dispatch` checks `$TAG` and `:sha-…` only).
- Live host: after pulling an updated image, `python3 tools/check_image_digest.py --host <registry> --tag $TAG --container openwatch` must exit 0 before announcing the release.
- Run: [`compose.yml`](compose.yml); `FROM scratch` container entrypoint (`cmd/openwatch/docker_entry.go` `__docker-entry`) with embedded `time/tzdata` and `/etc/ssl/certs/ca-certificates.crt` (zero Alpine/BusyBox GPL-2.0 userspace).
- Size: `MAX_RAM` (GB) and `MAX_MATCHES` pass `--max-ram` and `--max-matches`; how many matches fit: [GUIDE.md, Sizing a host](../docs/GUIDE.md#sizing-a-host)
- Small host: `NO_REPLAYS=1` passes `--no-replays`; what the memory holds: [GUIDE.md, Memory on a small host](../docs/GUIDE.md#memory-on-a-small-host)
- Headless `--pack` mode: running the server with `PACK` / `--pack` (without a mounted game client directory) still requires `local/client_profile.json` (or `OPENWATCH_CLIENT_PROFILE`) generated once from a compatible client install via `openwatch client prepare`.

## Choose the input directory in Compose

Set `SOURCE_URL` to the source for the deployed version. Set one input on the host.

- For a local game tree, set `OW_GAME_TREE` to the client directory. Leave `PACK` unset.
- For a pack, set `PACK` to the prebuilt pack directory. Leave `GAME` and `OW_GAME_TREE` unset. The named volume must already contain `/config/local/client_profile.json`.

Compose mounts the selected directory read-only at `/game`. In pack mode it passes `PACK=/game` to the container. A direct `docker run` still uses the container path in `PACK`. Do not add a private profile to the source archive.

Run `docker compose -f docker/compose.yml config` to inspect the effective paths before startup.

## Release (manual fallback)

From a checkout of the release commit (repo root), after `docker login <registry>`:

```bash
TAG=v0.0.1 # match the git tag
SHA=$(git rev-parse HEAD)
SHORT=$(git rev-parse --short=12 HEAD)
REG=<registry>/openwatch/openwatch

docker build -f docker/Dockerfile \
  -t "$REG:$TAG" -t "$REG:latest" -t "$REG:sha-$SHA" -t "$REG:main" \
  --build-arg "OW_COMMIT=$SHORT" \
  --label "org.opencontainers.image.revision=$SHA" \
  --label "org.opencontainers.image.version=$TAG" \
  .
docker push "$REG:$TAG"
docker push "$REG:latest"
docker push "$REG:sha-$SHA"
docker push "$REG:main"
```

Prefer pinning deploy to `$REG:$TAG` or `@sha256:…`. `:latest` / `:main` are mutable.

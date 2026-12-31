# tools

Scripts and Go helpers that build, check, release, measure, and inspect OpenWatch. Run them from the repository root,
for example `python tools/go.py test ./internal/game/...`.

Every script starts with a docstring giving its usage, inputs, outputs, and prerequisites; `python tools/NAME.py --help`
prints it. The Go helpers under `tools/<name>/` run with `python tools/go.py run ./tools/<name> ARGS`.

## Setup

Shared paths come from `toolpaths.py`. Each path is taken from an environment variable, else a key of
`private/local.json` (untracked), else a default inside the repository:

| Variable | `local.json` key | What | Default |
|---|---|---|---|
| `OW_INSTALL` (or `OW174_INSTALL`) | `game_root` | Local compatible game install (the folder holding `_retail_`) | none |
| `OW_CLIENT_EXE` | `client_exe` | Local compatible game client executable | none |
| `OPENWATCH_CACHE` | | Parsed graph store cache built from the local install | `local/cache` of the main checkout |
| `OW_SERVER_WT` | | Server tree the Go helpers build in | this repository |
| `OW_TOOLS_CACHE`, `OW_TOOLS_OUT` | | Tool caches and outputs (reports, traces, worktrees) | `scratch/tools-cache`, `scratch/tools-out` |

`scratch/`, `local/`, and `private/` are git-ignored. A linked worktree uses the main checkout's `local/` and
`private/local.json`.

All Python scripts use the Python 3 standard library only.

Run `git config core.hooksPath .githooks` once after cloning so the gate runs on every commit.

## Build and toolchain

| Tool | What it does |
|---|---|
| `go.py` | Runs the Go toolchain pinned under `.toolchain/` (or `go` on `PATH`). Modules use `proxy.golang.org` and `sum.golang.org`. `-C DIR` runs in another tree. |
| `get_staticcheck.py` | Builds the pinned `staticcheck` binary into `.toolchain/bin`. |
| `build.py` | Builds `OpenWatchServer`, `OpenWatchServer.exe`, `openwatch.exe`, `OpenWatchLauncher.exe`, `OpenWatchLauncher`, and `openwatch.dll` into an output folder (`--src`, `--out`, `--commit`, `--test-dll`). |
| `bisect_test.py` | Runs one `go test` across commits, or at a commit with one change reverted, in a reusable detached worktree. |
| `toolpaths.py` | Shared repository, cache, output, install, and graph-store path resolution. |
| `machine.py` | Waits for free memory and caps a process tree's memory during heavy build/test runs. |

## Gate and content rules

| Tool | What it does |
|---|---|
| `gate.py` | The commit and CI gate. Hooks use `--quick` and `--msg`; local full runs use `--staged` or `--head`; CI calls `rules`, `records`, `dll`, and `test`. |
| `rules.py` | Content and source-hygiene rules checked on every tracked file and commit message: salted forbidden-phrase hashes (`rules_hashes.txt`), private-pointer checks, regression gates (client VAs, third-party CDN/personal infra domains, workstation paths, purged symbols), binary/size checks, and generic-code hero checks. Exceptions go in `rules_allow.txt`. |
| `done.py` | Single `READY` / `NOT READY` readiness check for the tree. |
| `roles_fix.py` | Runs the role-table test and applies reported fixes until the role table agrees with the schema. |

## Release and launchers

| Tool | What it does |
|---|---|
| `OpenWatchLauncher` | Linux Proton wrapper around `OpenWatchServer.exe` / `openwatch.exe` reading `OpenWatchLauncher.env`. |
| `OpenWatchLauncher.env.example` | Example Linux launcher environment configuration. |
| `pack-launcher.sh` | Packages the SemVer Windows GUI launcher bundle (`windows-gui/`) and `SHA256SUMS.txt` into `dist/`. |
| `release_notes.py` | Generates (and optionally publishes) release notes from commit subjects since the previous SemVer tag. |
| `attach_release.py` | Uploads release assets idempotently by SHA-256 comparison. |
| `image_tags_match.py` | Verifies that container registry tags for a release share one manifest digest. |
| `check_image_digest.py` | Compares a running container's `RepoDigests` against a registry tag digest. |

## Local install and graph store inspection

Go helpers share `tools/internal/gameload` to read the user's local install or cached graph store:

| Tool | What it does |
|---|---|
| `client.py` | `verify`: verifies local install files against a user-provided or recorded install manifest by size and SHA-256. |
| `gdump/` | Prints a graph's nodes with flattened fields and decompiled expressions (`--class-index`, `--insts`, `--state-flags`, `--node-flags`, `--random-vars`). |
| `classdump/` | Dumps instances of a node class from the graph store as JSON (`CLASSDUMP_FULL=1` for uncut JSON). |
| `mapent/` | Inspects graph side flags (`ClientOnly` / `ServerOnly` / shared) per class directly from the local install. |
| `launchers/` | Lists graph launch sites; `foreach` lists for-each nodes. |
| `msgsend/` + `msgsend.py` | Lists senders and receivers of game messages across graphs and server Go code. |
| `soflags/` | Summarizes per-class instance counts, side flags, and field keys as CSV. |
| `chunkdump/` | Prints a map chunk asset's header and referenced graph/entity GUIDs (`-kind`, `-maps`). |
| `statdump/` | Flattens stat assets (`--list` prints one line per stat). |
| `components/` | Dumps entity definition component maps. |
| `refs.py` | Queries asset GUID references from the index built by `cmd/refsidx` (`--build`). |
| `hashnames/`, `guidrefactor/` | Codebase maintenance utilities for schema field hashes and GUID references. |

## Coverage and agreement analysis

| Tool | What it does |
|---|---|
| `agree.py` | Diffs two agreement traces (`client.jsonl` vs `server.jsonl`) of the same graphs and inputs. |
| `vdiff.py` | Summarizes `agree.py` trace differences per node class. |
| `fieldcov.py` | Joins asset field presence (`cmd/fieldcov`) with static server reads into `fields.csv`. |
| `unread_census.py` | Ranks graph data fields set in assets that no server code currently reads. |
| `list_consumers.py` | Lists server lines reading fields that can hold a given STU class. |
| `classdump_fields.py`, `classdump_values.py` | Inspects set fields and value distributions from `classdump` output. |
| `gapcensus.py` | Ranks server log gaps (unanswered config vars, unmodeled node classes, unhandled messages, refusals). |
| `statecov_top.py` | Summarizes unreached state classes and unentered graphs from state coverage CSVs. |

## Server measurement

| Tool | What it does |
|---|---|
| `capacity.py` | Runs `TestLoadMatches` load/soak matrices (`run`) and formats latency, tick health, GC, and memory tables (`report`). |
| `pprof_callees.py`, `pprof_callers.py` | Summarizes CPU/profile hotspots and callers from `go tool pprof -peek`. |
| `slowtests.py` | Ranks the slowest Go tests from test JSON output or the gate's `tests.jsonl`. |
| `slowtrace.py` | Summarizes per-tick goroutine behavior from a Go execution trace dump. |

## Tests

Run the tool unit tests (no local install required):

```bash
python -B -m unittest discover -s tools -p "test_*.py" -v
```

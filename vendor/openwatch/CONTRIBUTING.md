# Contributing to OpenWatch

Thank you for your interest in contributing to **OpenWatch**. OpenWatch is a **source-available (non-commercial)** independent interoperability server and launcher project distributed under the [OpenWatch Snapshot License, Version 1.0](LICENSE) (`LicenseRef-OpenWatch-Snapshot-1.0`).

Before opening a pull request, please read the licensing, source-hygiene, build, and testing requirements below.

## 1. Licensing and DCO 1.1 Sign-Off

Contributions submitted to OpenWatch are accepted under the [OpenWatch Snapshot License, Version 1.0](LICENSE) (`LicenseRef-OpenWatch-Snapshot-1.0`). Every commit must include a human **Developer Certificate of Origin (DCO) 1.1** sign-off trailer:

```text
Signed-off-by: Your Name <your.email@example.com>
```

Use `git commit -s` to add this trailer automatically. **Human contributors only:** automated coding tools and bots MUST NOT appear in `Signed-off-by:` or co-author commit trailers (`tools/rules.py` rejects automated attribution trailers).

### REUSE 3.3 and Provenance Records

- Every source file must carry valid SPDX copyright and license headers (or be covered by [REUSE.toml](REUSE.toml)), referencing only licenses present in [LICENSES/](LICENSES/).
- Every code or data file under `cmd/`, `internal/`, `pkg/`, `dll/`, or `data/` must have an accurate origin entry in [docs/MERGE-LEDGER.md](docs/MERGE-LEDGER.md). If any code or data derives from a compatible third-party open-source upstream, record its upstream license and copyright notice in [NOTICE](NOTICE) and [docs/MERGE-LEDGER.md](docs/MERGE-LEDGER.md).

## 2. Source-Hygiene Rules (`tools/gate.py` and `tools/rules.py`)

Automated checks cover selected content rules. Contributors must also document the origin of their work. The checks run through [tools/rules.py](tools/rules.py) and [tools/gate.py](tools/gate.py):

- **Zero proprietary game content:** Never commit game executables, DLLs, artwork, audio, maps, models, localized strings, retail session recordings, or decryption keys. Functional metadata derived from a user's local install is generated locally (`openwatch client prepare`, `openwatch data build`) and stays gitignored under `local/`.
- **Source hygiene:** Tracked files and commit messages must not contain 64-bit client virtual addresses, third-party CDN or personal infrastructure domains, local workstation or private research paths, purged proprietary symbols, or forbidden identifiers checked by `tools/rules.py`.
- **Generic, hero-agnostic code:** Generic server and DLL source files (`cmd/`, `internal/`, `dll/`, excluding `*_test.go` and `dll/tests/`) must not hardcode hero names, hero GUIDs, or hero-specific imports (`tools/rules.py`); per-hero behavior belongs in data and statescript graphs.
- **Documentation style:** Write docs and comments in plain, concise Simplified Technical English (see [AGENTS.md](AGENTS.md)).

Enable the repository hooks once after cloning:

```sh
python tools/get_staticcheck.py # once: builds pinned staticcheck (requires network)
git config core.hooksPath .githooks # runs content rules on every commit
```

## 3. Building

### Prerequisites

- **Git:** required by the build and contribution tools
- **Go:** `1.27.2` or later
- **Python:** Python 3 (for `tools/build.py`, `tools/gate.py`, and `tools/get_staticcheck.py`)
- **C++ toolchain (for `openwatch.dll`):**
  - **Windows:** Visual Studio with the x64 C++ build tools (`VSINSTALLDIR` set in an x64 Developer Command Prompt, or automatic Visual Studio discovery).
  - **Linux:** MinGW-w64 (`x86_64-w64-mingw32-g++`) to cross-compile `openwatch.dll` and Windows binaries without a Windows PC (see [docs/LINUX.md](docs/LINUX.md)).

### Build Commands

```sh
python tools/build.py
```

On Windows, this builds the Go binaries (`build/openwatch.exe`, server, launcher) and MSVC `openwatch.dll`. On Linux, it builds native Linux server/launcher binaries plus cross-compiled Windows binaries and MinGW `openwatch.dll`.

## 4. Testing and Gate Expectations

Run the repository gate before submitting any pull request:

```sh
python tools/gate.py --quick # fast content and source-hygiene rules on staged files
python tools/gate.py --staged # full local gate on the staged index
```

The full gate verifies:

1. **Content & source-hygiene rules** (`tools/rules.py`) across all tracked files and commit messages;
2. **Records & REUSE 3.3 compliance** (`docs/MERGE-LEDGER.md`, `NOTICE`, `REUSE.toml`, and byte-identical `LICENSE` / `LICENSES/LicenseRef-OpenWatch-Snapshot-1.0.txt`);
3. **Go quality checks:** `gofmt`, `go vet ./...`, `go build ./...`, `go mod tidy -diff`, and `staticcheck ./...`;
4. **Go unit & integration tests:** `go test ./...` (tests requiring a local client install skip cleanly when `OW_CLIENT_EXE` is not configured);
5. **DLL build and native DLL tests** (MSVC + native tests on Windows; MinGW cross-build on Linux).

### Writing Tests

- Add focused, deterministic unit or regression tests for every bug fix and new behavior.
- Keep default tests runnable without a local game client install; gate any real-install tests cleanly on the test helper's install check.
- On Windows, if your change touches launcher injection or DLL startup, also verify with `OPENWATCH_GATE_INJECTION=1` (see [docs/DECISIONS.md](docs/DECISIONS.md), D28).
- See [docs/CI.md](docs/CI.md) for how CI runs each stage.

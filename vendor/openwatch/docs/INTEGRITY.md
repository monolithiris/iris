# Integrity Checks & Consent Protocol

For operators. Standard in-process integrity checks default to `enforce` on `openwatch host` and `openwatch serve` (elevated PC-wide checks such as `--integrity-handles` and `--integrity-window` remain off unless explicitly enabled). Before operating a public server with integrity checks enabled, describe the data processed, purpose, retention, access and contact for review in a notice players can read before joining. Treat pseudonymous records as potentially identifying. Technical opt-in alone does not determine the operator’s legal obligations.

OpenWatch separates client integrity verification into two independent tiers so private and public server operators can choose the level of assurance they need while preserving player transparency and privacy.

---

## Tier 1: Launcher Clean-Install Verification (`internal/cleanpolicy`)

Tier 1 runs entirely inside the player's launcher before the game client starts:

- When a server provides a clean-install policy (`local/clean_policy.json` or generated from `--game`), signed-in launchers fetch it over `signon` kind 4 (`Policy`).
- The launcher verifies every required executable (`code`), optional executable (`optional`), storage archive/index (`data_files`), and the `no_stray_executables` rule against the local install directory.
- To avoid re-hashing tens of gigabytes of unchanged storage archives on every launch, `cleanpolicy.Cache` persists `(relPath -> {size, mtime_ns, sha256})` atomically with mode `0600`. `cleanpolicy.VerifyCached` skips re-hashing files whose size and modification time are unchanged and immediately invalidates and re-hashes any file whose size or mtime changed.
- The server never inspects the player's filesystem; Tier 1 is a local launcher pre-flight check.

---

## Tier 2: Built-In Client Integrity Checks (`--integrity`)

The game client implements built-in integrity scanners armed by lobby message `38300`, reporting back via messages `38201` (binary reports) and `38202` (integrity check hits). The server **never sends `20819`** (see below).

### Modes (`enforce` by Default)

| Mode | Flag | Behavior |
|---|---|---|
| `enforce` (default) | `--integrity=enforce` | Advertises the active scope in `signon` `Welcome`, requires explicit player consent (`signon` kind 9), polls consented sessions on a jittered interval, stores sanitized reports in private daily logs, and automatically kicks the session on confirmed detections (`integrity.kick` in the hash-chained audit log). **Never** automatically permanently bans an account. |
| `log` | `--integrity=log` | Same disclosure, consent, polling, and sanitized private daily logging as `enforce`, without automatic kicks. |
| `off` | `--integrity=off` | No `38300` messages (not even empty) or probes are sent, no integrity disclosure is advertised, no `logs/integrity/` files are created, and any unsolicited `38201`–`38203` reports are dropped before decoding, capture, or storage. Launchers (`v1.0.6+`) display a risk warning pop-up before joining servers with integrity checks turned off. |

### Active Probes (Consented Sessions Only)

When `--integrity=log` or `--integrity=enforce` is enabled and a session holds verified consent, the lobby sends the enabled `38300` scanner probes after login and repeats every `--integrity-poll` (default `60s`, minimum `5s`, jittered by +/- 1/3).

The server **never sends `20819`**. Although the client answers `20819` with `38203`, it also acts on `20819` once the player has a character: it applies window display affinity (`SetWindowDisplayAffinity` with `WDA_MONITOR`) that blacks out the game window in streams, recordings, and screen shares, and applies a random UI color override shift to enemy health bars.

| Message | Purpose | Configuration |
|---|---|---|
| `38300 [4]` | Arms in-game memory checks; hits arrive as `38202`. | Always enabled when integrity is active |
| `38300 [2]` | Compares non-writable sections of loaded modules matching configured substrings (known release DLL names) against their on-disk files; reports only when bytes differ. | Always enabled when integrity is active |
| `38300 [1]` | Scans external process handles open to the game process. | Opt-in via `--integrity-handles` (requires `--integrity-denylist`) |
| `38300 [3]` | Checks window class/title rules (up to 10 rules), **unconditionally in hash-only mode (`flag = 1`)**. | Opt-in via `--integrity-window` |

---

## Explicit Consent Protocol (`signon` Kind 9)

When a server runs with `--integrity=log` or `--integrity=enforce`:

1. **Disclosure in `Welcome`**: During password sign-in (`signon` kind 1), the MAC-authenticated `Welcome` JSON includes an `integrity` object (`signon.IntegrityDisclosure`) listing `version`, `mode`, `scope` (`clean_install`, `modules`, `file_compare`, `memory_checks`, `attestation` for launcher/DLL SHA-256 attestation, `handles`, `window_hashes`), `poll_seconds`, `retention_days`, `policy_hash`, and `digest`.
2. **Policy-Bound Digest**: `digest` is the SHA-256 hex digest of canonical JSON `{version, mode, scope, retention_days}`. Any change to mode, scope, or retention produces a new digest and invalidates prior consent.
3. **Signed Consent Submission**: After displaying the exact scope to the player and obtaining explicit opt-in, the launcher sends `signon.IntegrityConsent` over `signon` kind 9, authenticated with an HMAC-SHA256 tag under an HKDF-SHA256 key derived from the SRP session key and transcript (domain `"openwatch signon v3 integrity consent"`).
4. **Channel Gating**: `signon.Server` refuses to open login service channels with `"integrity consent required for current server policy"` until the session's recorded consent digest matches the server's active disclosure digest.
5. **Restart Persistence**: Kept sign-in sessions persist their `consented_digest` and optional `own_dll_sha256` across restarts (`0600`), automatically invalidating if the server restarts with a different policy digest.
6. **Lobby Defense-in-Depth**: Even if a lobby session exists without verified consent for the active policy, `pollIntegrity` will not arm and any incoming `38201`–`38203` messages are ignored without decoding or storing.

---

## Privacy & Data-Minimization Guardrails

All integrity handling enforces strict data minimization before any data reaches disk:

- **Forced Hash-Only Window Scanning**: Command 3 unconditionally sets `flag = 1`. Plaintext window titles and classes are never requested, and any `class`/`title` fields on `38201` window reports are always removed before storage and replaced with an ephemeral keyed ID.
- **Zero Raw Capture**: Integrity messages (`38201`–`38203`) are excluded from `OW174_WORKSHOP_CAPTURE` and `telemetry.jsonl`.
- **Ephemeral Monthly-Rotated HMAC IDs**: Any process, DLL, or PDB name that is neither a known release/game module nor on `--integrity-denylist` is replaced with an 8-byte HMAC-SHA256 ID keyed by a 32-byte random key generated in RAM at server start and rotated every UTC month. The key is never written to disk, so stored logs cannot be reversed via offline dictionary hashing.
- **Path Removal & Scrubbing**: Full DLL/PDB paths are dropped from stored reports and replaced with a coarse folder category (`game-dir`, `windows`, `program-files`, `user-profile`, `other`) plus a base filename (known/denylisted only) or ephemeral ID. Diagnostic path scrubbing removes OS user profile prefixes (`<drive>:\Users\<name>\`, `/home/<name>/`, etc.).
- **Handle Scan Reduction**: Process IDs (`pid`) and raw path lists (`strings`) are deleted before storage; only denylisted base names appear in `detections`, while all other handles are reduced to `others` (count) and `otherIds` (ephemeral IDs).
- **Private Daily Storage & Retention Caps**: Reports are written to `logs/integrity/integrity-YYYY-MM-DD.jsonl` inside a `0700` directory with `0600` files, pruned automatically after **30 days** or **64 MB** total (with a 25% reserve dedicated to confirmed detections). Per-account UTC daily budgets cap ordinary reports at **5,000/day** and detections at **200/day**.
- **Kick-Only Enforcement**: In `--integrity=enforce` mode, confirmed detections (`38202` check hit excluding benign randomized `115/0` and `115/2` self-tests, `38201` file mismatch, module impersonation, denylisted handle hit, window rule hit, or strict own-DLL mismatch) kick the active session and write an audit log entry. Account bans remain strictly manual operator decisions.

---

## Known Release & Game Module Stamps

At startup, the server dynamically computes full 64-hex SHA-256 digests and PE metadata stamps (`internal/lobby/knownmod.go`) for:

- Release client DLLs passed via `--dll`, `<server exe dir>/openwatch.dll`, and `build/openwatch.dll` (role `own-dll`).
- Optionally the operator's configured `--game` executable (role `game-exe`).

Incoming `38201` module reports matching all PE header fields, entry bytes, and section descriptors of a known stamp are labelled `"release"`. A report claiming a known module's filename without matching its PE stamp is flagged `"impersonation": true`. When `--integrity-strict-dll` is enabled, the server also verifies the launcher-submitted `own_dll_sha256` against known `own-dll` SHA-256 stamps.

---

## Audited Admin Surface Acts

All inspection of integrity and aim-statistics data is exposed only on the loopback admin surface and recorded in the tamper-evident audit log:

- `integrity.status`: active mode, disclosure digest/scope, known module stamps, retention settings, and consented session counts.
- `integrity.sessions`: per-session consent state, launcher DLL attestation status, `38300` scan probe counts, and detection summary (optional `account` filter).
- `integrity.detections`: recent confirmed detections from `logs/integrity/integrity-*.jsonl` (optional `limit`, `account`).
- `aimstats.recent`: recent match aim-statistics summaries from `*-aimstats.json` files in the logs folder (optional `limit`, `review_only`, `player`).

---

## Data-Controller Notice for Public Server Operators (GDPR / Privacy Compliance)

Server operators who enable `--integrity=log` or `--integrity=enforce` on a publicly accessible server act as the **data controller** for any integrity telemetry collected from players' machines:

1. **Disclose clearly**: Rely on the built-in `signon` consent disclosure and publish an operator privacy notice stating who operates the server, what checks are active, how long records are retained (maximum 30 days by default), and how players can request deletion or review.
2. **Minimize scope**: Pass `--integrity=off` on trusted private servers if you do not want client integrity checks. On public servers, keep `--integrity-handles` disabled unless necessary, and use a narrow, well-maintained `--integrity-denylist` when enabled.
3. **Restrict access**: Keep `logs/integrity/` readable only by the server account (`0700`/`0600`), never publish raw integrity logs publicly, and review automated `enforce` kicks alongside human judgment and match telemetry (`aimstats.recent`) before issuing manual account sanctions.

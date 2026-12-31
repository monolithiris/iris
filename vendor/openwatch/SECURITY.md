# Security Policy

## Supported Snapshot Posture

OpenWatch is distributed under the [OpenWatch Snapshot License v1.0](LICENSE) (`LicenseRef-OpenWatch-Snapshot-1.0`). See [NOTICE](NOTICE) for component licenses.

- **Supported:** Only the latest published OpenWatch snapshot release receives security fixes and source-hygiene updates from OpenWatch Team.
- **Unsupported:** Older snapshots, third-party forks, and custom operator deployments are not supported by OpenWatch Team. Public server operators remain solely responsible for keeping their deployed builds patched and keeping their published Corresponding Source (`--source-url`) accurate and current.

## Reporting a Vulnerability Privately

Do **not** open a public issue, pull request, or community chat post for an unpatched security vulnerability.

Instead, report vulnerabilities privately to the OpenWatch Team maintainers using:

1. the hosting forge's built-in **private security advisory / vulnerability reporting** feature for the official published snapshot repository; or
2. a private message to the listed OpenWatch Team stewards on the project's official maintainer channels.

When reporting, include:

- the affected component or file path (for example, DLL network policy, sign-in/lobby handshake, UDP game link, admin surface, or voice server);
- clear reproduction steps or a minimal proof of concept;
- the security impact (for example, remote denial of service, unauthorized access, policy bypass, or secret disclosure); and
- any suggested fix or mitigation if known.

Maintainers will acknowledge receipt, triage the report, coordinate a fix before public disclosure, and credit reporters who wish to be acknowledged.

## In Scope: Interoperability and Integrity Posture

The following classes of issues are in scope for security reports:

- **Client network policy bypasses:** Any flaw in `dll/policy*`, `dll/net_rules.*`, or `dll/hooks.*` that allows a locally launched game client to contact unapproved hosts, open unapproved listeners, or spawn child processes when the policy is active.
- **Client-side server-boundary protections:** Any bypass of the launcher's local login-service and lobby JAM filtering proxies (`cmd/openwatch/bnet_proxy.go`, `cmd/openwatch/lobby_proxy.go`, `internal/bnet/protocol/sanitize.go`) or the runtime Warden guard (`dll/warden.*`) that allows a malicious or compromised server to deliver blocked packets (such as Warden blobs or capture-blackout commands), spoof unapproved endpoints, or bypass integrity consent boundaries.
- **Authentication and transport security:** Weaknesses in sign-in tokens, password verification, rate limiting, lobby handshake (`internal/jamhandshake`), UDP game-link sealing/replay protection (`internal/game/link`), or local admin authentication (`internal/app/admin*`).
- **Remote server robustness:** Unauthenticated crashes, memory/CPU exhaustion, or privilege escalation against public-facing listeners (`serve`, `host`, lobby, game UDP, voice server, or add-on bridges).
- **Source-hygiene and privacy regressions:** Accidental inclusion of proprietary game files, decryption keys, client virtual addresses, private infrastructure pointers, or unintended leakage of secrets, tokens, passwords, or private host/player data in logs, diagnostics, or integrity reports (`internal/lobby/integrity*`, `internal/signon/integrity*`).

## Out of Scope

- **Local same-user tampering:** Processes running as the same local OS user already have full memory access to the client process; OpenWatch does not claim to defend against same-user local privilege abuse (see [docs/DECISIONS.md](docs/DECISIONS.md), D13).
- **Modified builds and third-party add-ons:** Issues introduced by operator modifications, disabled policy checks, or third-party add-ons not maintained in this repository.
- **Third-party software:** Vulnerabilities in locally installed game clients, operating systems, Wine/Proton, or unmodified external transport/proxy software (such as OpenSSH, WireGuard, nginx, or HAProxy).
- **Non-security gameplay bugs:** Hero ability parity, physics differences, or missing features without security impact should be reported through standard issue tracking rather than private security channels.

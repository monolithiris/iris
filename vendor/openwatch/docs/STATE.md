# OpenWatch: state

## Decisions for the owner (options in DECISIONS.md; the work follows each default until the owner changes it)

| # | Question | Default |
|---|---|---|
| D1 | Licence wording | OpenWatch Snapshot License v1.0 (`LicenseRef-OpenWatch-Snapshot-1.0`), subject to [component terms](LICENSING.md) |
| D2 | The base | ow-private-server's `go/`: it plays furthest here as it stands and all its tests pass here |
| D3 | Which Gibraltar | decided by the owner: Gibraltar's later development where it beats OpenWatch, each file cited by its commit |
| D4 | Server or extra | in scope: what the client asks of a server in normal play, plus the seven additions |
| D5 | Listening and hosting | 127.0.0.1 unless `host`; hosting needs password sign-in and source URL; random sign-in keys |
| D6 | How a hosted server offers its source | the server tells each player the source address; the host option requires one |
| D7 | Game-derived data | ship functional data only; never strings, art, recorded live traffic, account data or content keys; the login content is rebuilt without recordings; none of the map objects' ten tables ships: the objects, the statics, the breakable props, the routes, the kill volumes, the area chunks' keys, the objects' models, their idle poses and the definitions' flags are read from the install (DECISIONS.md, D7, "The tables of the map objects") |
| D12 | Where accounts and passwords are made | only on the server's machine, through the local admin surface |
| D28 | The tests that start a stand-in game and load the DLL into it | run only when asked: the machine's antivirus ends them; allowing the build folders there would let the gate run them |

## Where things stand

- **Phase 1 (ground): done.** The seven inputs are at the commits named in LINEAGE.md; the client's files match the
  local installation's manifest.
- **Phase 2 (inventory): done.** Every source inventoried on 40 capability rows (INVENTORY.md) and each inventory
  checked by an independent verifier; every source's own tests run here:

| Source | Its tests here | Run of the game here, as it stands |
|---|---|---|
| ow-private-server `go/` | 71/71 packages pass | sign-in to exit through the Practice Range: spawn, movement, fire, killed by a bot, respawn, leave |
| Gamayun | 38/43 packages with another tree's data (its own is not in its repository) | to the Practice Range: spawn, movement, fire, leave; held at 31 frames a second |
| reference lobby server (MIT) | 706 pass, 9 skip | to the Practice Range: spawn, movement, fire, leave; no map collision here |
| menkai | 2,512 pass, 421 skip (no gathered data folder), one platform test fails | not run (needs that data folder) |
| Gibraltar | 23/23 packages pass | not run (its route needs its own client module) |
| glorp-1.74 `gameserver/` | 40/40 packages pass | not run |
| ow1-revival `reference-lobby-server/` | 301 pass, 1 fails | not run (its own route patches the executable) |

- **Phase 3 (lineage): done.** LINEAGE.md.
- **Phase 4 (design): done.** DESIGN.md and DECISIONS.md; one adversarial review found thirteen problems, each
  checked against the sources and addressed (DECISIONS.md, "The design review").
- **Phase 5 (skeleton): done.** The program with its subcommands, the DLL's build, the contained toolchain and the
  commit gate (content rules, among them that generic code names no hero; origin records, format, vet, build, module tidiness,
  static checks, tests, the DLL and its native tests).
- **Phase 6 (ports): done.** Every capability row of MERGE-LEDGER.md is decided: 38 merged and 2 gaps (row D11, the
  match rules, and row G1, hosting). In the tree, each part with its ledger rows:
  - the launcher and the DLL: the executable check, the suspended start, the settings names, the relay with its build
    check and its scans paced by the client's dials, the network policy of 56 hooks (49 required on every Windows or Wine)
    that fails closed, and `openwatch play` and `openwatch join`;
  - the login-service emulator and the sign-in store: a random connection id, keys and session key per sign-in, and the
    client's stream kept open;
  - the lobby: its cipher, framing, handshake, codec and message layouts, the login content built without recordings,
    the profile and progression, matchmaking, parties, friends with their presence, chat, the shop and the gallery;
  - the game server in the same process: the game link, world frames, hero select (a controller's frames confirm only
    what its own stepping changed: DESIGN.md; written, not checked live), the mover on the map's collision,
    the statescript runtime and the hero runtime (86.0% of the client's own predictions on the 332 recorded keys, a
    floor pinned per hero and graph; KNOWN-GAPS.md, gap-hero-runtime), projectiles, statuses, made entities, combat, bots, notices and stats, input and
    communication; the maps' objects, the mode's own script, the carriers, the breakable props and the kill volumes
    (row D11, still a gap: no run of the game has shown them, and gap-match-rules says what is open); after a death, the
    death script's way to the death spectating at 3 s, with no kill cam while the server makes no replay (gap-death-view);
  - the additions: password sign-in by SRP with sealed channels, kick and ban, the local admin surface and its
    hash-chained audit log, the test switches and commands, the fake client in the gate, and each game of this PC
    registered by its process to play its own account;
  - the general admin acts (server info, players, matches and ending one, the heroes and the bots running, the log, typed settings, the audit list, the
    cards' maps and modes, the accounts' event and hero challenge: gap-login-content; the side an account plays in the
    modes with an attacking and a defending team, kept for its next matches and taken at once in its running match:
    gap-team-choice; the accounts made and given a password by the server, their items, credits, points, tokens, level and loot boxes given, taken and read, and their deletion with the profile: ADMIN-PROTOCOL.md, "Accounts", written and checked offline by the end-to-end check, not live: gap-account-live) and the add-on launcher that starts enabled add-ons as child processes (DESIGN.md, "The local
    admin surface" and "Add-ons"; install-modifying add-ons are omitted from this public release);
  - every goroutine and timer that runs the server's work contained: a panic ends only its unit of work and is
    logged with a stack (gap-panic-containment).
- **Phase 7 (proof): done.** PROOF.md: P1 to P4 and P10 to P12 PROVEN at e90092c; P5 (the frame rate on an
  idle machine), P6 (the Practice Range with every ability), P7 (every hero's keys), P8 (two games in one match) and
  P9 (the switches in a run) are gaps, each with its reason in KNOWN-GAPS.md.
- **Phase 8 (close): done.** REVIEW.md: four independent reads (safety, claims, code, and a lock audit in place of the
  race detector), each finding fixed, refuted or named as a gap; a bounded run of every fuzz target; the licence of
  every ledger row checked against its source and NOTICE; every file and commit in the history checked for personal
  data.

## Known limits of this machine

- Go's race detector needs cgo and a C compiler for cgo; none is installed here, so race runs are not possible.
- Windows event tracing needs an elevated session; frame rate is read from the game's own counter and the server's
  count of client command frames.
- The machine's antivirus ended a test program that starts a stand-in game and loads the DLL into it, so the gate runs
  that test only when asked (DECISIONS.md, D28; gap-launcher-injection-tests). The stand-in that loads the DLL itself
  runs on every gate.

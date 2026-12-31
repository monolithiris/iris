# Capability inventory of the seven sources

Each source was read on the same 40 capability rows (the rows are defined in the order of work: launch, login service,
lobby, game server, infrastructure, the additions, hosting). One reader filled each source's column with file and line
evidence; an independent second reader checked every cell, corrected it where it was wrong, and re-classified the
tests' expected values. The cells below include those corrections.

How to read a cell: the status (present, partial, absent, out-of-route = only for a route OpenWatch does not use),
the evidence word, then the pass/fail/skip counts of the tests that cover it, as run here.

- **PROVEN**: shown by a run of the game here, the source as it stands, the game's files unchanged after the run.
- **TESTED**: the source's own tests that cover it pass here, in a scratch copy.
- **TESTED c**: as TESTED; the source labels some of these tests as compared with recordings of the real client,
  which is not confirmed here yet. Nothing in this table is marked MEASURED until such a comparison is confirmed.
- **SAID**: the code or its notes claim it; no test covering it ran, or one failed.
- `*`: the second reader corrected or disputed the first reader's cell (status, evidence or detail).

| Row | Capability | Gibraltar | ow-private-server | Gamayun | glorp-1.74 | menkai | Reference lobby | ow1-revival |
|---|---|---|---|---|---|---|---|---|
| A1 | launcher | partial SAID* | present PROVEN 55/0/0 | present PROVEN 33/0/0* | present TESTED 43/0/0 | present TESTED 115/0/0 | present PROVEN 59/0/0 | present TESTED 48/0/0* |
| A2 | relay | out-of-route SAID* | present PROVEN 12/0/0* | present PROVEN 0/0/2* | present TESTED 12/0/0 | present TESTED 27/0/0 | present PROVEN 25/0/0 | present TESTED 35/0/0 |
| A3 | settings files | present SAID | present PROVEN 18/0/0 | absent | present TESTED 8/0/0 | absent | absent | absent |
| A4 | net policy | present SAID* | absent | absent* | absent | partial TESTED 13/0/0* | absent | absent* |
| A5 | second game | present SAID | present TESTED 43/0/0 | present TESTED 7/0/0 | present TESTED 6/0/0 | present TESTED 29/0/0 | present TESTED 55/0/0 | present TESTED 10/0/0 |
| B1 | bgs transport | partial TESTED 3/0/0* | present PROVEN 11/0/0 | present PROVEN 15/0/1* | present TESTED 6/0/0 | present TESTED 89/0/2* | present PROVEN 4/0/0 | present TESTED 4/0/0 |
| B2 | bgs sign-in | partial TESTED 1/0/0* | present PROVEN 12/0/0 | present PROVEN 15/0/1 | present TESTED 3/0/0 | partial TESTED 44/0/0 | present PROVEN 4/0/0 | present TESTED 14/0/0 |
| B3 | bgs services | partial TESTED 1/0/0* | partial TESTED 10/0/0 | present TESTED 5/0/0 | partial TESTED 3/0/0 | partial TESTED 32/0/0 | partial TESTED 4/0/0 | present TESTED 4/0/0 |
| B4 | bgs to lobby | partial TESTED 5/0/0* | present PROVEN 19/0/0 | present PROVEN 6/0/0 | present TESTED 5/0/0 | present TESTED 38/0/0 | present PROVEN 10/0/0 | present TESTED 10/0/0 |
| C1 | lobby transport | partial TESTED 7/0/0* | present PROVEN 16/0/0* | present PROVEN 11/0/0* | present TESTED 3/0/0 | present TESTED 28/0/2 | present PROVEN 25/0/0 | present TESTED 25/0/0 |
| C2 | jam codec | present TESTED 8/0/0 | present PROVEN 14/0/0 | present PROVEN 12/0/0* | present TESTED 5/0/0 | present TESTED 24/0/1* | present PROVEN 20/0/0 | present TESTED 20/0/0 |
| C3 | lobby messages | partial TESTED 5/0/0* | partial PROVEN 139/0/0* | partial PROVEN 2/0/0* | partial TESTED 2/0/0 | partial TESTED 207/0/0 | partial PROVEN 217/0/0* | partial TESTED c 158/0/0* |
| C4 | profile/progression | partial TESTED 7/0/0 | partial TESTED 71/0/1* | partial TESTED 10/0/0* | partial TESTED c 8/0/0* | partial TESTED 70/0/0 | partial TESTED c 118/0/0* | partial TESTED 63/0/0 |
| C5 | matchmaking | absent | present PROVEN 55/0/0 | present PROVEN 7/0/0 | present TESTED 2/0/0 | partial TESTED 82/0/0 | present PROVEN 118/0/0 | partial SAID 44/1/0 |
| C6 | match hand-off | present TESTED c 7/0/1 | present PROVEN 13/0/0 | present PROVEN 11/0/0 | present TESTED 3/0/0 | present TESTED 69/0/7 | present PROVEN 82/0/0 | partial SAID 22/2/0* |
| D1 | link | partial TESTED 14/0/1* | partial PROVEN 21/0/0* | present PROVEN 16/0/0 | present TESTED 7/0/0 | present TESTED 96/0/8* | present PROVEN 23/0/0 | absent* |
| D2 | world frames | partial TESTED 8/0/1 | present PROVEN 39/0/0 | present PROVEN 12/0/0* | present TESTED 18/0/0 | present TESTED 95/0/17 | partial PROVEN 122/0/0* | absent |
| D3 | hero runtime | partial TESTED 13/0/1* | partial TESTED c 162/0/0* | partial TESTED 13/0/0* | partial SAID 0/0/5 | partial TESTED c 117/0/141* | partial TESTED c 123/0/0* | absent* |
| D4 | movement/collision | partial TESTED 17/0/1* | partial TESTED 95/0/0 | partial TESTED c 9/0/1* | partial TESTED c 17/0/2* | partial TESTED 262/0/26* | partial TESTED c 156/0/27* | absent |
| D5 | projectiles | partial TESTED 21/0/1 | partial TESTED 13/0/0 | present TESTED 10/0/0 | partial TESTED 6/0/0 | partial TESTED 30/0/5 | partial TESTED 31/0/0 | absent |
| D6 | statuses | partial TESTED 3/0/1 | absent | partial TESTED 12/0/0 | partial TESTED 4/0/0 | partial TESTED 10/0/23 | absent | absent |
| D7 | made entities | partial TESTED 13/0/1 | partial TESTED 28/0/0 | present SAID 5/1/0 | partial TESTED 11/0/0 | partial TESTED 11/0/33 | partial TESTED 7/0/0 | absent |
| D8 | combat | partial TESTED 18/0/1 | partial PROVEN 37/0/0 | present SAID 9/1/0 | present TESTED 14/0/0 | partial TESTED 45/0/28 | partial TESTED 22/0/0* | absent |
| D9 | bots | partial TESTED 3/0/1 | partial PROVEN 9/0/0 | partial TESTED 11/0/0 | present TESTED 7/0/0 | partial TESTED 35/0/22 | partial TESTED 54/0/0 | absent |
| D10 | hero select | partial TESTED 7/0/1 | partial PROVEN 12/0/0* | present PROVEN 3/0/0 | present TESTED 4/0/9 | present TESTED 30/0/19 | partial PROVEN 58/0/0* | absent |
| D11 | match rules | partial TESTED 3/0/1 | partial TESTED 10/0/0 | partial TESTED 7/0/0 | partial TESTED 8/0/2 | partial TESTED 29/0/50 | partial TESTED 50/0/0 | absent |
| D12 | notices/stats | partial TESTED 7/0/1 | partial TESTED 29/0/0 | partial TESTED 8/0/0 | partial TESTED 7/0/0 | partial TESTED 21/0/16 | partial TESTED 53/0/0 | absent |
| D13 | input | present TESTED 23/0/1 | present PROVEN 18/0/0 | present PROVEN 9/0/0 | present TESTED 2/0/0* | present TESTED 47/0/5 | partial PROVEN 130/0/27* | absent |
| D14 | comms | partial TESTED 15/0/1 | absent | absent | partial TESTED 7/0/0 | partial TESTED 11/0/24* | partial TESTED 89/0/0 | absent |
| E1 | accounts | present TESTED 5/0/0 | present TESTED 44/0/1* | present TESTED 8/0/0 | present TESTED 1/0/0 | present TESTED 74/0/0 | present TESTED 39/0/0 | present TESTED 12/0/0* |
| E2 | config | present TESTED 8/0/0 | present TESTED 17/0/0* | present TESTED 13/0/0 | present SAID | present TESTED 82/0/0 | present TESTED 24/0/0 | present TESTED 13/0/0 |
| E3 | logging | present TESTED 5/0/0 | present TESTED 3/0/0 | present TESTED 9/0/0* | present TESTED 1/0/0 | present TESTED 27/0/4 | present TESTED 11/0/0 | present SAID |
| E4 | runtime data | present TESTED 7/0/0 | present TESTED 2/0/0 | partial TESTED 15/0/0* | present SAID 0/0/3 | present TESTED 26/0/3 | present TESTED c 50/0/0* | present TESTED 8/0/0* |
| E5 | process model | present TESTED 5/0/0 | present PROVEN 22/0/0 | present TESTED 17/0/0 | present TESTED 2/0/0 | present TESTED 131/0/2 | present TESTED 10/0/0 | present TESTED 5/0/0 |
| E6 | tests | present TESTED c 29/0/1* | present SAID* | present SAID* | present SAID | present TESTED 13/0/0* | present TESTED c 875/0/27* | present TESTED 11/0/0 |
| F1 | passwords/kick/ban | absent | partial TESTED 21/0/0 | absent* | present TESTED 14/0/0 | partial TESTED 60/0/0 | absent | partial TESTED 10/0/0 |
| F2 | admin surface | present TESTED 2/0/0 | present TESTED 42/0/0 | present TESTED 21/0/0* | present TESTED 2/0/0 | present TESTED 107/0/3 | present TESTED 31/0/0 | present TESTED 28/0/0 |
| F3 | fake client | present TESTED 6/0/1 | partial TESTED 2/0/0* | present TESTED 1/0/0* | present TESTED c 2/0/2 | present TESTED 48/0/10 | present TESTED 24/0/0 | present TESTED 15/0/0 |
| F4 | test switches | partial TESTED 4/0/1 | present TESTED 13/0/0* | partial TESTED 15/0/0 | present TESTED 14/0/2* | present TESTED 20/0/10 | partial TESTED 92/0/0 | partial TESTED 18/0/0 |
| G1 | hosting | absent | present TESTED 12/0/0 | partial TESTED 21/0/0* | present TESTED 1/0/0 | present TESTED 108/0/0 | partial TESTED 63/0/0 | partial TESTED 19/0/0 |

## How the tests were run here

| Source | Command (scratch copy) | Result | Notes |
|---|---|---|---|
| ow-private-server `go/` | `go test ./...` | 71/71 packages pass; 785 tests pass, 1 skips | modules fetched from the Go proxy, checked against `go.sum` |
| Gamayun | `go test ./...` | without `data/`: 36/43 packages; with the 21 files its code names, copied from reference lobby server (MIT)'s `data/`: 38/43, 485 pass, 10 fail | its `data/` is not in its repository; the failures are data-version mismatches, and one Unicode-version mismatch |
| glorp-1.74 `gameserver/` | `go test ./...` | 40/40 packages pass; 385 pass, 50 skip | skips need files its repository does not hold |
| Gibraltar `server/` | `go test ./...` | 23/23 packages pass; 132 pass, 7 skip | skips need local recorded sets |
| menkai | CMake (Ninja, MSVC 19.50), `ctest` | `pro_tests` 2,512 pass of which 421 skip themselves (no gathered data folder); `platform_h0` fails | the data folder is made by .NET tools that would have to be downloaded |
| reference lobby server (MIT) | `pytest tests` | 706 pass, 9 skip | `cryptography` 49.0.0 in place of the pinned 50.0.0 (only pure-Python packages were fetched) |
| ow1-revival `reference-lobby-server/` | `pytest tests` | 301 pass, 1 fails | the failing test expects an unmasked hand-off |

## Runs of the game here, each source as it stands

Each with the relay built here from its source, the game's files checked against the client manifest before and
after (unchanged), and the user's live settings restored afterwards where the source has no settings separation.

| Source | Reached |
|---|---|
| ow-private-server | sign-in, main menu, Practice Range, hero select, spawn, movement, fire, killed by a bot and respawned, leave to the menu, exit; its own settings files used; client command rate 62.5 per second |
| Gamayun | sign-in, main menu, Practice Range, hero select, spawn, movement, fire, leave, exit; 31 frames a second by the game's own counter while its login stream stays open |
| reference lobby server (MIT) | sign-in, main menu, Practice Range, hero select, spawn, movement, fire, leave, exit; 300 frames a second; no map collision here |

Not run: menkai (its match server needs the gathered data folder), Gibraltar (its route answers the sign-in with its
own client module, a second DLL), glorp-1.74 (built from ow-private-server's launcher and Gibraltar's packages),
ow1-revival (its own route patches the executable).

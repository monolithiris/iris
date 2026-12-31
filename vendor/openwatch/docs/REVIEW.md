# Final review

The review that closes the merge. It was made at 19a6ccf in four independent reads: safety (what a stranger's bytes can
reach and what guards the machine), claims (every document's claims against the tree, figures re-derived), code (the
game server and the hero runtime), and a lock audit of the shared state, which stands in for the race detector this
machine cannot run (gap-race-detector). The fixes it led to were then read again, in two reviews of the changes made at
the close. Each finding was checked before it was acted on; each fix carries a test that fails without it, shown by
undoing the fix once. The close's own checks follow the findings.

## Findings

| Finding | Read | Status |
|---|---|---|
| A1. A game holding its link keys could queue a pong for every ping without bound | safety | fixed at d536698 |
| A2. A client that stopped reading held every other lobby session up to 5 s, since handlers send under the state lock | safety | fixed at 14bf0bf |
| A3. Each repeated lobby login started another goroutine | safety | fixed at 14bf0bf |
| A4. A login-service connection's listeners grew with every Connect | safety | fixed at d536698 |
| A5. The group finder's watched set had no bound | safety | fixed at 14bf0bf |
| A6. A chat command's typed words reached the log | safety | fixed at 14bf0bf |
| A7. `--log-dir` could put logs inside the game's folder | safety | fixed at d536698 and 43e0ab6 |
| A8. The join welcome is not covered by the proof, and its addresses are let through | safety | gap gap-launcher-join |
| A9. A native policy test whose hooks failed to install went on to bind every interface | safety | fixed at dacbb4d |
| A10. The admin flag is read by the spelling a profile was first opened under | safety | fixed (account.set checks Spellings; ChatCommands checks all spellings) |
| A11. Other programs' full paths reached the server's log | safety | fixed at d536698 |
| A12. An unreadable profile was overwritten without a copy | safety | fixed at d536698 |
| A13. The documents did not say where the server writes besides `local/` and `logs/` | safety | fixed at ff99141 |
| B-M1. PROOF.md's lines were made at a commit whose code has changed since | claims | fixed in the commit of this record |
| B-M2. The code's unverified rules and guessed values were named in no gap | claims | fixed at ff99141 (gap-unverified-readings) |
| B-M3. Ledger rows D10, D12 and E4 named comparisons the tree does not run as tests | claims | fixed at 7f7c15c |
| B-M4. STATE.md was stale in five places | claims | fixed in the commit of this record |
| B-m1. The README said no match had been played | claims | fixed at ff99141 |
| B-m2. P7 gave 80.7% where the pins hold 82.2% | claims | fixed in the commit of this record |
| B-m3. Three native and link test counts were stale | claims | fixed at 7f7c15c |
| B-m4. D14's breakdown of the static checker's findings summed to 102 of 104 | claims | fixed at ff99141 |
| B-m5. DESIGN.md named four external modules; the module requires none | claims | fixed at ff99141 |
| B-m6. DESIGN.md said `data/` holds the client's manifest | claims | fixed at ff99141 |
| B-m7. P11 was open though the gate runs the fake client against the whole server | claims | fixed in the commit of this record |
| B-m8. P2's row left out its last clause, which rests on the handlers' comparison, not a run | claims | fixed in the commit of this record |
| B-m9. The ledger's capability rows and the decisions share the numbers D1 to D14 | claims | fixed at 7f7c15c |
| B-m10. The gaps file said every id is named by the ledger and PROOF.md | claims | fixed at ff99141 |
| B-m11. The admin request reader had no fuzz target; the fuzz run and the lock audit were not recorded | claims | fixed at d536698 and in this record |
| B-m12. Comparison figures came from harnesses outside the tree without saying so | claims | fixed at 7f7c15c |
| B-m13. A frame-rate sample count matched no run log | claims | fixed at ff99141 |
| B-m14. A relay log rate was given as lines where it was counted events | claims | fixed at ff99141 |
| B-m15. DESIGN.md said every vector file is marked by kind | claims | fixed at ff99141 and 7f7c15c |
| B-m16. Recovers logged a panic's value whole | claims | fixed at d536698, 14bf0bf, 0e3918d and 461b49e |
| B-m17. The README's list of the gate's checks left out the DLL's native tests | claims | fixed at ff99141 |
| C-M1. One match whose tick panics stopped every match | code | fixed at 09d9968 |
| C-M2. A client's command records were not tied to real time | code | fixed at 5329641 and eb09eb5 |
| C-M3. Hero-select messages queued work and memory without bound | code | fixed at 5329641 and 09d9968 |
| C-m1. Two maps of combat and projectiles only grew, 171 KB a respawn | code | fixed at 5329641 |
| C-m2. A refused voice press left its line for the next press | code | fixed at 5329641 |
| C-m3. A panic in a reliable message's handler left the messages held behind it stuck | code | fixed at 09d9968 |
| C-m4. A hero picked while dead ended the respawn wait | code | fixed at 5329641 |
| C-m5. Match time was wall-clock time | code | fixed at 09d9968 and abe0609 |
| C-m6. The vibration change moved three goldens with no switch | code | fixed at f3ad38f |
| C-m7. Fourteen one-line undos no test noticed | code | fixed at f3ad38f and 5329641 |
| C-m8a. A gap said the value J is not computed | code | fixed at 7ce41d6 and 5329641 |
| C-m8b. A log line per game message, with no limit | code | fixed at 5329641 and eb09eb5 |
| C-m8c. In free-for-all one player's voice wait holds for all | code | gap gap-comms |
| L1. A session's cleanup changed shared maps outside the state lock: a player leaving could crash the server | locks | fixed at c8ed10b |
| L2. A new login could slip between a session's check and its unregistering | locks | fixed at c8ed10b |
| L3. Each repeated login started another goroutine | locks | fixed at 14bf0bf |
| L4. A console that stopped taking output held every log line, the state lock's holders among them | locks | fixed at c8ed10b |
| L5. The lobby's test client encrypted a frame before taking its write lock | locks | fixed at c8ed10b |
| R1. One client could fill other players' send queues through chat and whispers until they were dropped | close | fixed at e90092c |
| R2. A kick waited for the whole queue, not only its reason | close | fixed at e90092c |
| R3. Two closed-session checks and a send's no-wait had no test that could fail | close | fixed at e90092c |
| R4. A commit message said every recover logs as the task wrapper does; eight did not | close | fixed at 0e3918d |
| R5. A mistyped `--game` skipped the log folder's check | close | fixed at 43e0ab6 |
| R6. A client held past its pace by a growing then falling delay was refused for good | close | fixed at eb09eb5 |
| R7. The match clock's test passed with the wall clock put back | close | fixed at abe0609 |
| R8. The lobby's hero command said a dead player plays the hero now | close | fixed at e90092c |
| R9. A player's game messages shared one log count, so a new id went unlogged | close | fixed at eb09eb5 |

Not adopted: two tests the claims read proposed, which would hold the documents' wording to the code by regular
expressions; the figures were corrected instead.

## The close's checks

- **Fuzzing.** Every fuzz target, one at a time, 60 s with 4 workers, at 19a6ccf: 62 targets in 23 packages, 478 million
  executions, no failure; the fewest, 5,786, for the sign-in client's reading of a welcome, where each input is a whole
  exchange. Then every target of the 8 packages the close's fixes changed, the admin request reader's new one among
  them, the same way at e90092c: 17 targets, 40.5 million executions, no failure.
- **Listeners.** Every listen call in the Go code binds 127.0.0.1; the DLL listens nowhere of its own; `openwatch host`
  would not start at that time; since PR 70 it listens beyond loopback (gap-hosting).
- **Licences.** Every row of the ledger's Files table against its source's licence and NOTICE: each source cited has its
  section in NOTICE, and every row's licence reflects its permissive upstream terms or the project license (`LicenseRef-OpenWatch-Snapshot-1.0`).
- **The sources.** All seven are at the commits LINEAGE.md names, read again at the close.
- **Personal data.** Every blob reachable from any ref, every commit message and every author and committer identity:
  no personal name, e-mail address, machine name, user folder or private project's folder, and every commit carries
  one author and committer identity, the project's public one.
- **The README's commands**, run as written: the build, `version`, the help of each command, and `host` refusing.

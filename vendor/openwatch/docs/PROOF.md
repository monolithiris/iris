# Proof

Each acceptance item of DESIGN.md is `PROVEN at <commit>` (the commit the run was made at; later commits may change
only docs/), `gap <id>` (its entry in KNOWN-GAPS.md, which says why it is not proven) or `open`. Run logs are kept
outside the repository. The two scripts below build from a clean tree, start the real game, read its connections every
2 s, compare its folders before and after, and print the commit their lines are PROVEN at.

## Working-tree observations, 2026-10-10

These observations are not a clean-commit proof of the acceptance items below.
The storage package's body digest is
`bdf455164a61d915e62eacfb9905dd3efe6177f26c9b77ede8b2e987d0dce48d`.
The server executable used for the fast departure has SHA-256
`00c54e57603aae2a34f7e42c09f78695fb11e31b7a2f2b69f8e65c56b42e7530`.
Logs and screenshots are kept in the local run folder.

| Check | Observation |
| --- | --- |
| Summer Games 2021 badge | The operator's screenshot shows the Russian badge and its "What's new?" button. |
| Summer Games trophy list | Empty with resource key unset (0). The operator confirms skins appear with resource key 0x0F10000000000178; 20504 still contains no encryption keys. |
| Practice Range departure | Before the message-alignment correction: 20304 at 16:38:36, grace expiry at 16:38:39, menu message 60002 at 16:38:49. After it: 20304, client FIN, player departure and 60002 all at 16:56:30. The operator confirms the fast return. |
| Menu after departure | With the applied build 64cc604378fecbc0b704648bfea55c45, which leaves the main menu graphs unchanged, the operator confirms the badge after the Collection and after a match, and the login backdrop. |
| Event welcome | The operator confirms the full Russian Summer Games 2021 screen with its texts and weekly pictures from the regular server, which sends an empty key list (applied build 64cc604378fecbc0b704648bfea55c45). |
| Soldier: 76 Sprint | The operator reports normal speed with a broken running animation. An isolated run without concurrent test load reproduces it; the server movement trace holds 8.25 m/s. Cause found (gap-soldier-kit): the client was never sent the sprint's speed bonus; fix awaits a run. |

The constructed message regression fails before the alignment correction: the
leave following a boolean-ending combat notice decodes as message 22300 instead
of 20304. The corrected writer passes it. A stand-in receives the leave on the
first send tick and completes FIN/ACK immediately. These do not establish the
remaining animation or menu behavior.

The message-type audit checks 21 profiles, 2,553 message instances and 53 distinct
schemas in both the regular and diagnostic builds. It includes the saved test
profile, every event preset, challenges, gifts and settings. Each message encodes,
decodes strictly and re-encodes to identical bytes. The expanded permanent login
test also exercises settings after a JSON save/load cycle. In the diagnostic build,
20504 contains 170 identifiers and 2,720 key bytes; the wire arrays use `[]any`.
Key values are not included in this record.

The operator subsequently reports an incorrect Practice Range spawn, with the
camera inside geometry. An isolated comparison build disables only the two
inter-message alignment calls; the resource-key probe and storage patch are
unchanged. The spawn's cause is not established.

## Acceptance items

| Item | Status | Shown by |
|---|---|---|
| P1 launcher refuses a wrong exe, loads the DLL, the DLL swaps the login stream, a failed policy hook stops the launch | PROVEN at e90092c | `python tools/prove_launcher.py` at e90092c; the failed-hook clause is by tests only (gap-launcher-hook-failure). |
| P2 password sign-in reaches the main menu on rebuilt content; wrong password and ban refused; kick; every request a source answers is answered | PROVEN at e90092c | `python tools/prove_join.py` at e90092c; the last clause rests on a comparison of handlers, not a run (gap-lobby-requests). |
| P3 the game reaches the server's addresses and no other | PROVEN at e90092c | The DLL's refusal log and the game's connection table in both scripts' runs at e90092c; start-up, login and main menu only (gap-policy-paths). |
| P4 settings go to the game's own files; the live game's files are unchanged outside an install add-on's applied state, and after its revert equal to the snapshot | PROVEN at e90092c | Folder hashes before and after both scripts' runs at e90092c, with no install add-on; the interface settings file was never seen in use (gap-settings-second-file); the install add-on clause is shown on a fake install only (gap-install-addons). |
| P5 frame rate not held down by the DLL | gap gap-relay-frame-rate | Two runs on a loaded machine; none on an idle one. |
| P6 Practice Range, every step, every hero the base proves; client error log empty | gap gap-ability-runs | Runs played the Practice Range; several abilities do not work yet. |
| P7 every measured hero passes its recorded keys offline | gap gap-hero-runtime | 86.0% of the 332 keys reproduced. |
| P8 two games on one PC, own accounts, one match | gap gap-second-game-run | Not run (D41). |
| P9 test switches work and are refused to non-admins | gap gap-test-switches | Offline tests only; no game run. |
| P10 admin surface on 127.0.0.1 only; `serve` on 127.0.0.1 only; host option refuses without its advertised address | PROVEN at e90092c | `python tools/prove_join.py` at e90092c. |
| P11 the fake client passes in the gate | PROVEN at e9c2a1ee | `TestTheFakeClientDecodesEveryReplyOfTheLobby`, run by the gate and re-run at e9c2a1ee. |
| P12 the game's files hash the same after the runs as before, outside an install add-on's applied state; after its revert equal to the snapshot | PROVEN at e90092c | `python tools/client.py verify` before and after both scripts at e90092c, with no install add-on; the install add-on clause is shown on a fake install only (gap-install-addons). |

## Notes

**P1.** Two mismatched client executables were refused and nothing started: one of the wrong length (360448 bytes),
and one of the expected length with different contents. With the prepared client executable the launcher logs "The
network policy is in force (56 hooks)" and the DLL logs "relay: stream N swapped (asked to connect to '127.0.0.1' port
1119)"; the server then logs "Login as" for the sign-in that came through. A DLL step given 1 ms ends the game before it
runs. The game is in a job of its launcher's (shown at 4a1f19f): a launcher killed while the game ran took the game with
it. The first real launch showed the relay refusing the client; fixed at 1db1944 (D22).

**P2.** Another password gives "The sign-in failed." and starts no game; a banned account's own password was refused the
same way (before D46: now it signs in, and its game is shown the client's ban screen at the logon). `openwatch account
kick` logs "the lobby session ended", the lobby "Kicked by the admin", and the game's lobby connection is gone within 5
reads. The password reaches the programs on standard input only; no log, record or output
holds it. The main menu was first reached at 5f5aca7, without a password, on the core login set ("Sent 5/5 login messages
of the core set") with a random connection id and keys per sign-in; the lobby connection was still established 123 s
after the login. A screenshot of the menu shows no behaviour. The full login set was run once, at 90bf629 (see
gap-login-content).

**P3.** Refused by name and logged: the external content and telemetry hostnames the client asks for at start-up, this PC's
name, sends to the multicast address 224.0.0.5 port 4242, proxy lookups and the crash reporter (details in
gap-policy-paths). At e90092c the DLL's last counts read "connects 6 let through, 1 refused (the self-test's); name calls
2 let through, 17 refused; binds moved 3; programs refused 1", and the game's connections were TCP to 127.0.0.1 only
(ports 1119, 13724, 21119 under `play`; 1120, 13724, 21120 under `join`; and its own loopback sockets) and UDP bound to
127.0.0.1. At 1db1944 a connect to an unlisted loopback port was refused ("policy: refused WSAConnect 127.0.0.1:13724").
The client's own log holds "No such host is known" for those names (gap-client-log-refusals).

**P4.** Of the 34 files of the client's folder of settings, logs and cache, only the client's own log file differs after a run
(the client writes it under one fixed name; it was put back from a copy for the comparison), apart from
Settings/ow1Settings.ini, the new file the client writes.

**P7.** 95,106 of 110,538 predictions are reproduced (86.0%, the key run gap-hero-runtime names), pinned per hero and graph. P7 asks for every one, or each difference
shown to come from the recording server or from an input the key does not hold.

**P10.** The server's sockets are TCP listeners on 127.0.0.1 only (ports 1119, 13724, 13726, 21119 and the admin
surface's) and UDP on 127.0.0.1:13730. `openwatch host` historically required `--advertise` (now replaced by `--source-url`; `--advertise` is accepted and ignored for backward compatibility).

**P11.** Until the tests were cut on 2026-10-16 this item was shown by `TestServeTakesTheGameFromSignInToTheGameServer`,
the fake client against the whole server. That test no longer exists. The remaining test runs the fake client against
the lobby on a free loopback port, signed in by the test harness, and checks that it decodes every reply with the
client's own message schemas; the login-service sign-in is not part of it. A run of the gate, not of the game.

**P12.** "670 of 670 files match the manifest, 0 problems", the shmem pair as baseline, both times.

**P4 and P12, historical install add-on note.** Install-modifying add-ons (D42) were subsequently removed before public release, so OpenWatch now keeps the player's local game client folder strictly read-only at all times.

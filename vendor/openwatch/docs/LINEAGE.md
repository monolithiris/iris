# Lineage of the seven sources

Measured by content, so that nothing is merged twice and the true divergences are known. Every count below was
computed from the sources at the commits named here; none is taken from a source's own notes.

| Source | Commit | Commits in its history |
|---|---|---|
| Gamayun | `6dbd1bdc85` | 4 |
| ow-private-server (branch `wip`) | `0ce61e97d6` | 387 |
| glorp-1.74 | `a8a95ff6c0` | 1 |
| menkai-pro-server-174-public | `9825cf2f34` | 2 |
| reference lobby server (MIT) | second revision | 2 |
| ow1-revival | `ac702d4c28` | 3 |
| Gibraltar | `ccc8a8563c` | 72 |

No commit id is shared by any two of the seven histories.

The map objects' port (MERGE-LEDGER.md, row D11) takes from ow-private-server's later development on the same branch:
commit `adcd74e1ac`, 107 commits past `0ce61e97d6`, which is its ancestor (494 commits in its history). The counts
below are of the sources at the commits of the table; they were not made again for the later commit.

`internal/game/match/cards.go` is from the later milestone `c0a2f32` (m1.2; parent `9825cf2f34`) of the predecessor repository that this page
already names, under the same MIT License; the counts above were not repeated.

## Descent of the Python server

The first commits of ow-private-server's history (2026-09-28 to 2026-10-03) hold a Python server. Each Python tree
below was compared, file by file by git blob id, with every commit of that history; the closest commit is named.

| Tree | Closest ow-private-server commit | Python files identical at the same path |
|---|---|---|
| reference lobby server (MIT), first revision | `dffd5975ab` | 186 of 186 |
| reference lobby server (MIT), second revision | `dffd5975ab` | 178 of 188 (its second commit adds voice-wheel and gesture code) |
| ow1-revival `reference-lobby-server/`, `ac702d4c28` | `82f994e8a4` | 107 of 116 |
| ow1-revival, first commit `b4860bb` (removed by its later commits) | `4ca48eddac` | 153 of 192 |

## Pairs of trees

Files of the first tree whose content is also in the second: at the same path and identical; identical anywhere;
identical once whitespace and line endings are ignored. In the last two columns, files of 64 bytes or less are not
counted.

| First tree | Second tree | Files in the first | Same path | Same path, identical | Identical anywhere | Identical ignoring whitespace |
|---|---|---|---|---|---|---|
| glorp-1.74 `gibraltar/` | Gibraltar | 772 | 771 | 369 | 365 | 762 |
| ow-private-server `go/` | glorp-1.74 `go/` | 608 | 369 | 141 | 142 | 142 |
| ow-private-server `go/` | glorp-1.74 `gameserver/` | 608 | 4 | 0 | 15 | 15 |
| reference lobby server (MIT) | ow1-revival `reference-lobby-server/` | 3,058 | 2,958 | 2,921 | 2,913 | 2,913 |
| ow-private-server, outside `go/` | reference lobby server (MIT) | 2,927 | 50 | 38 | 2,862 | 2,862 |
| glorp-1.74 `research/` | reference lobby server (MIT) | 905 | 4 | 2 | 109 | 109 |
| menkai | Gibraltar | 1,731 | 3 | 0 | 0 | 32 |
| Gamayun | any other tree | 587 | at most 57 | at most 1 | at most 6 | at most 7 |

- glorp-1.74's copy of Gibraltar differs from Gibraltar in 401 files by line endings only, in one file in substance
  (`gibraltar/1.74/data/mp-status-1.74.txt`), and by one added file (`server/udp/host_support.go`).
  glorp-1.74's `gameserver/` imports Gibraltar's packages `jam`, `gr`, `udp`, `kits` and `status` from that copy.
- The 32 menkai files equal to Gibraltar's are menkai's `tests/hero_census/answer_keys/`, taken from Gibraltar's
  `gibraltar/1.74/data`.
- The about 2,800 files ow-private-server, reference lobby server (MIT), ow1-revival and glorp-1.74 share outside their
  code are the same dashboard picture set.
- Gamayun shares almost no file content with any other tree: it is a separate implementation. Its few shared files
  are the relay source and licence texts.

## The relay source

The relay source `owwfd_relay.cpp` is the same file, byte for byte (11,396 bytes), in Gamayun, ow-private-server,
reference lobby server (MIT) and ow1-revival's `reference-lobby-server/`. menkai's `adapter/relay.cpp` is that file
(181 lines) with six changed regions (208 lines): a header note, a receive wait read from the environment in
`DllMain` and used by the receive in place of the fixed 30 ms, a comment and two log lines. glorp-1.74's relay is a different, larger source (1,686 lines in two files).

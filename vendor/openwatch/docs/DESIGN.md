# OpenWatch: design

## What it is

One server for a compatible local game client, one launcher that starts the user's own game on it, and one
DLL loaded into that game at launch. The game's files are never changed. The server gives the client what the
original service gave it, plus seven additions: separate settings files, the game kept off external vendor hosts,
passwords with kick and ban, a small local admin surface, a fake client for tests, test switches, and a second game
on one PC.

## The base and how the merge works

- **Base: ow-private-server's `go/`** (DECISIONS.md, D2). Its package structure is the master's. Every capability
  row of the inventory is then decided on its own evidence: the base's implementation is kept only where nothing better
  is shown, and replaced or completed where another source is shown better (a run of the game here, then recorded
  client data, then its own tests here, then fewer assumptions, test cover, clarity and fewer dependencies). A port
  goes into the master's one model; two implementations of one thing never live side by side. Each capability's
  choice and the evidence for it is a row of MERGE-LEDGER.md.
- **What the base cannot bring:** its lobby reaches the menu by replaying a recorded retail session and content keys
  recorded from live traffic (and so does every other source that reaches the menu). Those are never shipped (D7).
  The login content is rebuilt (below, "Login content"), and that is scheduled work, not inherited.
- **Language:** Go 1.27. The core server keeps dependencies minimal (WebSocket and protobuf code written by hand,
  collision cache compressed with standard-library zlib); `go.mod` requires `gioui.org` and `golang.org/x/sys` for the
  Windows GUI launcher and platform calls, plus `github.com/google/go-cmp` for tests.
- **The DLL:** C++ for MSVC x64, built from source by a script in the repository; no built DLL is ever committed.

## Layout


cmd/openwatch/ the one program: play, serve, host, join, admin, account (subcommands)
cmd/fakeclient/ the fake client (a test tool; the gate runs it)
internal/ the server, the launcher and their parts, in the base's package structure
pkg/ what programs outside OpenWatch use (OpenWatch tools): the storage reader, the event catalog
dll/ the one DLL: relay + network policy + Warden guard, its build script, MinHook (BSD-2-Clause)
data/ the data shipped (per D7)
tools/ the gate, the done check, the client check, the contained-toolchain runner
docs/ STATE, DECISIONS, DESIGN, MERGE-LEDGER, PROOF, KNOWN-GAPS, LINEAGE, INVENTORY


The launcher validates the executable against the locally prepared client profile (`local/client_profile.json`, created via `openwatch client prepare --game "<client executable>"`).

## Boundaries

### The launcher (`openwatch play`, `openwatch join`)

1. Finds the user's local game client executable (a flag, then a remembered path); refuses any file whose SHA-256 does not match the
   prepared local client profile; writes nothing under the game's folder.
2. Starts it suspended with `--BNetServer=127.0.0.1:1119` (and `--tank_NoFullScreen=1` for a second game).
3. Loads the one DLL with a remote `LoadLibraryW`, then calls the DLL's start function with a second remote thread
   (outside the loader lock), passing the allow-list, settings redirect prefix, and log path; the start function returns a status.
   Settings isolation (`Settings_v0.ini` / `Settings_v0.ini.bak` -> `Settings_OpenWatch.ini`) is performed by Win32 file-API
   redirection hooks in `dll/settings_redirect.cpp` (no in-memory string patching of the game executable).
4. **Resumes the game only if the network policy reports its whole hook set installed and refusing.** Otherwise it
   ends the game it started, before the game's first instruction ran, and says why. The relay's own failure (a build
   mismatch) does not stop the launch: the game is resumed untouched by the relay and the log says so.
5. Writes into the game's memory nothing beyond the DLL's path and the start function's argument block.
6. A second game gets its own account; each login service connection is told apart by the process that owns it. The
   launcher registers each game with the server, by its process, before the game runs (D40).
7. The game is put in a job that ends it when the launcher ends, so that a launcher ended before the game runs leaves
   no suspended game behind.

### The DLL

- **Relay:** the published relay's method-table swaps on heap objects (no inline patch of the game's code), plus a
  check of the build's bytes before any swap (the image's size and time stamp and the bytes at each address it uses;
  on any mismatch it swaps nothing, leaves the game as it is, and logs why); no payload bytes in its log; a bounded,
  cleaned registry of streams. Its receive wait and its heap scan are measured before they are kept or changed. The
  heap is looked for from the lowest application address (0x10000) on every system: with Bottom-up ASLR off, as under
  Wine or Proton, the heap sits below 1 TB, and a fixed 1 TB lower bound skipped it. The DLL's reads of memory that may be
  unreadable (the game's arguments, the heap scan) go through `ReadProcessMemory` on the process itself, which fails
  on a region freed meanwhile where a `__try` around `memcpy` let the fault kill the game under clang-cl (gap-wine-proton).
- **Network policy:** inline hooks (MinHook) on the exports of system DLLs only, never on the game's image; default
  mode refuse, with no switch to turn refusing off. The hook set:
  - name resolution: `getaddrinfo`, `GetAddrInfoW`, `GetAddrInfoExA`, `GetAddrInfoExW`, `gethostbyname`,
    `gethostbyaddr`, `getnameinfo`, `GetNameInfoW`, `WSALookupServiceBeginA`/`W`, `DnsQuery_A`, `DnsQuery_UTF8`,
    `DnsQuery_W`, `DnsQueryEx`: only numeric addresses (parsed, not matched by character class), `localhost` and the
    server's own names resolve; `WSAAsyncGetHostByName` and `WSAAsyncGetHostByAddr` are refused;
  - outbound: `connect`, `WSAConnect`, `ConnectEx` (through `WSAIoctl`), `WSAConnectByNameA`/`W`,
    `WSAConnectByList`, `sendto`, `WSASendTo`, `WSASendMsg`, `send` and `WSASend` (by peer): allowed only to the
    allow-list (the server's addresses and ports, the relay's 127.0.0.1:21119, and the game's own loopback sockets)
    and, when `local/voice.json` names a Vivox application, its hosts and address ranges (gap-voice);
  - inbound and binding: `bind` (any non-loopback address, wildcard or specific, is moved to loopback; with voice
    settings the request has `wildcard-binds allow`, and a bind to every interface then stays one, as the Vivox SDK's
    sockets reach its servers from it: gap-voice), `listen`,
    `accept`, `WSAAccept` (loopback peers only);
  - other paths: `WinHttpOpen` (unless the request has `http-sessions allow`, which the launcher asks for with voice
    settings: then a session opens without a proxy and its lookups and connects meet the hooks above),
    `WinHttpGetProxyForUrl`, `WinHttpGetIEProxyConfigForCurrentUser`, `WinHttpDetectAutoProxyConfigUrl` refused; ICMP echo (`IcmpSendEcho`, `IcmpSendEcho2`, `IcmpSendEcho2Ex`,
    `Icmp6SendEcho2`) refused; service discovery and multicast DNS (`DnsServiceBrowse`, `DnsServiceResolve`,
    `DnsServiceRegister`, `DnsStartMulticastQuery`), raw DNS (`DnsQueryRaw`) and NetBIOS (`Netbios`), which the system's
    DNS service or a driver would carry past the socket hooks, refused; the voice component's (Vivox) own sockets,
    lookups and HTTP sessions meet the same hooks, which are patches of the system DLLs' own code and so also catch a
    library the client loads later (D30);
  - programs (D21): `CreateProcessW`/`A` and `WinExec` (kernel32), `CreateProcessAsUserW`/`A`,
    `CreateProcessWithLogonW`, `CreateProcessWithTokenW` (advapi32), `ShellExecuteW`/`A`, `ShellExecuteExW`/`A` refused;
    kernelbase's own `CreateProcess*`, `CreateProcessAsUser*` and `CreateProcessInternal*`, and kernel32's
    `CreateProcessAsUser*` and `CreateProcessInternal*`, are left open (gap-policy-paths).
  - 56 hooks where the system has every export; the five DNS-SD, multicast and raw DNS exports are hooked where the
    system has them (an older Windows lacks them, and then nothing can call them), and so are `GetAddrInfoExA` and
    `WSAConnectByList`, which Wine lacks (gap-wine-proton); the set is 49 on any Windows or Wine,
    and the launcher refuses a DLL that reports fewer. Every refusal is logged by name or address, never
    with payload; a refused program by the file name of its program only (its folder can name the user, and its
    command line can hold anything). Hooks are installed before the game's first
    instruction runs; if any hook fails, the start function reports failure and the launcher does not resume the game.
  - How it is checked: a stand-in for the game (`dll/tests/standin`) tries every route above and the exports and
    libraries that lead to them (WinINet, the C runtime's `_wsystem` and `_wspawnl`), once alone, where each reaches the
    test's loopback endpoints, has the machine answer for its own name or starts a program, and once with the DLL in
    force, where none does and the allowed endpoints are still reached (`TestEveryRouteOutOfTheGameIsRefused`, on every
    gate; the same run through the launcher's own steps when asked, D28). What it cannot try: gap-policy-paths.
- Never anything machine-wide.

### The server (`openwatch serve`)

- **One process:** the login service emulator (the stall on 1119 the client dials, the RPC on 21119 the relay pipes to),
  the lobby (TCP), the game server (UDP) and the local admin socket. The base's lobby-to-game-server contract is kept
  as an interface inside the process; its control socket is removed (it listened wherever configured, had no
  authentication, and the lobby used whatever answered first).
- Keeps the client's login service stream open once its sign-in succeeds and answers its keep-alives; a stream that has
  sent nothing for two minutes is closed. A closed stream made the client sign in again (D32). Shown here: with the
  published relay's 30 ms receive wait, a stream left open holds the game at 31 frames a second; this relay's receive
  does not wait (D23).
- A queue's calls to the game server hold no lock of the lobby. One pop per card runs on its own goroutine: it takes the tickets under
  the state lock, calls the game server off it, and takes the lock again to send the players or give the tickets back. While a call is
  out the tickets count as searching; a party that cancels, disconnects or searches again loses its place in that call and its seats go
  back. What comes for the card meanwhile makes the pop look again when it has done, so a card makes one match at a time and a late party
  joins the one just made. Any failed match leaves its players searching, as their clients show: they read once that it failed, and the
  queue asks again in 2 s when the machine has no room and in 15 s otherwise. The Practice Range, the Tutorial, `.map`, rejoining and
  custom games still call under the state lock (10 s each at most, the game server's `callTimeout`), and so do the handlers' other calls
  (3 s, `hostTimeout`).
- The console and the log file take their lines from a bounded queue each, on a goroutine of their own, so that no match waits for a
  slow disk; a queue that overflows drops lines and says how many. `Close` waits for both. A rotation that fails leaves the lines going
  to the same file, which says so, and is tried again.
- The process's memory limit is `--max-ram`, or half of the machine's, 2 GB at the least (`app.memoryLimit`); the match limit follows it
  (`server.Capacity`, at 60% of it live: at 75% an 8 GB machine let in 10 matches and their collector took 1.43 cores). A full match counts for 205 MB of live heap and a core, the most a fighting match
  held (with the compact reel keys; 460 MB before them) and where the ticks start to skip in the 2026-11-25 capacity run. A new match is also refused while half of the running
  matches skip over 2% of their ticks, on a machine whose matches take half the cores or whose goroutines wait for a thread. One
  match that stalls on its own work does not refuse.
  In a container with a memory limit (`docker run --memory`), it is nine tenths of that limit when that is less (`server.ContainerMemory`
  reads the cgroup). The game threads are Go's own count: the hardware threads, or a container's CPU limit (`app.TuneGC`).
- **An admin's match gets the room of others** (`gamehost.MapSpec.Priority`, `server/priority.go`). It is a match an admin asks
  for with `.map`; a queue's, a custom room's and a training match with an admin in it have no priority. When the machine refuses it, for any of the four reasons, the game
  server cancels other matches in the same call.
  - Never cancelled: a match an admin stays in, as a player or a spectator, and one that is over. An admin is one the lobby said so of when
    the seat was made (`PlayerSpec.Admin`); an account made an admin during a match does not protect that match.
  - The choice: no competitive match while the others are enough, the fewest players, then the youngest. One match that is enough
    goes before several. When all of them together are not enough, none goes and the match is refused.
  - A match that only the new match's players are in ends when they go: its room counts, and it is not cancelled.
  - The choice and the reservation are one step, so two admins get one room each. The matches are cancelled only when the new match is
    made: a match that cannot be made, or whose caller gave up, cancels nothing.
  - A chosen match counts for nothing at once and takes no new player. Its memory is taken off the live heap (205 MB a match) for
    later admins' matches until a collection has run after its last game left. Matches without priority read the heap as it is.
  - When the running matches are behind (`ErrBusy`), one cancelled match is enough: their figures are up to 10 s old.
  - The cancel is `.endgame cheat`'s: no result, no replay, no leave. `gamehost.Cancelled` has no cheater then, so the lobby sends each player
    one notice (42402) and no 36313. The client clears the lines of its chat only when its lobby connection changes (a listener
    of connection 2; a match is connection 3), so the notice is there in the menu too. The lines it
    takes out one by one are of another kind (a notice is 0x3C6844). CODE; not seen in the game yet.
  - It takes no lock of the lobby. What it tells the lobby waits in the events until the lobby's call is over.
- **An admin does not wait in the login queue** (`rpc.Queue.Admin`): it gets its place at once, over the limit on a full server. It counts as
  signed in, so the line moves again only when the count is under the limit. Nobody loses a place or a turn for it. An account made an
  admin while it waits gets in at its next check, 20 s at most.
- **Each team of a match has a chat of its own** ({match, 5, team}, `services.TeamChannel`), opened at the match's start beside
  its match chat and before the 20600, on every server, with voice settings or without: the client's team tab is a chat
  whatever voice does, and with voice the client names its team voice channel after it. **Team membership is pushed by the
  game server**, the authority on teams: a match tells each team it sets, at the player's seat and at every change
  (`Match.changeTeam`, the one place a team changes: a side the mode applies, a spawn placement, `.team1`/`.team2`, a
  custom room's move), and the server sends it to the lobby as `gamehost.TeamChanged`, through the same queue as the
  leaves (`runner.teamSet`: off the tick, never dropped, a change not yet sent replaced by the player's later one). The
  lobby records it (`services.Social.SetMatchTeam`, seeded with the matchmaker's teams at the start and taken from
  `gamehost.Joined`) and moves the player's team chat at once, which takes it out of the old team's voice room. A team
  line goes to the chat of the team that record names, whichever team's chat the client wrote it in (`teamChatNow`):
  both teams' chats carry the match's id, and a game moved onto the other team was seen still writing in the chat of
  the team it left (two-game test, 2026-11-13). A team line, the 51401 own-channel check and the 51402 answers read that record: a lookup (50 ns, 0 allocs; the team's members
  250 ns for a match of 12), never a call to the game server, so there is nothing to go stale. A game that leaves the
  match gives the seat and the record up (MERGE-LEDGER.md G2).
- Logins queue before the state lock (`Server.loginTurn`): one login takes milliseconds under it, so a wave of them keeps one at the lock
  and another player's message waits for that one, not for the wave.
- A login's disk work runs off the state lock. Before its turn, the login's lookup (`Server.LoginLookup`, one at a time) reads the
  account's profile file, or writes a new account's profile beside it as `<name>.json.staged` (`Registry.Stage`). Under the lock,
  `Registry.Get` takes it only while the profile file (for a new account, the template) reads as the lookup read it, and renames the
  staged file into place; otherwise it does its own work, as before. The login's own save takes the profile's content under the lock
  and writes it after the lock (`Account.SaveLater`). A Save or Remove of the account before that write makes it first, so the file
  never goes back to older content. What stays under the lock is the account's open (stats and a read; for a new account also a
  rename and a listing of the folder, for the id check), building the login
  messages and encrypting them: they read the shared state, and each client's frames keep their order among the other handlers'.
  100 logins at once (2026-11-25, 9 runs each, before and after taking turns): new accounts 1.28 to 1.35 s in all before, 0.57 to
  0.60 s after; 12.8 to 13.5 ms under the lock per login before, 5.7 to 6.0 ms after; another handler's p99 wait 27 to 32 ms before,
  11.5 to 15.6 ms after. Accounts already open did not change (0.47 to 0.51 s, about 4.8 ms each): their logins touch no file.
- The list of saved account names stands in for the profile folder for 5 s, as the lobby reads it under its state lock. What the
  registry makes or removes changes it at once; a lookup that finds nothing reads the folder first, so a profile put there by hand is
  found at once by the lookups and listed within those 5 s.
- Listens on 127.0.0.1 only, unless `openwatch host`.
- Signs in only a login service connection the server can tie to an account: on this PC, the connection owned by the
  game process it expects; from another PC, one that arrives inside the sealed sign-in channel. An address alone
  proves nothing: a web page can reach 127.0.0.1 through a name that resolves there. The login service listeners, and the
  lobby for a connection from this PC, close a connection whose other end is not a game the server serves before they
  read from it (D31).

### Replays: the kill cam and the Play of the Game (`internal/game/reel`)

The stock client records nothing: its replay record writer is reached only from a completed transfer, so the server
makes the reels and sends them. Wire format:
- **25010** (ordered, combat group): key (u64[2], 0; for kind 3 the highlight's UUID), transfer id (i32, 1..0x7fff),
  piece count (i16), total size (u32), kind (i8: 1 kill cam, 2 Play of the Game, 3 highlight; 5 is not a
  replay record), replay id (i32), reserved (u64, 0), blob (empty). Only the first announcement of an id counts.
- **Raw pieces**: a datagram of header nibble 15 (`reel.Nibble`; handed whole to the replay transfer queue) whose body is `u16 transfer, u16 index, u16 length, length bytes` (LE), nothing after; at most 1,024 bytes.
  The pieces may come before or after 25010; a repeated index is dropped; the client assembles when it holds `count`
  pieces and copies them in index order into `size` bytes without checking the sum, so `reel.Split` makes them add up exactly.
  The game link sends them `piecesPerTick` (8) a tick after the frame, in the link's sequence window, and again when lost. The
  reels that are not shown at once (the Play of the Game, the highlights) go `latePiecesPerTick` (4) a tick, and only when no
  kill cam piece waits: they go to every player of a match in the same tick. The lobby and the replay downloads share a rate
  for their large sends for the same reason (`internal/sendpace`).
- **25011**: the kill cam's viewpoint entity `+0x78`; the overlay fields are HYPOTHESIS.
- **25012**: the 0xE0 record's hero `+0x10`, viewpoint entity
  `+0x74` and replay ID `+0x84`. Index 0 clears the old candidates before the store copies the record.
  A zero hero leaves an empty slot. The preload and POTG readers (kind 2)
  skip it. The saved-highlight path also fills the same list, so match entry resets it.

Built: the codec (round trip through the game schemas), the split/assembly, the per-match transfer ids, a per-viewer
`reel.Recorder`, `reel.SendKillCam` / `SendPOTG`, the game link's nibble-15 queue with resend, and combat's kill cam trigger
(25010 kind 1, pieces, 25011 naming the killer, to the victim only; length `min(10.5, 0.7 respawn)`). The trigger is off until
`combat.Config.KillCamReel` is set, and stays off until the client side plays a reel. Not built: the death script's
`STUConfigVarSkipKillCamForPlayer` answer (so 0x1CB reaches the kill cam branch), the make/send nodes `STUStatescriptActionGenerateReplayReel` / `STUStatescriptActionTransferReplayReel` as the trigger,
the Play of the Game's pick (0xD94), and a snapshot of the world at the window's start (below).

**The reel file ("prp", `reel.Write`; reader `servertest.ReadReel`)** - the assembled transfer becomes a replay record. All little-endian:
- **File header, 0xa9 bytes**: `prp`, version 9 (errors 2 / 3); map GUID,
  mode, mission, the replay world's request; u32 1..1000 (error 15; low 16
  bits -> tick rate / 16 as our 20300); u32 length in ms; flags (0x02 = section follows; 0x01 compressed,
  0x08 zstd, 0x04 metadata: not written); 32-byte content key, all zero (a non-zero unknown key stops the replay world);
  index list, zero.
- **Section** (flag 0x02): `[u32 0x28][u32 0 entries][u64 ms]
  [u64 first tick][u64 last tick >= first (error 17)][i32 first frame][i32 last frame >= first (error 18)][i32 0]`. The ms is the
  play request's length; the meaning of the four bounds beyond their order is HYPOTHESIS.
- **Frame record**, 20 bytes: `u32 frame | bit 31 snapshot`, `u32 tick`, `u32 payload
  length (<= 0x40000-20)`, `u32 entity record count`, `f32 seconds since the previous frame (0..86400)`. Only the first snapshot is
  applied; a reel without one is refused. There is no end marker: the frames run to the end
  of the file.
- **Payload** (LSB-first bits from the payload's first byte): channel 0's frame part (a
  0 bit), queue 5's frame part (a 0 bit, or 1, 0 and the breakable field byte list), 32 bits read and dropped, then per record `entity id`, channel 0's entity
  part (0 bit; messages only reach the view entity), Statescript (same reader as live:
  `chunk bit [skip bit, chunk]`), queue 2 (two bits), entities (`2-bit op [14-bit length, record]`), movement (`bit [12-bit length record]`, then 1 bit [16-bit ms]). So
  each part is what a live body carries after that channel's run bit, without the run bits, and entities come before movement.
  Component bytes are aligned to the PAYLOAD's bytes: `reel.Write` builds every create/update again with
  `Build(payload bit)`. Movement is never written in the frame that creates its entity (the length is read only for an
  entity holding its snapshot component).
- Test `match.TestAViewersRecordsMakeAReelTheClientReads` records a headless practice match's queued records per tick in a
  `reel.Recorder`, writes the reel, reads it back (every create/update parsed to its exact length) and, with
  `OW_UPDATE_GOLDEN=1`, writes `internal/game/reel/testdata/practice.prp`, the golden the client's `ow_net::game::reel` test reads.
- **Kill cam cut** (`reel.Views`, `match/reels.go`): every player's outbox is wrapped (`reelTap`) so the entity updates and the
  combat-group ordered messages (wire index 2, the kill feed 25004 / 25005; not 25010-25012) and the voice lines it is
  queued are kept per slot for 13 s;
  `RemoteMovements` adds the other bodies' movement records and the viewer's own body's (never sent to its owner). A body's, bot's, pet's, made entity's or moving object's record goes against the newest record of it the client acknowledged, about half the size of a whole one (`Client.relate`, `world.MovementRecordAgainst`); one in 32 goes whole, as does any state with a block or a changed break counter, since the client drops a record whose reference it lacks without a word. A record sent before its entity's Create was acknowledged is no reference: it can reach the client ahead of the Create, which empties the ring (`Client.newRings`). A state the client runs itself goes to other clients told once (`runtime.RemotePayloader`): a chase with no bone at its begin, a running cooldown at its restart, a clip per begin and counter; a client that was not there gets where it stands (`JoinPayload`). The chase's and the cooldown's variable goes bound to that state with its base value under it (`observers.toldValue`), and a binding in an H = 0 frame names its state by its place in the remote-sync nodes (`statescript.Graphs.remotePlace`, the client's). `Match.KillCam`
  cuts the window: the first frame is the snapshot, which first creates every entity the viewer held at that tick and that was
  created earlier (creation order; their update records of that frame dropped), and the messages go in channel 0's entity part of
  the viewpoint's record (`World.View`, 16.3: 1 bit, 32-bit count, from the next payload byte the encoded messages back to back,
  the last one's tail bits only) and its body's (`World.ViewBody`; a view given as the body, the Play of the Game's and a
  highlight's, names the same player). The messages are the viewpoint player's own, whoever's views the records are cut from
  (`Views.CutSaid`): a bot has no game, so its kill cam is cut from its victim's views, and its own combat messages (its hit
  markers, its kill notice) are kept for its slot as a player's are (`Player.QueueReliable`). Tests
  `match.TestABotsKillCamShowsTheBotsMessagesNotItsVictims`, `TestAPlayOfTheGameCarriesItsStarsMessagesInHisPlayerAndHisBody`. Test `match.TestAKillCamIsTheKillersViewFromASnapshot` (Deathmatch, A kills B; goldens
  `reel/testdata/killcam.prp` and `.pieces` for the client). HYPOTHESIS / open: a held entity's create is built when the reel is
  written (current state and tick, not the window's start); Statescript state before the window is only what the create carries;
  the trigger (`combat.Config.KillCamReel`) is still nil.
  A reel key of a body's Statescript (`observers.reelKey`, what a cut opens with of what the viewer's client held) keeps the
  entries that differ by key from the body's previous key, and both tables whole every 64 keys or when a quarter changed
  (`observers/reelkeys.go`); the snapshot is put together when a cut asks for it. Keys that held their snapshots kept 220 to
  278 MB of a 12-player fight's 400 MB for the 13 s; the nodes keep 9 to 13 MB (e2e `TestPerfFight`, 2026-11-25, the sums of
  every client's bytes the same). The nodes hold their entries as bytes (`observers/keywire.go`), many nodes to a block, and the reels
  hold a key as numbers that name its block and place (`reel.keyList`): a garbage collection reads all of that memory that holds
  pointers, and the keys were the most of a match's (15 MB in 78,000 objects, now 2.5 MB in 12,000; 2026-12-28, 40 s of the same fight).
  Tests `observers.TestAReelKeyIsTheSnapshotItNames`, `observers.TestAKeyNodeGivesEveryFieldBack`; `OW_SNAP_CHECK=on` puts every key
  together as it is made and refuses one that is not its snapshot.
- **Shared data and garbage collections** (`internal/settle`): what is decoded once and read by every match until the process ends (graphs,
  assets, entity definitions, skeletons, poses, tables) is copied into blocks without pointers for the collector (`settle.Data`), so a mark does not walk it.
  Nothing may write a pointer into settled data: the collector would not see it. Data that holds a lock, or changes, stays where it is. MEASURED 2026-12-28, a forced
  collection before any match: 174 to 12 MB scanned, 1.37 M to 0.12 M objects, 160 to 10 ms of processor time.
- **Today's Top 5** (`match/highlight.go`, `reel/highlight.go`): every player with a game gets his own best play of the match as a
  saved highlight, by the Play of the Game's own scoring (`potgScore`'s anchors, filtered to the player as the star; the earliest
  of equal ones) and timing (window `[anchor - 10 s, anchor + 2 s]`, cut from his own views 2 s after each new personal best and
  held, `potgCut`). At most one highlight is cut a tick: the play due longest first, none on a tick whose Play of the Game cut is
  due, and the Play of the Game's own bytes when it is the same play from the same views. Only the anchors of the current tick can
  change, so earlier ones are folded into each player's settled best once (`highlightPick`). At game over, after the Play of the
  Game's send (at once with no scored play; 30 s after the game over when none is sent), each player is sent, in order: **25015**
  (a pending highlight: the 0xE0 record of 25012 with a UUID, the score's category,
  Unix seconds (the client prunes a Top 5 highlight a day off its clock), the score, set on the Play of
  the Game's star when it is that play, clear, / the name 25012 uses), **25014** {UUID, HeroData 0x68} for
  every player with a body when it was cut (his own hero first), then a **kind 3** transfer whose 25010
   is the UUID (finds the pending highlight by it; the client lists and writes the file itself) and whose reel's
  section holds the same hero list in its entry array (`reel.WithHeroes`: u32 count, each HeroData JAM coded as 25014,
  the rest of the file unchanged). At the game over every player with a game is sent **25013** {HeroData, seconds} for every
  player with a body (`match.preloadHeroes`, `reel.PreloadHeroes`, kept 120 s): the client's preload of a hero's cosmetics
  without which a Play of the Game or a highlight gave its sprays up (their asset not loaded). One a player a match; a play still waiting for its cut goes when it is cut; nothing goes to a
  player without a game. Kill cam and Play of the Game bytes are unchanged (their section's array stays empty). Measured in the
  headless Deathmatch bench (2026-11-08, 12 players, one play each, `go test -v`): a 12 s cut 4.5 ms (1.7 ms at 4 players, 3.3 at
  8), about 285 KB a reel and 3.4 MB held a match, 3,346 pieces at the match's end besides the Play of the Game's 278 each
  (8 a tick: about 1.1 s a player). Unproven on a client: gap-highlight-menu-playback. Recently Captured: gap-highlight-capture-request.
- **Recently Captured** (`match/highlightcapture.go`): the capture key's request, ClientOutInstance 21622 (`messages.HighlightRequestID`,
  dispatched to `server.HighlightRequester`), is answered at once with **25018** (`reel.Answer`: the request's
  id, the capture's UUID, "Highlight requested!", "Highlights unavailable." when the player's views hold
  nothing, neither flag "Highlight limit reached!" past 3 a round or 36 a match, a round being a playing phase of the mode). An
  accepted request queues a cut of the player's last 12 s from his own views in the Top 5's queue (one cut a tick, none on the Play
  of the Game's tick), which is sent at once as a capture (`sendCapture`: 25015 with, 25014 for every player with a body,
  the kind 3 reel keyed by the UUID), during the match. Measured (12 players, the headless bench, 2026-11-08): a capture cut is
  the same 750-tick cut as a Top 5 one, about 284 KB; 9 to 10.5 ms while three other builds loaded the machine (load average 25
  to 29), where the same cut measured 4.5 ms on a quiet one.

### Replays: the whole match for the Replays tab (`reel.Record`, `match/replay.go`)

Every match records itself whole as one reel file, in its normal play and with no step of its own; `OW174_NO_REPLAYS=on` (a
"parts turned off" switch, read when a match is made) or no folder (`paths.ReplaysIncoming`, default `local/replays/incoming`;
`match.Deps.ReplaysDir`) turns it off.
- **What is recorded**: what the reels' views (`reel.Views`, above) hold and nothing else, the records the kill cam and the
  Play of the Game are cut from: the recording takes no hook in the views; each tick it reads the ticks they gained since
  (`Entities.Window` and the key frames, `Recording.Flush`), and a leaving player's unread ticks before his views are forgotten
  (`Recording.Leave`, `Match.leaveReplay`). Each entity's records are taken from one viewer, its source, so its create, its
  updates, its statescript chunks and its movement are one client's consistent stream. A player's body comes from his own views
  (`RecordOptions.Own`): its create, its H = 0 frames of `observers.ownReel` and its own movement, as the Play of the Game's
  star and a kill cam's killer are cut, so a replay that follows him plays his body as his own reels do. Every other entity
  (another player's player entity, whose own copy carries no statescript in its views, the mode entity, the map's objects, the
  bots) comes from the first viewer told of its create that does not own it; a client's copy of another player's shot that has
  reels is left out (`RecordOptions.Skip`, `projectiles.CopyOf`): every client's views hold their own copy, and the shooter's
  are the ones his body's shot records name (his reels take his shots as the other clients get them, `projectiles/reels.go`).
  A source that leaves hands its entities to another
  viewer that holds them: a destroy in that tick's frame, then that viewer's create, changes since and full statescript chunk
  in the next. Each player's own channel 0 messages of a tick (his hit markers, his kill notices with their On Fire score) go in
  his player entity's record and his body's (`Frame.Carried`, `RecordOptions.Carrier`), the records a reel seen from him
  carries them in, so a playback that follows him is given what his client was; a bot's too, whose messages are kept for its
  reels though it has no views of records
  (`match.TestTheWholeMatchCarriesEachPlayersOwnMessagesInHisOwnRecords`).
- **File** (`reel.Write`'s layout): the 0xa9 header (map, mode, quanta 16, length), the flag 0x02 section (length, first and
  last tick, frames 1..N), then one frame a tick that holds records, numbered from 1, its step the real seconds since the
  frame before (ticks a late server skipped keep their gap). The first frame, and one frame every `reel.KeyEvery` ticks
  after that tick's own delta frame (its own number, step 0), is a snapshot frame (bit 31): the head `Views.Cut` opens a reel
  with (every live entity's create in creation order, its changes since, its statescript as a full chunk), self-contained, so
  a cut of the file at any snapshot frame is a reel the client opens. The client applies a snapshot frame only as the first it
  plays, so a playback runs through the deltas and a seek starts at a snapshot. The writing starts at the first
  tick a player has a body (a file that starts in the empty map before any player shows nothing: the replay fades to black).
  Uncompressed (gap-replay-compression).
- **Cost** (`reel/replay.go`): a frame is encoded on the match's goroutine at the start of the next tick (`Match.stepReplay`,
  before the tick changes what the updates' Build closures read) and goes through a bounded queue (1,024 frames, 8 MB) to the
  match's writer goroutine, which appends it to `<match>.prp.part` and keeps the snapshot frames' index; nothing on the tick
  touches the disk. A full queue or a failed write removes the file. At `match.ReplayMaxBytes` (128 MiB), capture stops before
  a frame would exceed the cap. The frames that fit are saved at match end.
  MEASURED: `reel.BenchmarkTwelveViewersTick` (twelve viewers' reels of twelve bodies'
  movement) 44 to 47 us a tick with the recording, 26 to 29 without, +30 allocations and 2.4 KB a tick; e2e `TestPerfFight` (a
  12-player fight) +45 KB and +267 allocations a tick, the heap after a collection 45 s into the match the same with and
  without (725 MB, so under 1 MB held), the file about 4 MB a minute; its mean tick 10.0 to 12.9 ms with, 11.0 to 11.9 ms without
  (three runs each, interleaved, on a loaded machine: the difference is under the noise).
- **End**: the tick after the game over (the winner is the game over's), or `server.Replayer.EndReplay` when the match is over
  for the server (its players left, it was given up, a restart in place, the server stops: then with a wait of 3 s). The writer
  writes the final header over the first, syncs, closes and renames the file to `<match>.prp`, then `gamehost.ReplaySaved`
  (players with their account, name, team 1 or 2, last hero, bots flagged; Winner 1 or 2, 0 a draw, -1 no game over) goes to the
  lobby through the server's event outbox (`Server.emit`, from the writer goroutine). A recording that never began sends nothing.
  A server's start removes the `.prp.part` files a stopped or crashed run left in the folder (`app.sweepIncoming`); the match
  package's test bench records only when a test asks for it. Tests: `reel.TestAWholeMatchRecordingReadsBackFrameByFrameAsTheClientReadsAReel`,
  `TestTheFirstFrameAndEverySnapshotCreateEveryLiveEntityAndTheViewsHoldTheSame`, `TestABodyIsTakenFromItsOwnViewersViews`,
  `TestASlowDiskBreaksTheRecordingWithoutHoldingTheTick`, `match.TestAWholeMatchRecordingCreatesEveryPlayerInEverySnapshot`,
  `TestEachBodyInTheReplayIsWhatItsOwnPlayersReelHolds`, `TestTheReplayEventCarriesThePlayersAndTheWinner`.

### Replays: whole matches and the Replays tab (`internal/replays`, handlers' `replays.go`, `replayshare.go`)

A match whose whole recording ended reaches the lobby as `gamehost.ReplaySaved` (the recorder writes the reel file off the tick).
`app.applyEvent` hands it to `handlers.GameReplaySaved`, which builds the entry under the state lock (the client's InstanceType from the
queue card: Versus AI, Ranked, Unranked, Ruleset; Custom Game without a card) and moves the file into the store on a goroutine of its
own, then takes the lock again to give each player in the menu its row. A broken recording, or one no account played, is logged and
its file removed.
- **Store** (`replays.Store`, `local/replays/`): one reel file per match under 128 random bits in hex and `index.json` (written
  atomically by the store's own goroutine, so no handler touches a file). Kept: each player's last 10 matches and what someone pinned
  (at most 5 pins an account, the pinned ones within half the cap); over `--replays-mb` the oldest unpinned go. Files the
  index does not name are removed at start. Link codes are 6 letters of `ABCDEFGHJKMNPRSTUVWXYZ23456789` (the client folds I and L
  to 1 and O to 0, the font shows Q like G), one per replay; a code lookup is bounded to 10 a minute per account and per address (not loopback: every game of the PC's own comes from it), and
  20 unknown codes in an hour block that key for the hour.
- **Tab** (lobby group 5894D085, client group CAE25D1B; the client's reads are listed at the top of `handlers/replays.go`): the
  login's 51804 lists every root id 0 to 8 in every region 0 to 8, all at the View route's root; the recent and pinned replays go as a
  51800 row and a 51802 record each before 51807, which holds only the pinned ones (expiry: end + a year; past it the client unpins); 51810 empty; 51812 the
  imported codes, each followed by 51813; 51817 the player's own codes. 51902 is answered first with a 51802 for each row the
  connection holds. SHARE 51903 > 51805 {uuid, 0, code} and the record again with the code field; Import 51904 > 51806
  {typed code, 0, record with typed code} and 51815, or 51806 and 51814 with error 2; PIN 51905 > 51808 and the code lists;
  UNPIN 51906 > 51809 {uuid, 0}. K128 carries the target build number (the Compatible gate), 1/1 flags, 32 zero bytes,
  `r/<id-lo>-<id-hi>/`, and the code.
- **View route** (`replays.Store.Handler`, `--replays-port`, TCP 13728, on the lobby's address: loopback unless `openwatch host`;
  `--no-replays` turns replays off): `GET r/<id-lo hex16>-<id-hi hex16>/manifest.json` and `/<chunk hash>` of a stored replay, 404
  for anything else, 600 requests a minute per address, an IPv6 one counted as its /64 (loopback, where the PC's own games and a proxy on it come from, 6000; past 4096 senders the newcomers share 2400 rather than being refused), the last 8
  streams built kept (512 MB at most, each built once, two at a time). `replays.BuildStream` reads the reel file
  (header, section, frames) and writes manifest.json version 1 by hand (floats with a decimal point for the client's strict reader;
  the header's fields from the file with the section flag cleared and the target build number where the file has 0; instance_id the folder's
  id) and chunks of at least 10 s, each starting at a snapshot frame, each one zstd frame of raw blocks (no compression, standard
  library only) named by its SHA-256. The stream starts at the first snapshot that holds more records than the first one (the first
  player's body), its frames renumbered 1, 2,... and its time at 0. The root's scheme is `--replays-scheme` (http): unproven for
  the 1.74 viewer (gap-replays-view-http). A route reached through a reverse proxy names the proxy's URL instead,
  `--replays-url https://NAME/` (any http or https URL of a folder): the 51804 roots then name it, and the route still
  listens on `--replays-port` behind the proxy.
- **The DLL's allow-list**: `play` allows the game the replay route's loopback port unless `--no-replays`; `--replays-winhttp`
  also lets it open WinHTTP sessions. `join` adds nothing (gap-replays-join).

### Map objects and the mode script

- **The match's own objects run in the server.** `internal/game/mapobjs` runs, as statescript components of their own,
  the placeables the server creates on each map and that run a graph, from the install's graph data
  (`graph.Store.Placed`) with their graphs and variables, and the health-pack pads, from the install's graph data (`packs.Pads`: the placeables of the map's
  entity chunk that run a pad's root graph; the table's pad rows are not read). A placeable runs its graphs when its definition has a statescript component (flag S) and either the match runs the mode's
  graph or none of its graphs takes a game message (the health-pack pads, and the Practice Range's second hero pad, graph 0x26F8: the
  same with or without the mode). The ones that take messages run with the mode script, and which ones is the install's data: every
  placeable of that kind (spawn walls and rooms, doors, the payload cart, lifts,
  control points, the phase ends, the volumes and markers, the objects that only play effects), and what each one is for follows from its
  definition and graphs: a model with hulls makes it a solid, the movement component gets it a record, a route moves it, a graph that
  takes game messages is dropped with the mode's graph if it fails. The objects
  that run no graph but have a model (`graph.Store.Statics`) are created for the clients, with the mode script too, as soon as a
  client's connection is up and before it reports the map loaded. Routes (`path`, read from each map's entity chunk in the install: `graph.Store.Routes`) give a payload or
  a platform its walk as the client computes it. An object's TrackTargets (a spawn room's scans, a pusher's, a point's) lists the bodies of the match within
  its radius that pass its filter, the filter's condition included, which is evaluated for each body as the candidate: the object's world answers what it
  reads about a body (team, place, volume) through the match's search world, the one the bodies' own searches use (`query.Native`).
  A payload's movement state (`STUStatescriptStateParametricMoveTo`, `nodes/route.go`) writes, besides its progress, the two variables the cart's escort bar
  draws from: the route's phase ends as fractions of its length in `CheckpointDistances` (0x1D9E) at every begin, and the distance
  along the route in `Distance` (0x1DF) whenever it changes. What the graph itself last wrote to 0x1DF (where the round placed the
  cart) is the floor the state never rolls back past (`RouteWorld.RoundStart`); the state's own writes are told to the world
  (`WroteDistance`) so they are not taken for the graph's. An object's graph that asks for a voice line (a Criteria action, a
  VoiceLine state) is heard through `mapobjs.SpeechHost`, the match's `speak`, as the bodies' and the mode entity's asks are.
- **The mode's own graph runs on the mode entity** (`internal/game/modescript`). A game mode's record names its graph
  (`graph.Store.Mode`, read from the install: 0xF4A for Assault, Escort and Hybrid, 0xEC2 for Control, 0xF60 for Team
  Deathmatch, 0xF73 for Deathmatch, 0xCE8 for Capture the Flag and so on), and a match runs the graph of its own mode,
  never another mode's (KNOWN-GAPS.md, gap-modes, says what is known of each). The runner's directory holds the map's
  entities the match does not host (a placeable that runs a graph and has no statescript component); the objects above are hosted
  by the match and take their orders from the graph through one signal path (`match/signal.go`). What of the graph reaches
  the players (the mode entity's frames, the controller's graph, the messages to their scripts) reaches them in every match
  that has a runner, with no setting; the mode's order to a body to come back (0x5D1) is the body's graph 0x1CB's, which asks the
  mode for a spawn point that the controller's Respawn puts the body at. The graph decides the stages of a match
  (assemble, setup, the match) and its end (gap-match-end). A match with no runner (a mode whose record names no graph, and
  one whose graph failed) keeps its static mode frame, the hand-written controller and spawn and the match's own countdown;
  the objects whose graphs take no game message, the breakable props and the kill volumes run in it too, and so do the
  changes to the frames and the mover below. The Practice Range's graph (0x13C0) runs, and its clients keep the hand-written
  mode frame (KNOWN-GAPS, gap-modes). The
  mode's world answers
  the graph with the map's objects (what it tells everyone, and the entities by tag) and with the match's bodies (its one-shot entity
  search lists the map's tagged entities and the match's players' bodies and entities, bots and body pets through the entity filters'
  own test, `modescript.World.ListEntities` over `Config.Entities` and `Config.EntityFacts`; the relation classes `STUConfigVarIsHostileTo` and
  `STUConfigVarIsAlliedTo` are answered from the same facts; the spawn managers' point finder `STUStatescriptStateAIPointFinder` ranks the points they register,
  `nodes/pointfinder.go`), and
  the graph's draws come from the match's own seed (the first place of a Control match). On Control the players' spawn
  points follow the round: the spawn manager picks a point of the team's tag of the round's place, and a body the mode calls
  back is put there by the same chain. What the runtime does not model of the mode's or an object's graph is
  written to the server's log, once each.
- **A controller's frames confirm only what the server's own stepping changed.** A body's owner frames are C = 1 at every
  command frame that changes what its client holds: its client predicts it from its input and must be confirmed. A
  frame that changes nothing goes as a plain acknowledgement (C = 0, nothing listed; at most `AckRun` 20 in a row,
  none once a chunk with data is known lost): each C = 1 undoes the client's records, and its abort of a state the
  chunk turns off stamps the frame's start time, which took back the client's own mid-frame end times
  (`driver/delta.go`, `Stream.mayAck`; after earlier tooling). A player's controller (the hero select
  graph on the player's entity) is not: a C = 1 frame makes the client undo it and re-simulate, and while it re-simulates
  it makes and removes no cosmetic entity, so a C = 1 at every frame kept every hero select preview model and left the
  skin label empty (live 2026-10-16). Its frames are C = 1 only when the server's stepping changed what the client holds,
  never for what the component was told from outside its frame (a game message of the client, the mode or another
  entity, a variable the match set, a polled re-check of the world) or what follows from that through the graph
  (`runtime/told.go`). Such a change gets no C = 1 later either: one within 32 frames made the client re-simulate a hero select
  it had just opened, whose preview model then stayed in the match (measured in the game, 2026-12-22). The client undoes the
  records it made of such a change itself, at 40 frames, so what the frame changed goes again around then, with C = 0.
  Each controller frame names a CmFD past the client's own frame, so that no undo plays its key presses again
  (`driver/rollback.go`). The end-to-end check reads every controller frame's C bit (`controller_c1_carries`).
- **Objects are solids.** The objects' shapes are an overlay of the map's collision, one a match
  (`collision.World.WithOverlay`, `match/layer.go`): rays, the ground probe and the bodies' moves meet them. The shapes
  are read from the models of the player's installed game; without the game an object has none and stops nothing. An
  object whose shapes stop shots is created with the shot-candidate word (0x10000 in component 26), a door only while
  its hulls stand where it is shut. A health-pack pad is created with its kind bit (bit 29, `packs.Kind`, a HYPOTHESIS:
  KNOWN-GAPS gap-object-kinds) and carries its placement's target tags from the install, so the entity filters and the
  target searches know it as the client does (an EMP hacks it). The hulls of an object whose graphs play a collision animation (a door) are built from
  the clip of its alias at the time since it began, from the definition's baked samples read from the install
  (`match/slide.go`, `mapobjs.Runner.CollisionClip`, `graph.Store.ClipOf`). Breakable props (`internal/game/breakables`) are solids of the match in place of shapes of the map's
  collision, are in the frames as a field of bits, take damage from hitscan shots, a projectile's direct hit and its
  explosion wherever it explodes (a hit the volley names, its expiry, a detach: `combat.blast`), and leave the world when
  broken. Kill volumes kill a player whose feet are inside one of their boxes, and the map's out-of-world solids one who lands
  in or under them or falls 18 m past their top (`collision.Solids`, MAP-OBJECTS.md, "Kill volumes"). Neither depends on the
  mode script: the Practice Range's 43 props that the server breaks are solids too.
- **Carriers.** A body standing on an object that carries (its definition has the carry marker, and it has a movement,
  idle-animation or platform component or follows a route) is kept in the frame of the node it stands on
  (`mover/parent.go`): the movement record carries the parent entity and the sub-index, which is that node, and the
  body's place in that frame; the parent is taken as soon as the ground probe names it and given up at the second tick
  the probe does not. A statescript's move of a carried body (a dash's step, a relocation) keeps the parent, and the
  place in its frame follows the move (`scriptMoved`). A body's mover asks the match for the standing objects by the
  reach of each move: round the body once a tick, and the whole way of a dash, a slide, a rewind or a fast step
  (`mover.Objects`). Every record of a corrected hero's own body carries state flag 0x01000000, on every map, so that
  the client keeps the orientation and the velocity in the world frame. The mover's ground probe takes
  the ray's ground in the air as on the floor, and the swept disc's only where the ray finds none.
- **Records and faults.** A moving object's movement record is worked out once a tick, the same for every viewer,
  with its velocity (`poseObjects`). An object a route moves has its record in every frame; one that only stands has
  it in every frame of its first second on a client and then once a second, and yields its place in a frame that is
  full, so that no body's record waits behind a door (`standingTurn`, `server.Client.fit`). An object's graphs and the
  mode's are contained where they run and where they are told something: one that panics is logged and dropped, and
  the match goes on (`mapobjs.Runner.contained`, `Match.modeRuns`). The training bots' ways are searched on a world
  the tick never writes (`waysWorld`).
- **Data.** No table of the map objects ships: what the ten tables held is read from the player's install with the graph
  data (`graph.Store.Placed`, `Statics`, `Breakables`, `Routes`, `KillVolumes`, `ModelOf`, `IdlePose`, `Flags`, `ClipOf`).
  DECISIONS.md, D7, says what each held and what reads it now;
  MAP-OBJECTS.md holds the findings in the client that the frames, the records and the shapes rest on, and says which
  of them a run of the game has shown.
- **The version tables.** What the evaluator and the runtime read of a game version that is neither in the install's
  records nor a plain field name comes from three tables shipped in `data/` and embedded (`data/embed.go`): the
  identifiers the code names (`statescript_ids_174.json`, package `script/ids`), the class and fields of each role the VM
  evaluates (`statescript_roles_174.json`, package `script/roles`) and the numbers only the client holds
  (`client_constants_174.json`, package `clientconst`), each entry with its evidence (upstream's PR #67). The match builds
  their names once (`expr.NewNames` in `match/load.go`) and gives them through every component's configuration
  (`runtime.Config.Names`, and the driver's, the made entities', the map objects' and the mode script's configurations);
  a component made without them panics. The ids and roles tables are checked against the install's graphs and the
  client's schema by one test each (`ids/real_test.go`, `roles/roles_test.go`). KNOWN-GAPS.md, gap-version-tables, says
  which entries have no reader and what of the tables our line answers another way.

### Login content

- The login and menu messages the client needs (dynamic configuration, store, arcade, collections, career, events,
  presence, content keys and the rest the base sends at login) are listed message by message in MERGE-LEDGER.md with
  their fields, and each is built from functional data the server owns: identifiers and numbers from the game's data,
  shapes from the client's message catalogue, and server-owned values; or sent empty; or left out. No recorded traffic,
  account identifier, Blizzard host name, token or content key from a recording is shipped. Proof: the client reaches
  the main menu on the rebuilt content (P2). Event content that needs keys only a live service gave stays locked, and
  the gaps file says which.
- What the evidence supports (a read of the base's login against the other sources): the base sends 61 messages at
  login, 39 of them from a recorded 1.68 session, and its dynamic configuration and replay-storage messages name
  Blizzard hosts. Gibraltar's lobby reaches the menu while sending no recorded message: its 51 messages are built from
  the client's own records, account state and constants, and many go out empty. OpenWatch starts from the smallest set
  the evidence supports and adds only what its features need, each built from functional data:
  - the account's hello and player card;
  - the content-key list sent with no keys (the client files three keys from its own data; the rest only
    gate individual assets, such as one hero's holiday skin);
  - the preload list of every hero, skin theme and map header, as identifiers only;
  - the leaver meter with its neutral values;
  - for its features: account features, data centers, the arcade cards built, friends and
    settings.
  Left out: store products and prices, the recorded chat word-filter document, the opaque blobs, and every host in
  the dynamic configuration and the replay storage. Open until runs of the game settle them (run numbers are those of
  the study in the working notes): whether the four-message core alone reaches the menu and what the empty key list
  does to gated items; the form of 55500 (the base and the client's handler disagree); the play cards; the hero gallery
  and loot boxes; presence.

### Accounts, sign-in, kick and ban

- **Accounts are created, and passwords set or changed, only on the server's machine** through the local admin
  surface: the password is typed there, turned into an SRP verifier with a salted slow derivation, and only the
  verifier and salt are stored. No path sends a password or a verifier across a network. Two ways reach the surface:
  `openwatch account create|password` makes the verifier in the command line and sends only that (`account.set`), and
  `account.create` and `account.password` (`openwatch admin account-create|account-password`, or a panel) send the
  password itself over the loopback connection, for a client without SRP code, and the server makes the verifier. In the
  second way the password is in the request and in the server's memory until it is collected, and nowhere else: not in
  the audit entry (which keeps only the arguments an act names), not in any log line or error.
- **Sign-in:** the player's password is typed into their own launcher and never crosses the network nor enters the
  game. The launcher proves it to the server with SRP-6a (over a 3072-bit safe-prime group with a generator of the
  whole group) and both sides derive a session key; the launcher then carries each of the game's login service streams
  to the server inside its own channel sealed with AES-GCM, under keys derived from that session, the channel's index
  and fresh randomness from both ends, with a counter per direction (replayed, reordered or cross-channel frames are
  refused). The server's login service side then knows the account. An unknown account goes through the same exchange, at
  the same cost, and fails only at the proof. A banned or suspended account's right password passes it, and its game's
  login service logon is refused with the client's own screen for it (D46).
- **Sign-in attempts are throttled:** connections being read per source, exchange starts and failed proofs, per account
  and per source address, with growing delays and a temporary lockout, each logged (an account name from the network
  is logged quoted). A relay the operator names (switch `OW174_SIGNON_RELAYS`, a tunnel that brings every remote player
  in from one address) counts each account behind it as a source of its own; the account's limits and lockout hold.
- **The lobby and game links.** The client keys its lobby handshake from the four 64-byte keys of the login service
  referral: k0 keys its own proof, k1 the server's proof (which it checks, failing with code 196824 on a mismatch), k2
  the stream from the server and k3 the stream to it (verified against client behavior as listed in the sources; the directions
  agree with the base's run here on zero keys and a logged run of Gibraltar's server on distinct keys, and which
  attribute fills which key was observed at runtime). The sources send four zero keys, which puts both stream
  keys on the wire in the clear. OpenWatch issues four random keys and a random connection id for every sign-in, keeps
  them by that id, checks the client's k0 proof and answers with the k1 proof, so an observer can derive neither stream
  key and a client that skipped the sign-in cannot reach the lobby; the game link's keys travel inside that stream. A
  sign-in's keys open the lobby again for as long as the sign-in lives (24 hours), with at most two connections at once,
  so that the client can reconnect: they are not used once only. The handshake proves only that the peer holds the keys
  of a connection id: the lobby takes the account from that id's sign-in and ignores any account the login names. An
  unknown id, or keys that are zero or repeat, are refused only after the proof and with the same work, like a wrong
  proof, so a peer cannot tell which ids are signing in; the lobby answers both refusals alike. The lobby caps a frame's
  length near the client's largest messages, the live connections per sign-in, the handshakes in progress per source
  address, and the time from a handshake to its login (30 seconds). The logon's session key is random per sign-in and
  checked at the lobby login. Open until a proof run shows them: the client playing with fresh random keys and
  connection id; what it re-sends after its second login service logon and after a lobby reconnect. The lobby stream
  carries no per-frame integrity check (the client's design).
- **Kick, ban and suspension** are admin acts on the local admin surface; a kick ends the player's live sessions as well as their
  sign-ins, a suspension is a ban until a time, and a new password ends what the old one opened (D37). A ban and a
  suspension are flags of the password record, so they hold only for an account that has a password; a game of the
  server's own PC that plays a name without a record cannot be refused. Every act of the admin surface (accounts, passwords, kicks, bans, settings, switches) is appended to an
  audit log before it runs, each entry carrying the hash of the one before it. The chain shows an entry edited,
  inserted, reordered or removed when an entry follows it, unless whoever edits the file also recomputes the hashes
  after it; it cannot show the last entries removed or the whole file rewritten, so the server writes the log's head
  to its own log at every act. Under the local-peer model a process of the same user can do all of these: the log is
  for accountability and against mistakes, not against the machine's own user. The server checks the chain at start
  and refuses to start on a break, with a repair only for a half-written last line.

### Sanctions: suspension, silence and competitive leaves

A sanction shows in the 1.74 client's own screens and texts; the server only chooses which state and which time the
client is sent. The acts are in ADMIN-PROTOCOL.md (`account.ban`, `account.suspend`, `account.silence`,
`account.comp-suspend`, `account.say`); what is not done or not proven is in KNOWN-GAPS.md (gap-sanctions-password,
gap-silence-flag, gap-competitive-leaves, gap-sanction-letters).

- **Where each one is kept.** A ban and a suspension (an end time, the admin's reason) are flags of the password record
  (`internal/passwords`), next to the admin flag: they decide whether the account may sign in. A silence, a competitive
  suspension, a ban for the competitive season and the count of competitive leaves are in the profile
  (`accounts.Profile`), so they hold for every account and change with play.
- **Retail behaviour, and what is this server's choice.** The competitive ladder (15 minutes, 1 hour, 8 hours,
  20 hours, then the rest of the season) and the cost of a leave (a loss, 50 rating less) are what players measured on
  retail after patch 1.52 (2020-09-15); 1.74 is later, and Blizzard did not publish the numbers. Retail cancelled a
  match that a player left at its start (the game server does, gap-competitive-leaves), and a third season ban in an account's history made the
  competitive ban permanent with a letter (type 5, gap-sanction-letters), which is not built. This server's own values:
  10 matches played to their result forgive one leave (no source gives a number), and the rest of a team may leave 1
  minute after a teammate left (sources say 1 or 2 minutes). All are in `lobby.Settings.LeaveRules` (`accounts.DefaultLeaveRules`).
  A silence refuses General, the match's and the team's chat, team voice and whispers to players who are not friends;
  the group's chat and whispers to friends stay (Blizzard's support text, of the Overwatch 2 era: INFERRED for 1.74).
  The Quick Play leaver meter is the existing 20813 (`accounts.LeaverWindow`).
- **No group leave in a competitive match in play.** The lobby refuses a group leave of a match on a competitive card
  while it is played (`competitiveMatch`, by the game server's Snapshot): the leader leaves alone with its own leave,
  and no member is taken out or counted a leave. Once the game is over (Snapshot `Over`) the end screen's "Leave as
  group" takes the party out, as outside competitive (live 2026-12-06: the client offers it there).

Wire format (verified live on 2026-11-20, two clients on one PC):

- **A refused login** (`rpc.Refusal`, `protocol.LogonRefusal`): AuthenticationClient.OnLogonComplete with
  field 1, the error code, and no other field. With the account's fields beside it the client ignores the code and
  shows only "DISCONNECTED". Under "SORRY, WE WERE UNABLE TO LOG YOU IN." it shows the client's built-in error text for
  0x34 (banned, 07C/4BEF), 0x35 (suspended, 07C/4BF0), 0x39 (locked, 07C/11679, not used), 0x46 ("ERROR:
  BN-112"), 0x48 ("ERROR: BN-114"), and 0x60 ("ERROR: BN-138"). The map from code to text is built into the client, not its
  data. The screen has no place for an end time or a reason, and retail showed neither; the client has no text
  for "banned or suspended". A connected client that the ban or the suspension kicks shows 07C/45AE ("ACCOUNT HAS BEEN
  BANNED.") or 07C/75D8 ("ACCOUNT HAS BEEN SUSPENDED."), then the login screen; its next LOGIN gets the code's screen.
- **20400, a line of the server's own** (`services.SystemLine`): a chat line whose channel has type 1
  and no sender. The client shows it in red with no name, in whatever chat tab is open, in the menu
  and in a match, with any text. Types 2 to 6 show yellow, pink, green, blue and orange, 0 and 7 or more white; the
  flags field changes nothing visible.
- **The Staff room** (`services.Social.Staff`, `handlers/staff.go`): a chat channel of type 2 for the admins alone. The
  client names it "System" and shows it in yellow (054/5); the server cannot change the name. The client keeps one joined
  channel of each type, in the order of the types, and a 20404 takes one out by its type, so the
  room stays through a group and a match. When the chat opens with no channel chosen yet, or with General or Group chosen and
  left since, the client takes the first of the list: for an admin that is the Staff room, before
  Group, Team, Match and General. After Team or Match a state of the client that is not read yet decides.
- **The name in a chat line** (`handlers/gmmode.go`): the client puts the name of the sender record (+0x90 +0x40), up to
  its '#', in the line as rich text, unescaped; only the line's text has its '<' escaped.
  In the parser, `<fgRRGGBBAA>` puts a color on a stack of 8 and `</fg>` takes it off,
  so the bracket after the name has the channel's color again, and the text starts with a color tag of its own.
  `<tx%16llx>` draws a texture as high as the font, without the `<fg>` color. The client copies up
  to 128 bytes before the '#' into a buffer of 128 and then writes the end mark, so a name is 127 bytes at most. It keeps
  the name in its player cache, where it looks up a name the player types: the player's own card
  (20816, then 20817) follows each line with a marked name. A client drops a 20400 of its own player and shows
  the line itself, with the name its player cache has for its own id. So the server gives an admin in GM mode its own card
  with the mark (`Session.OwnCard`, `gamehost.PlayerSpec.OwnTag`) after each message that has its plain one.
- **The restriction table, jam group 0x48151833** (`jamgroups.Restrictions`, `content.Restrictions`). The client
  keeps one table per connection (11 slots) supporting set, get, has (value not 0), clear one, and clear all. Only two
  messages do work:
  - 41604: for each element of the list (u64 value, u32 slot) it sets the
    slot to the value, then raises event 0x38. Slots it does not list keep their value.
  - 41605: clears the named slot (u32).
  - The slot is the kind of restriction plus 1: HasPARSRestriction maps the enum
    STUUXPARSRestriction 0 to 7 to slots 1 to 8. Silence is slot 4, MultipleSuspensionCompBan is slot 8.
  - Slot 4: the chat box shows the silence box in place of the chat input, a white box with a red
    triangle. All ones gives 07C/6C68 ("You have been silenced permanently due to repeated abusive chat or spam
    violations."); another value is the end in Unix milliseconds, divided by 1000 and compared with the client's own
    clock, and while it is in the future 07C/6C67 shows the time left ("You have been silenced for %1$s
    ...", rounded down: 1 hour 59 minutes shows "1 hour"). 41605 of slot 4 removes the box at
    once.
  - Slot 8: both competitive cards are locked with a padlock and 07C/7C8A ("Your account was banned from Competitive
    Play during three or more seasons...", or 7C89 "Indefinitely"), and a
    click does not open them. No slot of the table is known for a ban of one season.
  - The whole table is cleared on login and logout state events, so the login
    sends it again (after the competitive state, before 35500) and each push of the profile sends 41604 and a 41605
    for each slot that does not hold.
- **20811, lobby status** (`content.SilenceFlag`, jam group Lobby 0x1A9879A4): contains a nested status block (u64 and
  boolean flags) plus two voice-control booleans:
  - The silenced boolean drives STUConfigVarIsPlayerSilenced. The login popup graph 0xC75 then opens dialog 05A/5D2 with 07C/6CDC ("FOLLOWING MULTIPLE REPORTS OF ABUSIVE
    CHAT FROM OTHER PLAYERS, WE HAVE SILENCED YOUR ACCOUNT") and ACCEPT (6CDD), unless the session variable 11759 is
    set; ACCEPT sets it, so the popup shows once a game start. Shown at the login of a game started while silenced,
    and at once for a silence set while the game plays. The lobby refuses General chat lines from silenced accounts.
  - The chat-disable boolean is never set.
  - The two voice-control booleans control whether the client can use its mic (Options > Sound > Voice Chat Mic Volume
    and push-to-talk) and output voice volume (Voice Chat Volume). Both are sent on, silenced or not (the lobby refuses a
    silenced player's team channel itself). Verified live 2026-11-25.
  - Slot 4 in the restriction table alone does not drive the popup (a fresh client with only slot 4 set shows the box
    and no popup).
- **36300, the competitive cards** (`content.Ranked`): a card record's suspension-seconds field (f64) is the seconds the competitive
  suspension has left, the same on every card. The cards then show "YOU ARE SUSPENDED: 00:59:40" (the 479E state) and
  count down; an end time sent there shows "20777 DAYS". STUConfigVarIsPlayerSuspendedOrBanned takes the queue from its
  m_optionalRulesetQueueGUID or the current queue, finds its record, and is true when the remaining suspension seconds are
  above 0. The cards' graphs 0x2978 and 0x2932 show 479E for it and
  7C8A for slot 8 above. The client still lets a suspended player pick a role
  and search, so the lobby refuses the queue and tells each member 07C/479E ("Unable to play while suspended
  or banned.") or C85E ("Unable to play while group member is suspended or banned") in a red line.
- **Leaving a match.** The in-match menu graph 0xC1E shows the client's leave dialog 47FD ("WARNING - PENALTIES FOR
  LEAVING", body 457F) in a ranked ruleset when STUConfigVarCanSafelyLeaveRankedMatch is false, else 2D78 ("LEAVING
  GAME. ARE YOU SURE?") or F1C0 (the same with the queue) with 40F9 (penalized) or 4120 (warning) from
  IsPlayerALeaver, which 20813 feeds. At the login, a meter at 4 of 20 leaves shows the client's red
  box "Repeatedly leaving matches early will result in a penalty.".
- **43000, the letters** (`content.Letters`, jam group 0xAFBE5037): [0x30] { u64[2] id, u64 0EB GUID,
   [0x50] {string, string}}`. The receive switch sends 43000 to, the list's only writer: for
  each element it looks up the 0EB and, when the letter has m_autoAcknowledge, sends its 43100 at once; else it
  pushes the element into system 0x64. STUConfigVarGetPlayerNotificationsCount (evaluator) is
  that system's count, and GetNextPlayerNotificationHeaderText reads the head (list, the 0EB
  checked as STUPlayerNotification). The login popup graph 0xC75 shows graph 0x12A5 for it (case 7). Its OK
  pops the head and sends 43100 of jam group 0x1D80BD86 `{ u64[2] id, u64 0EB GUID}`. 43001
  of 0xAFBE5037 ([0x10] {u64, u64}`) does not touch the list. The 0EB GUIDs of 1.74 are
  0x0570000000000001 to 0x0E and 0x10; the types the server gives are in KNOWN-GAPS.md (gap-sanction-letters).
- **The login screen after a lost stream** (D45). When its login service stream ends, the client shows "CONNECTING..."
  and dials again at once; when that fails it shows 0F49 ("SORRY, WE WERE UNABLE TO LOG YOU IN."), a reason line (seen:
  "TIME OUT COMMUNICATING WITH LOGIN SERVICE SERVICES.") and 0F51 ("LOGIN"). LOGIN dials a new stream with the same
  logon as the first. A reset of the lobby's link alone is not seen: the client signs in again by itself in about 4 s
  on a new login service stream. After a reset of the login service link alone the client stays in the menu (measured 2026-11-20, a joined 1.74 client, each link cut by a firewall reject).
- **Found on the way, not used.** 20500 (the hello) shows "PREMIUM IGR BENEFIT", "ORIGIN SKINS UNLOCKED!" and
  "20% XP BONUS" above the menu (Blizzard's internet cafe program); shows a "BUY OVERWATCH" button with box art
  and adds ".1" to the version text (a trial account);, and show nothing on the main
  menu (nothing on the Play screen either). None of them silences. 20814 with its four bools true shows the
  yellow line "Your digital goodies have been successfully claimed.". The server sends all of them false.

### The local-peer model

- Processes of the same user on the same PC are inside that user's trust: they can already read the game's memory.
  OpenWatch still gives them nothing for free: the launcher's login service forwarder accepts only the connection owned
  by the game it started; the server's login service listeners and lobby take a local connection only from a game the
  server serves (D31); the lobby admits only a client that proves k0; the admin socket needs the per-run token.
- Other accounts of the PC are outside it: the folder that holds the admin socket's token, the password records and
  the audit log is the user's alone (D39).

### Hosting for others (`openwatch host`)

- An explicit experimental IPv4 mode (D5): password sign-in and a source URL (D6) are required. Only lobby, game
  and password sign-in listeners use the selected bind address; internal login service and admin remain local.
- The welcome's endpoint/source JSON is authenticated with the password session. The same advertised IPv4/port
  pair is used for the referral, lobby handshake and game handoff. The supported router forward preserves ports.
- Both peers use OWS3. The channel keeps the package ID field for compatibility.
  In this release `join` sends a zero ID. `channelPatched` and `localPatched` return false.
  Install-changing add-ons are historical (D42).
- What has run, and what is open, is in KNOWN-GAPS.md, gap-hosting.

### Voice chat (`internal/voice`, `internal/voiceserver`)

- **Off without `local/voice.json`.** The file's `provider` picks where the 1.74 client's voice library (vivoxsdk 5.18)
  goes: `vivox`, the official Vivox cloud with the operator's own application (`server`, `issuer`, `domain`, `key`), or
  `builtin`, OpenWatch's own voice server. A file with `server` and no `provider` is `vivox`. The operator's side is in
  GUIDE.md, "Voice chat"; what is not shown yet is in KNOWN-GAPS.md, gap-voice.
- **The lobby's part is the same for both** (`internal/lobby/handlers/voice.go`): it answers 51400 with 51500 (login
  credentials: the bare user name `ow<account, 16 hex>`, a login token, the API base) and 51401 with 51501 (a join token
  for the channel's SIP address) for the player's own party, team and match channels only (MERGE-LEDGER row G3; the match's, named after its chat
  {match, 6, 0}, only in a custom game room's match with the room's Match Voice Chat on, while the lobby has the player
  in that chat; a silence takes the player out of its team's and match's rooms), and 51402 with
  one 51502: the record of the member its asks about, and only when that member is in the channel (retail sends one
  member record right after each member it adds; an unasked record came before the member and the client logged it as
  unknown). The tokens are Vivox's shape: `base64url("{}"). base64url(claims). HS256`, claims `iss`, `exp` (90 s), `vxa`
  (`login` or `join`), `vxi` (a counter from the lobby's start in milliseconds), `f` (the user's SIP address), for a
  join `t` (the channel's), and, for a login to a built-in server reached at the host the player dialed, `h` (that
  host; OpenWatch's own claim, not Vivox's).
- **`builtin`** (`app.startVoice`, before the lobby is built; closed with the lobby in `supervise` and on a failed start):
  the server listens on the lobby's bind address: TCP `xmpp_port` (5222), TCP `http_port` (13729) and UDP
  `media_ports` (3850 to 3889, or to 4105 with `public_host`; one port per call, up to 4096 ports). Its public host is `public_host`; a hosted one without it is reached at the host each player dialed for sign-in (`Config.Dialed`: the welcome, the API base, the prelogin's XMPP server and the SDP answer name it, the last from the login token's `h`; an IPv4 address, as a launcher signs in with the address a typed name reached, so the server looks no name up), as the lobby and the game server are; a server for
  this PC alone (`play`, `serve`) is on loopback whatever the file says. The lobby hands the client
  `http://<public host>:<http_port>/api2` as the API base. The key is made once into `local/voice.key` (32 random bytes,
  base64url, created with mode 0600 only when absent, refused when others may read it where the system keeps modes) and
  never logged; issuer `openwatch` and domain `voice.openwatch.invalid` unless the file names others.
- **The server's three parts** (package `voiceserver`, shaped after what Unity's Vivox realm answered real Vivox clients,
  captured 2026-11-07 and 2026-11-08):
  - HTTP: `viv_get_prelogin.php` answers a VCConfiguration whose XMPPServer is the public host (with `Config.Dialed`, the
    IPv4 host of the request's Host header, the address the player dialed) and the XMPP port with
    `tls` false, `DefaultRealm` the domain, the telemetry hosts this server, NeverRTPTimeout 15, LostRTPTimeout 30; every
    other path of `/api2/` gets the API's status OK.
  - XMPP (cleartext): SASL PLAIN with the login token, whose `f` must name the SASL user; stream management; empty roster
    and blocklist; channels are MUC rooms `confctl-g-<issuer>.<channel>@muc.<domain>` joined with the join token as
    `<password>`; the media offer comes as `<invite xmlns='urn:vivox:muc'>` and is answered with an SDP of the
    call's own port.
  - Media: RTP pt 127 carrying the library's frames, each call on a port of its own (below). Every member is told who each sender
    is by roster frames (a frame's size has 10 bits, so a roster of more than about 10 members goes in several frames,
    each entry with its own add or leave; 3 copies in its next three 20 ms slots, behind the voice due there and without the frame's
    marker, as Unity's server packs them; alone in a slot with no voice: as packets of their own, each took a sequence
    number and so 20 ms of everyone's voice at each join or leave; each frame's first copy keeps its room ahead of the
    voice and of any repeat, in the next slot whose packet of 1400 bytes still has room for it: a roster that fits one
    packet (up to 13 members of the game's names) lands whole in the slot after the join, a larger one (14 to 21 members)
    in the two slots after it, and the member hears the members of its later frame 20 ms later (in those slots the
    member, who knows nobody before its roster, gets only the voice that still fits); a repeat that finds the
    slot full waits, at most 10 slots, then keeps its room the same way, one repeat a slot so the voice always has some); a voice frame goes to the others with the speaking flag set (0x0001)
    under each listener's own RTP stream, never back to its sender, the frames of a slot in one packet of at most 1400 bytes
    (below an Ethernet MTU; the game's frames are 91 to 151 bytes, so about 10 talkers at once; more are left out and
    counted); idle frames go nowhere; a ping every 5 s
    under the stream's last sequence number, and a keepalive frame when the call heard no voice in that time (as Unity's
    server: the client plays either one in a voice stream as 20 ms of silence when it takes a number). A call whose game
    sent nothing for LostRTPTimeout (30 s from its last packet, or from the invite when none came; an idle game still
    sends a few packets a second and answers the server's pings) ends, and its game leaves the room unless another of
    its calls is in it, so a game that is gone with its connection still open (PC asleep, network lost) drops out of the
    others' member count. Each call's end line gives its game's longest silence.
- **Calls**: each call has a port of the media range. It takes packets only from the IP of the call's XMPP connection.
  Its first frame latches it when its sender id is no other account's; the call keeps that frame's sender and room ids
  and its RTP stream's SSRC, and only a frame of all of them from another port of the IP moves it (the SSRC reaches only
  the server, so another player behind the same address cannot). A sender id is an account's while it has a call with
  it and for 10 minutes after its last call, then free for another account; nothing is kept across restarts. Anything
  else is dropped and counted.
- **Checks, as the server is open to whoever reaches its ports**: each token is taken once (its `vxi`), with at most 16
  live tokens of one account, 4 per call `calls_per_address` allows of one address, and 4 per port of the range (1024 at
  the least) in all, a principal at its cap refused alone; the lobby answers a session 10 credentials requests of each
  kind a minute (`lobby.VoiceAskBurst`), past it unanswered and logged once a minute. Media and chat
  reach only joined rooms, a client's presence reaches the others with its `<m xmlns='urn:vivox:presence'>` only (the
  server's `muc#user` item is the only occupant data), a call takes packets only from the address of its XMPP connection, 64 connections in all and 8
  per address (more when `calls_per_address` allows more players of 3 calls, at most 32), SASL within 15 s, a stanza at most 8 KiB before the login and 64 KiB after (and 256 elements), 8 rooms
  per connection, at most 3 calls per account (party, team and match), `calls_per_address` (24: 8
  players of 3 calls; a LAN custom game of 18 needs 54) per address and as many in all as the media
  range has ports, at most 32 HTTP requests at once. What a peer can repeat is logged through a
  `logx.Limiter`; a client's string is logged quoted, cut and with any token hidden. `Server.Leave(user, channel)` takes
  an account out of a channel's room and ends its calls there; the lobby calls it (`lobby.VoiceRooms`, from
  `services.Social.Left`, off its lock) for every party, team or match chat channel an account leaves: a party left, removed
  from or logged out of, another party joined, a team move, its game leaving the match, a later match taking its seat.
- **Measured** (Go benchmarks on the build PC under WSL2, 16 threads; a send is a real loopback UDP write). What runs per
  voice frame does no allocation: the datagram is read with its address as a value, the frame copied into its talker's
  slot queue under the room's lock (each queue entry keeps its buffer), and one pacer goroutine per room that has voice
  sends each 20 ms slot, each listener's packet built in its own send buffer from the room's calls (one atomic load, a
  list replaced whole on a join or a leave). XMPP stanzas go to each
  client through an outbox of 256 stanzas and 1 MiB written by the client's own goroutine; what one connection has
  relayed to the others (its presence updates, its messages) is at most 8 KiB as written, escaped once before it goes to
  anyone, and 10 a second with bursts of 20 (the rest dropped, not queued; the sender's own answer to each presence
  update always goes, as its library waits for the update's id), so no single sender can fill another's
  outbox (a burst is 160 KiB, 80 KiB a second after it): no writer waits on a reader, and a client that
  stops reading is dropped. The team of each player comes pushed from the game server (the team chat, above), so what
  runs for every message of a match is a lookup instead of a call to the game server under the lobby's lock, which waits
  for the match's tick; a team the match sets costs its tick 18 ns and one 32-byte event, a push that changes nothing
  costs the lobby 50 ns:

  | path | before | after |
  |---|---|---|
  | a voice frame to 1 / 5 / 11 listeners (the sends) | 10 / 28 / 41-64 us, 3 / 7 / 14 allocs, and 1 more to read | 11 / 26-33 / 41-51 us, 0 allocs, read included |
  | a call's 5 s tick (keepalive + ping) | 35 us, 1 alloc | 20 us, 0 allocs |
  | the roster at a join, room of 12 | 170 us, 85 allocs | 52 us, 2 allocs |
  | a presence update relayed to 11 (writes free) | 14 us, the sender writing each | 15-27 us, handed to each client's writer |
  | an invite answered | 10.9 ms, nearly all the UDP bind of its port (10.5 ms on this host) | same: once per call, off the lobby |
  | a team line's, a 51401's or a 51402's team | a call: 4-7 us and 21 allocs, plus the rest of the match's tick, up to 3 s, under the lobby's lock | 50 ns, 0 allocs (the team's members: 250 ns, 0 allocs) |
  | a 51400 or 51401 answered (a token signed) | 2 us, 28 allocs | same: once per login or join, 10 a minute at most |
  | a leave handed on (Social.Left) | none | 0.4 us, 3 allocs, the leave itself off the lobby |
- **The game's side** (`cmd/openwatch/voice.go`): with voice settings the DLL's request has `http-sessions allow` and
  `wildcard-binds allow`. For `vivox` it adds the server's host, `allow_names`, their addresses at the launch and
  `allow_networks`; for `builtin` it adds one address: loopback for `play`; for `join`, the player's own `public_host`,
  else the address the server names. A remote address gets one entry of every port, so that the range can be any width:
  the tradeoff is that a joining game may reach every port of that one address, the host it joined or one its host named
  that the checks below accepted. This PC's own addresses (loopback too) never get one, as the DLL's filter keeps the
  game off local services such as the admin surface: there the game gets the XMPP and HTTP ports and the first media
  ports, as many as fit the 64 entries next to the request's others, and a voice server on loopback uses only its first
  40 media ports (`voiceserver.LoopbackMediaPorts`, logged). The welcome carries the ports for that.
- **A joining game needs no settings** (`signon.Welcome.Voice`, additive: an old server sends none, an old joiner
  ignores it): the welcome carries the server's voice settings without the key, for `builtin` its host (`public_host`,
  else the host the player dialed) and its ports, for `vivox` its host names (the API server's first) and ranges. A
  joiner's own `local/voice.json` wins over it. What a server names is taken only where it may lead the game: one of
  this PC's own addresses (public or not) only when the player joined this PC itself; else a public address; an
  address that is not public (private, shared such as 100.64.0.0/10, link-local) only when it is the very address the
  player's sign-in reached (`signon.Session.Reached`; a name the player typed is not looked up again, as it may
  resolve elsewhere the second time, and the lobby address is the server's word too); for `vivox` only names' public IPv4 addresses and wholly public ranges.
  Anything else leaves voice off and the request as it was.

### The local admin surface (`openwatch admin...`)

- The protocol (the token file, the request and the reply, the errors, and every act with its arguments and its
  reply) is in `docs/ADMIN-PROTOCOL.md`, written so that a client in another repository can be made from it alone.
  The list of acts and arguments comes from one table, `internal/app/actdocs.go`; a change to an act's arguments or reply
  changes that table and that page in the same commit.

- A command line that talks to the server over a loopback socket with a per-run token; no web page, so no game art
  and no cross-site request to defend against (D36). It manages accounts (create, set password, delete, kick, ban,
  unban, the right to the chat commands that change the game, and what an account owns: items, credits, points, tokens,
  level and loot boxes, `account.give`, `account.take`, `account.balance`), the test switches and test commands, the games
  registered with the server (D40), the map every queue plays (`openwatch admin map NAME|ID`, `none` forces no map, so each queue
  card plays its own maps again (`random`, `off` and `default` are accepted as aliases); also `.forcemap` in chat, for the players allowed the chat commands: an account with a password
  record and the admin flag, `openwatch account admin NAME on`; from anyone else a command is ordinary chat text and
  gets no reply; the chat command writes no audit entry, D36), the accounts' event and hero challenge (one event an
  account; `event-all` also sets the template profile new accounts copy; KNOWN-GAPS.md, gap-login-content), the side an
  account plays in the modes with an attacking and a defending team (`openwatch admin team ACCOUNT attack|defend|none`,
  act `team.set`, and `.team attack|defend|none` in chat: kept in the account's profile, which the matchmaker passes to
  the game server for its next matches, and in its running match the player goes at once to the team the mode's entity
  names for that side, its hero brought back in that team's spawn room; a mode without sides refuses it;
  KNOWN-GAPS.md, gap-team-choice), and reads
  the audit log's head, its entries and its
  chain. It also answers what an add-on such as a web panel needs, as JSON objects: the server's identity and counts,
  the connected players, the running matches (and ends one), the heroes the server knows (GUID, name, role: what the bot act takes) and the hero bots running now with their owner, the end of the log, and the switches as typed settings (every switch marked as a test switch, with its group, description and choices; no hero has a switch of its own). The match's settings are the files the server reads at its start; `matchmaking.json` in the
  repository folder (not tracked) holds each queue card's own `players_to_start`, `fill_running` and `fill_bots` (edited
  by hand, no act sets it) and the maps and modes the operator switched (`pairs`), keyed by the card's id, and a card without an entry
  starts with full teams and plays the maps its data lists.
- The surface describes itself: act `acts` (`openwatch admin acts`) lists every act with whether it changes something
  (is audited) and its arguments, each with its name, whether it is optional and a sentence. The descriptions are one
  table (`internal/app/actdocs.go`) that `admin.Server.Describe` checks against the registered acts when the server
  starts: an act without a description, or a description without an act, stops the start. A client (a panel in
  another repository) reads the list to hide what an older server lacks instead of failing on it.
- `card` takes `fields` (names separated by commas, or `all`) for what a card editor needs without a call per card:
  `modes` (the game modes the card plays, each with its team sizes and how many pairs of a map the server can host in
  it), `competitive` (the queue data's flag), `shown` (how the Arcade shows the card, from `content.Arcade`: `always`,
  `daily`, `event:NAMES` or `never`; the card's key and the Arcade's index share their low 32 bits), `live` (the card
  is in the Arcade and Quick Play messages today of at least one saved account or of the template that new accounts
  copy) and `hostable_why` (the modes no map can host, with the reason: the mode's loading waits for its own script,
  no map lists it, or the maps that list it have no spawn points for it, `catalog.GameMaps.WhyNotHosted`).
  `card=all` gives every card with its pairs in `pair_list`, one reply in place of one call per card.
- `maps` takes `fields` as well: `modes` (the game modes the game plays the map in, main mode first, named as the
  client's map list names them; none for a main menu scene, a lobby, a training map or a custom-game map: the rule is in
  `internal/lobby/matchmaker/played.go`, and the same rule bounds the pairs `card` lists, `card.maps` and `map.set`), `cards` (the queue cards that can host the map, each with whether it plays the map
  now) and `picture` (the GUID of the texture of the map header's `m_loadingScreen`, else its `m_smallMapIcon`, found
  in the player's install when first asked, not at the start: the server keeps no picture and no table of them; a
  client reads the texture through `pkg/casc`). Without an install, or when it does not open, no map has a picture and
  `picture_error` says why; a map whose header does not read only loses its own picture, counted in `picture_error`.
- `events` takes `fields`: `cards` (the Arcade cards the event adds, from `content.Arcade.EventCards`, each with the
  number of its group, a group taking one of the Arcade's seven slots; empty for an event that adds none) and `map_swaps`
  (the maps that have a variant while it runs, from the celebration type's swap table). The event's main menu scene is
  chosen by the client from its celebration id (the `celebration` field); the server holds nothing more of it. `accounts`
  and `players` take `fields` too: `event`, `challenge` and `side`, read from the account's profile (an open account's
  live one, else its file, else the template a new account starts as, without making a profile), each as the value
  `event.set`, `challenge.set` and `team.set` take (`off`, `off`, `none` for none).
- **A card that cannot play the forced map plays its own maps**, so that a match still starts (`Matchmaker.PickMap`:
  the card hosts the map in none of its modes), and says so: the server's log has a warning that names the map and the
  card at each such match, `map.set` answers "NAME (N of M cards cannot play it in their modes and play their own
  maps: ...)", and `changes` lists the cards in `forced_map.cannot_play` (`Matchmaker.CannotPlay`, the same test as the
  pick). `fields=cannot_play` on `map` and `map.set` gives the reply as an object with the list. A chat `.forcemap`
  answers as before and does not list them.
- **The Arcade cards of an event follow from the event's own data**, not from its name: the card groups of its
  celebration type (`typeCards`, keyed by `catalog.Kind*`, which an install add-on's edition has too:
  `lunar_2019` is of the Lunar New Year type), then those of its celebration (`celebrationCards`: the one edition's
  Competitive CTF, and Malevento's two cards, whose event has no type). An event with neither (the scene-only events)
  adds no card. An add-on's event shows its cards only while its change is on the install (`catalog.ActiveEvent`), as
  its record is sent only then. The `events` act (`fields=cards`) and the `shown` field of `card` read the same function.
- `card.maps` takes a list of maps in `map` (separated by semicolons; no map's name holds one) or `all` (every map the
  card can host, in `mode` when one is given), and applies it as one change: every map is checked first and one that
  the card cannot host refuses the whole, so a panel's All / None is one audited act with one saved file and one reply
  (`maps` in the reply, in place of `map`). `all` on a card that can host no map switches nothing and writes no file; it is no error. `match.set` without `card` sets the server-wide number of players to start
  that a card without a number of its own uses (`match` shows it); `fill` is a card's rule, refused there.
- **The map acts describe a map as the server holds it, read-only** (`map.collision`, `map.objects`, `map.routes`,
  `map.volumes`, `match.snapshot`; `internal/app/adminmaps.go`, `internal/game/mapinfo`): any add-on may use them, the map
  viewer draws its server layers from them (the acts' names and fields are the contract). Nothing is
  computed for a reader: the objects and their kinds come from the tables a match is built from (`mapobjs.Table`,
  `graph.Store`, `bots.Table`), the routes from the mover's own (`mapobjs.Routes`, each segment sampled 8 times) with the
  checkpoints a match finds on them (`Table.PhasesEnded`, the rule of `PayloadConfig`), the collision from the cache
  file of the map (`collision.Library.Cache`, built from the install when missing; `Cache.Parts` cuts it by the mask of
  each triangle), and a running match's bodies from `Match.Snapshot`. A reply stays under the 16 MiB a client reads:
  the collision comes in pages of at most 100000 triangles (4.8 MB as base64) and the server keeps the cut of the last
  map it was asked for while its pages are read. A placeable is named by its index in the entity chunk (`Object.Placeable`
  of `mapobjs` is that plus the map's first entity). The kind `point` (a control point) is a HYPOTHESIS: the match names
  no control point, so the rule is a zone plus a graph that shows a presenter, read from the data.
- **What an operator sets stays across a restart** (user, 2026-10-17): the map forced on every queue (`map.set`, and
  `.forcemap` in chat, which goes through the same matchmaker call), the server-wide players to start, and the
  settings, hero and test (`setting.set`, `switch.set`), and the Arcade slots the operator composed (`arcade.set`, `arcade.reset`: a group of cards in place of the game's own in a slot, for every account, sent to the connected clients at once; `internal/content/arcadeslots.go`), and the competitive season every account plays (`season.set`, sent to the connected clients at once; `internal/app/adminseason.go`), are written to `local/operator.json` (`paths.Operator`, the
  server's local folder, the same atomic write as the other files) by `keeper.save` after each change, and read at the
  next start: the settings are set before the game server starts, the forced map and the number go to the matchmaker.
  A queue card's own numbers and pairs stay in `matchmaking.json`. A change that is made but could not be written
  answers "set, but not kept for the next start" with the reason. A kept map that the data no longer has, a setting
  the server no longer takes, or a file that does not read is logged as a warning and left at the default. The act
  `changes` lists what differs from the defaults (forced map, server-wide number, changed settings, cards with
  numbers or switched pairs, the Arcade slots the operator chose, the competitive season), and each row of `settings` carries `changed`: its value is set and is not its default.

### Add-ons (`openwatch admin addons`)

- Optional programs that the server never needs and that reach it only through the admin surface, so a server with
  none installed plays exactly as before. An add-on lives in `addons/NAME/` (git tracks only `addons/README.md`,
  which says how to install one): its own executable and an `addon.json` manifest, `{"name", "description",
  "command", "args", "admin", "icon"}`, where `name` is the folder's name (lower-case letters, digits, `-` and `_`),
  `command` is a path inside that folder and `admin` (default true) says whether the launcher gives the add-on
  `--admin PATH`; a program with its own flag set that does not know that option says `false`; `icon`, optional, is a
  PNG of the folder (square, at most 512 x 512 pixels and 256 KB, found by the rules of `command`) for a window to
  show, read from its header only (`internal/addons/icon.go`) and dropped with a note, never an error, when it fails a
  rule. `addons.json` beside `matchmaking.json` lists the enabled ones, `{"enabled": [{"name": "NAME", "args": ["..."]}]}`, with args that
  replace the manifest's when given; a missing or empty file lists none.
- Args may hold placeholders, filled when the add-on starts from what the server already knows: `{game}`, the install
  folder it reads (the one that holds `data/casc`, found from the local game client executable it was given), `{data}`, its
  `data/` folder, and `{gamedata}`, where the add-on reads what it needs of the game: the install folder when the server
  has one (the same as `{game}`), else the add-on's own folder of the data pack the server reads when `openwatch data
  build` made one (`addons/NAME` in the pack; the server's own `local/cache` is a pack too, so it is
  `local/cache/addons/NAME`), else no value. With `--pack` the server reads that pack alone, so the add-on's folder
  there wins over an install the server also knows (`addons.Config.PackAlone`; the install then only lets a game of
  this PC into the lobby), when the add-on's manifest has a `data` hook: an add-on with only `event_presets` has two
  event files there and nothing to read, so it keeps the install. It is filled per add-on, each time the add-on starts, by `packValues`
  (`internal/addons/data.go`). Any `{word}` in the args that the server has no value for keeps that add-on from starting,
  with a log line naming it; the others start and the server goes on.
- An add-on's manifest may add a `data` hook, in the form of an install hook (`command` inside its folder, `args`,
  `timeout`; only `{game}` and `{out}`): the add-on's own program that writes, from the install, what it reads of it into
  `{out}`. `openwatch data build` makes the core's pack and then runs the hook of every enabled add-on that has one,
  one after another, each into a folder of `<pack>/addons/NAME` made empty first (the folders the core made there before,
  each marked by a file `.openwatch-made-NAME` beside it, are removed first, so the pack holds the data of the add-ons enabled at that build
  and no other; a folder it did not make is never removed or written into, and `--pack` refuses a folder that is not a pack,
  the OpenWatch folder or one that holds it, and the install, `cmd/openwatch/data.go` `refusePack`), with its timeout and
  in a job of its own, its output in the console and `logs/addons.log` (`[addon NAME data]`). A hook that fails or runs out
  of its time is reported, with the exit status and the tail of its standard error, its folder is removed, and the
  core's pack is whole; `pack.json` lists what ran (`addons`: name, made, ok, error; `datapack.Format` stays 1, the
  field being an addition no reader of the pack depends on) and so the folders the pack holds: `datapack.Build` keeps the
  list of the pack it remakes, the add-ons' step replaces it, and `addons.json` is read first so that one that cannot be
  read changes nothing. The core knows no add-on, and what an add-on writes into
  its folder is its own format (`openwatch data build`, `internal/addons/data.go`, `docs/DECISIONS.md` D7), except that
  an install add-on that names `event_presets` also gets two files of the core's own there, after its hook if it has one
  (`internal/addons/packevents.go`, "Add-ons that change the install" below).
- After the admin surface listens, the server starts each enabled add-on as a child process in its folder with
  `--admin PATH` (unless its manifest says `admin: false`) followed by its args, PATH being the admin address file (the file holds the token and is in the
  user's own folder, D39; the token is never on a command line). It gets only the variables a program needs to run
  (on Windows SystemRoot, windir, SystemDrive, PATH, PATHEXT, TEMP, TMP, USERPROFILE, LOCALAPPDATA, APPDATA,
  ComSpec, NUMBER_OF_PROCESSORS, PROCESSOR_ARCHITECTURE; elsewhere PATH, HOME, TMPDIR, USER, LOGNAME, LANG, TZ), so
  no secret of the server's environment reaches it. On Windows every add-on is put in one job object that ends its
  processes when the job's last handle closes, so they end with the server even if it is killed (a child that
  starts before it is put in the job is the one gap). Its output goes to the server's log, each line
  prefixed with `[addon NAME]`. One that cannot start or that ends is logged and the server goes on; nothing restarts
  it. The launcher holds each add-on's standard input open, and an add-on ends when it closes. At the server's stop each
  has its input closed and is interrupted (Windows has no interrupt for another process), and if it has not ended after 3 s
  (1 s where there is no interrupt) it is killed.
- Only the executable that a manifest names, inside that add-on's folder (links followed, no absolute path, no `..`),
  and only when `addons.json` lists it, ever runs. The acts `addons`, `addon.on NAME` and `addon.off NAME` (audited)
  list the installed manifests with their state, and enable or disable one, keeping `addons.json` and starting or
  stopping the process at once. `openwatch addons`, `openwatch addons on NAME` and `openwatch addons off NAME` do the
  listing and the keeping of `addons.json` with the same code and no server, starting and stopping nothing (the next
  start picks the file up; an edit made this way is not an admin act, so it has no audit entry). The launcher knows
  no add-on by name (D4).

### Add-ons that change the install (D42 — historical; removed)

> **Release status:** Install-modifying add-ons (which patched game client files) were removed from the public release. OpenWatch keeps the player's local game client folder strictly read-only and supports only runtime/admin/data add-ons (`addons/README.md`). The notes below are retained solely for historical design context.

- An add-on's manifest may add `hooks` (`apply`, `revert`, optional `status`: a command inside its folder, its args,
  a timeout) and `touches_install` (`modifies`, `adds`, `same_size`: slash patterns relative to the install, matched
  without regard to letter case); such an add-on may have no `command`. Its hooks get `{game}` (the install of the game
  this PC remembers; the journal's install when one is under way, and nothing else is accepted), `{data}` and
  `{state}` (`NAME/state` in the install's record folder, below). A hook runs in its folder with the add-ons' environment, its output in the
  log with `[addon NAME apply]` and the like (`logs/addons.log` for the commands without a server), and in a job of
  its own that is closed when it ends, when its timeout passes (10 minutes unless the manifest says, at most two
  hours) and by the system if the core dies, so nothing it started outlives it. Only one such add-on may be enabled.
- An install add-on may name `event_presets`, a file of its folder with the lobby events its change adds (name,
  celebration, resource key, kind, box, rewards, splash; `catalog.ReadEventPresets`). The server's catalog asks the
  launcher at every use (`addons.PresetFiles`, the journal read again; the file read again when its size or time
  changed): the add-on's presets are offered only while the journal says applied, with no step under way, for the
  install the server reads, and the add-on is enabled. `admin events` lists them with their add-on and whether they are
  available; `event` and `event-all` refuse one that is not, by its name or its celebration, with the reason; a profile
  that names one then runs no event (`catalog.ActiveEvent`). A name or celebration of 1.74's presets is refused. An
  install add-on may also name `package`, a file of its folder with the storage package its change applies (a storage
  package: `casc.PackageID` is its id; a slash path inside the folder, like `event_presets`).
- A server that reads a data pack alone (`--pack`, `addons.Config.PackAlone`) has no install journal to offer these events
  by the pack, and a host without the install or told not to read it never has the change applied. So `openwatch data build` gives
  every enabled add-on that names `event_presets` an implicit data step (`BuildData`, `buildEvents`): the presets file is
  copied into the add-on's folder of the pack as `openwatch-event-presets.json` and the id of the manifest's `package`
  (`casc.PackageID`, hex text; never the package) is written as `openwatch-package-id.txt`, after the add-on's own data hook
  if it has one, and the add-on is listed in `pack.json` like a hook's. With `--pack`, the catalog's add-on events come from
  that pack alone (`addons.Launcher.PackEvents`): an add-on whose folder there holds both files
  is available, in the state `in the pack` (`addons.StatePack`, also its install state in `addon.status` and the add-on
  list when the journal says nothing of it), whether or not the add-on is in the host's own `addons/`, and the id a joined
  game's sign-in says is compared with the pack's (`app.OfferedPackage`). Without `--pack` the journal is the only source,
  as above. The pack holds one add-on's events (D42). The package's id, which `casc` computes by reading the whole
  package, is computed once per package file and kept while its size and modification time stay (`app.packageID`), as
  every joined game's sign-in asks for it; the pack's id file is read up to 256 bytes (`addons.maxIDBytes`).
- Which clients are sent such an event is decided per client, as TripleFault's `Patched` does, with the core's record
  in place of his `.res`. Each sign-in records whether its game has the change of the add-on the server offers events of
  (`signin.Store.IssuePatched`, `rpc.Config.Patched`, `Session.Patched`, `content.Identity.Patched`): the local login service
  RPC says yes when the journal says that add-on is applied (a game of this PC reads this PC's install,
  `Server.localPatched`), and the RPC of joined games says yes when the id in the game's channel equals
  `casc.PackageID` of the package of the add-on the server has applied (`Server.channelPatched`, `AddonPackageID`; a
  server's add-on that names no package never matches, so its events reach this PC's games only). On a server that reads
  a pack alone the id compared with is the pack's, and a game of this PC (reachable with `--pack --game`) counts when the
  journal says the add-on the pack offers is applied on its install with a package whose id is the pack's. The joining
  line of the log says what the game said, what the server offers and whether they match. The flag is read once,
  at the sign-in. `catalog.ActiveEvent(names, patched)` runs an event with `EventDef.Patched` (every preset of an add-on's
  file) only for a client that has it; the login and live messages (38900, 38901 greeting, the Arcade 39802 to 39804, the
  competitive state 36300 to 36302) and the Arcade's slots take the flag from the identity. A client without the change is
  shown, instead of the add-on's event, 1.74's own edition of the same celebration type (`EventDef.Kind`):
  `catalog.Edition(kind)`, the first of `EventPresets` with that Kind (the Anniversary Kind has three, `anniversary`
  being the first, the one with a resource key and the hero challenges), the event def of that preset whole, so the
  record, the greeting, the Arcade's cards and the competitive cards are one consistent 1.74 event; with no preset of
  that Kind (or an add-on event with no Kind) such a client has no event. A raw celebration id of an add-on's event takes
  the Kind of that add-on's preset. `event.set` and `event.all` answer how many connected players lack the change and what
  they see (`catalog.UnpatchedSees`, `without_change`, `sees`, `warning`); a player counts by the flag of the running session
  (`Identity.Patched`), the one its messages are built with. The admin acts read a profile
  as a client with the change would (`withChange`), as they list the events the server can run; an operator's Arcade
  choice of a group only an add-on's events hold does not count for a client without the change: its slot shows the game's
  own group (`Arcade.Slots`). A stock 1.74 event runs for every client.
- Its change is on the install while it is enabled: enabling runs `apply`, disabling runs `revert`. Nothing runs
  while a program whose executable lies inside the install runs. In the server the acts answer at once and the work
  goes on in the background (an apply may take minutes; the admin call waits 60 s); the commands without a server do
  it before they return; a server stopped during one ends its hook through the job, and its next start finishes the
  journal. A `--game` naming another install than the one this PC remembers changes nothing. One lock file beside the install's record folder (`<key>.journal.lock`), held open without sharing, lets one
  program of the PC change the install at a time, whichever OpenWatch folder it runs from (the record and the lock are
  the install's, so a second folder on the same install is told which process holds it and what it does), and goes with
  its holder however it ends.
- The core's own record is kept per install, in a folder of its own outside both the install and the OpenWatch folder:
  `%LOCALAPPDATA%\OpenWatch\install-record\<SHA-256 of casc.InstallPath(install)>` (`app.InstallRecordDir`; the layout and
  the key of TripleFault's `userStorageRoot` and `storageStateDirectory`, PR 70; `OPENWATCH_INSTALL_RECORD` names another
  root, for the tests, the end-to-end run and an odd machine, and a test without it refuses the real folder). So a
  replaced or deleted OpenWatch folder leaves the record, and every OpenWatch folder that points at the install sees the
  same one; `openwatch addons status NAME` prints the folder (`record:`). Its files: `journal.json` (written whole through a synced
  temporary file renamed over it, at every step) with the state (off, applying, applied, reverting, needs repair), the
  step under way, the add-on, the install, its `touches_install`, the record before the apply (every file of the
  install but the shmem pair, with its size and time; `.build.info`, every `.idx`, the configuration files and what
  `modifies` and `same_size` name with their SHA-256 too) and the record after it (adding the SHA-256 of every new
  file); `snapshot/`, a copy of each hashed file of the record before, checked against its SHA-256 (at most 512 MB:
  an add-on that would rewrite more cannot be put back and is refused); `install-manifest.txt`, the install's
  manifest in the format `tools/client.py verify` reads, made from the install by the first full check when it is not
  there (the client's own manifest can be put there instead); and each add-on's `NAME/state`.
- What an older version kept in the OpenWatch folder's `local/addons` is moved to the folder of the install its journal
  names (else its full check's record names, else the one in use), once, by the first program that reads or locks the
  record (`internal/addons/legacy.go`), holding the install's lock: copied into a temporary folder beside the new one with
  every file hashed on both sides, renamed into place, and only then the old folder removed. A cut leaves either nothing
  new or all of it, or two identical places that the next program finishes removing. Two places that differ (two OpenWatch
  folders of older versions on one install, or an older version run again after the move) are refused with what each
  journal says and the folder to delete; nothing is chosen for the user. A record of another install than the one this
  program was started for goes to that install's folder and is not read as this one's. The old folder is not read once
  the move is done. A record folder is per install and an OpenWatch folder's `addons/` and `addons.json` are not.
  A folder that has the add-on installed but not enabled takes the change back at its next launch (disabled means
  reverted, D42). A folder that does not have the add-on installed at all (`addons/NAME` absent: a folder just replaced
  to update, or a second folder on the install) leaves the change on and says so in one line, in the console and in
  `logs/addons.log` (`recoverLocked`): the record explains the change, so its quick check does not flag the install; it
  offers none of the add-on's events (`PresetFiles` and `AppliedAddon` list only installed add-ons); it refuses to enable
  another add-on over it (`otherChange`); and `openwatch addons off NAME`, from that folder too, reverts it from the
  core's own copies (`holdsChange`). A cut apply or revert, and needs repair, are still finished by whichever folder
  starts first, from the core's copies when the add-on is not there.
- The full check keeps a record of what it read, `install-check.json` in the install's record folder (path, size, modification time and
  SHA-256 of every file; the install's folder; the active build key of its `.build.info`; when every file was last
  hashed), written only from an install with no add-on's change on it. The next full check reads again only the files
  whose size or time differ from the record, the files the record has not seen (a file an add-on adds is one), the
  storage's metadata and every file an installed add-on lists in `modifies` or `same_size` (its tool may put the time
  back); every other file is taken as checked with the hash the record holds, which is compared with the manifest as
  before. The files `adds` names are not in the always-read set: `data/casc/data/data.*` also matches the 33 archives that
  were there, 27 GB, and reading them again is what the record is for; an added file is unseen by definition. Size and
  time are enough here because they are what the quick check of every launch already trusts for those files; a rewrite
  that keeps both (a program that sets the time back by hand) or damage under the file system is seen only by
  `openwatch addons verify`, which ignores the record, reads everything and makes it anew, and by the record's age limit:
  one made more than 30 days after every file was last hashed is not used (long, so that no ordinary day sends a switch
  back to the full read; short enough that a failing disk does not go unseen for long). A record of another install or
  build key, one that cannot be read or is not valid, or none, is the full read. On the user's install (665 files,
  27.8 GB) the full read took 71 to 86 s and the next check 20 ms, 36 files read (measured on 2026-10-16).
- Without a record the first full check is made by itself, below the ordinary CPU priority, as `openwatch addons prime`
  (a program of its own, with no window): the server starts it at its start and the launcher window when it opens, only
  when an install add-on is installed, the journal is off, the install has its manifest (the first switch makes it,
  never a program nobody asked) and the game is not running. It holds the install's lock and `check.lock`,
  which says that it runs; an add-on's switch, `verify`, `restore`, a recovery or a launch that finds the install's
  lock held while the check lock is held too waits for it (at most 20 minutes) instead of reading the files a second
  time, and `openwatch addons` and the launcher's page say "checking the game files for the first time". The system's
  background mode (which also lowers the disk priority) was tried: the read of 27.8 GB then did not end in 11 minutes.
- Enabling: what the journal left is finished, the full check runs (every file of the install against the manifest,
  as `tools/client.py verify` does, reading again only what the record above says; it must find no difference), the record before is taken and copied, the journal
  says applying, `apply` runs, and the record after must differ from the one before only inside `touches_install`:
  changed files match `modifies` (at the same size when they match `same_size`), new files match `adds`, no file
  goes, and `data/CASCRepair.mrk` (the client's repair marker) is not there; an apply that changes nothing is not an
  apply. Then the journal says applied. Otherwise the add-on is not enabled and the install is taken back.
- Taking it back (disabling, a refused apply, a restore, a journal left unfinished): the journal says reverting,
  `revert` runs when the add-on is still installed, and the install is compared with the record before (hashed files
  by their SHA-256, the others by size and time). What differs is put back from the snapshot (`.build.info` last, so
  the build it names always has its files), the new files that match `adds` are deleted with the folders made for
  them, and the comparison is made again: equal is off, anything else is needs repair, with the files named. When the
  install is equal, the folders the record before did not have and that are empty are removed too (a revert hook that
  deletes its files may leave the folders the apply made for them).
- At every start of the server and of `play` and `join`, a journal that is applying or reverting is finished: an
  apply whose add-on's `status` says applied and whose change passes the delta check is kept, else it is taken back;
  needs repair is taken back again; applied with the add-on installed here but no longer enabled is taken back (applied with
  the add-on not installed here at all is left on).
- Before a game starts (`play`, `join`): needs repair refuses it; an enabled add-on that is off is applied first;
  an applied one passes the quick check (the files the record hashes, hashed again; every other file by its size and
  time; against the record after), and when the quick check finds a difference the full check runs, the journal says
  needs repair and the game is refused with what differs. The full check also runs on demand
  (`openwatch addons verify`, `openwatch admin addon-verify`), against the manifest with the applied change expected
  as the record after holds it.
- Acts and commands: `addons` lists each install add-on's state (`game files:...` under its line); `addon.status
  NAME`, `addon.verify` and `addon.restore` (audited; restore disables the add-on and takes the install back) and
  `openwatch addons status NAME | verify | prime | restore` without a server.

### Test switches

- Off by default; set only through the local admin surface (and kept in `local/operator.json` for the next start, as
  "The local admin surface" says): no damage, a hero bot spawned, the ultimate's charge set,
  and what the heroes' tests need. Chat commands that change the game are refused to anyone but a local admin.
- One kind: the test switches (`bodyscript.Helps` and the session recording's, `match.SwitchHelp`): traces and recording,
  parts of the match turned off, and experiments; no hero has a setting of its own. The settings act marks them `test`, so
  a panel can keep them out of sight.

## The acceptance list (phase 7; each item PROVEN at HEAD or in KNOWN-GAPS.md with its reason)

| # | Item |
| --- | --- |
| P1 | The launcher refuses a wrong exe, starts the right one and loads the DLL; the DLL's log shows its swaps; a failed policy hook stops the launch before the game runs |
| P2 | Sign-in with the right password reaches the retail main menu on content built without recordings; a wrong password and a banned account are refused; a kicked player leaves; every request any source answers is answered |
| P3 | The game reaches the server's addresses and no other: the DLL logs each refusal; a count of the game's connections by address, taken through the session, shows the rest; the paths the client uses only sometimes (voice, store, patch notes, the news page) are driven during the run |
| P4 | The game's settings go to its own two files; the live game's files are byte for byte unchanged outside an install add-on's applied state, and after its revert equal to the snapshot taken before its apply |
| P5 | The frame rate with the DLL loaded is measured with the login service stream open, by the game's own frame counter (its performance display enabled in the game's own settings file) and by the server's count of client command frames; both show the DLL does not hold it down |
| P6 | Practice Range: load, spawn, hero select, movement on the map's real collision, fire, each ability and the ultimate, a bot hit and killed, the pawn killed and respawned, leave to the menu, exit, for every hero the base proves today; the client's own error log stays empty |
| P7 | Every hero any source has measured passes its recorded keys offline in the master: for each such hero, every state change the key records of the kinds the keys can judge (the client's own states following its own presses) is reproduced; a difference closes only with evidence that it comes from the recording server or from an input the key does not hold. The keys cannot judge aim, movement, projectiles, made entities, bots or variables after first sight: those need their own evidence (P6 and the differential tests) |
| P8 | Two games on this PC, each with its own account, in one match |
| P9 | Each test switch and command does what it says, and is refused to a player who is not a local admin |
| P10 | The admin surface answers on 127.0.0.1 and nowhere else, and `serve` listens nowhere but on 127.0.0.1; `host` needs its advertised address and source URL |
| P11 | The fake client passes in the gate |
| P12 | The game's files hash the same after the runs as before, outside an install add-on's applied state; after its revert they equal the snapshot taken before its apply |

## The order of the ports (dependencies first)

1. Skeleton: the module, `cmd/openwatch` with its subcommands, the gate's Go checks, the DLL's build, the manifest.
2. Foundations of the base (bits, identifiers, vectors, JSON helpers, logging, paths, configuration).
3. The launcher, the DLL's relay with its build check, and the network policy with its fail-closed launch (P1, P3).
4. The login service emulator (sign-in), keeping the client's stream open.
5. The lobby: codec, cipher, framing, handshake, groups, catalog, accounts, services; then the login content rebuilt
   without recordings (P2's menu).
6. The game server in the same process: link, frames, messages, match, hero select, mover and collision, statescript
   runtime, combat, projectiles, bots, notices, stats (P6).
7. The additions: second game, admin surface, audit, test switches, fake client in the gate, accounts and SRP sign-in,
   random referral keys, kick and ban, the host option's refusals.
8. Where evidence shows another source better: the hero runtime (judged against the recorded keys), the mover,
   statuses, made entities, match rules, comms.

## Test plan

- The end-to-end check comes first (`internal/game/e2e`, one test, `TestEndToEnd`; skipped without the install: gap-end-to-end): every
  game mode a queue card hosts, on its first map the server can host, and the Practice Range, each played as a whole
  offline match through the server's own code (`server.NewDetached`, stepped tick by tick at a match time of its own, the
  map's collision loaded before the match is made; the time a datagram is taken at is still the machine's, so two runs may
  differ where it counts; about 1.5 minutes for all 18), with simulated games at the wire that
  connect, load, pick, walk, fire and press each ability and ultimate of Junkrat (the RIP-Tire), Cassidy (Deadeye cancelled
  by secondary fire, rule `join_waits`: a state a join begins comes on only after each of the join's ways in, client),
  D.Va (out of the mech and back), Genji (a hero switch) and Sombra (her stealth, pressed twice, rule `body_concealed`: bit 8 of the body word
  reaches the other game exactly while her own graph's concealing state is on, client; then she walks to the nearest health pack pad, stands in stealth beside it and casts her EMP there: rule `emp_hacks_pack`, every game is sent the pad running the hack's status 0x0B1F with the hacker in its 0x18FC, and rule `detection_takes_no_pad`, the client's mask test on the words the games hold refuses the pad for the stealth's detection); one more run, on King's Row's Hybrid, is one player whose account asked for
  attack and who chooses defend and attack again in the running match (rule `team_choice`), and one more, on the same mode,
  is two players of whom one walks to the map's nearest drop and dies with nothing pressed (rule `death_view`: the dead
  hero's death script read from the chunks as the client reads them, KNOWN-GAPS.md, gap-death-view). Everything the server sent is checked against the client's rules, each named
  with where it was measured in the client: the datagram and body limits, every frame read to its end as the client
  reads it (every entity's statescript chunks too, read and applied by `script/decode` as the client's record reader takes
  them: a run item's node in the owner or the remote width by the record's H bit, client), no record dropped, a movement state only on a definition built with the movement component, and a create
  carrying only components the client builds the definition with (the definitions' components read at run time from
  the install and, with optional local match recordings, from the client's own world in the recorded matches; what no source
  describes is reported as unknown), each voice line a line of its speaker's voice set, a player's controller frame
  C = 1 only when it carries a change and a change confirmed within 40 command frames, and every record of a player's own
  body newer than the newest state the client keeps of it, the create's first, never past the packet's frame and never
  before the body's create (rule `own_record_newer`) and only of a frame the client ran (rule `owner_record_ran_frame`: the
  simulated clients' clocks jump three times, and their records carry their last four commands, so the record steps over the
  frames in between as the client's does; client); no block for an entity the client does not have, no destroy
  of one it does not have and no create of one it has (rule `nothing_left_behind`; the client's handling of a second create
  is not measured, and the retail server's behaviour is not in the recorded matches, which are our own server's, so any stray
  fails the run); no warning in the match's log and no position that is NaN or infinite (rule `clean_log`); a joining game told
  its own entity, then the game struct, and the world's entities after both (rule `load_order`); the
  combat notices naming entities the client has and the kill notice crediting the receiver's
  own body (rule `combat_notices`); on a map with training bots, each bot carrying the spectator bit in its word exactly when it is on the team the
  client holds its own player on, within 1 s of either word changing (rule `bot_allies`: the client lets its player through
  an ally only, as the server's mover does; a bot's word is per viewer and goes out in its create); a ping answered by a pong with its stamps and a game's FIN answered
  FIN|ACK (rule `link_control`); every player given a body of a hero its mode's team may play, and every body out of its spawn room (20 m from where it was made, seen by the other game) within 150 s of the teams being assembled, the players walking by the map's collision meanwhile (rule `body_leaves_spawn`); and, over the whole check, the install's files the same after the runs as before (rule
  `install_unchanged`). A report per run and a summary go to `OPENWATCH_E2E_REPORT` (by default
  `local/e2e`). What it does not check: KNOWN-GAPS.md, gap-end-to-end.
- A session recording, for a fault seen in a live session: with the switch `OW174_SESSION_RECORD` on, the server writes each
  match it makes into a folder of the logs (`internal/game/server/record.go`): the match as the lobby made it, each link's
  keys, every client datagram as it came, every tick with its number and match time, every call of the lobby that changes
  the match, in the order the server goroutine took them, and the hash of every datagram it sent. An offline replay feeds it
  to a detached server with the recording's clock (`Config.Now`, from which every time of the server is read), links
  (`PlanHandoffs`) and tick numbers (`TickAs`), and holds each datagram sent to the recorded hash: on the build that recorded
  it the output is the same, and on a later one the first datagram that differs is where the new code parts from the
  recorded session (from there on the client's recorded answers no longer fit). The e2e check can record its runs
  (`OPENWATCH_E2E_RECORD`). The replayer itself is a tool outside this repository. What is not proven: KNOWN-GAPS.md,
  gap-end-to-end. The state trace (`OW174_STATE_TRACE`) writes each change of what an entity's snapshot sends of a networked
  state, on and off, with the entity and the frame (`driver.StateTrace`), the game mode entity's and the map objects' included
  (a door's, the payload cart's: `observers.SnapshotTracer`).
- The unit tests that remain are few and each meets the project's hard rules for a test (a failure a player or the client would
  see, named above it in a `Catches:` line; an expected value from outside our code; one the end-to-end check cannot
  catch): published vectors (RFC 6455, FNV-1a, PANAMA, Salsa20, the SRP group), vectors made by other implementations
  (the base's, Gamayun's, Gibraltar's, the reference lobby server), client code found at an address, the install's own files
  read at run time (skipped without it), the operating system's behaviour on real processes, and the answer keys. The
  tests that need a recorded lobby session of the retail client, which holds a real account's names and session keys,
  are not in this repository. The kind of every vector file
  (client-recorded, made by an implementation, named, or hand-written) is said in its ledger row, and in the test that
  loads it where that test says it.
- Differential tests where two sources compute the same thing offline (the lobby codec, the PANAMA lobby cipher, the
  AES-GCM game link, the login service messages, the mover, the hero runtime): both run on the same inputs, and every
  difference is settled by client data or recorded as open with both behaviours named.
- Client-recorded oracles: Gibraltar's 332 per-hero answer keys (all 32 heroes; 73 from its public repository and 259
  made by its own key maker from the client logs of its later runs, 12 of them from runs that had two clients, each made
  from its own connection's lines; each holds the client's own running states and
  variables at its first sight of the hero, then every state change per tick with the held buttons; read from the
  live runtime state) and the few client-recorded vectors of each source. A harness ports Gibraltar's key
  reader and comparator, replays each key's buttons into the runtime, and compares the state changes tick by tick and
  graph by graph (graphs, states and variables carry the game's own ids in all three Go runtimes). It cannot judge
  other entities, variables after first sight, aim or movement. The button masks and four line kinds of the keys
  were decoded or written by Gibraltar's own server; those parts are marked as made by an implementation. The client
  that was recorded was playing on Gibraltar's server, not on the original service: where a recorded state follows
  from what that server sent rather than from the client's own logic, the key can carry that server's errors, and a
  difference there is judged with that in mind.
- The gate: format, vet, the tests, the fake client against the lobby on a free loopback port, the content
  rules, and the records: every source file taken into the tree has its origin row in MERGE-LEDGER.md, and NOTICE
  holds every source's copyright line and permission notice.
- The race detector cannot run on this machine (D9). In its place, the phase-8 safety read includes a lock audit of
  every goroutine that shares state (lobby connections, the login service emulator, the matchmaker, the game server's
  loop and the admin socket).

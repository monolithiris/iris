# Using OpenWatch

> This is an independent community project. Blizzard Entertainment and Microsoft do not sponsor or endorse it. All third-party trademarks belong to their owners. You need your own lawfully obtained compatible game client.

Start here for local play, hosting, accounts, data packs and administration. Use [CONNECT.md](../CONNECT.md) for remote players. See [Status](../README.md#status) for the scope of earlier tests.

Every command below is PowerShell, run from your OpenWatch folder (the one that holds `data\` and `build\`).
`openwatch.exe` looks for that folder upward from where you start it and from where the program sits (so `build\` works),
and stops with "cannot find the repository folder" anywhere else.

## Build

For the full build, install Git, Python 3 and Go 1.27.2 or later. Windows also needs the Visual Studio x64 C++ tools. Linux needs MinGW-w64 for the Windows components. See [Linux support](LINUX.md).

For the server alone, run the following at the project root using Go 1.27.2 or later. The Go dependencies must be available locally or downloadable. Keep the executable with the source tree and its `data` directory.

```powershell
go build -trimpath -o build/OpenWatchServer.exe ./cmd/openwatch
```

On Linux use `go build -trimpath -o build/OpenWatchServer ./cmd/openwatch`. In the rest of this guide, use your server executable in place of `openwatch.exe` for server commands. The server-only build does not produce a player launcher or DLL.

For the full build on Windows:

```powershell
python tools/build.py
build\openwatch.exe version
```

`build.py` writes `OpenWatchServer` (Linux server), `OpenWatchServer.exe` and `openwatch.exe` (Windows server,
same program), `OpenWatchLauncher.exe` (Windows launcher), `OpenWatchLauncher` (Linux launcher), and `openwatch.dll`.
On Windows the DLL is built with MSVC. On Linux the DLL is a MinGW play build.
`version` prints the commit the server was built from (with `+changes` when the build had uncommitted changes).
Keep the exe and DLL together when you play: `play` and `join` look for the DLL beside the program.
A program that is still running cannot be replaced, so close the server and the game before a rebuild.

Launcher source is in this snapshot. Optional external add-ons are separate. A ZIP has no Git revision metadata. Record the archive digest separately and use the exact source link for any public host.

## Play on this PC

You need your own lawfully obtained compatible game client install (not launched through the official login service) and an account name, which is only a name:
a game of this PC is recognised by its process and needs no password.

Before running `play`, `serve`, `host`, `join`, or `data build` for the first time, generate your local compatibility profile (strictly read-only, stored in the gitignored `local/client_profile.json`):

```powershell
build\openwatch.exe client prepare --game "<your local game client executable>"
build\openwatch.exe play --game "<your local game client executable>" --account Player
```

This starts the server, then your game against it, and stops the server when the game ends. `--game` is kept in
`local\game_path.txt` for the next start. There is no default account: without `--account` the program stops with
"no account", unless the OpenWatch folder holds a file `default_account.txt` with the name in it (a plain text file you
make yourself; there is none in a clean folder). With it, you can omit `--account`.

Options you may want (the rest are in `build\openwatch.exe play -h`):

- `--locale none|auto|enUS...` the language the game starts in (auto by default).
- `--log-mb N` how much the server log may take in all, 2 to 1000 (6 by default).
- `--max-ram N` the most memory the server may use, in GB, 2 or more (by default half of the PC's, or nine tenths of a container's memory limit when that is less). With less, fewer matches fit:
  the server refuses a new match rather than run out.
- `--no-server` the game joins a server that is already running on this PC (below).
- `--second` and `--instance N` for a second game on the same PC; it needs `--no-server`.

The server log is `logs\openwatch.log`, the game's `logs\dll-game<N>-<date>.log`.

## A server without the game

To run the server without starting a game on this PC, give the path to your existing client. To host on a machine without an installation, first follow [The data pack](#the-data-pack).

```powershell
build\openwatch.exe serve --game "<your local game client executable>" --account Host
```

`serve` listens on 127.0.0.1 only and runs until Ctrl+C. Its enabled add-ons start with it. From another window the
game can use it:

```powershell
build\openwatch.exe play --no-server --account Host
```

and `build\openwatch.exe admin ...` works while it runs ([The admin commands](#the-admin-commands)).

## Memory on a small host

With no match, the server's live heap is about 490 MB when it reads the game install, and about 350 MB with a data pack
(`--pack`) (measured 2026-12-03). Each full match adds about 195 to 205 MB (`matchMemory` in
`internal/game/server/capacity.go`). Most of it is read once for all matches: map collision about 190 MB, the graph data
about 210 MB (its copies decoded as one) and the aim sheets about 145 MB. Matches share it, so it does not grow with them.

The server keeps the graph data in `local\cache` (`graphs-BUILD-dDECODER-DIGEST.json.gz`, made from the install on the
first start), or reads the pack's copy with `--pack`. The aim sheets come from that graph data in both cases, so the
install is not kept open for them. The log says where they came from: `aim sheets: from the graph data (graph data holds
1139)`.

The process's own memory once a collection gives its free pages back is about 0.9 GB from the install and 0.8 GB with a
pack, with no match (measured 2026-12-02).

The process grows up to its memory limit even when it holds less: the collector waits until the heap is five times the
live data (GOGC 400). Without `--max-ram`, the limit is half of the machine's memory, or nine tenths of a container's
limit when that is less. Only a machine whose memory is not known gets 8 GiB.

For a host with 4 to 8 GB:

- Use `--pack`: about 140 MB less with no match. `openwatch data build --pack DIR` makes one, about 1 GB on disk.
- Set `--max-ram` to the machine's memory minus 1 to 2 GB for the system.
- Use `--max-matches` to set a hard count when needed. The default of 0 leaves admission to processor, memory and tick-time checks. See [Sizing a host](#sizing-a-host).
- `--no-replays` keeps no replays and drops their stream cache, which can grow to 512 MB.

In Compose, set `PACK` to the host pack directory. The container reads it at `/game` with `--pack`. Set `NO_REPLAYS=1` to pass `--no-replays` ([docker/compose.yml](../docker/compose.yml)).

## Host for another PC, and join

`host` is `serve` for players on other PCs, and `join` is how they sign in. The two need the same OpenWatch bundle on
both PCs, three forwarded ports on the host and an account with a password for each player. [CONNECT.md](../CONNECT.md)
has all of it: the ports, `Start.cmd`'s two-option menu, the same two commands by hand, and what to check when a
friend cannot get in.

Accounts live on the host and are made there, while its server runs. The password is typed twice, never shown, and only
a verifier made from it reaches the server:

| To | Command |
|---|---|
| make an account | `build\openwatch.exe account create NAME` |
| change its password | `build\openwatch.exe account password NAME` |
| list the accounts that have a password | `build\openwatch.exe account list` |
| let it use the chat commands that change its game and the admins' Staff chat, or not | `build\openwatch.exe account admin NAME on` (or `off`) |
| end its play now | `build\openwatch.exe account kick NAME` |
| send it a red line of the server's own in its chat | `build\openwatch.exe account say NAME TEXT` |
| give it one of the client's own letters (a warning or a thanks for a report), shown at its next login until OK | `build\openwatch.exe account letter NAME chat` (or `sabotage`, `avoid`, `thanks`, `thanks-several`, `thanks-cheating`) |
| see whom it avoids as a teammate and who avoided it, or end its avoids | `build\openwatch.exe account avoids NAME` / `account unavoid NAME [PLAYER]` |
| silence its chat for a time or for ever (`permanent`), or lift it | `build\openwatch.exe account silence NAME TIME [REASON]` / `account unsilence NAME` |
| suspend it from competitive play for a time or the season, or lift it | `build\openwatch.exe account comp-suspend NAME TIME\|season` / `account comp-unsuspend NAME` |
| ban it, or lift the ban | `build\openwatch.exe account ban NAME [REASON]` / `account unban NAME` |
| ban it and its IP addresses (`account unban NAME` lifts both) | `build\openwatch.exe account ban-ip NAME [REASON]` |
| bar one more IP address for a banned account | `build\openwatch.exe account ban-address NAME ADDRESS` |
| suspend it for a time (`7d`, `12h`, `90m`), or lift the suspension | `build\openwatch.exe account suspend NAME TIME [REASON]` / `account unsuspend NAME` |
| delete it (its profile is moved aside, not erased) | `build\openwatch.exe account delete NAME` |

A new name is 3 to 12 letters and digits starting with a letter, as a retail BattleTag; accounts made before this rule
keep their names, and one whose profile was kept without its password signs up again under that name from the launcher.
A launcher older than this rule shows a refused new name as a wrong invitation code: give players the new launcher with
the server. A player signs in with:

```powershell
build\openwatch.exe join HOST[:13726] --account NAME
```

which asks for the password at the console (`--password-stdin` reads it from standard input instead), then starts the
game as `play` does.

## Words in chat

A chat line or whisper with a slur is not delivered, and its sender is told so. A curse word is shown as asterisks to each player
whose "Text Profanity Filters" option for that chat is on, which is the game's default. In a custom game's name, team names and
description and in a group's title both kinds are asterisks for everyone. The lists are in
`internal/lobby/handlers/chatwordlist.go`. Two switches change them, at once and without a restart:

- `openwatch admin switch OW174_CHAT_BLOCK "word1 word2"` refuses more words.
- `openwatch admin switch OW174_CHAT_STAR "word3 -word4"` stars `word3` and leaves `word4` alone.

A minus sign takes a word out of the list. An asterisk at an end stands for any letters (`noob*`),
and an underscore joins the words of a phrase (`uninstall_the_game`). A new value replaces the switch's
old one, so give all your changes each time. Voice chat is not filtered.

A player cannot sign up with such a word in the account name either (`internal/lobby/handlers/badnames.go`). Your own `account create`
takes any name, and the accounts that exist keep theirs. "hell" and "damn" are allowed in a name. A name is also refused when it
hides such a word in others or behind look-alike letters, and when it mixes Latin letters with Cyrillic or Greek ones, which look the
same and would copy another player's name.

## Sizing a host

A host takes a new match only while it has the cores and the memory for it. Past either, the match is refused with "busy"
or "no memory", and the running matches keep their pace. Two numbers decide how many fit.

- **Cores.** A full 12-player match in a fight counts as one core (`fullMatchCores` in `internal/game/server/capacity.go`).
  A core with two hardware threads counts once. The server runs as many Go threads as the machine has hardware
  threads. Measured with 24 full matches on 16 cores: 24 threads skipped 0.5% of the ticks, 32 threads 0.2%, 40 threads 0.3% with
  one tick of 164 ms. Leave `GOMAXPROCS` unset (`TuneGC` in `internal/app/tuning.go`).
- **More matches than cores.** `openwatch admin switch OW174_MATCHES_PER_CORE 1.5` takes 24 full matches on 16 cores instead of 16. The
  values are 1 (the default), 1.25, 1.5, 1.75 and 2. Measured with simulated players on one 16-core machine: 24 matches skipped 0.02 to
  0.04% of their ticks. Another processor can do worse: raise it a step at a time and read the skipped ticks in the log. The memory
  limit and the skipped ticks of the running matches still refuse a new match.
- **Playing on the same machine.** `openwatch admin switch OW174_HOST_PLAYS on` keeps the server to one half of the processor and
  leaves the other to your game. The server then takes new matches for its own cores alone. Turn it off with
  `openwatch admin switch OW174_HOST_PLAYS off`. Both apply within a second, and running matches go on.
- **Memory.** The server counts 650 MB with no match (`baseMemory`) and 205 MB more for each full match (`matchMemory`).
  These are estimates, set from the measured runs below. It takes a new match only while both that count and the live
  heap stay under 60% of its limit (`memoryShare`). The limit is `--max-ram` in GB. Without it, the
  limit is half of the machine's memory, or nine tenths of a container's limit when that is less.

The process grows up to its limit even when the live heap is smaller: the collector waits until the heap is five times
the live data (GOGC 400). So `--max-ram` is what the server will take of the machine. Leave room for the system.

Estimated: the guard's own count, (60% of the limit - 650 MB) / 205 MB, rounded down. Only the 2 and 4 GiB rows were
run (below).

| `--max-ram` | Matches the memory takes (estimated) | Cores for that many |
|---|---|---|
| 2 | 2 | 2 |
| 4 | 8 | 8 |
| 6 | 14 | 14 |
| 8 | 20 | 20 |

The host takes the lower of the two numbers. A 4-core machine with `--max-ram 8` takes 4 full matches. `--max-matches`
caps the count below both.

Measured 2026-12-02 with `tools/capacity.py run` (12 players a match fighting, `LOAD_EVENTS_EVERY=12`, 16 threads on a
16-core machine), from the install, before the aim sheets came from the graph data:

- Under a 2 and a 4 GiB limit, the guard let in 2 and 8 matches and refused the next.
- 8 matches, 4 GiB, 60 s: mean tick 3.83 ms, 0.11% of ticks skipped, the collector 0.38 cores, 3.9 GB of process memory.
- With a 32 GiB limit, 90 s each: 8 matches 3.79 ms and 0.01% skipped; 12 matches 3.99 ms and 0.10%; 16 matches 4.27 ms
  and 0.72%, 8.7 cores. The live heap: 850 MB at 1 match, 2039 MB at 8, 2841 MB at 12, 3787 MB at 16.

The idle install now holds about 140 MB less than in these runs (the aim sheets), so the 650 MB count leaves that much
room from the install.

An admin's match does not wait for room. A full server cancels another match for it, never one that an admin is in, and a competitive
one last. Its players read "This game has been aborted to leave room for an admin session, Sorry!" and go back to the menu. Nothing
of that match counts for them. When no match can be cancelled, the admin reads that there was no room even with priority.

A tick that skips is a hitch the players feel. The guard refuses a new match when the median running match skips more than
2% of its ticks while the machine is busy (`maxSkipped`, `busyShare`).

In Docker, set `MAX_RAM` and `MAX_MATCHES` in the environment ([docker/compose.yml](../docker/compose.yml)). Without
`MAX_RAM`, the limit is nine tenths of the container's memory limit, or half of the machine's.

## Voice chat

Only the PC that runs the server sets voice up; players who `join` it get voice from the server and need no file. On
the server's PC voice is off until `local\voice.json` exists; delete the file to turn it off again. Each player also turns
voice on in the game (Options, Sound). **Host and play** in `Start.cmd` asks whether your players get voice chat and,
on Y (the default), writes `{"provider": "builtin", "media_ports": [3850, 3889]}` when there is no file; N moves the
file aside as `local\voice.json.off`, so with `Start.cmd` answer N instead of deleting it ([CONNECT.md](../CONNECT.md#host)).
**Join and play** sets that written default aside too, so a game that joins takes the joined server's voice chat. The file names a provider. The built-in server is OpenWatch's own and needs
nothing else:

```json
{"provider": "builtin"}
```

It starts and stops with the server. Optional fields: `public_host`, the address or host name players on other PCs
reach it at (by default each player is sent to the host it dialed, as for the lobby and the game); the ports `xmpp_port` (TCP, 5222), `http_port` (TCP, 13729) and
`media_ports` (a UDP range, one port per call, up to 4096 ports; `[3850, 3889]`, or `[3850, 4105]` with `public_host`); and `calls_per_address`, how many
calls one address may hold (24: 8 players, each in a party, a team and the match; players who share an address, as at a LAN custom game of 12 players and 6 spectators, need 54). A host forwards TCP 5222, TCP 13729 and UDP 3850-3889 (or its own ports) to its PC,
as it does the lobby's ports. Those 40 ports carry 40 calls at once. For more, set `media_ports`, count 3 ports for each player
who is online (`[3850, 4105]` for 85 players), and forward the whole range: a call on a port that is not forwarded has no audio. The server takes one voice connection for each port, and at least 64. The first start writes the server's key to `local\voice.key`: keep that file private, as
anyone with it can sign in to voice as any player. Delete it to make a new one.

The other provider is an external compatible voice cloud, with an application of your own:

```json
{"provider": "vivox", "server": "https://<realm>.voice.example.invalid/api2", "issuer": "<issuer>",
 "domain": "<realm>.voice.example.invalid", "key": "<the application's secret>"}
```

`server` must be the classic API endpoint address; the variable `OPENWATCH_VIVOX_KEY` can hold
the key instead of the file. `allow_networks` lists the address ranges of the provider's media servers the game may reach (a
refused connect in `logs\dll-*.log` names one), `allow_names` more host names. A file from before there was a choice, with
`server` and no `provider`, selects the external voice provider.

A joining game takes from the server only a public address, or one that is not public when it is the address the
player joined (a LAN game, or a VPN address such as 100.x). A player can override what the server sends with a
`local\voice.json` of their own (without `key`), for example `{"provider": "builtin", "public_host": "<address>"}`.

## The clean-install check

Before the launcher starts a player's game it checks the player's install against the server's policy, and refuses to
start a game that does not match. It checks:

- every `.exe` and `.dll` of the game, by SHA-256;
- the data archives and their indexes (`data\casc\data`), by SHA-256, and that there is no extra archive or index
  there;
- that there is no other `.exe` or `.dll` anywhere in the install (an injected DLL, a dump, a tool);
- the optional files, such as an auxiliary launcher executable: an install may lack them, but one that is there must match
  the unmodified original copy.

Everything else (logs, settings, shortcuts, text files) is ignored. The first check on a player's PC reads the whole
install (about 28 GB) to hash it; later checks reuse the result.

It is a check in the launcher, on the player's PC: the server never sees the install, so a modified launcher can skip
it. It keeps honest players on the same game files; it does not stop a determined cheater.

**Where the policy comes from**, in this order:

1. `local\clean_policy.json`, the operator's file, when there is one;
2. else one made at start-up from the install `--game` points at (or the one this PC remembers);
3. else none, and launchers skip the check.

**If you use `--game`, that install must be the same game version, and clean, that you expect players to have while
playing.** The policy is made from it, so a different version or a modified file there makes every player's check fail.

At start-up the server logs which policy is in force, one of:

```
[serve] Clean-install check: the operator's file <file>
[serve] Clean-install check: made from the game install (build B), hashing it in the background
[serve] Clean-install check: off: no operator's file and no game install, launchers skip the check
```

and when it is ready, its counts (`ready: N code, M data by hash, K optional, build B`). An operator's file that cannot
be read or is not a valid policy is a `!` line saying launchers get no policy; fix the file and restart.

**Make a policy** from a CLEAN install of the version players have:

```powershell
build\openwatch.exe policy make "<game install folder>" --out local\clean_policy.json
```

Never make it from a dev install with dumps, tools or patched files in it: the policy then requires those files and
locks every clean player out. **Check an install** against a policy (the same check the launcher runs; it lists the
differences and exits 1 when the install is not clean):

```powershell
build\openwatch.exe policy check "<game install folder>" --policy local\clean_policy.json
```

To let players have an extra executable of your choice, add a glob of its path to the file's `allow_extra` (for
example `"_retail_/mytool.dll"`; `**` matches any folders). It is empty in a made policy.

## Add-ons

An add-on is an optional program next to the server that talks to it only through the admin acts; the server starts the
enabled ones and stops them with itself, and plays the same without them. [addons/README.md](../addons/README.md) says
what an add-on folder holds, its `addon.json` and the `{game}`, `{data}` and `{gamedata}` placeholders. The following examples describe separately installed add-ons. This archive ships no panel, map viewer, graph editor or events patch.

```powershell
build\openwatch.exe addons # what is installed, and which are enabled
build\openwatch.exe addons on NAME # enable it; it starts with the server
build\openwatch.exe addons off NAME
```

`on` and `off` need no server and keep `addons.json`. With a server running, `build\openwatch.exe admin addon-on NAME` and
`addon-off NAME` also start and stop the program at once. What an add-on prints appears in the server's log with
`[addon NAME]` in front of it. Windows will not replace an `.exe` that is running: switch the add-on off before you
copy a new version of it in. Add-ons run strictly as companion processes and never modify your local game install.

## The data pack

The server needs the game's statescript graphs, each map's collision and the physics of the map objects. It makes them
from your install the first time and keeps them in `local\cache` and `local\collision`. A **data pack** is the same data
in a folder of its own, so a server can run on a PC that does not have the game installed, or without reading the
install even when it has it. It holds no game file, only what the server reads of them. It is made on your PC from your
install and is yours: do not share it.

```powershell
build\openwatch.exe client prepare --game "<your local game client executable>"
build\openwatch.exe data build --game "<your local game client executable>" --pack "<pack folder>"
build\openwatch.exe data info --pack "<pack folder>"
```

`data build` takes a few minutes the first time and keeps what it has made already; without `--pack` it fills the
server's own `local\cache` and `local\collision`. With `--pack` the folder must be a new or empty one, or a pack made
before: a build writes files into it and replaces the add-on data folders it made before in its `addons\`, so it refuses
a folder that holds other files and no `pack.json`, the OpenWatch folder (or one that holds it, or the installed add-ons'
folders) and the game's install, and says why. A refused build changes nothing. Use the CLI commands above to build and inspect the pack.

**Which add-ons' data goes in.** `data build` then goes through the add-ons that are enabled in `addons.json` at that
moment; a disabled one leaves nothing, even if an older pack had its data.

- An add-on whose manifest has a `data` hook writes what it reads of the install into the pack (for example, menu and
  asset metadata). Without that, it cannot start on a server with no install.
- An add-on that reads the whole install (such as an external map viewer or graph editor) leaves nothing and does not
  start on a server with no install.

How the hooks and these files work is in addons/README.md, "An add-on's data in the data pack".

**Run a server from a pack**

On the destination host, keep the matching profile from `client prepare` in `local/client_profile.json` or set `OPENWATCH_CLIENT_PROFILE` to its private file path. Transfer it securely along with your own pack. Do not publish either file set. Do not copy the whole `local` folder. A pack alone does not supply the required client profile.

The following starts a local server. To accept remote players, use `host` with the correct source URL as described in [CONNECT.md](../CONNECT.md).

```powershell
build\openwatch.exe serve --pack "<pack folder>" --account Host
```

With `--pack` the server reads the game's data (graphs, collision, models) from that pack alone, so the PC needs no
game, and the add-ons with a folder in the pack read it too. If the PC does have the install and you give `--game`, the
install is still used for the lobby's admission of a game of this PC and by an add-on that has no folder in the
pack. `host --pack ...` is the same for a server others join ([CONNECT.md](../CONNECT.md)).

**The `--game` rule.** A game on the host's own PC is let into the lobby by its program, so the server must be told
which program. On a PC without the game, supply the pack and profile described above. Players join from other PCs with `join`. When the game is
on the same PC as a pack server (to try it, say), add `--game "<your local game client executable>"` as well: the server still reads only
the pack, and `--game` only says which game may sign in. Without it a game of that PC cannot enter.

The server's start lines show what it read, for example `[addons] NAME started (process N)`.

## Lobby events

A lobby event is a season's look in the menu: its scene, its welcome screen and its Arcade cards. An account runs one at
a time. They are set with the admin commands, on the host PC, while the server runs:

```powershell
build\openwatch.exe admin events # every event, the one new accounts get, and which are available
build\openwatch.exe admin event ACCOUNT NAME # one account (the hero challenge of its week goes with it; --week N)
build\openwatch.exe admin event-all NAME # every account, and every account made afterwards
build\openwatch.exe admin greet ACCOUNT # show that account's welcome screen once more
```

`off` in place of the name takes the event away. A new event shows when the player is back at the menu; `greet` repeats
the welcome screen without restarting the game, and gives the event's loot box again when it has one. These commands
choose what the menu shows and gives out as rewards; the match queues are set apart (`admin card`, `admin map`,
`admin match`).

**Available events.** The events built into client version 1.74 (`lunar`, `halloween`, `winter`, `anniversary`, `summer`,
`archives`, and the like) work for every compatible 1.74 client without modifying the local game install. See
[CONNECT.md](../CONNECT.md) ("Lobby events").

## The admin commands

`build\openwatch.exe admin -h` lists every command with its arguments; `build\openwatch.exe admin acts` lists the acts
behind them and whether each changes something. They need a running server (`play`, `serve` or `host`): they read
`local\admin.json`, which the server rewrites at each start and deletes when it stops. A few you will use first:

| To | Command |
|---|---|
| see who is connected, and the running matches | `admin players`, `admin matches` |
| end a match | `admin match-end ID` |
| see who aims like a cheat (admins in the lobby also get a notice; nobody is banned by it) | `admin suspects` |
| let new players sign in when the list of sign-ins is full | `admin signins-clear` |
| read the log (last 100 lines, or only warnings) | `admin log`, `admin log 200 warn` |
| see what differs from the defaults and survives a restart | `admin changes` |
| force one map for every queue, or release it | `admin map Gibraltar`, `admin map none` |
| let a queue card start with fewer players | `admin match-set CARD N` |
| list, switch on and off the add-ons | `admin addons`, `admin addon-on NAME`, `admin addon-off NAME` |
| see who changed what | `admin audit` |

Each is run as `build\openwatch.exe admin <command>`. The web panel and the launcher use the same acts, and so can a
program of your own: [ADMIN-PROTOCOL.md](ADMIN-PROTOCOL.md) says how to speak to the surface (the token file, the request
and the reply, every act).

## When something fails

- "no server runs on this PC": `admin` and `account` need a running server (`play`, `serve` or `host`).
- "no account: give --account ...": give it, or make `default_account.txt`.
- "the game ... is not a file": the remembered game path is gone; give `--game` again.
- "cannot find the repository folder": run the program from inside the OpenWatch folder, or from `build\` in it.
- A second `play` or `serve` on the same ports: another server already runs on this PC; use `--no-server` to join it, or close it.
- Hosting problems are listed in [CONNECT.md](../CONNECT.md), "Troubleshooting".

<div align="center">

# OpenWatch

A server for a compatible local game client, with a launcher that plays your own installed copy of the game on it.

[Quick start](#quick-start) · [Guide](docs/GUIDE.md) · [Status](#status) · [Commands](#commands) · [Documentation](#documentation) · [Credits](CREDITS.md)

</div>

---

> This is an independent community project. Blizzard Entertainment and Microsoft do not sponsor or endorse it. All third-party trademarks belong to their owners. You need your own lawfully obtained compatible game client.

OpenWatch provides sign-in, lobby services and match simulation. The launcher loads the OpenWatch DLL into your local client to connect it to a community server. Players must provide their own compatible installation.

## Status

Read [Known gaps](docs/KNOWN-GAPS.md) for limitations and unresolved reports. The [test notes](docs/PROOF.md) and [review](docs/REVIEW.md) describe particular development builds. A past test does not certify this snapshot or a later fork.

Before opening a public server, test a fresh account, joining from a second PC, starting a match and reconnecting with the exact builds you intend to use.

## Sharing this snapshot

This ZIP contains source, build scripts, technical documentation and tests. It includes the source for the server, launcher and client DLL. You must build the programs before using them. The original game client, a prepared data pack, private server state and the development repository's history are not included.

For local play, follow [Quick start](#quick-start). For hosting, see [Host and join](CONNECT.md) and the [license overview](docs/LICENSING.md). Set `--source-url` to the exact source for your running build, accessible without payment or registration.

If you use [Radicle](https://radicle.dev/guides/user), share the repository ID and the revision. Also provide an accessible HTTPS link to that exact source tree or archive. A repository ID alone cannot be used as `--source-url`. Check the link while signed out. See the [seed node guide](https://radicle.dev/guides/seeder) for web access. Never publish your local client profile, server accounts, keys or logs with the source.

## Quick start

You need a lawfully obtained local installation of a compatible game client.

For a full Windows build, install Git, Python 3, Go 1.27.2 or later and Visual Studio with the x64 C++ tools. Run the following commands at the root of the extracted project. Replace the client path and use a local account name.

```sh
python tools/build.py
build/openwatch.exe client prepare --game "<your local game client executable>"
build/openwatch.exe play --game "<your local game client executable>" --account Player
```

The first line builds the server binaries, client DLL, and Windows GUI launcher (`build/OpenWatchLauncher.exe`). For remote community servers, Windows players can run `build/OpenWatchLauncher.exe` directly without running a local server. For local play, the second line reads your local client installation strictly read-only to generate
local compatibility metadata into the gitignored `local/client_profile.json` file (required once per install before
running `data build`, `play`, `serve`, `host`, or `join`). The third starts the server and the game, and remembers the
game's path.

For a full Linux build, install Git, Python 3, Go 1.27.2 or later, MinGW-w64, and Proton/Wine. `build.py` writes
`OpenWatchServer`, `OpenWatchServer.exe`, `openwatch.exe`, `OpenWatchLauncher`, `OpenWatchLauncher.exe`, and
MinGW `openwatch.dll`. Host with `OpenWatchServer` and join under Proton. There is no native Linux client. Steps:
[docs/LINUX.md](docs/LINUX.md). A container for the server alone is in
[docker/](docker/).

For a [server-only build](docs/GUIDE.md#build), use Go directly. A host without a game installation needs both a data pack and the matching client profile. See [The data pack](docs/GUIDE.md#the-data-pack). Supply `--account` at startup unless you created `default_account.txt`.
An x64 Visual Studio developer prompt selects its compiler through `VSINSTALLDIR`; other shells use installation discovery.
Two PCs can play through [CONNECT.md](CONNECT.md)'s two-option launcher (`Start.cmd`). [docs/GUIDE.md](docs/GUIDE.md)
goes on from here: a server alone, accounts, add-ons, the data pack, lobby events and the admin commands.

## Commands

| Command | What it does |
|---|---|
| `client` | Prepare local compatibility metadata (`client prepare --game "<client executable>"`) into `local/client_profile.json` |
| `play` | Start the server and the game on this PC |
| `serve` | Start the server only, on 127.0.0.1 |
| `join` | Sign in to a server with a password and start the game against it |
| `account` | Manage this PC's accounts: passwords, kick, ban |
| `admin` | Use a running server's local admin surface: players, matches, maps, bots, the log, add-ons |
| `addons` | List, enable or disable the installed add-ons |
| `data` | Make the data pack the server reads from your install (graph data, collision), or say what one holds |
| `policy` | Make a clean-install policy from a game install, or check an install against one |
| `host` | Serve IPv4 players on other PCs, with an explicit bind and source URL |
| `license` | Print license, copyright, and non-affiliation notice |
| `version` | Print the commit and license summary |

`openwatch` alone lists them, and `openwatch <command> -h` gives a command's options.

In-game test commands (a local admin only; typed in the game's chat). An admin's chat also has a Staff channel, which the
game calls "System" and shows in yellow. Only admins read it, and nobody else sees a command typed there. TAB changes the
channel; the game opens an admin's chat on Staff first.

| Command | What it does |
|---|---|
| `.bot <hero> [self\|-self] [difficulty] [0\|1]` | Spawn a hero bot 4 m in front of you, on the other team unless `self` is given. The hero is a name, a unique prefix, a full GUID or its last three hex digits; the installed NPCs (for example `179`, the Nulltrooper) are there too, with the robots: Training Bot `16B`, the faster `16E`, Friendly Bot `16C` and `16D`, and the tutorial's `16F` and `170`, which have no gun. A difficulty (`normal`, `hard`, `expert`, `legendary`) gives a mission's unit the health and the damage the game has for it there, in any match: `.bot 1ba expert`. `.bot list` has the units; left out, a unit has its body's own health and its gun's own damage, or its mission's. `1` asks to steer the bot, which is not available yet |
| `.bot list [page]` | List the hero and NPC identifiers the install holds |
| `.bot remove` | Remove the hero bot under your crosshair |
| `.bots off` | Remove every hero bot you spawned |
| `.hero <hero> [player] [difficulty]` | Play the hero, an NPC or a robot, named as for `.bot`; with the start of a player's name, that player of your match plays it. The difficulty is as for `.bot`: `.hero 1ba Xref legendary`. Each has the communication wheel (HELLO and the others); a voice only where the game gives the NPC one |
| `.heal` | Fill your hero's health |
| `.nano [player]` | Nano Boost on you, or on the named player of your match, until the command is used again |
| `.dmgboost` | Mercy's damage boost on you, until the command is used again |
| `.supercharge` | Orisa's Supercharger on you, until the command is used again |
| `.lamp` | Your shots count as shot through Baptiste's Amplification Matrix, until the command is used again |
| `.nocd` | Your abilities have no cooldown, until the command is used again |
| `.infult` | Your ultimate does not run out, and is charged again at once, until the command is used again |
| `.infammo` | Your weapon uses no ammunition, until the command is used again |
| `.pocket <hero> [difficulty]` | Spawn an ally hero or NPC bot that follows you and fights beside you; a support heals you first. `.bots off` removes it |
| `.ally <hero> [difficulty]` | Spawn an ally hero or NPC bot that goes its own way: in a mission it hunts the enemies, in other modes it plays the objective. A support heals its team first. `.bots off` removes it |
| `.map <map> [mode] [players]` | Load a map for you and your group, in one match. `players` is the places of each team; the group must fit. Leave a custom game first |
| `.kick <player>` | End the player's play now; the player can sign in again. A player is an account name or a BattleTag |
| `.silence <player> <time> [reason]` | Refuse the player's chat for a time (`90m`, `12h`, `7d`) or `permanent` |
| `.unsilence <player>` | Let a silenced player chat again |
| `.suspend <player> <hours> [reason]` | Cancel the match the player is in, end its play and refuse its sign-ins for that many hours |
| `.unsuspend <player>` | Let a suspended player sign in again before the time is over |
| `.ban <player> [reason]` | Cancel the match the player is in, end its play and refuse its sign-ins until `.unban` |
| `.unban <player>` | Let a banned player sign in again |
| `.rename <player> <new name>` | Change the name a player shows, in its BattleTag. A player who has that name already gets another one (`Whatever2`). The player signs in as before |
| `.border <player> <level\|off>` | Give a player the border of a level (a new one every 10 levels, a star every 100, a new metal every 600); its own level stays. `off` gives back the border of its level |
| `.resetlevels confirm` | Put every account, new ones too, at level 25, where Competitive Play opens; `.resetlevels` alone says what goes with it. It works in the background |
| `.testban [player]` | Ban a player, or you, for one login: the login after it works again |
| `.endgame [victory\|defeat\|draw\|cheat]` | End the match now: your team wins, loses or draws (left out: a draw). `cheat` cancels it: no result, no replay, and each player reads that a cheater was found |
| `.theme <event\|off>` | Run an event (`halloween`, `lunar`, `winter`, `summer`, `anniversary`, `archives`) for every account; connected players get it at once. `.theme` alone lists every event |
| `.que <mode> [difficulty] [all]` | Search `uprising`, `retribution`, `stormrising`, `junkensteins` or `endless` with your group. The difficulty is `normal` when left out; `all` is All Heroes |
| `.gmmode` | Your name in chat is red with the Overwatch logo, for the others and for you, until the command is used again |
| `.puppet` | Steer the bot under your crosshair: not available yet (docs/KNOWN-GAPS.md, gap-pr79) |

The boosts (`.nano` to `.infammo`) are refused in a competitive match.

An admin's `.map` has priority on a full server: it cancels another match when there is no room, never one an admin is in, and a
competitive one last. A queue, `.que`, the Practice Range, the Tutorial and a custom game of an admin wait for room as everyone's do. The players of the
cancelled match read why, and nothing of it counts for them. An admin also does not wait in the login queue (`--max-signed-in`).

## Add-ons

This snapshot includes the [add-on interface](addons/README.md). A web panel, map viewer and event packs are examples of optional external programs and are not bundled here. See [Add-ons](docs/GUIDE.md#add-ons).

## Development

```sh
python tools/get_staticcheck.py # once: builds the pinned static checker (needs the network)
git config core.hooksPath .githooks # runs the gate on every commit
python tools/gate.py --quick # content rules on what is staged (pre-commit)
python tools/gate.py --staged # full local gate on the index
```

Hooks run content rules on every commit. CI runs format, vet, build, staticcheck, tests, and the DLL as separate stages; see [docs/CI.md](docs/CI.md).
An [end-to-end check](internal/game/e2e) plays every mode offline on the real install when the install is present.

## Documentation

| Document | What it covers |
|---|---|
| [GUIDE](docs/GUIDE.md) | Using it: build, play, serve, accounts, add-ons, the data pack, lobby events, the admin commands |
| [CONNECT](CONNECT.md) | Hosting a server for other players, joining, SSH fallback, and using `OpenWatchLauncher.exe` |
| [INTEGRITY](docs/INTEGRITY.md) | Clean-install checks, default server integrity enforcement, explicit player consent, and privacy guardrails |
| [RELEASE-FEED](docs/RELEASE-FEED.md) | Hosting an Ed25519-signed feed for automatic launcher updates, community server lists, and feed migration |
| [ADMIN-PROTOCOL](docs/ADMIN-PROTOCOL.md) | Local loopback admin protocol and acts |
| [CUSTOM-GAMES](docs/CUSTOM-GAMES.md) · [WORKSHOP](docs/WORKSHOP.md) | Custom game rooms, settings codes, spectators, and Workshop execution |
| [CI](docs/CI.md) | CI workflow: staticcheck toolchain, `build.py`, and one stage per check on PRs and on `main` |
| [docker/](docker/) | Linux server container image |
| [LINUX](docs/LINUX.md) | Native Linux build, Proton join, Docker pointer |
| [STATE](docs/STATE.md) | Where things stand |
| [KNOWN-GAPS](docs/KNOWN-GAPS.md) | What is not done, and why |
| [ACHIEVEMENT-TRIGGERS](docs/ACHIEVEMENT-TRIGGERS.md) | What earns each achievement of the modes that do not play yet |
| [PROOF](docs/PROOF.md) | What runs of the game have shown |
| [DESIGN](docs/DESIGN.md) · [DECISIONS](docs/DECISIONS.md) | How it is built, and why |
| [MERGE-LEDGER](docs/MERGE-LEDGER.md) · [INVENTORY](docs/INVENTORY.md) · [LINEAGE](docs/LINEAGE.md) | What was taken from each source, and from which commit |
| [MAP-OBJECTS](docs/MAP-OBJECTS.md) | The findings the maps' objects rest on |
| [REVIEW](docs/REVIEW.md) | The independent reviews that closed the merge |
| [CONTRIBUTING](CONTRIBUTING.md) · [SECURITY](SECURITY.md) | Contribution and source-hygiene rules, DCO sign-off, build/test steps, and vulnerability reporting |
| [AGENTS](AGENTS.md) | Agent rules; how to write docs and comments (Simplified Technical English) |

## Credits

OpenWatch is developed by the **OpenWatch Team**. See [CREDITS.md](CREDITS.md) for the team and upstream acknowledgments.

## License

OpenWatch is source-available (non-commercial) software under the **OpenWatch Snapshot License, Version 1.0** (`LicenseRef-OpenWatch-Snapshot-1.0`), except where third-party components are marked. See [NOTICE](NOTICE) for third-party terms. Public server operators must offer free, unauthenticated access to the Corresponding Source of their running build via `--source-url` and comply with the non-commercial terms in [LICENSE](LICENSE).

[LICENSE](LICENSE) · [License Overview](docs/LICENSING.md) · [CLA](CLA.md) · [NOTICE](NOTICE) · [REUSE.toml](REUSE.toml) · [SECURITY](SECURITY.md) · [CONTRIBUTING](CONTRIBUTING.md)

## Non-Affiliation and Trademark Notice

OpenWatch is an independent community interoperability project and is **not affiliated with, endorsed by, sponsored by, or connected to Blizzard Entertainment, Inc.** "Overwatch", "Battle.net", "Blizzard", and all original game logos, artwork, and designs belong exclusively to Blizzard Entertainment, Inc. OpenWatch ships no game client files; players must supply their own lawful local installation.

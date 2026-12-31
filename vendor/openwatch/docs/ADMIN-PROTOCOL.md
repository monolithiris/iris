# The admin protocol

A running OpenWatch server takes orders on a loopback port of its own PC: one JSON request and one JSON reply for each
connection, from whoever has the token of this run. `openwatch admin` and `openwatch account` are one client of it. This page is
enough to write another one, in any language: a web panel, a map viewer, a store page. `docs/DESIGN.md` ("The local admin
surface") says why it is made this way.

An order is an **act**. A client asks the act `acts` what the server can do, because an older server has fewer acts. Where this page and `acts` differ,
`acts` is right.

## Finding the server

At its start the server listens on a free port of the loopback address and writes the file `admin.json` in its local folder (`local/` of the
repository folder):

```json
{"address": "127.0.0.1:51234", "token": "9f0c...64 hex digits..."}
```

Both values are new at each start, so read the file again for each call. Only the user who runs the server can read it. When the server ends, the
file goes. A file that is left over from a dead server names a port that does not answer: treat that as "no server runs".

An add-on is given the path of this file by the launcher as `--admin PATH`, unless its manifest says `admin: false`.

A client must not send the token anywhere but to a loopback address, and should refuse a file that another account of the PC owns.

## Request and reply

Connect, send one JSON object, read one JSON object, done. The server closes the connection after its reply.

```json
{"token": "9f0c...", "act": "account.sr", "args": {"name": "Alpha", "queue": "tank", "sr": "2500"}}
```

- `args` is an object whose values are all **strings**, also numbers. It may be left out. An argument the act does not know is ignored.
- A request is at most 64 KiB and must arrive whole within 10 seconds; after that the server closes the connection without a word.

The reply is one line, and has either `result` or `error`:

```json
{"ok": true, "result": {"account": "Alpha", "online": true, "message": "Alpha now has 2500 SR in tank"}}
{"ok": false, "error": "no account is called \"Alhpa\": openwatch admin accounts lists them"}
```

The error texts of the surface itself:

| Text | Cause |
| --- | --- |
| `refused` | the token is wrong |
| `the request is not valid` | it is not JSON, has another form, or an argument is not a string |
| `the request is too long` | it is over 64 KiB |
| `no such act: "NAME"` | the server has no such act |
| `the audit log refused the act: ...` | the entry could not be written, so the act did not run |
| `the server is stopping` | the server ends; the act did not run |
| `the act failed` | a fault of the server; its log has the details |

Every other error text is the act's own. It is for a person to read; do not parse it, except the few beginnings this page names.

The server takes 10 seconds at most to send its reply. A reply is below 16 MiB. Give a call a minute: some acts wait for a running match or read the
game's files, and only one act runs at a time.

The server's log has a line for each audited act that worked, and for each act that failed. A read that works leaves no line, so a panel may ask every few
seconds.

```
12:00:01.250 admin: account.sr done name="Alpha" queue="tank" sr="2500"
12:00:09.800 ! admin: account.sr failed: no account is called "Alhpa": openwatch admin accounts lists them
```

## Rules for all acts

**One at a time.** The server runs one act, then the next. A slow act holds up the others.

**Audit.** An act that changes something is written in the audit log before it runs, with its arguments. A password, verifier, salt, key or token is
never written there. When the entry cannot be written, the act does not run. An entry says that the act was asked for, not that it worked.

**Errors change nothing.** An error means that everything is as it was, with these exceptions, whose texts say what was done:

- an error that begins with `set, but not kept for the next start` (next rule);
- `match.end`, when some of the players could not be sent away;
- `sr.all`, which stops at the first account that cannot be saved;
- `account.delete`, when only its last step failed.

**What a restart keeps.** Accounts and their profiles are files of their own. The forced map, the server-wide number of players to start, the
settings, the Arcade slots, the season and the login limit are kept in `local/operator.json`; a queue card's own numbers and pairs in
`matchmaking.json`. Such a change takes effect first and is written then. When the write fails, the change holds until the server ends and the error begins with
`set, but not kept for the next start`.

**GUIDs** are `0x` and 16 hex digits, capital in replies, in any letter case in arguments. `celebration` and `resource_key` of an event are shorter hex
indexes and no GUIDs.

**Names.** Where an argument takes a name (of a card, map, mode, hero, event), letter case and spaces do not matter, and a name that fits nothing
or several things is refused. Send GUIDs from a program. Maps are the exception: when several maps share a name and only one of them is played in some mode, that one is meant.
An account's name is the same account in any letter case.

**Spaces** round an argument, and the letter case of words such as `on`, `all` or `none`, do not matter to most acts; an account's name must have no spaces round it. Send words as this page writes them.

**Conventions of this page.** `?` after a key means that the key is left out when it has nothing to say. A **text** is a JSON string made for people. A `message` tells what was done and a
`note` what to expect; both are for people too. Times are RFC 3339 in UTC where nothing else is said. Lists have the server's order. Ignore keys you do not know: later servers may have more.

**`fields`.** Some reads can give more than their basic keys: `card`, `maps`, `events`, `players`, `accounts` and `arcade`, and `map` and `map.set`, where it changes the form of the reply.
`fields` is a list of names separated by commas, or `all`. A field that was not asked for has no key.

## The surface itself

### `acts` (reads)

What this server can do.

It takes no arguments.

Reply: `{"acts": [...]}`, by name. A row is `name`, `about`, `audited` (true: it changes something) and `args`, a list of `name`, `optional`, `about`.

```json
{"acts": [{"name": "account.unban", "about": "let a banned account sign in again", "audited": true, "args": [{"name": "name", "optional": false, "about": "the account's name"}]}]}
```

### `changes` (reads)

What an operator changed and a restart keeps, against a fresh server.

It takes no arguments.

Reply: an object with

| Key | Meaning |
| --- | --- |
| `forced_map` | null, or `map` (GUID), `name` and `cannot_play`: the cards that cannot play it and play their own maps, a list of `{card, name}` |
| `players_to_start` | the server-wide number; 0 means full teams |
| `settings` | the settings that are set, rows of `settings` |
| `cards` | the cards with settings of their own: `card`, `name`, `players_to_start`, `fill_running`, `pairs_changed` (a pair of it is switched) |
| `arcade` | the Arcade slots an operator chose: `slot`, `group?`, `name?`; the last two are left out for a slot that was emptied |
| `competitive_season` | the season's number, or 0 for the default |
| `login_limit` | null when the command line's limit counts, else the operator's number; 0 means no limit |

`settings` can hold secrets of the operator, see `settings`.

### `server.info` (reads)

The server's version, start, uptime, listeners and counts of games, matches, players and searchers.

It takes no arguments.

Reply: an object: `version` (the commit), `started`, `uptime_s`, `listeners` (`host:port` texts: `battlenet`, `battlenet_rpc`, `lobby`, `game_udp`,
`password_signin`), `registered_games`, `matches`, `players` (signed in and in the lobby), `searching` (in a queue).

## Players, matches and bots

### `players` (reads)

The connected players.

| Argument | Needed | Meaning |
| --- | --- | --- |
| `fields` | no | more fields of each account, separated by commas: event (the first name of its profile's events, or off), challenge (the name challenges lists, or off), side (attack, defend or none), balance (its level, credits, competitive points, league tokens and loot boxes by type), or all |

Reply: `{"players": [...]}`, by account name. A row:

| Key | Meaning |
| --- | --- |
| `account` | the account's name |
| `name` | its BattleTag |
| `state` | `menu`, `queue` or `match`; a player who is in a match and searches too is `match` |
| `card?` | the queue card's GUID, in a queue |
| `match?` | the match's id, in a match |
| `hero?` | the hero's name, in a match, once there is one |
| `event?`, `challenge?`, `side?`, `balance?` | with `fields`; as in `accounts` |

```json
{"players": [{"account": "Alpha", "name": "Alpha#1234", "state": "match", "match": "0123456789ABCDEF-0123456789ABCDEF", "hero": "Mercy"}]}
```

### `matches` (reads)

The running matches: id, queue card, map and mode (by name and by GUID), phase, time and players.

It takes no arguments.

Reply: `{"matches": [...]}`. A row:

| Key | Meaning |
| --- | --- |
| `id` | the match's id: two halves of 16 hex digits with a hyphen between them. As an argument it is taken in any letter case |
| `label` | a short name, as in the server's log |
| `card?`, `card_name?` | the queue card it was made for; not for a custom game or the Practice Range |
| `map`, `mode` | their names |
| `map_guid?`, `mode_guid?` | their GUIDs |
| `phase` | `playing` when a player is in the world, else `loading` when one is on the way in, else `waiting`. A match that has ended is not listed |
| `elapsed_s` | whole seconds since it began |
| `players` | rows of `account`, `name` (played under), `hero`, `team` (from 1), `state` (`playing`, `loading`, `waiting`) |

### `match.end` (changes something; audited)

Ends a match by sending all its players to the menu. A match without players closes by itself, so it is gone a moment later, not at once. Its players lose it as if they had left. Bots
stay until it closes.

| Argument | Needed | Meaning |
| --- | --- | --- |
| `id` | yes | the match's id, as matches gives it |

Reply: `ended` (true), `id`, `sent_home` (how many players were sent away; those who had left by themselves do not count), `message`.
When some players could not be sent away, the act goes on with the others and then answers with an error that says how many went and how many did not.

### `match.snapshot` (reads)

Where everything in a running match is at this moment, for a program that draws the map.

| Argument | Needed | Meaning |
| --- | --- | --- |
| `match` | yes | the match's id, as matches gives it |

Reply: `match`, `map`, `mode` (GUIDs), `tick`, `entities`. An entity:

| Key | Meaning |
| --- | --- |
| `id` | the entity, `0x` and 8 hex digits |
| `kind` | `player`, `bot`, `pet` or `object` |
| `account?` | a player's account; for others their own name |
| `team?` | from 0 |
| `hero?` | the hero's GUID |
| `position` | `[x, y, z]` in metres, the feet; y points up |
| `yaw` | degrees, 0 looks along +z and 90 along +x |
| `pitch?` | degrees, up positive; left out when 0 |
| `alive` | true or false |
| `health?` | what its health pools hold now, all together; left out for a body without pools |
| `route?`, `ahead?` | for an object on a route (a payload, a platform): the metres it has gone along it, and the direction `[x, y, z]` of the route there |

```json
{"match": "0123456789ABCDEF-0123456789ABCDEF", "map": "0x0000000000000001", "mode": "0x0000000000000002", "tick": 4711,
 "entities": [{"id": "0x00000123", "kind": "player", "account": "Alpha", "team": 0, "hero": "0x0000000000000003", "position": [1.5, 0, -20.25], "yaw": 90, "alive": true, "health": 200}]}
```

### `queue.accuracy` (reads)

How close the role cards' estimated waits came to the real ones, per queue card, pick (damage, tank, support or flex) and priority pass, over the players its matches took in the last day: medians of the shown and real wait, of real minus shown and of the gap, and the share whose wait fell under the minute the card showed.

It takes no arguments.

Reply: An object `{"queue_accuracy": [...]}`. A row is `{card, card_name, pick, pass, players, no_estimate, shown_s, waited_s, bias_s, error_s, kept}`. A player's shown wait is the one role card they picked (with a pass spent on it: its wait with a pass), the shortest of the cards they picked, or the flex card for every role, as the last 56200 before their search gave it; `pick` is `flex` for several roles. `players` counts those whose card showed a wait and `no_estimate` those whose card showed none (left out of the medians). `bias_s` above 0 means the cards promised too short a wait. `kept` is the share whose real wait was under the minute the card drew ("< 3 MINS" for 150 s; past the "> 20 MINS" band, a wait past 20 minutes). At most the last 200 players per row; kept in memory only, so a restart starts them again. Each comparison is also logged at the pop (`[MM] Card ... wait: shown ... s, waited ... s`).

### `suspects` (reads)

The players whose aim over their last matches looks like a cheat's, the likeliest first: two or more signs each. It bans nobody.

It takes no arguments.

Reply: An object `{suspects}` of `{name, strong, signs, mouse, matches, range, presses, last_match, seen, banned, in_lobby}`, the likeliest first. `strong`: three signs, or two from a view that a mouse does not turn; the admins in the lobby get a notice when a player becomes one. `signs` are texts. `mouse` is the percentage of small turns in whole mouse steps, -1 with too few to say (turns through a scope are not counted); a controller and a very low sensitivity give a low one too. `range` is how many of the `matches` were in the Practice Range, where most targets are bots: numbers from there alone say less. `presses` are the fire presses counted, halved at 2,000 with every other number, so that old matches fade. `last_match` is the match's id, as in the names of its recordings.

### `signins.clear` (changes something; audited)

Forget the sign-ins of accounts that are not connected, when the server refuses new ones because it holds its maximum: nobody is disconnected, and a sign-in of the last 10 minutes stays.

It takes no arguments.

Reply: An object `{cleared, left, message}`.

### `heroes` (reads)

The hero table: GUID, name and role.

It takes no arguments.

Reply: `{"heroes": [...]}`: `guid`, `name`, `role` (`Tank`, `Damage`, `Support`).

### `bodies` (reads)

The bodies that `bot` can play: the heroes, and bodies no player can pick, such as training bots and the characters of missions.

| Argument | Needed | Meaning |
| --- | --- | --- |
| `kind` | no | hero: only the playable heroes; npc: only the NPC bodies (left out: all) |

Reply: `{"bodies": [...]}`: `guid`, `name`, `role?`, `npc` (true for a body no player can pick), `body?` (such a body's entity record). Several of them can share a name; take those by
GUID.

### `bots` (reads)

The hero bots that players put in the running matches.

| Argument | Needed | Meaning |
| --- | --- | --- |
| `account` | no | only the bots of this account |

Reply: `{"bots": [...]}`: `account` (who asked for it), `name` (the bot's), `hero`, `match`, `entity` (8 hex digits without `0x`). An account without bots gives an empty list.

## Test acts in a running match

These are tools for a developer. Each one wants its account in a running match, waits up to 10 seconds for the game server, and is audited with all its arguments; `start` and `match.join`
want a connected account that is in no match.

### `bot` (changes something; audited)

Puts a bot in the account's match. A match takes at most 8. A place in the enemy's spawn room is refused.

| Argument | Needed | Meaning |
| --- | --- | --- |
| `account` | yes | the account's name |
| `hero` | yes | a hero's or an NPC body's name or GUID, as bodies lists them |
| `mode` | no | words joined by commas: passive: the bot has no AI, it stands and never fires (a test target); ally: on the account's own team; follow: it walks after the account to 2.5 m and still fights (ally,follow: an escort that revives); enemy: the default |
| `place` | no | X,Y,Z: the bot's feet there; AHEAD[,RIGHT]: metres along the account's facing and to its right; on the floor below, facing the account (default: the first free spot ahead) |

`mode` is one word or several joined by commas: `enemy` (the default), `ally`, `passive` (no AI, it only stands there), `follow` (it walks after the player to 2.5 m and still fights).
`place` is `X,Y,Z`, or `AHEAD[,RIGHT]` in metres from the player; without it the bot stands on the first free place about 4 m ahead.

Reply: `entity`, `name`, `hero`, `team` (from 1), `match`, `position`.

### `bot.press` (changes something; audited)

Make a bot the account spawned hold buttons through its own command, as a player presses them, so its body's statescript takes them (abilities, fire, ultimate).

| Argument | Needed | Meaning |
| --- | --- | --- |
| `account` | yes | the account's name |
| `buttons` | yes | the command's button bits, hex or decimal: 0x01 fire, 0x02 secondary, 0x08 ability 1, 0x10 ability 2, 0x20 ultimate, 0x40 jump, 0x80 crouch, 0x800 melee |
| `ticks` | yes | how many ticks to hold them, 1 to 3600 |
| `bot` | no | last (default: the last the account spawned), enemy, ally (the last of that team) or an entity id |
| `face` | no | player (default: aim at the account's hero every tick), keep (its own facing) or a yaw in degrees to turn to and keep |
| `walk` | no | forward,right: the command's throttles while it holds, -127 to 127 (left out: it stands) |

Reply: the bot, as `bot` gives it.

### `ult` (changes something; audited)

Fill the ultimate of the account's hero.

| Argument | Needed | Meaning |
| --- | --- | --- |
| `account` | yes | the account's name |
| `share` | no | the share of its cost to charge, a number (1 when left out) |

Reply: `hero`, `charge`, `cost`.

### `bot.ult` (changes something; audited)

Fill the ultimate of a bot the account spawned.

| Argument | Needed | Meaning |
| --- | --- | --- |
| `account` | yes | the account's name |
| `bot` | no | last (default), enemy, ally or an entity id |
| `share` | no | the share of its cost to charge, a number (1 when left out) |

Reply: as `ult`, for the bot.

### `bot.hurt` (changes something; audited)

Take the pools of the account's bots down to a share of their maximum, as a hit with no attacker (a heal test's hurt targets).

| Argument | Needed | Meaning |
| --- | --- | --- |
| `account` | yes | the account's name |
| `share` | no | the share of the maximum pools left, 0 to 1 (0.5 when left out); 0 kills, a teammate bot by one of the account's enemy bots when there is one |
| `bot` | no | every bot the account spawned (default, or last), enemy or ally (every one of that team) or an entity id |

Reply: a list of the bots, as `bot` gives them.

### `bots.remove` (changes something; audited)

Take the bots the account put in its match out again.

| Argument | Needed | Meaning |
| --- | --- | --- |
| `account` | yes | the account's name |

Reply: a JSON number: how many went.

### `hero` (changes something; audited)

Pick a hero for the account's player as its hero select's pick (game message 1361) would, so its game is sent what a real pick sends; a dead player gets it at the respawn.

| Argument | Needed | Meaning |
| --- | --- | --- |
| `account` | yes | the account's name |
| `hero` | yes | a hero's name or GUID, as heroes lists them |

Reply: a text. An NPC body is refused.

### `start` (changes something; audited)

Start the Practice Range, the Tutorial or a map for a connected account, as its menu or the .map command would.

| Argument | Needed | Meaning |
| --- | --- | --- |
| `account` | yes | the account's name |
| `what` | yes | practice, tutorial, or a map as .map takes it (name, part of it, initials, short id or GUID) |
| `mode` | no | a map's game mode GUID in hex (auto or left out: the map's own) |
| `players` | no | players per team, 1 to 12 (left out: the mode's) |
| `card` | no | a queue card GUID in hex whose premade ruleset the match plays (a competitive card: two rounds); left out: none |

Reply: a text, what was started.

### `match.join` (changes something; audited)

Put a connected account in the running match of another account, on a team, as a custom game room's join does (a test of two games of one PC in one match).

| Argument | Needed | Meaning |
| --- | --- | --- |
| `account` | yes | the account's name |
| `with` | yes | the account whose match it joins |
| `team` | no | 0 or 1 (left out: 1, the team a started map does not seat its account on) |

Reply: a text.

### `phase-time` (changes something; audited)

Set the time the current phase of the account's match has left (assemble, setup, a round): the timer the mode's own graph counts, as the test command does.

| Argument | Needed | Meaning |
| --- | --- | --- |
| `account` | yes | the account's name |
| `seconds` | yes | the seconds left, more than 0 |
| `phase` | no | assemble: only while the match assembles (refused in a round, and in a mode with no assemble phase such as Skirmish); any (default): the current phase |

Reply: `seconds`.

### `mode-var` (changes something; audited)

Write a variable of the game mode entity of the account's match, as its graphs write it (the Tutorial's step: 0x1721, TutorialCurrentPhase, 1 to 5).

| Argument | Needed | Meaning |
| --- | --- | --- |
| `account` | yes | the account's name |
| `var` | yes | the variable's id, hex with 0x or decimal |
| `value` | yes | a number; a bool variable takes 0 or 1 |

Reply: `id`, `was`, `now`: the variable, and its value before and after.

### `mode-state` (changes something; audited)

Jump a graph the game mode entity of the account's match runs to one of its states, as the graph would reach it: the states before it end and the actions they would run on the way run (a Tutorial lesson: graph 0xB58, node 184 the Visor phase).

| Argument | Needed | Meaning |
| --- | --- | --- |
| `account` | yes | the account's name |
| `graph` | yes | the graph's index, hex with 0x or decimal |
| `node` | yes | the state's node position in the graph |

Reply: `graph`, `node`, `ended` (the states that ended), `ran` (the actions that ran), `var?`.

### `mode-pass` (changes something; audited)

Play the graph of the account's game mode entity that writes a variable's next value on to that write, as if its states before it were played: the Tutorial's next step, mode-pass ACCOUNT 0x1721.

| Argument | Needed | Meaning |
| --- | --- | --- |
| `account` | yes | the account's name |
| `var` | yes | the variable's id, hex with 0x or decimal |

Reply: as `mode-state`, with `var`.

### `teleport` (changes something; audited)

Put the account's living hero at a place, at rest, by the path a statescript's TeleportTo of another body takes (a server-forced move: its owner's client takes the place with no replay). A dead hero is refused.

| Argument | Needed | Meaning |
| --- | --- | --- |
| `account` | yes | the account's name |
| `at` | yes | `X,Y,Z`, metres of the map (the feet) |

Reply: `"moved"`. The server's log line gives where the body was put, and adds "over the map's invisible roof (clip, mask 0x1a) at y ..." when the first ground under the feet is clip geometry, a face only characters meet. Such a roof is the map's own rule, not the command's: on Eichenwalde a player clip slab covers the whole playable area from y 32 to 33 (over the street at x 14, z -72 its sloped top is at y 32.505, with more clip at y 38.65 to 39.65), so a teleport above it stands the hero on the invisible roof, as the client's own body would, and the hero does not fall. Shots pass through it (the clip stops only characters). A fall from higher needs a map without such a roof, or a place outside its edges.

CLI: `openwatch admin teleport ACC X,Y,Z`, for example `openwatch admin teleport blue 14,20,-72`.

### `bot.teleport` (changes something; audited)

Put bots the account put in its match at a place, at rest, as `teleport` puts the account's own hero. A test tool: it moves bodies only, never scoring, damage or the mode's state; a bot with `follow` walks back to the account from there.

| Argument | Needed | Meaning |
| --- | --- | --- |
| `account` | yes | the account's name |
| `bot` | yes | which of its living bots: `last` (the last one put), `enemy` or `ally` (the last one of that side), `all`, `enemies`, `allies` (every one of both sides, of the other team, of the account's own), or an entity id (hex with 0x, or decimal, as `bots` lists them) |
| `at` | yes | `X,Y,Z`, metres of the map (their feet). Bots picked together all land on the one spot and push apart |

Reply: A JSON array of the bots moved, `[{entity, name, hero, team, match, position}]`. No living bot the choice picks is an error.

CLI: `openwatch admin bot-teleport ACC BOT X,Y,Z`, for example `openwatch admin bot-teleport blue allies -90,3.2,-100.5`.

### `player.heal` (changes something; audited)

Heal the account's living hero up to a share of its maximum pools (health, armour and shields together), as a health pack heals: health first, then armour and shields, under the body's healing taken modifiers, with no healer credited. Pools already at or above the share take nothing; a dead hero is refused. A test tool to keep a human alive through a long run without switching damage off. With `bot`, the account's living bots that it picks are healed the same way instead of the hero (allies in a mission's hold; `bot.hurt` only lowers pools); a dead bot is not picked, and none picked is an error.

| Argument | Needed | Meaning |
| --- | --- | --- |
| `account` | yes | the account's name |
| `share` | no | the share of its maximum pools to heal to, 0 to 1 (1 when left out) |
| `bot` | no | heal bots instead, picked as `bot.hurt` picks them: `last` or `all` (every bot the account spawned), `enemy`/`enemies` or `ally`/`allies` (every one of that team), `me` (the hero) or an entity id (hex with 0x, or decimal) |

Reply: An object `{hero, total, most, given}`: the pools after the heal, their maximum and what the heal gave. With `bot`: the list of the bots healed, as `bot.hurt` lists them; the server log has a line per bot with what it was given.

CLI: `openwatch admin heal ACC [SHARE] [BOT]`, for example `openwatch admin heal blue` or `openwatch admin heal blue 1 allies`.

### `player.cooldown` (changes something; audited)

Set the running ability cooldowns of the account's living hero to 0, as the Workshop's Set Ability Cooldown with the value 0 does (a write of the ability's cooldown variable; the ability is ready from the body's next update). A dead hero is refused.

| Argument | Needed | Meaning |
| --- | --- | --- |
| `account` | yes | the account's name |
| `button` | no | `all` (when left out: every ability), `lmb`, `rmb`, `shift`, `e`, `q`, or a logical button number (hex with 0x, or decimal) |

Reply: An object `{hero, cleared}`: `cleared` lists the logical buttons whose cooldown was running and is now 0 (35 shift, 36 e, 37 q). A button the hero has no ability on is an error.

CLI: `openwatch admin cooldown ACC [BUTTON]`, for example `openwatch admin cooldown blue e`.

### `player.face` (changes something; audited)

Turn the view of the account's living hero to a facing, exactly, where mouse moves sent into the game window turn it by a varying amount. The client keeps its view angles itself (they are what its commands carry), so the server sends it the message it turns its view by when a body is placed at a spawn point (25009: the body's entity and the rotation of the yaw about the vertical, then the pitch about the body's right), and sets the server's own copy of the angles at once. A dead hero is refused.

| Argument | Needed | Meaning |
| --- | --- | --- |
| `account` | yes | the account's name |
| `yaw` | no | degrees: 0 looks along +Z, 90 along +X (`atan2(dx, dz)`), the convention of `bot.press`'s `face`. The word `at` here takes `pitch` as the point (the CLI's `face ACC at X,Y,Z`) |
| `pitch` | no | degrees, up positive, held to 89 either way (0 when left out) |
| `at` | no | `X,Y,Z` in metres: look at that point from the hero's eyes, in place of `yaw` and `pitch` |

Reply: An object `{hero, entity, yaw, pitch, yaw_units, pitch_units}`: the facing sent, in degrees and in the command's units (1/65536 turn; a command's pitch is positive down).

The server then reads the owner's next 120 commands and logs either "...'s client took the facing: command frame F looks yaw Y pitch P" or "...'s client kept its own facing". That line is the proof the turn landed: the yaw is the spawn turn's own path (the client's handler, RVA 0x6C36A0, sets the view through RVA 0x5D00A0); that the handler takes a pitch from the rotation is a hypothesis this line confirms or refutes.

CLI: `openwatch admin face ACC YAW [PITCH]` or `openwatch admin face ACC at X,Y,Z`, for example `openwatch admin face blue 104 -30` or `openwatch admin face blue at 22.2,6,-73.5`.

### `team.set` (changes something; audited)

The side an account plays on in the modes with an attacking and a defending team. The profile keeps the choice. A player in a running match is moved right away; a mode without sides refuses it.

| Argument | Needed | Meaning |
| --- | --- | --- |
| `account` | yes | the account's name |
| `side` | yes | attack, defend or none |

Reply: a text.

## The login queue

### `login` (reads)

The most accounts signed in at once (0: no limit), how many are signed in and how many wait in the login queue.

It takes no arguments.

Reply: An object `{limit, signed_in, waiting, message}`. An account counts once however many login service streams it holds,
on this PC's RPC or the RPC of games that join. A game past the limit waits at its login screen and is told how many wait
ahead of it; the client shows that number from 10 on. An admin (`account.admin`) never waits: `signed_in` can be over
`limit` by the admins who came to a full server.

CLI: `openwatch admin login`.

### `login.set` (changes something; audited)

The most accounts signed in at once, through either login service RPC; kept across a restart, over the command line's --max-signed-in. A higher limit places the first in the login queue at once; a lower one takes no place from anyone.

| Argument | Needed | Meaning |
| --- | --- | --- |
| `limit` | yes | a number, 0 or more (0: no limit) |

Reply: As `login`, after the change.

CLI: `openwatch admin login N`.

## The Play menu

A **card** is a queue card: what a player clicks to search. A **pair** is a map and a mode that a card can play. The **fill rule** lets players who search join a running match of the
card that has room. Several cards can share one set of numbers and pairs; a change of one then shows at the others. A lower number of players to start can start a match at once with the players
who wait. No change here touches a running match.

### `match` (reads)

The server-wide number of players to start and the cards that have numbers of their own.

It takes no arguments.

Reply: `players_to_start` (the server-wide number; 0 means full teams) and `cards`, the cards with settings of their own: `card`, `name`, `players_to_start` (0: the server-wide number counts),
`fill_running`.

### `match.set` (changes something; audited)

A card's players to start and fill rule, kept in matchmaking.json; without card, the number every card without one of its own starts with, kept across a restart.

| Argument | Needed | Meaning |
| --- | --- | --- |
| `card` | no | a queue card, by name or GUID, as card lists them; left out, players is the server-wide number and fill must be left out too |
| `players` | yes | players to start, 0 to 64 (0: full teams) |
| `fill` | no | on: players who search join its running matches; off (default) |

Careful: with `card` and without `fill` the fill rule is turned **off**, also when it was on. 0 players and `fill` off take the card's own settings away.

Reply with `card`: `card`, `name`, `players_to_start`, `fill_running`, `message`. Without: `players_to_start`, `cards` (an empty list), `message`.

### `map` (reads)

The map that every queue plays. Without one, a card draws one of its pairs that are on and can be hosted, each with the same chance.

| Argument | Needed | Meaning |
| --- | --- | --- |
| `fields` | no | cannot_play: the reply is an object {map, guid, forced, cannot_play} in place of the name, with the cards that cannot play the forced map in their modes and so play their own maps |

Reply: a JSON string, the map's name or `none`. With `cannot_play` in `fields` an object: `map` (the name or `none`), `guid`, `forced`, `cannot_play` (a list of `{card, name}`).

### `map.set` (changes something; audited)

Force one map on every queue card, or none to force no map (each card plays its own maps); kept across a restart. A map the game plays in no mode (a main menu scene) is refused. A card that cannot play the map in its modes plays its own maps, and the reply says how many.

| Argument | Needed | Meaning |
| --- | --- | --- |
| `map` | yes | a map's name or GUID (a name that several maps share names the one the game plays in some mode, when exactly one is), or none for no forced map (the old names random, off and default are accepted too) |
| `fields` | no | cannot_play: the reply is an object {map, guid, forced, cannot_play, message} in place of the text |

Reply: a JSON string, the map's name, and how many cards cannot play it and play their own maps. With `cannot_play` in `fields` the object of `map`, and `message`.

### `maps` (reads)

Every map the server knows.

| Argument | Needed | Meaning |
| --- | --- | --- |
| `fields` | no | more fields of each map, separated by commas: modes (the game modes the game plays it in, main mode first: the modes a queue card of the game plays it in, or its base map's when it is an event version an event of the server swaps in; none for a main menu scene, a lobby, the Tutorial and the Practice Range (the Range is started from its own menu) or a map only custom games use, so a client offers only the maps with modes), cards (the queue cards that can host it, and whether each plays it now), picture (the GUID of the texture of its loading screen, else its small icon, read from the install; picture_error says why there is none), or all |

Reply: `{"maps": [...], "picture_error"?: "..."}`. A row is `guid`, `name`, and with `fields`:

- `modes`: a list of `{mode, name}`, empty for a map that no queue plays, such as a menu scene. Offer only maps that have modes.
- `cards`: the cards that can host it, a list of `{card, name, on}`; `on` says whether the card plays it now.
- `picture?`: the GUID of the picture of its loading screen, or of its icon. `picture_error` says why pictures are missing; the rest of the reply is good all the same.

### `card` (reads)

Without card: the queue cards with how many of their pairs of a map and a mode are on; with card: that card's pairs; with card=all: every card with its pairs in pair_list.

| Argument | Needed | Meaning |
| --- | --- | --- |
| `card` | no | a queue card, by name or GUID, as card lists them, or all |
| `fields` | no | more fields of each card, separated by commas: modes (the game modes it plays with their team sizes and how many hostable pairs), competitive, shown (how the Arcade shows it: always, daily, event:NAMES or never), live (shown to an account or to new accounts today), hostable_why (the modes no map can host, with the reason), or all |

Reply without `card`: `{"cards": [...]}`. With `all`: the same, and each row has `pair_list?`. With one card: `{"card": ..., "pairs": [...]}`.

A card is `card`, `name` (some have none), `players_to_start`, `fill_running`, `pairs_on`, `pairs` (both counts), `changed` (an operator switched a pair), and with `fields`:

| Field | Meaning |
| --- | --- |
| `modes` | a list of `mode`, `name`, `free_for_all`, `team_sizes`, `pairs` |
| `competitive` | true or false |
| `shown` | when the Arcade shows it: `always`, `daily`, `event:NAME[,NAME]` or `never` |
| `live` | true when a saved account, or a new one, is shown it now. This reads every saved account, so ask for it only when you need it |
| `hostable_why` | the modes that no map can host: a list of `mode`, `name`, `why` |

A pair is `map`, `map_name`, `mode`, `mode_name`, `on`, `unplayable?` and `why?` (why the server cannot host it).

### `card.maps` (changes something; audited)

Switches maps of a card on or off. Either all maps of the request are switched or none.

| Argument | Needed | Meaning |
| --- | --- | --- |
| `card` | yes | a queue card, by name or GUID, as card lists them |
| `state` | yes | on or off |
| `map` | yes | a map's name or GUID, as maps lists it (a name that several maps share names the one the game plays in some mode, when exactly one is; a GUID names any of them); several maps separated by semicolons are switched together, all is every map the card can host (a mode narrows it to the maps the card can host in that mode), and to switch off also every map of a choice the card cannot play; a map is refused on when the game does not play it in the card's modes (maps lists the modes it is played in) or the server cannot host it, with the reason, and when one is refused none is switched |
| `mode` | no | a mode's name or GUID, as card lists it for the card; every mode of the card when left out |

`all` means every map the card can host; to switch off, also those that are on though they cannot be played. An empty part in a list and a map named twice are refused.

Reply: `card`; `map?` for one map, or `maps?`, the GUIDs that were switched, for a list or `all`; `mode?`; `on`; `message`.

```json
{"card": "0x0630000000000001", "maps": ["0x0800000000000001", "0x0800000000000002"], "on": false, "message": "Quick Play: 2 maps switched off in every mode"}
```

### `card.only` (changes something; audited)

Leaves a card one map. It takes the place of every earlier choice of the card. With `match.set` and one player to start, this is the way to a test match on a map.

| Argument | Needed | Meaning |
| --- | --- | --- |
| `card` | yes | a queue card, by name or GUID, as card lists them |
| `map` | yes | a map's name or GUID (a name that several maps share names the one the game plays in some mode, when exactly one is; a GUID names any of them) |
| `mode` | no | a mode's name or GUID; every mode of the card when left out |

Reply: `card`, `map`, `mode?`, `on` (true), `message`.

### `card.reset` (changes something; audited)

A card plays the pairs its data lists again.

| Argument | Needed | Meaning |
| --- | --- | --- |
| `card` | yes | a queue card, by name or GUID, as card lists them |

The card's number of players and its fill rule stay.

Reply: `card`, `on` (false), `message`.

## The Arcade menu

The Arcade has 7 slots. A slot shows a **group**: the cards that the client puts behind one tile. The game fills the slots by itself from the account's event and the date. An operator can put another
group in a slot, or empty it, for everybody.

### `arcade` (reads)

The Arcade menu as an account sees it now, or as new accounts will (the template): each slot with its group, its cards, why it is there (event, daily-fixed, daily-rotating, permanent, or the operator's choice) and whether the server can host a match in it, and every group that could be put in a slot, with whether the install can serve it.

| Argument | Needed | Meaning |
| --- | --- | --- |
| `account` | no | the account's name; left out, the template profile new accounts copy |
| `fields` | no | all: the command line prints the whole reply and not a summary (the act's reply is the same) |

Reply: `account` (the name, or `template`), `event` (the name of its event, or `off`), `capacity` (7), `slots` and `candidates`.

A slot:

| Key | Meaning |
| --- | --- |
| `slot` | its number, from 1 |
| `group?`, `name?` | GUID and name of the group's first card; left out for an empty slot |
| `cards` | the group's cards, a list of `{card, name}` |
| `why` | `event`, `daily-fixed`, `daily-rotating` or `permanent` for the game's own group; `operator` for an operator's choice, also an emptied slot; `none` for a slot the game leaves empty |
| `event?` | the event's name, when `why` is `event` |
| `own?` | `{card, name}`: what the game would show there, when `why` is `operator` |
| `plays` | whether a match can be made for a card of it |
| `plays_why?` | why not |

A candidate is a group that could be put in a slot: `group`, `name`, `cards` (names), `source` (`event:NAME[,NAME]`, `daily-fixed`, `daily-rotating`, `permanent`, or `card` for a group that the
game itself never shows), `available` and `why?` (what would make it possible), `slot?` (where it is now), `plays`.

### `arcade.set` (changes something; audited)

Put a group of cards into a slot of the Arcade for every account, or leave the slot empty; kept across a restart, and every connected client is sent the menu at once. A group already in another slot moves. A group the install cannot serve (an install add-on's event whose change is not on the install) is refused, with what would let it.

| Argument | Needed | Meaning |
| --- | --- | --- |
| `slot` | yes | the slot, 1 to 7 |
| `group` | yes | a queue card, by name or GUID, as card lists it: the whole group of cards the client files under its tile goes in (the card of an event's group puts the event's whole group); none leaves the slot empty, which is also how a card is hidden from the menu |

A group that an operator put in another slot moves; that slot is the game's own again. A player who searches or plays in a card that leaves the menu goes on.

Reply: `slot`; `group?` and `name?`; `moved_from?`; `pushed`, how many clients were sent the new menu; `relogin`, always false; `warning?`, when no match can be made for the group; `message`; `note`.

Every connected client is sent the menu, also when the choice could not be written for the next start. A Play screen that is open may show the old menu until it is opened again (not checked in the game).

### `arcade.reset` (changes something; audited)

Take the operator's choice of a slot out, so that the game's own group is shown there again; every choice when slot is left out.

| Argument | Needed | Meaning |
| --- | --- | --- |
| `slot` | no | the slot, 1 to 7 |

Reply: `slot?`, `reset?` (how many choices were taken out), `pushed`, `relogin` (false), `message`, `note`.

## The competitive season

The server runs one season for all accounts, 32 when nobody chose another. A season needs a record, with its names, rewards and dates. The server has those of seasons 1 to 32; it reads later ones from the
game's files.

### `season` (reads)

The competitive season the server runs for every account: its number, its card and open queue card, each with its record's names (the title the competitive screen shows) and rewards, where the record comes from (data: the recording's season list; install: the card's own asset), and whether the server hosts a match on its card; then every season the queue table has, with its name and whether it can be chosen (record none cannot).

It takes no arguments.

The first call can take a while, when the server has not opened the game's files yet.

Reply: `season` (the one that runs), `default` (32), `choices`, and `install?`: why the game's files could not be read. Names and texts are empty then.

`season` is `season` (its number), `roles` (true: separate ratings for tank, damage and support), `card`, `open?` (its open queue card), `current`, `plays` and `plays_why?`. A card there is:

| Key | Meaning |
| --- | --- |
| `card` | its GUID |
| `record` | where its record is from: `data` (the server's), `install` (the game's files), `none` |
| `name`, `second` | `{id, text}`: the two texts of the record; `name` is the title of the competitive screen |
| `competitor`, `hero` | the rewards for playing and for the Top 500, lists of `{item, name}` |
| `start?`, `end?` | the record's own dates. The client is sent other ones |

A choice is `season`, `card`, `open_card?`, `name`, `record` and `current`. `record` is `none` when one of its cards has no record; such a season cannot be chosen.

### `season.set` (changes something; audited)

Make the server run another competitive season for every account; kept across a restart, and every connected client is sent the competitive state and the Play menu at once. A season after the recording's (33 to 36) takes its cards' records from the install.

| Argument | Needed | Meaning |
| --- | --- | --- |
| `season` | yes | the season's number, as season lists it |

Ratings belong to a season and stay with it: they are back when the season is. A ban "for the season" ends with it. A player in a competitive match plays it to its end.

Reply: `season` (as above), `pushed`, `relogin` (false), `message`, `note`. Every connected client is sent the season, as with `arcade.set`.

## Maps

Four acts give a map as the server holds it, for a program that draws it. Lengths are metres and y points up. `map` and `mode` are GUIDs in full; an error about them begins with
`bad map:`, `bad mode:`, `bad part:` or `bad from:`, and one for a map the server does not have with `no data for map 0x...`. `docs/MAP-OBJECTS.md` has the background.

A **placeable** is the index of an object in the map's data, from 0. Its `entity` in a running match is 0x80000000 plus the number of the map's first entity plus that index. A **rotation** is a
quaternion, x, y, z, w. An **identifier** is short hex; `0x0` stands for every mode.

### `map.collision` (reads)

The triangles that stop bodies and shots, in parts.

| Argument | Needed | Meaning |
| --- | --- | --- |
| `map` | yes | a map's GUID, as maps lists it (0x and 16 hex digits, any letter case) |
| `part` | no | a part's name, as the list gives it; left out, the list of parts and the walker |
| `from` | no | the index of the first triangle of the page, 0 when left out; a page holds at most 100000 triangles |

| Part | What it is |
| --- | --- |
| `world` | floors and walls that stop heroes and shots |
| `clip` | invisible walls that stop only characters |
| `shots` | what stops shots, dashes and sight but no hero |
| `hulls` | convex hulls, as fans of triangles |
| `props` | the solid bodies of placed things, where they stand, for all modes |
| `huge` | the triangles of more than 5000 square metres. They are in the part they belong to as well |
| `oow` | solids outside the world, which no living hero meets |

A part without triangles is not listed.

Reply without `part`: `map`, `parts` (a list of `part`, `title`, `triangles`) and `walker`, the body the server moves a hero without data of its own with: `height`, `radius`, `eye`, `run`, `jump`,
`gravity`, `step`, `source`, in metres and seconds.

Reply with `part`: `map`, `part`, `triangles` (in the whole part), `from`, `count`, `data`. `data` is base64 of `count` times nine float32 numbers, little endian: x, y, z of the three corners. One page
has at most 100000 triangles; the next one is at `from` plus `count`, until that is `triangles`.

The first call for a map can take some seconds, because the server makes its collision from the game's files. The parts' names are taken in small letters only.

### `map.objects` (reads)

The objects the server plays on a map, with their kind, label, graphs, teams and tags, and the bots its modes make.

| Argument | Needed | Meaning |
| --- | --- | --- |
| `map` | yes | a map's GUID, as maps lists it (0x and 16 hex digits, any letter case) |
| `mode` | no | a game mode's GUID: only the objects that stand in that mode; left out, those of every mode |

Reply: `map`, `first_entity?`, `objects`: `placeable`, `entity?`, `kind`, `label`, `hero?`, `identifier?`, `modes?`, `position`, `rotation`, `graphs`, `teams`, `tags`. Things that only the client shows are not
listed.

| Kind | What it is |
| --- | --- |
| `payload` | a payload |
| `platform` | rides a route |
| `pad` | a health pack |
| `point` | a control point. HYPOTHESIS from the maps' data: the sign is a zone together with a graph that puts a presenter on the screen. A control map with a point that has none would refute it |
| `graph` | runs a graph and is none of the above |
| `spawn` | has tags and runs no graph |
| `bot` | a bot of a mode; `placeable` is -1 and `hero` says which |
| `other` | everything else |

CLI: `openwatch admin map-objects MAP [MODE]` writes a line per object: kind, id (the entity, else `p` and its placeable), `X,Y,Z` as `teleport` takes it, label, spawn teams and modes. MAP (and MODE) are GUIDs, as `maps` lists them.

### `map.routes` (reads)

The payload and platform routes of a map as the server runs them, with the checkpoints its match finds on a payload's route.

| Argument | Needed | Meaning |
| --- | --- | --- |
| `map` | yes | a map's GUID, as maps lists it (0x and 16 hex digits, any letter case) |

Reply: `map`, `routes`: `kind` (`payload` or `platform`), `placeable`, `points` (each segment sampled 8 times, and the end), `stops`. The stops are a payload's checkpoints: `phase`, `distance` (metres along), `letter`,
`end`, `placeable`, `position`. `letter` is A for phase 0; the first stop of a hybrid map is B, because its control point is not on the route.

CLI: `openwatch admin map-routes MAP` writes a line per route (kind, placeable, its first and last point) and one per checkpoint stop (letter, phase, metres along, `X,Y,Z`). MAP (and MODE) are GUIDs, as `maps` lists them.

### `map.volumes` (reads)

The damage areas of a map that the server kills a body in, as oriented boxes.

| Argument | Needed | Meaning |
| --- | --- | --- |
| `map` | yes | a map's GUID, as maps lists it (0x and 16 hex digits, any letter case) |
| `mode` | no | a game mode's GUID: only the objects that stand in that mode; left out, those of every mode |

Reply: `map`, `volumes`: `placeable`, `identifier`, `amount`, `lethal`, `flags`, `boxes` (`shape?`, `centre`, `half`, `rotation`, `length?`, `radius?`). That every amount but 0 kills is a HYPOTHESIS;
`docs/MAP-OBJECTS.md` has the reasons.

CLI: `openwatch admin map-volumes MAP [MODE]` writes a line per volume (placeable, identifier, `lethal` or its amount) and one per box (shape, centre, half size). MAP (and MODE) are GUIDs, as `maps` lists them.

## Events and challenges

### `events` (reads)

The events an account can run, with the resource key each names, whether it greets, whether it is the template's event (active: the one new accounts get), and for an add-on's event the add-on, whether it is available and why not.

| Argument | Needed | Meaning |
| --- | --- | --- |
| `fields` | no | more fields of each event, separated by commas: cards (the Arcade cards it adds, each with the number of its group, which takes one Arcade slot), map_swaps (the maps that have a variant while it runs), or all |

Reply: a list of `name`, `celebration`, `resource_key?`, `greets` (it greets an account with a splash or a loot box), `addon?`, `available`, `why?`, `active` (new accounts get it), and with `fields`:

- `cards?`: the Arcade cards it adds, `{card, name, group}`. Cards with the same `group` number take one slot.
- `map_swaps?`: `{base, base_name, variant, variant_name}`.

### `event.set` (changes something; audited)

Switch one account to an event and its hero challenge; for an install add-on's event the reply says whether the account is connected without the add-on's change and what it sees instead (1.74's edition of the event's type, or none).

| Argument | Needed | Meaning |
| --- | --- | --- |
| `account` | yes | the account's name |
| `event` | yes | an event's name, as events lists it, or off |
| `week` | no | the challenge week, else the account's week of the event, else the first |

Reply: `event`, `sees?`, `without_change`, `warning?`, `message`. An event of an add-on that changes the game's files looks different to a player whose game is not changed: `sees` is what such a player gets instead (the
game's own edition of the event, or `off`), `without_change` how many connected players that are, and `warning` says so when there are any.

### `event.all` (changes something; audited)

Switch the template new accounts copy, then every saved account, those in the lobby first, to an event; for an install add-on's event the reply says how many connected players lack the add-on's change and what they see instead (1.74's edition of the event's type, or none).

| Argument | Needed | Meaning |
| --- | --- | --- |
| `event` | yes | an event's name, or off |
| `week` | no | the challenge week |

Reply: as `event.set`.

### `event.greet` (changes something; audited)

Let the account's event greet it once more.

| Argument | Needed | Meaning |
| --- | --- | --- |
| `account` | yes | the account's name |

Reply: a text. An event with a loot box gives the box again. The act refuses an account without an event, and an event that has neither a loot box nor a splash.

### `challenges` (reads)

The hero challenges an account can take and the event each runs in.

It takes no arguments.

Reply: a list of `name`, `title`, `celebration`, `tier_wins` (the wins that a reward takes), `event`.

### `challenge.set` (changes something; audited)

Give an account one hero challenge, its wins counted from 0.

| Argument | Needed | Meaning |
| --- | --- | --- |
| `account` | yes | the account's name |
| `challenge` | yes | a challenge's name, as challenges lists it, or off |

Reply: a text. The account gets the event that the challenge runs in too; `off` takes only the challenge. The wins stay when the account has the challenge already.

## Accounts

An account is a name with a password record, a profile, or both. The acts here that change what an account **has** (items, balances) want one with a password; those on
chat, letters and competitive play take any account, and refuse a name that nobody has.

A change reaches a connected player at once, in the menu, in a queue and in a match, and nobody is kicked by it. Nothing in a running match changes.

### `accounts` (reads)

The accounts that have a password: name, whether banned, the end of a suspension that runs, the reason of the ban or suspension, whether admin, whether in the lobby.

| Argument | Needed | Meaning |
| --- | --- | --- |
| `fields` | no | more fields of each account, separated by commas: event (the first name of its profile's events, or off), challenge (the name challenges lists, or off), side (attack, defend or none), balance (its level, credits, competitive points, league tokens and loot boxes by type), or all |

Reply: a list of the accounts that have a password: `name`, `password` (true), `banned`, `admin`, `in_lobby`, `suspended_until?`, `reason?`, and with `fields` `event`, `challenge`, `side`, `balance` (as `account.balance`
shows it).

### `account.create` (changes something; audited)

Makes an account that a player signs in to with a name and a password.

| Argument | Needed | Meaning |
| --- | --- | --- |
| `name` | yes | the new account's name: 3 to 12 letters and digits starting with a letter, as a BattleTag (a name whose profile is saved from before keeps its form) |
| `password` | yes | its password, 1 to 1024 bytes |

Refused when the name is banned or taken in any letter case, has spaces round it, or has another form. A profile that is saved under the name from before is taken over with all it has. The server's filter for the names that
players choose is not used here.

The password crosses the loopback connection in this request. It is in no reply, error, log line or audit entry; the entry has the name alone.

Reply: `account`, `message`, `note`.

### `account.password` (changes something; audited)

Sets a new password. A ban, a suspension and the right to the chat commands stay. The account's sign-ins and its lobby session end: a player who is online is thrown out and signs in again with the new password.

| Argument | Needed | Meaning |
| --- | --- | --- |
| `name` | yes | the account's name, spelled as it is |
| `password` | yes | the new password, 1 to 1024 bytes |

The name must be spelled as `accounts` lists it. The password is treated as in `account.create`.

Reply: `account`, `message`, `note`.

### `account.set` (changes something; audited)

The same as the two acts above for a client that can do SRP: the server never sees the password. `openwatch account create` and `openwatch account password` use it.

| Argument | Needed | Meaning |
| --- | --- | --- |
| `name` | yes | the account's name |
| `new` | yes | 1 to create the account (refused when it has a password, or when a name without a saved profile is not 3 to 12 letters and digits starting with a letter), 0 to change it |
| `salt` | yes | the SRP salt, in hex |
| `verifier` | yes | the SRP verifier, in hex |
| `iterations` | yes | the PBKDF2 iterations |

The audit entry has neither the salt nor the verifier.

Reply: a text.

### `account.delete` (changes something; audited)

Deletes an account. The name is free afterwards.

| Argument | Needed | Meaning |
| --- | --- | --- |
| `name` | yes | the account's name |
| `profile` | no | remove (the default) or keep: keep leaves the profile where it is, and a later account.create of the name starts from it |

The password record goes, with a ban, the addresses the ban barred and the admin flag. The sign-ins and the lobby session end. The profile's file is moved aside in the same folder as `<file>.removed-<UTC time>` and can be put back by hand. The name goes from the friends lists
of the others. With `profile` `keep` the last two are not done.

When the name cannot be taken out of every friends list, the error says so and under which name the profile lies now; call the act again to finish.

Reply: a text.

### `account.kick` (changes something; audited)

End the account's play now: its sign-ins, its login service streams and its lobby session.

| Argument | Needed | Meaning |
| --- | --- | --- |
| `name` | yes | the account's name |

Reply: a text that says what ended.

### `account.ban` (changes something; audited)

Refuse the account's sign-ins and end its play; a suspension it has is replaced. Its game is shown the login screen of a banned account (login service error 0x34) at its next logon.

| Argument | Needed | Meaning |
| --- | --- | --- |
| `name` | yes | the account's name |
| `reason` | no | the admin's reason, at most 1024 bytes, kept with the record; the player is not shown it |

The match the account plays in is cancelled first: no player still in it gets a result, a leave or a replay of it, everyone goes back to the menu (a custom game's players to their room), and the other players are shown the client's own notice that a cheater was found (36313). A match that is over already keeps its result, and the Practice Range and the Tutorial go on.

A connected client is thrown out with a line that says why. The account's addresses stay free; `account.ban-ip` bars them too.

Reply: a text.

### `account.testban` (changes something; audited)

Try a ban out: cancel the match the account plays in, end its play and refuse its next sign-in, as `account.ban` does. The sign-in after that one is let in. The test is not kept across a restart of the server.

| Argument | Needed | Meaning |
| --- | --- | --- |
| `name` | yes | the account's name |

Reply: A JSON string, a sentence.

### `account.ban-ip` (changes something; audited)

Ban the account as `account.ban` does, and bar the addresses it signed in from within the last 7 days and those it signs in from later: no account is made and no other account signs in or plays from them. An address many players may share (see `account.ban-address`) is left free. `account.unban` lifts both; `account.ban` on an account banned so leaves its addresses barred.

| Argument | Needed | Meaning |
| --- | --- | --- |
| `name` | yes | the account's name |
| `reason` | no | the admin's reason, at most 1024 bytes, kept with the record; the player is not shown it |

Reply: a text that ends with how many addresses were barred at once.

### `account.ban-address` (changes something; audited)

Bar one more address for a banned account, as `account.ban-ip` bars those it signed in from. Refused for an address many players may share: this PC's, a private network's, a relay's (`OW174_SIGNON_RELAYS`). The audit entry holds the name only, not the address.

| Argument | Needed | Meaning |
| --- | --- | --- |
| `name` | yes | the banned account's name |
| `address` | yes | the IP address |

Reply: a text.

### `account.unban` (changes something; audited)

Let a banned account sign in again, and lift the addresses its ban barred.

| Argument | Needed | Meaning |
| --- | --- | --- |
| `name` | yes | the account's name |

Reply: a text.

### `account.suspend` (changes something; audited)

Refuse the account's sign-ins until a time and end its play; it may sign in again once the time is over. Its game is shown the login screen of a suspended account (login service error 0x35, "YOUR OVERWATCH ACCOUNT HAS BEEN SUSPENDED") at its next logon, and a connected client is kicked with "ACCOUNT HAS BEEN SUSPENDED.". The match the account plays in is cancelled first, as for `account.ban`. Refused for a banned account. A ban or a suspension holds only for an account that has a password (`accounts` lists them).

| Argument | Needed | Meaning |
| --- | --- | --- |
| `name` | yes | the account's name |
| `until` | yes | how long from now: a number of days (`7d`) or a duration (`12h`, `90m`, `1h30m`) |
| `reason` | no | the admin's reason, at most 1024 bytes, kept with the record; the player is not shown it |

Reply: A JSON string, a sentence (`suspended until 2026-11-27 18:00 UTC; 1 sign-ins, 1 login service streams, 0 password sessions ended; the lobby session ended`).

### `account.unsuspend` (changes something; audited)

Let a suspended account sign in again before its time is over.

| Argument | Needed | Meaning |
| --- | --- | --- |
| `name` | yes | the account's name |

Reply: a text.

### `account.admin` (changes something; audited)

Let the account use the chat commands that change its game and the admins' Staff chat channel, or not. A connected client joins or leaves the channel at once.

| Argument | Needed | Meaning |
| --- | --- | --- |
| `name` | yes | the account's name |
| `on` | yes | true or false |

Reply: a text.

### `items` (reads)

The items there are, by hero and kind, and which of them an account owns.

| Argument | Needed | Meaning |
| --- | --- | --- |
| `account` | no | mark what this account owns |
| `hero` | no | only this hero's items: a name or GUID, as heroes lists them; none is the account's own list |
| `kind` | no | only this kind: skin, weapon-skin, highlight-intro, victory-pose, emote, voice-line, spray, icon or frame |

Without a filter there are about 7000. Each argument narrows the choice.

Reply: `account?`, `total` (how many were chosen), `owned?` (how many of them the account owns), `groups`, `names_error?` (the game's files could not be read, so no item has a name). A group is `hero?`, `name` (the hero's name, or `Account` for the
list of no hero: icons, frames, general sprays) and `kinds`. A kind is `kind` and `items`: `guid`, `name`, `rarity`, `owned?`.

```json
{"account": "Alpha", "total": 1, "owned": 0, "groups": [{"hero": "0x02E0000000000004", "name": "Mercy", "kinds": [{"kind": "spray", "items": [{"guid": "0x0250000000000001", "name": "Halo", "rarity": "Common", "owned": false}]}]}]}
```

### `account.give` (changes something; audited)

Give an account items: the ones listed, or all of them, narrowed by hero and kind; the partner skin of an Overwatch League team skin comes with it. A connected client is sent them at once.

| Argument | Needed | Meaning |
| --- | --- | --- |
| `name` | yes | the account's name |
| `items` | yes | item GUIDs separated by commas, as items lists them, or all |
| `hero` | no | only the items of this hero (a name or GUID), or none for the account's own list |
| `kind` | no | only this kind, as items takes it |

Reply:

| Key | Meaning |
| --- | --- |
| `account` | the name |
| `changed` | how many items are new, partner skins counted |
| `already?` | how many of the items asked for it owned before |
| `announced?` | how many the connected client was told of as new. Left out for a player who is not connected, and for more than 400 new items, which go out as whole lists only |
| `items?` | the new items' GUIDs, when they are 1 to 20 |
| `online` | whether the player was connected |
| `message`, `note` | texts |

```json
{"account": "Alpha", "changed": 1, "already": 1, "items": ["0x0250000000000001"], "online": false, "message": "items given to Alpha: 1; asked for but owned before: 1", "note": "..."}
```

### `account.take` (changes something; audited)

Takes items away. There is no undo. A worn item is taken off. The partner of a team skin stays.

| Argument | Needed | Meaning |
| --- | --- | --- |
| `name` | yes | the account's name |
| `items` | yes | item GUIDs separated by commas, or all |
| `hero` | no | only the items of this hero (a name or GUID), or none for the account's own list |
| `kind` | no | only this kind, as items takes it |

Reply: as `account.give`, without `announced`; `changed` counts what was taken, `already?` what it did not own, and `kept?` what it keeps because its starting set, its level or an unlocked profile gives it.

HYPOTHESIS: a connected client shows a taken item until its next sign-in. One live session in which the item vanishes at once would refute it (`docs/KNOWN-GAPS.md`, gap-account-live).

### `account.balance` (changes something; audited)

Sets numbers of an account. There is no undo.

| Argument | Needed | Meaning |
| --- | --- | --- |
| `name` | yes | the account's name |
| `credits` | no | the credits: N, +N or -N |
| `comp_points` | no | the competitive points |
| `league_tokens` | no | the league tokens |
| `level` | no | the level, 1 to 9999 |
| `boxes` | no | the account's unopened boxes of box_type: the number it holds after, or +N or -N; at most 1000 are added at once |
| `box_type` | no | a box type, by name or number (Standard, Summer Games, Halloween Terror, Winter Wonderland, Lunar New Year, Archives, Anniversary, Golden, Legendary Anniversary, Wrecking Ball, Legendary); Standard when left out |

At least one of the five numbers must be given. When one is refused, none is changed. `N` sets, `+N` adds and `-N` takes away.

- `credits`, `comp_points` and `league_tokens` go from 0 to 2147483647: the client holds each in a signed 32-bit number.
- `level` goes from 1 to 9999. HYPOTHESIS of the server's authors, not a limit read in the client: the menu's field for it has four digits. A look at a higher level in the client would refute it.
- `boxes` is how many unopened boxes of the type the account has afterwards: 0 to 1000 more than it has. HYPOTHESIS: so many still fit in the messages of a sign-in. A client that fails to sign in with a few thousand boxes would show that a limit is there.
- `box_type` is checked also when no `boxes` are given, and does nothing then.

`internal/accounts/balance.go` has the evidence. The box types:

| Type | Name |
| --- | --- |
| 0 | Standard |
| 1 | Summer Games |
| 2 | Halloween Terror |
| 3 | Winter Wonderland |
| 4 | Lunar New Year |
| 5 | Archives |
| 6 | Anniversary |
| 7 | Golden |
| 9 | Legendary Anniversary |
| 10 | Wrecking Ball |
| 12 | Legendary |

Reply: `account`, `level`, `credits`, `comp_points`, `league_tokens`, `boxes` (a list of `type`, `name`, `count`, without the types it has none of), `online`, `message`, `note`.

```json
{"account": "Alpha", "level": 25, "credits": 1500, "comp_points": 0, "league_tokens": 0, "boxes": [{"type": 0, "name": "Standard", "count": 3}], "online": true, "message": "Alpha now has 1500 credits", "note": "..."}
```

A connected client shows new balances, a new level with its frame and more boxes at once; that there are fewer boxes it shows after its next sign-in. This comes from another project's work on the client and was not checked with this server (gap-account-live).

### `account.say` (changes something; audited)

Send a connected player a line of the server's own in its chat: a 20400 in a channel of type 1 with no sender, which the client shows in red without a name, in whatever chat tab is open. Any text, so another program can give a player its own message (a notice, a warning, a reason); a line longer than the chat takes (512 characters) is cut. Refused when the account is not in the lobby.

| Argument | Needed | Meaning |
| --- | --- | --- |
| `name` | yes | the account's name |
| `text` | yes | the line |

Reply: the JSON string `said`.

### `account.notice` (changes something; audited)

Show a connected player a notice of the server's own: a 42402 (group `0x5F8C3ADD`), which the client shows as a yellow line with no sender in the system feed above its chat. The line stays, and later lines stack under it. Any text, cut like `account.say`'s (512 characters); the client itself shows only about the first 150 characters of a notice. `account.say`'s line is red and reads as chat; a notice reads as the server's word. Refused when the account is not in the lobby.

| Argument | Needed | Meaning |
| --- | --- | --- |
| `name` | yes | the account's name |
| `text` | yes | the notice |

Reply: A JSON string, `shown`.

### `notice.all` (changes something; audited)

Show every connected player the same notice, as `account.notice` does: for a restart or maintenance.

| Argument | Needed | Meaning |
| --- | --- | --- |
| `text` | yes | the notice |

Reply: An object `{"players": N}`: how many logged-in players it went to.

### `account.letter` (changes something; audited)

Give an account one of the client's own letters (STUPlayerNotification, asset type 0EB): a warning or a thanks for a report, in the client's own orange or blue screen with its own text and an OK (ACCEPT) button. The letter is kept in the profile (`letters`) and sent with each login in 43000 of jam group 0xAFBE5037 (`content.Letters`), before the client's login popups, which show it after their other popups (a new player's tutorial offer, the silence popup); several are shown one after another. The OK sends 43100 of jam group 0x1D80BD86 {id, 0EB} and the letter leaves the profile, so it does not come again (`handlers.letterRead`). A letter given while the player plays shows at its next login. The text is fixed per patch; a letter not read within its days (7 for `avoid`, 90 for the others, the client's own m_notificationLifetimeDays) is no longer sent. A letter of a type the player has not read yet is refused, and so is a 17th letter. Every account can get one, with a password or without. Shown in the 1.74 client 2026-11-20 (`docs/KNOWN-GAPS.md`, gap-sanction-letters).

| Argument | Needed | Meaning |
| --- | --- | --- |
| `name` | yes | the account's name |
| `type` | yes | `thanks` (a player you reported was punished, 0EB 1), `thanks-several` (several were, 3), `thanks-cheating` (a player you reported for cheating was, 0x10), `chat` (a warning for abusive chat, 2), `sabotage` (a warning for inactivity or gameplay sabotage, 4), `avoid` (a warning that many players avoid you as a teammate, 6) |

Reply: An object `{account, online, id, note}`: `id` is the letter's number, which the client's OK names; `online` whether the player was connected.

### `account.avoids` (reads)

The players an account avoids as a teammate (Avoid as Teammate in the client's player menu: at most 3, each for 7 days
from its click; `accounts.AddAvoid`) and the players who avoided it within the last 7 days (`avoided_by`, also those that
took the avoid back), each with the Unix time it ends. The matchmaker never puts an avoided player on the avoider's team
(D49). The fifth different avoider within 7 days gives the account the client's avoid letter (gap-avoid-teammate).

| Argument | Needed | Meaning |
| --- | --- | --- |
| `name` | yes | the account's name |

Reply: An object `{account, avoids, avoided_by}`: each a list of `{name, until}`.

### `account.unavoid` (changes something; audited)

End an account's avoids: of one player, or all of them. A connected client gets its avoid list (20821) again at once.
Who avoided the account is kept for the letter count.

| Argument | Needed | Meaning |
| --- | --- | --- |
| `name` | yes | the account's name |
| `player` | no | the avoided player's name; all of them when left out |

Reply: An object `{account, ended}`: how many avoids ended.

### `account.silence` (changes something; audited)

Silence an account (a chat ban) for a time or for ever. The lobby refuses its chat lines in every channel but its group's (General, the match's, the team's), its whispers but those to its friends, and its team voice channel; its group's chat and voice stay. It is never kicked. The client shows its own silence popup with ACCEPT ("FOLLOWING MULTIPLE REPORTS OF ABUSIVE CHAT ...", 20811 +0x80, `content.SilenceFlag`) once a game start: at the login of a game started while silenced, or at once for a silence set while it plays. The client shows its own silence box in place of its chat input, with the time left or for ever, at once and at each login: the silence slot of its restriction table (41604 of jam group 0x48151833, slot 4, the end in Unix milliseconds; `content.Restrictions`). Each refused line gets the client's own sentence as a red line of the server's own (`You have been silenced for 1 day due to multiple reports of abusive chat from other players.`, or `You have been silenced permanently due to repeated abusive chat or spam violations.`), with `Reason: ...` after it when there is one. The reason, when there is one, also comes as a red line (`Reason for your silence: ...`) when the silence is set and at each login (a line sent while the game still plays its intro is lost). The time left is rounded down as the box counts it. Every account can be silenced, with a password or without (the silence is kept in its profile). Shown in the 1.74 client 2026-11-20 (`docs/KNOWN-GAPS.md`, gap-silence-flag).

| Argument | Needed | Meaning |
| --- | --- | --- |
| `name` | yes | the account's name |
| `until` | yes | how long from now: a number of days (`7d`) or a duration (`12h`, `90m`, `1h30m`), or `permanent` |
| `reason` | no | the admin's reason, at most 1024 bytes; the player is shown it in a red line |

Reply: An object `{account, online, message}`: `message` is the line the player is shown at a refused line, `online` whether it was connected and told.

### `account.unsilence` (changes something; audited)

Let a silenced account chat again. A connected client's silence box goes at once (41605 of slot 4).

| Argument | Needed | Meaning |
| --- | --- | --- |
| `name` | yes | the account's name |

Reply: the JSON string `unsilenced`.

### `account.rename` (changes something; audited)

Give an account's player another name to show, the part of its BattleTag before the '#'. A player who shows the name already gets another one: its start and a number (`Whatever2`). The account's own name, which signs it in, and the digits of the BattleTag stay. Its party and its friends see the new name at once.

| Argument | Needed | Meaning |
| --- | --- | --- |
| `name` | yes | the account's name |
| `to` | yes | the new name: 3 to 12 letters and digits, starting with a letter |

Reply: A JSON string, a sentence (`Bob is now Whatever#1234; Ana, who had the name, is now Whatever2#5678`).

### `account.border` (changes something; audited)

Give an account's player the portrait border of a level; its own level stays. A new level (`account.balance`) brings back the border the level shows.

| Argument | Needed | Meaning |
| --- | --- | --- |
| `name` | yes | the account's name |
| `level` | yes | the level, 1 to 9999, or `off` for the border of its own level |

Reply: A JSON string, a sentence.

### `account.comp-suspend` (changes something; audited)

Suspend an account from competitive play for a time, or ban it for the rest of the server's competitive season, as leaving competitive matches early does: each leave is a loss (one match more, 50 rating less in the queue played) and the season's next step of 15 minutes, 1 hour, 8 hours, 20 hours, then the season; 10 matches played to their result forgive one leave, and a new season starts the count again. A player whose teammate left may leave a minute after with the loss alone. While suspended, the account's competitive cards show "YOU ARE SUSPENDED" with the time left counting down. While banned for the season, they are locked with the client's own text of a ban during three or more seasons, and the client does not open them (slot 8 of its restriction table, for ever; `content.Restrictions`). A party with a suspended or banned member is refused the competitive queues, each member told why in a red line. A connected client is sent its cards at once. Every account can be suspended, with a password or without.

| Argument | Needed | Meaning |
| --- | --- | --- |
| `name` | yes | the account's name |
| `until` | yes | how long from now: a number of days (`7d`) or a duration (`12h`, `90m`, `1h30m`), or `season` |

Reply: An object `{account, online, message}`.

A suspension and a ban for the season are two things, and each stays when the other is set: `message` names the other one while it holds. `account.comp-unsuspend` lifts both. The sanction holds from the next search on; a player in a competitive match plays on.

### `account.comp-unsuspend` (changes something; audited)

Lift an account's competitive suspension and its ban for the season, and forgive its leaves of the season.

| Argument | Needed | Meaning |
| --- | --- | --- |
| `name` | yes | the account's name |

Reply: a text.

### `account.sr` (changes something; audited)

Set an account's competitive skill rating (SR) in a queue for the server's season, or in every role queue at once. Its placements in the queue end, and its hidden matchmaking rating moves to the same number, so the matches that follow move the SR from there rather than pull it back. A new season resets it as any SR. A connected client is sent its competitive state at once.

| Argument | Needed | Meaning |
| --- | --- | --- |
| `name` | yes | the account's name |
| `queue` | yes | `tank`, `damage`, `support`, `open`, or `all` for the four |
| `sr` | yes | the SR, 1 to 5000 |

Reply: An object `{account, online, message}`.

Example: `{"act": "account.sr", "args": {"name": "Ana", "queue": "all", "sr": "3500"}}` answers `{"account": "Ana", "online": true, "message": "Ana now has 3500 SR in tank, damage, support, open"}`.

### `sr.all` (changes something; audited)

Set the competitive skill rating (SR) of every saved account in a queue, or in every role queue at once, as `account.sr` sets one account's. Connected clients are sent their competitive state at once. Accounts made afterwards start unranked as before.

| Argument | Needed | Meaning |
| --- | --- | --- |
| `queue` | yes | `tank`, `damage`, `support`, `open`, or `all` for the four |
| `sr` | yes | the SR, 1 to 5000 |

Reply: An object `{accounts, updated, message}`: `accounts` is how many saved accounts there are, `updated` the names set. The accounts are set one at a time, each saved before the next; the first that cannot be saved stops the act. Its error names that account, which keeps its old SR in memory and on disk, and the accounts set before it, which keep the new SR.

Accounts that have a password but never played have no saved profile and are not among them.

### `level.all` (changes something; audited)

Put every saved account, and the accounts made afterwards, at the start of a level: the experience in the level and a border set by `account.border` go. It returns at once and works in the background, one account at a time with a rest after each; the admins online read when it is done. Connected clients get their level and card. Refused while one is at work. A server that stops meanwhile leaves the rest as they were.

| Argument | Needed | Meaning |
| --- | --- | --- |
| `level` | yes | the level, 1 to 9999 |

Reply: A JSON string, a sentence (`the level of 1200 accounts is being set to 25; new accounts start at it`).

## Settings, log and audit

### `settings` (reads)

The server's switches, each with what is known of it.

It takes no arguments.

Reply: `{"settings": [...]}`, by name:

| Key | Meaning |
| --- | --- |
| `name`, `value` | the switch, and its value; empty when it is not set |
| `default` | always empty. A switch that is not set has the behaviour its `description` names |
| `kind` | `choice`, or `text` |
| `choices?` | what a `choice` switch takes |
| `description?`, `group?` | what it does, and the kind of switch it is. No hero has a switch of its own |
| `test?` | true for every switch |
| `changed` | true when it is set |

**Warning.** Some switches hold a secret or an address of the operator: `OW174_SIGNUP_CODE`, `OW174_SIGNON_RELAYS`, `OW174_GAME_RELAYS`. `settings`, `switches` and `changes` show their values in full, and
`setting.set` and `switch.set` write them in the server's log and in the audit log. Do not show these replies to others, and do not post such a log.

### `setting.set` (changes something; audited)

Set a setting as a typed value; kept across a restart.

| Argument | Needed | Meaning |
| --- | --- | --- |
| `name` | yes | the setting's name, as settings lists it |
| `value` | yes | its value; a choice setting takes one of its choices; empty takes it off |

It works from then on; what it reaches in a running match depends on the switch. `OW174_NET_SIM` is not kept across a restart.

Reply: `name`, `value`, `message`.

### `switches` (reads)

The test switches and their values.

It takes no arguments.

Reply: a list of `name`, `value`. The warning at `settings` holds here too.

### `switch.set` (changes something; audited)

As `setting.set`, but it takes any text, also for a switch with choices. `OW174_NET_SIM` is not kept across a restart.

| Argument | Needed | Meaning |
| --- | --- | --- |
| `name` | yes | the switch's name |
| `value` | yes | its value; empty takes it off |

Reply: the JSON string `set`.

Example, god mode for a mission played alone: `{"act": "switch.set", "args": {"name": "OW174_GOD_MODE", "value": "on"}}`. While
it is on, the hero of every player who plays from a game takes no damage from any source (strikes, scripted damage, the world's
kill of a fall), so it is never downed or killed; hits still count and show, the bots and a mission's units still target,
shoot and die as before, and objectives and scoring run unchanged. It is read at each hit, so it works in a running match;
`settings` lists it with the other test switches. Empty takes it off.

### `log.tail` (reads)

The end of the server's log.

| Argument | Needed | Meaning |
| --- | --- | --- |
| `limit` | no | lines, 1 to 1000 (100 when left out) |
| `level` | no | info (every line) or warn (only warnings) |

Reply: `{"lines": [...]}`, oldest first: `time` (as in the log, empty for a line without one), `level` (`info` or `warn`), `text`. With `level` `warn` these are the last `limit` warnings. Only the last 1 MiB of the log is
read. A text is cut after 1000 characters, and 32 or more hex digits in a row are replaced by `[hidden]`, because they could be a key.

The lines have names of accounts and addresses of players. They are for the operator of the server, not for a page that others see.

### `audit.list` (reads)

The audit log's verified entries.

| Argument | Needed | Meaning |
| --- | --- | --- |
| `limit` | no | entries, 1 to 1000 (100 when left out) |
| `after` | no | only the entries after this entry number |

Reply: `entries` (oldest first: `seq`, `time`, `actor`, `act`, `args`; `actor` is `chat admin NAME` for a chat command), `total` and `head`, the number and the hash of the log's last entry. Without `after`, or with 0, these are the last `limit` entries; with it, the first `limit` entries after that number, so a client that
remembers the last `seq` it saw reads on from there. The whole chain is checked first; a damaged log gives an error and no entries.

### `audit.head` (reads)

The audit log's last entry number and hash.

It takes no arguments.

Reply: `entries`, `head`.

### `audit.verify` (reads)

Check the audit log's whole chain.

It takes no arguments.

Reply: `entries`. An error when the chain is broken.

## Games

A game on this PC that is registered with the server, and the account it plays as.

### `games` (reads)

The games registered with the server: process, start, account.

It takes no arguments.

Reply: a list of `pid`, `started` (a number, which `game.remove` wants back), `account`.

### `game.add` (changes something; audited)

Register a running game with the server.

| Argument | Needed | Meaning |
| --- | --- | --- |
| `pid` | yes | the game's process id |
| `account` | no | the account's name |

Reply: the game, as `games` lists it.

### `game.remove` (changes something; audited)

Take a game's registration off.

| Argument | Needed | Meaning |
| --- | --- | --- |
| `pid` | yes | the game's process id |
| `started` | yes | its start, as games gives it |

Reply: `{"removed": true}`.

## Add-ons

`docs/DESIGN.md` ("add-ons") says what an add-on is and what the states mean.

### `addons` (reads)

The add-ons installed in addons/, which are enabled and which run, with the install state of the ones that change the game's files.

It takes no arguments.

### `addon.on` (changes something; audited)

Enable an installed add-on and start it now.

| Argument | Needed | Meaning |
| --- | --- | --- |
| `name` | yes | the add-on's name |

### `addon.off` (changes something; audited)

Take an add-on out of addons.json and stop it now.

| Argument | Needed | Meaning |
| --- | --- | --- |
| `name` | yes | the add-on's name |

## Not exposed yet: the modes' debug commands

The mode graphs take eight game messages that no graph sends and the match never raises: the retail game's debug or admin
commands. Each sets the mode's cheat flag (variable `0x4328`) as it acts, so a match that used one is marked. They are recorded
here for a later admin act; none is implemented. Evidence: the mode graphs `0xF4A` (Assault, Escort, Hybrid) and `0xEC2`
(Control), read with the gm4 walker (node numbers below are `0xF4A`'s).

| message | node | what it does |
|---|---|---|
| `0x70E` | n6 (`0xEC2` n7) | sets `0x4328`, waits, then sets `Phase` (`0x3B`) to 5: ends the match |
| `0x733` | n104 | sets the score from its parameters `Team0Score` / `Team1Score` |
| `0x7EE` | n105 | sets `DebugSpeedScalar` (`0x2872`) from its parameter: the objective's speed |
| `0x789` | n81 | sets `0x25CD` to true (read by Capture the Flag, Team Deathmatch, Yeti Hunter) |
| `0x8D9` | n210 | changes the mode's `Time` (`0x517`) |
| `0x8DA` | n212 | sets `Time` (`0x517`) from its parameter |
| `0x657`, `0x658` | n216, n215 | change the spawn room team (`0x6F1`) and the time used (`0x2F64`) |

Message `0x934` (restore a round's state: attacking team, checkpoint, scores, times, round number) is the other message only the
engine raises; a match resumed into a new instance would need it. Each round runs in one instance, so it is not needed now.

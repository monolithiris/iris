// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

//go:build !owclient || !windows

package main

const accountUsage = `usage: openwatch account <command> NAME [options]

The accounts of the server that runs on this PC. create and password ask for the password twice in the console and do not
show it; the server is sent only a salted verifier of it. openwatch admin account-create and account-password do the same
job another way: they hand the server the password itself, inside this PC, as a program without SRP code would.

commands:
  create NAME          give a new account its password
  password NAME        set an account's password again
  delete NAME          delete the account: its password with its ban, its sign-ins and its name in the friends lists of
                       others. Its profile is moved aside, not erased
  ban NAME [REASON]    refuse the account's sign-ins and end its play
  ban-ip NAME [REASON] ban the account and its IP addresses, those it signs in from later too: nobody makes an account
                       or signs in from them
  ban-address NAME ADDRESS
                       bar one more IP address for a banned account
  unban NAME           lift the ban and its addresses
  suspend NAME TIME [REASON]
                       refuse the account's sign-ins for TIME (7d, 12h, 90m) and end its play
  unsuspend NAME
  silence NAME TIME|permanent [REASON]
                       refuse the account's chat but in its group and to its friends, for TIME or for ever; the
                       player is told why in a red line, never kicked
  unsilence NAME
  comp-suspend NAME TIME|season
                       suspend the account from competitive play for TIME, or ban it for the rest of the season
  comp-unsuspend NAME  lift the competitive suspension or ban and forgive the season's leaves
  sr-tank NAME SR      set the account's tank SR (1 to 5000); its placements end and its hidden rating follows
  sr-damage NAME SR    the same for damage
  sr-support NAME SR   the same for support
  sr-open NAME SR      the same for open queue
  sr-all NAME SR       the same for all four at once
  kick NAME            end the account's play now: its sign-ins, its login streams and its lobby session
  say NAME TEXT        send the connected player a red line of the server's own in its chat
  notice NAME TEXT     show the connected player a yellow notice of the server's own above its chat
  letter NAME TYPE     give the account one of the client's letters, shown at its next login until it presses OK:
                       thanks, thanks-several, thanks-cheating, chat, sabotage or avoid
  avoids NAME          the players the account avoids as a teammate, and who avoided it within 7 days
  unavoid NAME [PLAYER]
                       end the account's avoid of PLAYER, or all its avoids
  admin NAME on|off    let the account use the chat commands that change its game, or not
  list                 the accounts that have a password

options:
  --password-stdin     read the password once, from the first line of standard input
`

const adminUsage = `usage: openwatch admin <command> [arguments]

The local admin surface of the server running on this PC (accounts: see openwatch account).

commands:
  acts                     every act the server offers, with its arguments; docs/ADMIN-PROTOCOL.md describes them
  info                     the server's version, start and addresses, and how many games, matches and players it has
  changes                  what an operator changed and a restart keeps: players to start, forced map, settings, cards,
                           Arcade, season, login limit
  login [N]                the most accounts signed in at once, with how many are signed in and wait: show it, or
                           set N (0: no limit). A game past it waits in the login queue. Kept across a restart
  log [N] [warn]           the last N lines of the server's log (100 when left out); warn shows warnings only
  signins-clear            forget the sign-ins of accounts that are not connected, when nobody new can sign in because
                           the server holds its maximum: nobody is disconnected
  notice TEXT              show every connected player a yellow notice of the server's own above its chat (a restart,
                           maintenance); account notice NAME TEXT shows one player

 matches and queues
  players [--fields F]     the connected players as JSON; F: event, challenge, side, balance or all, with commas between
  matches                  the running matches with their ids, players and phases
  match-end ID             send all players of the match ID to the menu; it closes when they have left
  queue-accuracy           how close the role cards' estimated waits came to the real ones, per card, pick and pass
  snapshot ID              the bodies of the running match ID with a place: kind, team, hero, position, facing, alive
  suspects                 the players whose aim over their last matches looks like a cheat's, the likeliest first: watch
                           their last match before you ban

 Play menu (CARD, MAP and MODE are names or GUIDs)
  match                    how many players start a match, and the cards with numbers of their own
  match-default PLAYERS    the number for every card without one of its own, 0 to 64; 0 waits for full teams
  match-set CARD PLAYERS [on|off]
                           the number of one card, and whether searching players join its running matches (off when left
                           out). match-set CARD 1 and then card-only CARD MAP MODE give one player a test match
  map [MAP|none]           the map that every queue plays: show it, or force MAP, or force none (random, off and default
                           mean none too). Kept across a restart
  maps [--fields F]        every map with its GUID; F: modes, cards, picture or all
  card [CARD|all] [--fields F]
                           the queue cards, or one card with its pairs of a map and a mode, or all with their pairs;
                           F: modes, competitive, shown, live, hostable_why or all
  card-maps CARD on|off MAP [MODE]
                           switch maps of a card on or off, in one mode or in all. MAP is one map, several with ; between
                           them, or all
  card-only CARD MAP [MODE]
                           leave a card one map alone, in one mode or in all it has there
  card-reset CARD          let a card play the maps and modes of its own data again

 Arcade, season, events
  arcade [ACCOUNT] [--fields all]
                           the seven slots of the Arcade as ACCOUNT, or a new account, sees them, and the groups that
                           could be there; --fields all prints the whole reply
  arcade-set SLOT GROUP    put the group of a card in a slot for everybody, or none to empty the slot
  arcade-reset [SLOT]      give a slot, or every slot, back to the game
  season [N]               the competitive seasons and the one that runs: show them, or run season N for everybody
  events [--fields F]      the events an account can run, the key each names, which greet, and which one new accounts get;
                           F: cards, map_swaps or all
  event ACCOUNT EVENT [--week N]
                           stop the account's event and start EVENT with its hero challenge, at week N, else at the
                           account's week, else at the first. off only stops
  event-all EVENT [--week N]
                           the same for every account, and for those made later
  greet ACCOUNT            let the account's event greet it once more
  challenges               the hero challenges and the event of each
  challenge ACCOUNT NAME   give the account a hero challenge, its wins counted from 0; off takes it away

 accounts and items
  accounts [--fields F]    the accounts that have a password; F as for players
  account-create NAME [--password-stdin]
                           make an account from a password, typed twice or read from standard input
  account-password NAME [--password-stdin]
                           set the password of an account again; its sign-ins and its lobby session end
  account-delete NAME [--profile keep]
                           delete the account. Its profile file is moved aside as <file>.removed-<time>, or not touched
                           with --profile keep
  items [--account NAME] [--hero H] [--kind K]
                           the items there are, by hero and kind, and which of them the account owns. H is a hero, or none
                           for the account's own list; without a filter there are about 7000
  give NAME ITEMS [--hero H] [--kind K]
                           give the account items: GUIDs with commas between them, or all, narrowed by hero and kind
  take NAME ITEMS [--hero H] [--kind K]
                           take items away; what the account has from its start or its level stays. There is no undo
  balance NAME [--credits N] [--comp-points N] [--league-tokens N] [--level N] [--boxes N] [--box-type T]
                           set numbers of the account: N sets, +N adds, -N takes away. T is a loot box type by name or
                           number, Standard when left out
  sr-everyone QUEUE SR     set the SR of every account (1 to 5000) in QUEUE: tank, damage, support, open, or all for the
                           four; placements end and each hidden rating follows (one account: openwatch account sr-tank)

 tests in a running match (ACCOUNT plays in it)
  hero ACCOUNT HERO        pick HERO for the account's player as its hero select's pick would
  ult ACCOUNT [SHARE]      fill the ultimate of the account's hero (SHARE of its cost, 1 when left out)
  heal ACCOUNT [SHARE] [BOT]  heal the account's living hero to SHARE of its maximum pools (1 when left out), as a health pack
                           heals; with BOT (as bot-hurt takes it: last, all, enemy, ally, enemies, allies or an entity id)
                           the account's living bots that BOT picks instead
  cooldown ACCOUNT [BUTTON]  set the account's hero's running ability cooldowns to 0 (BUTTON all, lmb, rmb, shift, e, q
                           or a logical button number; all when left out), as the Workshop's Set Ability Cooldown does
  bodies [hero|npc]        the bodies that bot can play: heroes, and training bots and mission characters (npc)
  bot ACCOUNT HERO [MODE] [PLACE]  put a bot that plays HERO in the account's match (MODE passive: no AI, a target;
                           ally; passive,ally; enemy; follow: it walks after the account to 2.5 m and still fights,
                           as ally,follow. PLACE X,Y,Z or AHEAD[,RIGHT] metres from the account's facing)
  bot-press ACCOUNT BUTTONS TICKS [BOT] [FACE] [WALK]
                           let a bot of the account hold BUTTONS (bits: 0x01 fire, 0x02 second fire, 0x08 and 0x10
                           abilities, 0x20 ultimate, 0x40 jump, 0x80 crouch, 0x800 melee) for 1 to 3600 TICKS. BOT last,
                           enemy, ally or an entity id; FACE player, keep or degrees; WALK FORWARD,RIGHT, -127 to 127
  bot-ult ACCOUNT [BOT] [SHARE]
                           fill the ultimate of a bot of the account (SHARE of its cost, 1 when left out)
  bot-hurt ACCOUNT [SHARE] [BOT]
                           take bots of the account down to SHARE of their maximum pools (0.5 when left out; 0 kills); all
                           of them, those of one team (enemy, ally) or one by its entity id
  bots [ACCOUNT]           the hero bots of the running matches (of the account)
  bots-off ACCOUNT        take the bots the account put in its match out again
  teleport ACCOUNT X,Y,Z    put the account's living hero at a place, at rest (over a map's invisible roof, such as
                           Eichenwalde's at y 32 to 33, it stands on the roof)
  face ACCOUNT YAW [PITCH]  turn the account's hero's view to YAW degrees (0 +Z, 90 +X) and PITCH degrees (up positive)
  face ACCOUNT at X,Y,Z    turn the account's hero's view to look at a point from its eyes
  bot-teleport ACCOUNT BOT X,Y,Z  put the account's living bots that BOT picks at a place, at rest (BOT as bot-press
                           takes it: last, enemy, ally, all, enemies, allies or an entity id)
  phase-time ACCOUNT SECS [assemble]  set the time the current phase of the account's match has left (assemble: only the assemble countdown)
  mode-var ACCOUNT VAR VALUE  write a variable of the game mode entity of the account's match (VAR hex 0x... or decimal),
                           as its graphs write it: the Tutorial's step, mode-var ACCOUNT 0x1721 5 (TutorialCurrentPhase 1-5)
  mode-state ACCOUNT GRAPH NODE  jump a graph the account's game mode entity runs to its state at NODE, as the graph would
                           reach it: the Tutorial's Visor lesson, mode-state ACCOUNT 0xB58 184 (in step 4)
  mode-pass ACCOUNT VAR      play the mode's graph that writes VAR's next value on to that write, as if played:
                           the Tutorial's next step with what its lessons hand on, mode-pass ACCOUNT 0x1721
  start ACCOUNT WHAT [MODE] [PLAYERS] [CARD]
                           start practice, tutorial or a map (as .map takes it) for a connected account; CARD is the GUID
                           of a queue card whose rules the match plays (auto for MODE and "" for PLAYERS keep the map's own)
  join ACCOUNT WITH [TEAM]  put the connected ACCOUNT in WITH's running match on TEAM (0 or 1, 1 when left out): a
                           test of two games of one PC in one match
  team ACCOUNT attack|defend|none
                           the side the account plays on, now and in later matches; none lets the match decide and moves nobody

 maps
  map-objects MAP [MODE]   the objects the map places, a line each: kind, id (entity, else p and its placeable), X,Y,Z,
                           label, spawn teams; spawn points, health pads, control points, payloads, doors, bots. MAP and
                           MODE are GUIDs, as maps lists them; MODE keeps the ones that stand in that mode
  map-volumes MAP [MODE]   the map's damage areas (kill volumes and the rest): placeable, amount or lethal, each box's
                           centre and half size
  map-routes MAP           the payload and platform routes: start, end and their checkpoints with X,Y,Z

 settings, games, add-ons, audit log
  settings                 every setting with its value, its choices and what it does
  setting NAME VALUE       set a setting to one of the values it takes; "" takes it off. Kept across a restart
  switches                 the test switches and their values
  switch NAME VALUE        set a test switch to any text; "" takes it off. Kept across a restart, but not OW174_NET_SIM
  games                    the games registered with the server: process, its start, account
  game-off PID STARTED     take a game's registration off, as its launcher does when the game ends
  addons                   the installed add-ons: which are enabled, which run (openwatch addons needs no server)
  addon-on NAME            enable an add-on, keep that in addons.json and start it
  addon-off NAME           disable an add-on, keep that in addons.json and stop it
  integrity status         show active built-in integrity mode, disclosure digest/scope, retention and session counts
  integrity sessions [ACCOUNT] [--account NAME]
                           show per-session integrity consent, attestation replies, missed probes and detections
  integrity detections [LIMIT] [--limit N] [--account NAME]
                           show recent confirmed integrity detections from the private daily integrity logs
  aimstats [LIMIT] [--limit N] [--review-only true|false] [--player NAME]
                           show recent match aim-statistics summaries
  economy status           show active non-commercial economy mode, auto-refill, XP multiplier and reward code counts
  economy set [MODE] [--mode sandbox|progression] [--xp-multiplier F]
                           change live economy mode and/or match XP multiplier (0.5 to 10.0)
  reward-code create CODE [--label TEXT] [--max-uses N] [--per-account-limit N] [--expires-at RFC3339|--expires-in DUR]
                           [--credits N] [--comp-points N] [--league-tokens N] [--boxes SPEC] [--box-type TYPE] [--items GUIDS]
                           create a free, non-commercial server reward code
  reward-code list         list all configured reward codes and redemption counts
  reward-code revoke CODE  deactivate a reward code so it can no longer be redeemed
  audit [N]                the last N entries of the audit log (100 when left out)
  audit-head               the audit log's last entry
  audit-verify             check the audit log's whole chain
  repair-audit             with the server stopped: cut a half-written last line off the audit log, and record that
`

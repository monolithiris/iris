# Workshop (custom game rules)

Server-side map of the Workshop and the state of its executor (`internal/game/workshop`). This file keeps what the
server code relies on and the ordered plan. Evidence: MEASURED or HYPOTHESIS (with the check).

## 1. Data model (MEASURED, generic settings 054)

| asset | class | holds |
| --- | --- | --- |
| `0x0CA0000000000154` | `STUGenericSettingsCustomGameConditions` | `m_targets`: the 14 events (index 0 Ongoing - Global, 1 Ongoing - Each Player,...); `m_conditions`: the one condition, graph `0x14A4`, params value / operator / value |
| `0x0CA0000000000155` | `STUGenericSettingsCustomGameActions` | Stock `m_actions`: 222 actions `STUCGLogicScript` {`m_displayName` string GUID, `m_graph`.01B, `m_params`}; 211 name a graph, 11 are flow control (If, While, Wait, Call Subroutine...) |
| `0x0CA000000000019D` | `STUGenericSettingsCustomGameActionsInInstance` | the same 211 graphs (second list, cv14) |
| `0x0CA0000000000162` | `STUGenericSettingsCustomGameValues` | 267 values (no graphs: server code), 40 enums, 725 built-in strings |
| `0x0CA00000000001D5` | `STUGenericSettingsCustomGameExtensions` | 10 Workshop Extensions |

- `graphmap.Collect` now holds these five assets as records and queues every graph they name (`graphmap.WorkshopCatalogue`,
  `gamedata.DecoderVersion` 51): all 212 graphs and the catalogue are in the server's graph data. Test:
  `TestTheCatalogueAndEveryActionGraphAreInTheGraphData`.
- Calling convention: an action graph reads parameter i from dynamic variable `0x4933[i]` (`ArgsVar`), sets `0x1D8E` = list(`0x4933[0]`)
  (targets), does the work, ends in `STUStatescriptActionCGLogicActionDone` ("action finished", unmodelled: follows its out plug). Parameters are read
  through `STUConfigVarGetCGLogicValue` {`m_valueObject` value, `m_minValue` min, `m_maxValue` max}: client evaluator evaluates the
  wrapped value and copies it (no compare seen), so `expr` now passes it through (HYPOTHESIS: the range is the editor's).
- Condition graph `0x14A4` (MEASURED, gdump): Entry -> BooleanSwitch n3 (gate: `cv0 && cv1`, cv0 = parameter read of the map
  {`0x229A` "Identifier": `0x4878` Boolean} (opcodes `7 0 14 0 19 1 0`, always true), cv1 = `STUConfigVarIsCGLogicConditionTrue`{var `0x5753`})
  -> Switch n4 (`STUStatescriptStateSwitch`) over the operator identifiers `0x0D8...333A` == / `333B`!= / `333C` < / `333D` <= /
  `333E` > / `333F` >= (+ a 7th case with no value) -> one BooleanSwitch per operator over `0x4933[0]` and `0x4933[2]` ->
  true plug begins state n0 `STUStatescriptStatePassCGLogicCondition`. The comparison holds when n0 is on.
- `STUConfigVarIsCGLogicConditionTrue` (E1, MEASURED class / HYPOTHESIS meaning): OWLib `STUConfigVarBoolBase` with one embedded config var
  `m_dependencyProviderIndex`; node-classes registers it with the base `1482DDBB`'s (no own evaluator), so `expr` reads
  it as the truth of the wrapped value. `0x5753` ("Yes or no, while on", scriptedit) has no graph writer: the executor sets it
  true on each condition it evaluates (`workshop.OnVar`); a disabled condition (GameSetup element `bool) is not run.
  Check: a stock rule with a disabled condition, or the server's write of `0x5753`, in a capture.
- Set Global Variable (`0x1367`): `STUStatescriptActionCGLogicSetVar` writes, on the settings entity `STUConfigVarGetMasterEntity`, the variable named by
  `0x4933[0]` (out_Var expression opcodes `14 0 8 0 6 0 17 72 0`) = `0x4933[1]`: Workshop global variables are the settings
  entity's variables (`workshop.Globals`).
- Opcode 72 (E2, MEASURED): `Expression_run` case 72 ([71]`), no operand:
  pops an index (to int, held in 0..127) and an entity. As an out var with only the entity left it writes the descriptor
  case 32 writes (entity scope) with key `uint16(index - 129)`, so Workshop variable i is entity variable `0xFF7F + i`
  (`expr.EntityVarKey`, `expr.IndexedEntityVar`, `nodes.writeEntityVar`); as a value it reads that entity's variable through
  the context's entity lookup (HYPOTHESIS that the read applies the same key: `0xd8` not read).

## 2. What runs where (stock)

- Client: editor UI and its validator (against 0x154/0x155/0x162), the compact text codec (v3/v4),
  clipboard text, Inspector; it receives the rule tree in the GameSetup (custom game 240xx/233xx, match 20300).
  No client code runs rules (no executor in the binary). The action graphs replicate like any statescript (HUD text, effects).
- Server: the rule executor (events, condition re-evaluation, flow control, the 267 values, variables, subroutines, load
  limits) - not in the client, so derived from the catalogue descriptions and client-visible results.

## 3. The executor slice (`internal/game/workshop`)

- `LoadCatalogue(store)`: actions, events, condition, enum members from the records.
- `Rule{Event, Conditions{Left, Op, Right}, Actions{Action, Args}}`, values `Literal`, `EventPlayer`.
- `Executor.Tick(frame, players)`: Ongoing - Each Player per player, fires on the false-to-true edge of its conditions;
  `Compare` runs `0x14A4` with `0x4933` = [left, operator, right] on the player's component; `Run` creates the action's graph
  instance with `0x4933` = the evaluated arguments, runs a frame, destroys it. No per-action code.
- Tests (`go test./internal/game/workshop/`, needs OW_CLIENT_EXE + OPENWATCH_CACHE):
  all three pass, none skip (ws2): catalogue; the condition (6 operators x equal/less/greater, 3 true per pair, 6 distinct
  answers); Ongoing - Each Player edge firing + instance cleanup + global variable 3 = 42 (entity variable `0xFF82`).

## 3a. Text export import (ws3)

- `ParseText` (parse.go) reads the editor's text export: `settings` skipped (custom game settings, not rules), `variables`
  (global/player index -> name), `subroutines`, `[disabled] rule("name") { event / conditions / actions }`; statements split on
  top-level `;`, per-statement comment strings and the `disabled` prefix read; values are nested calls, bare names, numbers,
  strings and `X.Var` (Var a declared variable; names may hold dots, "D.Va"); conditions split on a comparison, actions on an
  assignment (`=`, `+=`...).
- Names (names.go, MEASURED): a `.0DE` string asset is 2 header bytes + NUL-terminated UTF-8 (`0x0DE00000000077DE` =
  "Set Global Variable"). `Catalogue.LoadNames(source)` maps action/event/value/enum-member display names to entries.
- Catalogue fixes (MEASURED, 0x162): an enum is `STUCGLogicEnum` {`m_enumIdentifier` id, `m_defaultChoiceIdentifier` default member,
  `m_choices` members `STUCGLogicEnumChoice`}; ws1 read `m_identifier`/`m_members`, so `Enums` was empty. Values `STUCGLogicValue`
  {`m_displayName`, `m_identifier`, params `m_inputDefs`} are now `Catalogue.Values`. Enum parameter `STUCGLogicParamEnum` names its
  enum in `m_enumIdentifier`; Button/Team/Hero take literal-kind params (`STUCGLogicButton`/`STUCGLogicTeam`/`STUCGLogicHero`) naming no enum.
- Operators: the operator param (`STUCGLogicOperator`) has no names and `0x0D8...333A..333F` are no 0x162 enum members, so
  `Executor.OpsByBehaviour` names them by the stock graph's answers (equal/less/greater): == 333A,!= 333B, < 333C, <= 333D,
  > 333E, >= 333F (agrees with section 1).
- `Binder.Bind` -> executor rules + `Coverage`. Values evaluated (bind.go `builtins`, by display name; match/player state via
  the `MatchState` interface): Event Player, True, False, All Players, Has Spawned, Is Alive, Is Between Rounds, Host Player,
  Is Button Held, plus the one-parameter literal/enum form (Button(X), Team(X): the member; HYPOTHESIS for literal kinds: the
  enum holding the name).
- Coverage of `testdata/boxing.txt` (the user's "Overwatch boxing improved", Elimination): 42 rules (19 disabled section
  headers, 23 live, all Ongoing - Each Player); actions 23 distinct: 23 in the catalogue, 23 with a graph; events 2/2; values
  58 distinct names = 26 catalogue values (11 evaluated) + 17 enum members + 15 unknown (13 hero names, the wait behaviours
  "Ignore Condition"/"Abort When False"). Rules bound 4/23.
- Run (`TestTheBoxingExportBindsAndRuns`, headless components + fake `MatchState`, 120 frames, 2 players): "cooldowns" fires
  per player (Set Ability Cooldown graph x6), "Primary Fire to melee" only for the player holding Primary Fire (Press Button
  x1), "between rounds" only after the match goes between rounds (Set Move Speed/Set Gravity/Set Ultimate Charge x2 each);
  no instance left. Not a real match yet: no server match drives the executor (E10).

What the file still needs, ordered (rules it unlocks):
1. Event hero filters (`Ongoing - Each Player; All; Ana`): 7 rules.
2. Hero literal: hero names -> hero GUIDs for `Hero(X)` (5 rules).
3. Values: Is Using Ability 1 (3 rules), Is Using Ultimate, Hero Of, Players On Hero, Null; then Ultimate Charge Percent,
   Health, Facing Direction Of, First Of, Randomized Array, Opposite Team Of, Team Of, Allowed Heroes, Custom String (strings).
4. Flow control: Wait (+ wait behaviour literal `STUCGLogicWaitBehavior`: names in client code, not 0x162), Abort If (E3/E5).
5. Player variables and the `X.Var = v` assignment (Set Player Variable, "Sigma ult").
6. A match driver: the server match (Elimination) ticks the executor with a `MatchState` of its players (E10).

## 3b. Match driver and more values (ws4)

- E10 (match/workshop.go): `Match.RunWorkshop(executor, names)`; every `Update` runs `stepWorkshop` after the mode step:
  Ongoing - Each Player for each player that has spawned into the world (`p.spawned`). Each player's action graphs run on a
  Workshop component of its own for the player entity (`runtime.NewComponent`, the match's names/graphs), so they never step the
  body or controller scripts outside their command frames; globals are a `workshop.Globals` on `GameModeEntity`. A panic stops
  the rule set, not the match. `workshop.Compile` = operators (`Catalogue.Operators` + `OpsByBehaviour`) + bind + executor.
- MatchState from the match: Has Spawned = has a hero body; Is Alive = body and not dead (combat); Hero = the body's 075;
  Is Between Rounds = mode stage 4 (round end; HYPOTHESIS); Host = first non-bot player (HYPOTHESIS); Team members "All Teams"/
  "Team 1"/"Team 2" -> -1/0/1 (HYPOTHESIS team index 0 = Team 1). NOT answered (false): Is Button Held (Button member ids not
  mapped to command button bits), Is Using Ability 1/2/Ultimate (which body states count is not derived).
- Hero names: `HeroNames(store)` = graph bodies' name text (075 `m_externalName`), playable first. Used by `Hero(X)` and the event
  hero filter (`Ongoing - Each Player; All; Ana`); event team filter = Team member. Slot filters not run yet.
- Values added: Null (null entity), Hero Of, Players On Hero, Is Using Ability 1/2, Is Using Ultimate.
- Actions that wait (E3, generic): an action graph whose instance still has a state on after its first frame is kept; the rest of
  the rule waits until no state is on (HYPOTHESIS: STUStatescriptActionCGLogicActionDone "action finished" leaves no state on), and the component runs
  one frame per tick meanwhile. Wait = graph 0x1370 (StateWait): 0.5 s holds the next action 31 frames (TestAWaitHoldsTheRestOfTheActions).
  Wait behaviour literals (`STUCGLogicWaitBehavior`, names in client code): "Abort When False" drops the rest when the conditions go false
  during the action; the graph gets a null member (identifiers open). Abort (no graph) ends the actions. A running rule does
  not fire again until its actions end.
- Tests: `TestAMatchRunsTheBoxingWorkshopScript` (match: Elimination/Ecopoint 1v1, cooldowns fires 0 before the picks, once per
  player after, Set Ability Cooldown x6), `TestAWaitHoldsTheRestOfTheActions`, boxing bound >= 18.
- boxing.txt: rules bound 18/23 (ws3 4/23); unknown names 0. Still missing for the 5 others: Ultimate Charge Percent (ana ult,
  Sigma ult), Health (d.va egg), Custom String (Sombra invis 5 secs), player variables `Event Player.SigmaUlt` (Kinetic Grasp).
  Bound but answered false by the match: Is Button Held (most input rules), Is Using Ability/Ultimate.

Next generic steps: Button member -> command button bit (client action table, memory: Interact 0x04, melee
0x800) for Is Button Held; Is Using Ability from the hero's ability states (the kit's ability slots in the hero data);
 player variables (`0xFF7F + i` on the player entity) and `X.Var = v`; Health/Ultimate Charge Percent from combat/
ultimate; strings (Custom String, HUD text graphs need E3 instances that persist); the other events (E4) and a lobby/
loader path that hands a script to the match (Deps/admin command) instead of tests only.

## 3c. Real inputs, abilities, variables (ws5)

- Is Button Held (MEASURED, game data): the Press Button action graph `0x1380` plays `0x1381`, whose `STUStatescriptStateAIPressButton` node lists
  `configVars` pairs {`STUConfigVarIdentifier` Button member, `STUConfigVarLogicalButton`}: Primary Fire `4A3A` 20, Secondary
  Fire `4A3B` 29, Ability 1 `4A3C` 35, Ability 2 `4A3D` 36, Ultimate `4A3E` 37, Interact `4BAA` 30, Jump `4A3F` 11, Crouch
  `4A40` 12, Melee `6ED8` 31, Reload `6ED7` 14. `workshop.ButtonMap` walks the action graph and the graphs it plays (no table in
  code); the match answers with the body statescript's held set (`buttonHeld`, the same set the hero graphs' button conditions
  read; command bits -> logical buttons in driver/input.go edgeBits). The hero graphs agree: Genji's ability nodes start on 35
  (`0x1DB` Swift Strike), 36 (`0x3A3` Deflect), 37 (`0x317`), 20/29 (`0x304`), 31 (`0x43`).
- Is Using Ability 1/2/Ultimate (HYPOTHESIS): a running `nodes.Ability` (flag 1) of the body statescript whose start button
  (`m_startButton`) is the slot's member's logical button. The bench's earlier "pushed and popped at once" (ab1) was
  Elimination's round intro, not a server fault: the intro camera `0xD42` applies message `0x72A`, whose entry in the respawn
  cycle `0xC8E` (n47 GameMessageEntry -> n48 -> n49 Stack) holds the ability stack variable 33 at priority 20 (Swift Strike
  pushes at 10, Deflect at -5) for about 5 s after the heroes spawn; a press then pushes and is taken off by `StackChanged`, as
  the data says. The match test now waits for the hold to lift (`abilityHeldOff`) and asserts Is Using Ability 1/2 (10/10,
  30/30 ticks); `TestAbilityOneRunsAfterATapOnFourHeroes` covers Genji, Tracer, Winston, Reaper on the practice floor.
- Variables: `X.Var` reads (`VarRead`) entity variable `0xFF7F + i` of player X, `Global.Var` of the settings entity, from
  `Executor.Vars` (the match's `workshop.Globals`, which now also stores player entities' Workshop keys). `X.Var = v` binds to
  Set Player Variable (X, i, v) / Set Global Variable (i, v) with the index as a number (opcode 72). `+=` etc. (Modify *
  Variable) not bound. Set Player Variable's write is not asserted by a test yet.
- Match test (`TestAMatchRunsTheBoxingWorkshopScript`): A holds command bits: Primary Fire to melee fires once (bit 0x01), Reload
  + crouch fire once (0x400|0x80). boxing.txt binds 19/23 (ws4 18): Sigma ult/Kinetic Grasp bound; left: Health (d.va egg),
  Ultimate Charge Percent (ana ult, Sigma ult), Custom String (Sombra invis).
- Not done in ws5 (still HYPOTHESIS): between rounds = mode stage 4, host = first non-bot player, team 0 = Team 1; event slot
  filters; how a custom game's script reaches the stock server (lobby/GameSetup; E7/E8).

## 3d. Rest of boxing.txt, player variables, script path (ws6)

Bound 23/23 enabled rules (`TestTheBoxingExportBindsAndRuns` now fails on any unbound rule). New values: Health (combat
`Vitals.Total`), Ultimate Charge Percent (100 * #342e / #338e of the steered body), Custom String (text parameter
`STUCGLogicString` taken as the quoted string; `{0}{1}{2}` replaced; arguments left out of the export are Null), Team Of, First
Of, Randomized Array, Allowed Heroes (the hero select's `UsableHeroes`). Event filter `Slot N` (match: lobby slot; HYPOTHESIS
stock numbers it per team). `+= -= *= /= %= ^=` bind to Modify Player/Global Variable with the operation member of that name.
PROVEN from graph `0x136C`: its Switch cases are the operation members (Add `0x0D80000000004A29` -> `op72 + v`, Subtract
`4A2A` -> `-`, Multiply `4A2B`, Divide `4A2C`, Modulo `4A2D`, Raise To Power `4A2E`, Min `4A5A`, Max `4A5B`, Append `4A2F`,
Remove By Value `4A30`, Remove By Index `56A3`); the symbol -> member pairs are the text form's (HYPOTHESIS, editor code).
Two runtime fixes: `STUConfigVarCGLogicClamp` (the value the Modify graphs write) evaluates its `m_value` (client evaluator,
shared by 32 classes: pass-through), so Modify wrote null before; and a player's variable lives in the component its action
graphs run on (`writeEntityVar` keeps an own-entity write there), so `Globals.PlayerVar` reads it there and writes from
another player's graph go there too: "X.Var" reads never saw Set/Modify Player Variable before.
Test: `TestCompoundAssignmentsSlotsAndPlayerValuesRun` (Count = 10 += 5 -= 2 = 13 from slot 0 only, Slot 5 never, Hits += 7 for
both players once Health is 15). Match test fires cooldowns / Primary Fire to melee / Reload+crouch; the hero-gated rules
(d.va egg, ana ult, Sigma ult, Sombra invis) bind but are not driven in the match test yet (need those heroes + health/ult).
ws5 (match test, real values): Health(A) = Genji's full pools 200 (combat `Vitals.MostTotal` from hero data), 170 after 30
damage; Ultimate Charge Percent = 50 at #342e = #338e / 2 (cost 1932 set by the graphs), 100 at full; Is Using Ultimate true
30/30 ticks of Dragonblade (bit 0x20 -> logical 37), Is Using Ability 1/2 10/10 and 30/30. boxing.txt bound 23/23 (no change).
Is Using Ability = running `nodes.Ability` by start button stays HYPOTHESIS (no client reader of the Workshop value looked up).

Guesses of ws4, still HYPOTHESIS (not proven this pass): "between rounds" = mode stage 4 (elimination_test.go
stageRoundEnd; the stock value is server code, no client reader), host = first non-bot player (lobby data has no host field
we parse yet: proven only by the 24xxx lobby messages, L1), team index 0 = "Team 1" (Team members are 0x162 enum members; the
match's team index is the lobby's). Each needs the custom game lobby capture (L1) or a client reader of the Team member.

Script path in stock:
1. Editor (client UI, menus 054) holds the rule tree and exports clipboard text ("Copy Settings", our boxing.txt form).
2. Storage/transport form: the compact text v3/v4 (RLE `#N`/`@N` expansion, `v3|v4 [ rules {..} ]`), parsed from
   GameSetup into the rule tree and validated against
   054's 0x154/0x155/0x162 ("Value mismatch (please re-save your script)").
3. Lobby: the custom game groups (24000 create; 24008-24025 client emitters; 23300-23328 handlers) carry GameSetups (with the rule block). Which message is "host edited the
   script" is unknown (no names).
4. Match: 20300 carries the GameSetup to the client (Settings card, Inspector); the server runs it (no client
   executor).

Next steps, ordered: (S1) server codec for the compact text v3/v4 and the rule tree, oracle = round trip of the client's own strings; (S2) map the tree onto `workshop.Script` (rules/conditions/
actions by catalogue index, so ParseText becomes one of two front ends); (S3) custom game lobby: accept the GameSetup blob in
24xxx (needs L1 capture: one hour of the user's "Copy Settings" + message log), keep it per lobby, hand it to the match;
(S4) match: bind + run at start (RunWorkshop), send it in 20300; (C1) client: Workshop editor/inspector from the
parsed 054 menus (no replacement UI), clipboard import via the same text parser.

## 3e. Stock compact text and the rule tree (ws7, `tree.go`)

MEASURED unless marked.
- Compact text parser: clears the tree, expands the run-length code (`#N` = N `'0'`, `@N` = N x `"0,"`,
  N in 2..9, else "String decompression failed..."), then parses. Whitespace = tab, LF, CR, space and
  **comma** (mask `0x100100002600`). Blank text = empty tree (no error).
- Grammar (`ParseCompact`): `v<3|4>` `[` rule* `]`;
  rule `{ {i32 event, i32 team, i32 player, u64 id} [cond*] [action*] }`;
  cond `{i32 disabled, i32 index, [node*]}`; action `{i32 index, [node*]}` (no disabled flag in the text);
  node: `{i32 kind, u64 value, bool, bool, i32 subcount, [u64*]` then v3: one string,
  v4: `[str*]` `}`. Rule name, rule disabled and element comment are not in the text.
- Numbers: i32 (decimal or `0x` hex, "Expected integer"); u64: with `.` or a leading `-` it is a float
  stored as its 32 bits zero-extended, else `strtoull`.
- Strings: `'...'`, escapes `\x` for x in `\trfn^'ha` -> `\ TAB CR FF LF " ' # @`;
  an unknown escape is the character itself. `#`/`@` are escaped because the expansion runs over the whole text first.
- Validator (loads 054 `0x154/0x155/0x162`): skips rules with event >= 14; condition indexes the `0x154`
  list, action indexes `0x155` (m_actions); pads an element's nodes to its entry's
  parameter count with defaults by parameter kind (4 bool, 5 i32, 6 u32; 0xC nested value; 0xD enum member id; 0x15).
  HYPOTHESIS: nested values use a prefix u64 stream (kind, payload per sub-parameter).
- Writer: `Tree.Compact` is ours.
- S2 (`TreeFromScript`): element level only: event index, conditions (index 0, disabled), action indices (assignments ->
  Set/Modify Global/Player Variable). boxing.txt: 42 rules text -> tree -> compact (1373 B) -> tree, every action index names
  the text's action (`TestTheBoxingExportRoundTripsThroughTheTree`). Nodes are left empty (validator pads defaults).
- Open: nested value stream grammar and auxiliary flags (needs a stock-written oracle: a share string/preset or capture);
  event id u64 and the Team/Player encodings; tree -> Script needs the nodes.
- S3 (next): lobby group `A6E53896`: accept 24009 (GameSetup + u64) / 24010 (GameSetup + bool) and 24008 (state with
  rule block); keep the GameSetup per lobby; echo in 23305/23306 (`21286B49`); script = GameSetup rule tree and
  compact text. Which id is edit/echo/start is unknown (L1 capture).
- S4 (next): at match start `ParseCompact` (or the tree) -> Script -> `Compile`; send the GameSetup in 20300 (schema
  `C77F6403`): locate the GameSetup field in the 20300 schema before writing it.

## 3f. 20300 GameSetup and the client side of the actions (ws8)

- S4 DONE (MEASURED, `data/game_schemas_174.json` C77F6403/20300): u8 kind, the 1064-byte game struct; game struct
   = 632-byte block, its = the 312-byte GameSetup; GameSetup = the 168-byte rule tree (rules array of 0x78-byte
  rules: conditions, actions, event {u64, i32, }, disabled, name; element
  {nodes, i32, bool, (conditions only), string }; node exactly the layout), the
  compact text. "" was game-struct relative: no conflict with InstanceMessage. Client reader:
  (only caller of) re-parses text ptr/len of its source when the length differs from its cache.
- Server: `Tree.Setup` / `SetupTree` (setup.go), `Match.ShowWorkshop(tree)` merges it into `gameStruct`
  (`TestTheBoxingSetupTravelsIn20300`: 42 rules through a real 20300 encode/decode, 5010 B; `TestAMatchRunsTheBoxingWorkshopScript`
  checks InstanceMessage). Without a rule set gameStruct still writes one rule per player with the player's name at (Python
  era, no stock reader found: HYPOTHESIS, likely wrong; remove once a stock 20300 capture or reader says so).
- Client presentation (`TestActionGraphsClientPresentation`, OW_WS_PRESENT=file): 25 action graphs hold ClientOnly nodes:
  HUD/UI via `STUStatescriptStateUXPresenter` (Create HUD Text 0x1D8A x5, Create In-World Text 0x1D8D, Create Progress Bar HUD
  Text 0x2E53,... In-World Text 0x2E6A); effects (Create Effect 0x1CE8, Play Effect 0x1DB1 ActionEffect, Create Beam Effect
  0x20EA, Create Icon 0x1AB1 STUStatescriptStateUXInWorldCalloutTarget); client-only game messages via `STUStatescriptActionSendClientOnlyGameMessage` (Communicate 0x1D51, Set Objective
  Description 0x1D7D); facing/camera (Start/Set Facing 0x1DAC/0x1DB2 split client+server, Start Camera 0x1E87 STUStatescriptStateCameraLookAt);
  the Disable* HUD toggles (Kill Feed 0x2983, Hero HUD 0x2986, Scoreboard 0x2989, Game Mode HUD 0x298C, Messages 0x298F,
  In-World UI 0x29C3, Nameplates 0x29CE, Text/Voice Chat 0x2FC7/0x2FC9: a BooleanSwitch + STUStatescriptStateSendGameMessage "apply a message
  while on"), Set Status 0x1C4B, Start Forcing Player Outlines 0x29F0, Disable Built-In Game Mode Music 0x1E89.
- Small Message 0x1D7B / Big Message 0x1D7A (boxing uses Small x5): no ClientOnly node; SetVar + "Send values from the server"
  (STUStatescriptStateForceSyncVars, sync vars) + networked "Send a message if" (STUStatescriptActionSendClientOnlyGameMessage) game message 0x024..F70 / 0x024..FCE with a string
  param. No graph in the store takes 0xF70/0xFCE (senders only: 0x67, 0xCB, 0x169, 0x173 / 0x29, 0xB5, 0x10F), so the taker is
  native client UI code. Our client: `send_client` posts BoardOp::Send, which only reaches script machines -> the text is never
  shown. Next (C2): RE the stock taker of game message 0xF70 (UI message queue), then route unheard client sends to it.
- Our client status for the rest: the ClientOnly nodes run only if the server's per-player action-graph instance reaches the
  client (workshop.go runs them on a component of the player's entity; replication not verified) and the HUD presenter wiring
  (ow-ui hud_wiring.rs) takes non-hero graphs (not verified).

## 4. Ordered plan

1. **E1** DONE (ws2): `STUConfigVarIsCGLogicConditionTrue` and `0x5753` (section 1). Open: skip disabled conditions once the rule tree has the flag (E7).
2. **E2** DONE (ws2): opcode 72 (section 1). Open: per-player variables (Set Player Variable writes the player entity's
   `0xFF7F + i`: no test yet); the client's numeric evaluator (ow-formats statescript.rs) has no entity opcodes at all, so 72
   stays unmodelled there with 12/31/32.
3. **E3** `STUStatescriptActionCGLogicActionDone` as "action finished" + actions that wait (Wait, Chase, Create HUD Text...): keep the instance until
   it ends; Abort/Loop (`STUStatescriptActionAbortCGLogicAction`, `STUStatescriptActionLoopCGLogicAction`); `STUStatescriptStateForceSyncVars` remote-synced lists.
4. **E4** the other 12 events (damage/heal/kill/knockback hooks from combat, joined/left, Subroutine, Ongoing - Global) and
   the event's team/player filters.
5. **E5** flow control (11 actions without a graph) and subroutines; the variable store (global, per player, named).
6. **E6** the 267 values in batches: math/logic/arrays/strings/vectors, then player and match state.
7. **E7** codec: GameSetup rule tree (168-byte block) and compact text v3/v4 (R1 of menkais workshop.md), fed from the lobby.
8. **E8** custom game lobby 240xx/233xx (needs a live capture, L1) and the 20300 GameSetup; Workshop Settings card.
9. **E9** client (OpenWatchClient): editor/inspector menus from the parsed menus (no replacement UI), extensions content.
10. **E10** (ws3) text export import DONE (section 3a); next: the match drives `Executor.Tick` with a `MatchState` of its
    players, then the list in 3a.

## 5. Action table (index, display name string GUID, graph, parameter count)

Names resolve through the string table (`0x0DE...`).
Graph `0000` = flow control.

| index | name | graph | params |
| --- | --- | --- | --- |
| 0 | `0DE00000000077DE` | `1367` | 2 |
| 1 | `0DE00000000077DF` | `136B` | 3 |
| 2 | `0DE000000000786E` | `136C` | 3 |
| 3 | `0DE000000000786F` | `136D` | 4 |
| 4 | `0DE0000000007872` | `1370` | 2 |
| 5 | `0DE0000000007873` | `1484` | 2 |
| 6 | `0DE00000000078F5` | `1377` | 0 |
| 7 | `0DE0000000007874` | `1378` | 0 |
| 8 | `0DE0000000007875` | `137C` | 3 |
| 9 | `0DE0000000007876` | `1483` | 3 |
| 10 | `0DE0000000007877` | `1482` | 2 |
| 11 | `0DE0000000007878` | `1481` | 1 |
| 12 | `0DE00000000078F6` | `137A` | 5 |
| 13 | `0DE00000000078FA` | `137E` | 2 |
| 14 | `0DE00000000078FB` | `1380` | 2 |
| 15 | `0DE00000000078FC` | `1383` | 1 |
| 16 | `0DE00000000078FD` | `1384` | 1 |
| 17 | `0DE000000000ABF8` | `1A79` | 0 |
| 18 | `0DE000000000ABFA` | `1A7A` | 0 |
| 19 | `0DE000000000ABFB` | `1A7B` | 2 |
| 20 | `0DE000000000AC1B` | `1A7E` | 1 |
| 21 | `0DE000000000ACFA` | `1AB1` | 6 |
| 22 | `0DE000000000AD2F` | `1AB9` | 0 |
| 23 | `0DE000000000AD2D` | `1ABA` | 0 |
| 24 | `0DE000000000AD30` | `1ABB` | 1 |
| 25 | `0DE000000000AD31` | `1ABC` | 1 |
| 26 | `0DE000000000B4E7` | `1C17` | 1 |
| 27 | `0DE000000000B573` | `1C3C` | 2 |
| 28 | `0DE000000000B574` | `1C3D` | 1 |
| 29 | `0DE000000000B588` | `1C4B` | 4 |
| 30 | `0DE000000000B595` | `1C4C` | 2 |
| 31 | `0DE000000000B842` | `1CC9` | 4 |
| 32 | `0DE000000000B841` | `1CCA` | 5 |
| 33 | `0DE000000000B840` | `1CCB` | 4 |
| 34 | `0DE000000000B83F` | `1CCC` | 5 |
| 35 | `0DE000000000B83E` | `1CCD` | 1 |
| 36 | `0DE000000000B83D` | `1CCE` | 2 |
| 37 | `0DE000000000B878` | `1CDF` | 1 |
| 38 | `0DE000000000B87A` | `1CE0` | 1 |
| 39 | `0DE000000000B8AF` | `1CE8` | 6 |
| 40 | `0DE000000000B8AE` | `1CE9` | 1 |
| 41 | `0DE000000000B8AD` | `1CEA` | 0 |
| 42 | `0DE000000000B8AC` | `1CEB` | 0 |
| 43 | `0DE000000000B8AB` | `1CEC` | 0 |
| 44 | `0DE000000000B991` | `1D1E` | 2 |
| 45 | `0DE000000000B993` | `1D20` | 2 |
| 46 | `0DE000000000B995` | `1D24` | 2 |
| 47 | `0DE000000000B997` | `1D22` | 2 |
| 48 | `0DE000000000B998` | `1D2C` | 2 |
| 49 | `0DE000000000B999` | `1D2F` | 2 |
| 50 | `0DE000000000B99B` | `1D32` | 2 |
| 51 | `0DE000000000B99D` | `1D35` | 2 |
| 52 | `0DE000000000B9AE` | `1D3A` | 1 |
| 53 | `0DE000000000B9B1` | `1D3B` | 2 |
| 54 | `0DE000000000B9B5` | `1D3C` | 1 |
| 55 | `0DE000000000B9B4` | `1D3D` | 1 |
| 56 | `0DE000000000B9B3` | `1D3E` | 1 |
| 57 | `0DE000000000B9B8` | `1D3F` | 2 |
| 58 | `0DE000000000B9B7` | `1D40` | 2 |
| 59 | `0DE000000000B9B6` | `1D41` | 2 |
| 60 | `0DE000000000B9BA` | `1D45` | 2 |
| 61 | `0DE000000000B9C5` | `1D46` | 4 |
| 62 | `0DE000000000B9C4` | `1D47` | 1 |
| 63 | `0DE000000000B9C3` | `1D48` | 1 |
| 64 | `0DE000000000B9C2` | `1D49` | 4 |
| 65 | `0DE000000000B9C1` | `1D4A` | 1 |
| 66 | `0DE000000000B9C0` | `1D4B` | 1 |
| 67 | `0DE000000000B9CD` | `1D4C` | 2 |
| 68 | `0DE000000000B9D0` | `1D4D` | 2 |
| 69 | `0DE000000000B9CF` | `1D4E` | 2 |
| 70 | `0DE000000000B9D3` | `1D4F` | 2 |
| 71 | `0DE000000000B9D2` | `1D50` | 2 |
| 72 | `0DE000000000B9E3` | `1D51` | 2 |
| 73 | `0DE000000000B9ED` | `1D52` | 2 |
| 74 | `0DE000000000B9EF` | `1D53` | 0 |
| 75 | `0DE000000000B9F0` | `1D54` | 0 |
| 76 | `0DE000000000B9F1` | `1D55` | 0 |
| 77 | `0DE000000000B9F2` | `1D56` | 1 |
| 78 | `0DE000000000BA5B` | `1D57` | 2 |
| 79 | `0DE000000000BA5A` | `1D58` | 1 |
| 80 | `0DE000000000BA88` | `1D7A` | 2 |
| 81 | `0DE000000000BA87` | `1D7B` | 2 |
| 82 | `0DE000000000BA85` | `1D7D` | 3 |
| 83 | `0DE000000000BAD3` | `1D8A` | 11 |
| 84 | `0DE000000000BAD2` | `1D8B` | 1 |
| 85 | `0DE000000000BAD1` | `1D8C` | 0 |
| 86 | `0DE000000000BAD0` | `1D8D` | 8 |
| 87 | `0DE000000000BACF` | `1D8E` | 1 |
| 88 | `0DE000000000BB06` | `1D9F` | 1 |
| 89 | `0DE000000000BB05` | `1DA0` | 0 |
| 90 | `0DE000000000BB09` | `1DA6` | 0 |
| 91 | `0DE000000000BB04` | `1DA1` | 1 |
| 92 | `0DE000000000BB03` | `1DA2` | 0 |
| 93 | `0DE000000000BB02` | `1DA3` | 0 |
| 94 | `0DE000000000BB01` | `1DA4` | 1 |
| 95 | `0DE000000000BB00` | `1DA5` | 2 |
| 96 | `0DE000000000BB0F` | `1DA7` | 7 |
| 97 | `0DE000000000BB0E` | `1DA8` | 1 |
| 98 | `0DE000000000BB0D` | `1DAA` | 6 |
| 99 | `0DE000000000BB0C` | `1DA9` | 1 |
| 100 | `0DE000000000BB1C` | `1DAB` | 2 |
| 101 | `0DE000000000BB20` | `1DAC` | 5 |
| 102 | `0DE000000000BB21` | `1DAD` | 1 |
| 103 | `0DE000000000BB22` | `1DAE` | 2 |
| 104 | `0DE000000000BB25` | `1DAF` | 2 |
| 105 | `0DE000000000BB24` | `1DB0` | 2 |
| 106 | `0DE000000000BB27` | `1DB1` | 5 |
| 107 | `0DE000000000BB29` | `1DB2` | 3 |
| 108 | `0DE000000000BBAA` | `1DDD` | 3 |
| 109 | `0DE000000000BBA9` | `1DDE` | 4 |
| 110 | `0DE000000000BF93` | `1E2D` | 1 |
| 111 | `0DE000000000C364` | `1E7D` | 2 |
| 112 | `0DE000000000C393` | `1E87` | 4 |
| 113 | `0DE000000000C3B1` | `1E88` | 1 |
| 114 | `0DE000000000C3FA` | `1E8C` | 0 |
| 115 | `0DE000000000C3F8` | `1E8B` | 0 |
| 116 | `0DE000000000C3F6` | `1E8A` | 0 |
| 117 | `0DE000000000C3F4` | `1E89` | 0 |
| 118 | `0DE000000000C5B5` | `1EF9` | 0 |
| 119 | `0DE000000000C639` | `1F15` | 4 |
| 120 | `0DE000000000C649` | `1F16` | 1 |
| 121 | `0DE000000000C647` | `1F17` | 0 |
| 122 | `0DE000000000C6C5` | `1F2B` | 2 |
| 123 | `0DE000000000C6C4` | `1F2C` | 2 |
| 124 | `0DE000000000C7DF` | `1FB2` | 5 |
| 125 | `0DE000000000C7E1` | `1FB3` | 4 |
| 126 | `0DE000000000CA6A` | `203A` | 5 |
| 127 | `0DE000000000CC21` | `2080` | 2 |
| 128 | `0DE000000000CC26` | `2081` | 4 |
| 129 | `0DE000000000CC25` | `2082` | 1 |
| 130 | `0DE000000000CE80` | `20EA` | 6 |
| 131 | `0DE000000000CEA4` | `20EB` | 6 |
| 132 | `0DE000000000CEA3` | `20EC` | 1 |
| 133 | `0DE000000000D1D4` | `2115` | 0 |
| 134 | `0DE000000000FB2E` | `2425` | 0 |
| 135 | `0DE000000000FB2F` | `2426` | 0 |
| 136 | `0DE000000000FB32` | `0000` | 1 |
| 137 | `0DE000000000FB33` | `0000` | 1 |
| 138 | `0DE000000000FB34` | `0000` | 0 |
| 139 | `0DE000000000FB35` | `0000` | 1 |
| 140 | `0DE000000000FB37` | `0000` | 0 |
| 141 | `0DE000000000FD40` | `2470` | 4 |
| 142 | `0DE000000000FD37` | `2471` | 1 |
| 143 | `0DE000000000FD3B` | `2472` | 0 |
| 144 | `0DE000000000FEE2` | `0000` | 4 |
| 145 | `0DE000000000FEE1` | `0000` | 5 |
| 146 | `0DE000000001001E` | `0000` | 1 |
| 147 | `0DE0000000010022` | `0000` | 2 |
| 148 | `0DE0000000010596` | `2643` | 2 |
| 149 | `0DE00000000105A3` | `2647` | 2 |
| 150 | `0DE00000000105A5` | `2648` | 2 |
| 151 | `0DE00000000105B6` | `0000` | 0 |
| 152 | `0DE00000000105B7` | `0000` | 0 |
| 153 | `0DE000000001098F` | `272A` | 0 |
| 154 | `0DE00000000109CA` | `2735` | 3 |
| 155 | `0DE00000000109CB` | `2736` | 1 |
| 156 | `0DE0000000010E4F` | `292A` | 3 |
| 157 | `0DE0000000010E52` | `292B` | 1 |
| 158 | `0DE0000000010E85` | `292F` | 3 |
| 159 | `0DE0000000010E8D` | `2930` | 1 |
| 160 | `0DE000000001105C` | `2974` | 2 |
| 161 | `0DE0000000011068` | `2977` | 2 |
| 162 | `0DE0000000011092` | `2982` | 1 |
| 163 | `0DE0000000011093` | `2983` | 1 |
| 164 | `0DE000000001109B` | `2985` | 1 |
| 165 | `0DE000000001109E` | `2986` | 1 |
| 166 | `0DE00000000110A1` | `2988` | 1 |
| 167 | `0DE00000000110A5` | `2989` | 1 |
| 168 | `0DE00000000110A7` | `298D` | 1 |
| 169 | `0DE00000000110A8` | `298C` | 1 |
| 170 | `0DE00000000110AD` | `298E` | 1 |
| 171 | `0DE00000000110AE` | `298F` | 1 |
| 172 | `0DE00000000110F1` | `2996` | 3 |
| 173 | `0DE00000000110F2` | `2997` | 3 |
| 174 | `0DE000000001120C` | `29B4` | 3 |
| 175 | `0DE000000001120F` | `29B5` | 3 |
| 176 | `0DE000000001122D` | `29BF` | 2 |
| 177 | `0DE000000001123F` | `29C2` | 1 |
| 178 | `0DE0000000011242` | `29C3` | 1 |
| 179 | `0DE0000000011253` | `29CD` | 2 |
| 180 | `0DE0000000011254` | `29CE` | 2 |
| 181 | `0DE00000000112FE` | `29F4` | 3 |
| 182 | `0DE00000000112FD` | `29F5` | 1 |
| 183 | `0DE00000000112FC` | `29F6` | 3 |
| 184 | `0DE00000000112FB` | `29F7` | 1 |
| 185 | `0DE00000000112FA` | `29F8` | 1 |
| 186 | `0DE00000000112F9` | `29F9` | 2 |
| 187 | `0DE00000000112F8` | `29FA` | 1 |
| 188 | `0DE00000000112F7` | `29FB` | 1 |
| 189 | `0DE00000000112EC` | `29F0` | 5 |
| 190 | `0DE00000000112ED` | `29F1` | 2 |
| 191 | `0DE00000000113C1` | `2A21` | 3 |
| 192 | `0DE00000000113C0` | `2A22` | 1 |
| 193 | `0DE0000000011423` | `2A2F` | 5 |
| 194 | `0DE0000000011425` | `2A30` | 1 |
| 195 | `0DE0000000011433` | `2A31` | 1 |
| 196 | `0DE0000000011440` | `2A32` | 2 |
| 197 | `0DE0000000011C08` | `2C6F` | 2 |
| 198 | `0DE0000000011FA9` | `2DCC` | 2 |
| 199 | `0DE0000000011FAA` | `2DCD` | 2 |
| 200 | `0DE00000000121C2` | `2E19` | 2 |
| 201 | `0DE0000000012200` | `2E1D` | 3 |
| 202 | `0DE00000000121FC` | `2E1E` | 1 |
| 203 | `0DE00000000121FA` | `2E30` | 0 |
| 204 | `0DE00000000122F3` | `2E53` | 9 |
| 205 | `0DE00000000122E4` | `2E54` | 1 |
| 206 | `0DE00000000122E2` | `2E55` | 0 |
| 207 | `0DE000000001233A` | `2E6A` | 10 |
| 208 | `0DE0000000012336` | `2E6B` | 1 |
| 209 | `0DE0000000012334` | `2E6C` | 0 |
| 210 | `0DE0000000012449` | `2E80` | 1 |
| 211 | `0DE0000000012BB3` | `2FC6` | 1 |
| 212 | `0DE0000000012BB6` | `2FC7` | 1 |
| 213 | `0DE0000000012BB9` | `2FC8` | 1 |
| 214 | `0DE0000000012BBC` | `2FC9` | 4 |
| 215 | `0DE0000000012C1F` | `2FD6` | 0 |
| 216 | `0DE0000000012C20` | `2FD7` | 0 |
| 217 | `0DE0000000012C22` | `2FD8` | 0 |
| 218 | `0DE0000000012C2E` | `2FDA` | 3 |
| 219 | `0DE0000000012C2B` | `2FD9` | 1 |
| 220 | `0DE0000000012E8B` | `3023` | 2 |
| 221 | `0DE0000000012E88` | `3022` | 1 |

Install extensions can append actions after the stock table. The executor keeps the catalogue indices from the install.

## 3g. A real match runs a script (ws10)

- The lobby prepares a completed Workshop input before it starts a match. Text import uses the matching locale from the
  install and resolves its labels and values into a portable program. The match admits players only after it can read the
  native rule tree or the prepared program. Both run through the same executor.
- `OW174_WORKSHOP` imports a local text export for testing. The switch is read when a match is made. It uses the same
  preparation step before the match runs the imported rules.
- Stock path (static evidence, 3e/3f): the host's script lives in the custom game's GameSetup; lobby 24009 (GameSetup 312 B +
  u64) / 24010 (GameSetup + bool) carry it, 20300 game struct brings it to clients, the client re-parses
  . The switch stands in for the lobby GameSetup until 24xxx is wired (needs the L1 capture
  to name edit/echo/start).
- No script: GameSetup rule tree and text stay empty (blank text = empty tree). The Python-era one rule
  per player named after the player is removed. Test `TestTheWorkshopSwitchRunsATextExportInTheNextMatch`.

## 3h. Codes and the lobby (ws11)

Import Code of an old retail share code gives the room that game's settings and its Workshop script; Start runs the script.
OW174_WORKSHOP still works for testing (a room's script wins over it).

- Codes (`internal/workshopcodes`): a code is 4 to 6 letters and digits. A code no player shared on this server is read from
  `local\workshop-codes\CODE.txt` (a file the site gave earlier, or one the operator put there for a code the site lacks), else
  fetched: GET `https://workshop.codes/CODE.json` (`code`, `title`, `snippet_url`), then GET the snippet_url (text/plain, the
  editor's text export), which must be on the same host. One request at a time, at least 3 s apart (robots.txt Crawl-delay 3),
  User-Agent `OpenWatch-workshop-import`, 15 s per request, 64 KiB for the JSON and
  2 MiB for the export; no cookie, no referrer, nothing but the code. The export is kept (written through `.part`, then
  renamed), so the next import is offline. Switch `OW174_WORKSHOP_FETCH off`: kept codes only. A code that fails anywhere
  answers 40912 (the existing import-failed path). The fetch runs outside the state lock; the import takes it again.
  No fetched script is in the repository (they are their authors' work); the tests use synthetic exports.
- Settings (`workshop.ParseSettings`, settings.go): the `settings` block (and a top-level `extensions` block) as blocks and
  lines; a brace alone on its line takes the line before as the block's name; strings may hold braces and colons. Rules'
  names are skipped (a rule named "settings {" is no settings).
- Mapping (handlers/customimport.go) onto the room's settings (the 23300 layout Share/Import and presets carry), over the
  importer's room's settings (a new room's when the player edits none):
  - main: Description -> (CGOptions.description). Mode Name and the rest: kept.
  - lobby: Max Team 1/2 Players -> each mode entry's and map entry's team (0..6); Max Spectators; Team
    Balancing; Swap Teams After Match; Pause Game On Player Disconnect; Map Rotation
    ; Return To Lobby; Match Voice Chat; Use Experimental Update If Available;
    Allow Players Who Are In Queue; Minimum Latency (ms) -> ns. Fields MEASURED (docs/CUSTOM-GAMES.md,
    CustomGame.proto); the words After A Game = 1, After A Mirror Match = 2, Paused/Never/Off = 3 are HYPOTHESIS (the editor's
    text read as the enums' order). Max FFA Players and Data Center Preference: kept.
  - modes: each mode block is a mode of the room, on unless `disabled`; its maps are the hosted maps of the mode
    (`matchmaker.CustomChoices`) less `disabled maps`, or only `enabled maps` (names compared as letters and digits, accents
    folded: "Workshop Expanse Night" = "Workshop Expanse (Night)"). The room's modes and maps become the listed ones
    (HYPOTHESIS: the export lists every mode that is on, as boxing.txt lists Elimination only); with no hosted map the room keeps
    its own. A mode's settings and General's go to its entry's; the mode's ruleset GUID is the first queue
    card's that plays it (HYPOTHESIS that the client takes it; 0 when no card plays the mode). Assault/Escort = Hybrid (HYPOTHESIS).
  - heroes: General (both teams), Team 1, Team 2 -> each mode entry's teams: settings for every hero, a hero block ->
    that hero's item (hero index), `enabled heroes`/`disabled heroes` -> roster with true/false
    (HYPOTHESIS: the flag's sense, from heroSettings' RosterEnabled). A team's own settings win over General's.
  - workshop (Workshop Settings) and any other block: kept (no server equivalent yet). extensions: see 3m.
  - A setting line is a ruleset key by its name (`rulesets.KeyNamed`, names.json; a hero's or a mode's own name first) and a
    value by the key's 1.74 limits (`rulesets.LimitOf`): On/Off, Enabled/Disabled, Yes/No; an int; a float or a percentage
    (150% = 1.5); an enum choice by name. A name, value or choice not known is kept and listed.
  - names.json (MEASURED, `cmd/rulesetnames` over the install): 438 names, 37 choice names. A.0C6 entry is named by its
    `m_displayText`; a hero ability entry has none and names the hero's.09E loadout on its `m_assignment m_logicalButton`, alone
    ("Biotic Grenade" -> 0x2542) or in the entry's format `m_loadoutFormatText` ("%1$s Cooldown Time" -> "Biotic Grenade Cooldown
    Time" 0x2541; "Ultimate Generation (%1$s)" -> "Ultimate Generation Nano Boost" 0x253C, the export dropping the
    parentheses as boxing.txt shows). A name with one key everywhere has no owner; one with several lists its heroes/modes.
  - Names as later editors write them (HYPOTHESIS, seen on workshop.codes): a mode's " 6v6"/" 5v5" and a map's trailing
    variant number ("Workshop Island Night 972777519512064579") are dropped before the lookup.
- Coverage: each import logs `settings: main 1/1, lobby 5/6 (kept:...),...` (applied/all per section, then every kept line)
  and tells the player the short form in chat.
- Script with the room: `services.CustomRoom.Script` = the imported export (a shared code's script, or "" when it has none). Start
  puts it in `matchmaker.CustomSetup.Workshop` -> Roster -> `gamehost.MapSpec.Workshop` -> `match.Custom.Workshop`; `loadWorkshop`
  compiles and runs it (as 3g) and `ShowWorkshop` sends the rule tree and compact text in 20300 (3f). setupKey holds it, so a
  Restart after a new import goes through the room. Share Code keeps it (`accounts.SettingsCode.Script`), so an import of the
  shared code gives a room the script again.
- Tests: `TestAFetchedCodeIsKeptAndAskedPolitely`, `TestOfflineAndFailures` (httptest site: JSON then snippet, kept file,
  offline, user file, bad codes, 404, a snippet off the host, an export over 2 MiB, the delay), `TestTheSettingsBlockOfAnExportParses`,
  `TestARetailCodeImportsItsSettingsAndScript` (kept code -> 40901 kind 2 with description, lobby rules, Elimination with its
  settings and team sizes 3/2, roster; room script; Start's MapSpec.Workshop; Share then another room's import keeps the
  script), `TestAFetchThatFailsAnswersImportFailed` (offline and 404 -> 40912), `TestARoomsWorkshopScriptRunsInItsMatch`
  (Custom.Workshop = boxing.txt -> compiled, 20300 back to 42 rules).
- One-off check against workshop.codes (MEASURED 2026-11-08, not in the tests, scripts not kept in the repository): 62WKR
  (Cass Potato): JSON + snippet 3.0 s apart, 21 KB, 27 rules parse; settings main 1/2, lobby 4/5, modes 25/41 (kept: the OW2
  modes Clash, Flashpoint and the Practice Range), heroes 13/13. 9SENE: 296 KB, but the export is Korean: every key is
  localized, so nothing maps and its rules do not parse (the export's language must be English). QSTXX: the site has no
  snippet (`snippet_url` empty) -> 40912.
- Open: exports in other languages; Max FFA Players; Workshop Settings (`workshop { }`, the script's own settings) have
  no server equivalent. The client's own Workshop part, the room settings' rule tree
  (168 bytes) and each mode entry's compact text (GameSetup) are left as the client sent them: the room's
  script is the server's and is not shown in the client's Workshop editor (HYPOTHESIS: filling them shows it; risk: the
  client's validator, 3e). Not checked in game yet: that the client applies a 40901 of kind 2 built by the server, and that
  Start's upload then carries the imported settings.

- **The editor's own rules (MEASURED, captures of 2026-11-08, OW174_WORKSHOP_CAPTURE).** The user pasted one rule ("Paste
  test": Ongoing - Each Player / All / All; `Is Button Held(Event Player, Button(Interact)) == True`; `Small Message(Event
  Player, Custom String("Hello {0}", Event Player))`, `Set Move Speed(Event Player, 150)`) and pressed Start.
  - The editor keeps the whole text export (settings and rules) in the room's Workshop part, as base64 of a zstd
    frame (`KLUv/Q` = the frame magic). 24013 sends the part in two messages: 0 with the part's lists at
    (the first list: hero GUIDs) and no text, then 1 with the text at and empty lists; = more.
    Every edit sends 24008 (its Workshop part without text), 24009, 24010, 24012, then the two 24013.
  - Each 240xx has the layout of the editor's 233xx four below it (24012 and 23316 share one schema, as 24013 and 23317).
    The editor's rules came back empty after a back-out (seen in game) while the server echoed only 23317: the room now
    keeps every 24012 part of the edit in order (24008 begins an edit's parts; every part has true, the 24013 after
    them ends it), echoes each as 23316, and sends them all in every snapshot before the Workshop part. Import replaces them
    with the code's rules (40905, the same layout), none for a code that has only text.
    A 121-rule paste (FCMNT) sent some 2,500 parts at once and a 65 KB frame: 24012 is a bulk route (its own bucket,
    `lobby.BulkBurst`), and a client frame may be 1 MiB. Back-out persistence of one rule SEEN in game; the paste UNVERIFIED.
  - The room's settings rule tree and the mode entries' compact text stayed empty, so 3e's tree is not
    where the editor keeps rules.
  - 24012 is the edited rule in the 120-byte rule-tree form (3f), and it gives the node grammar 3e left open:
    event {u64 0, i32 1 = Ongoing - Each Player, 0, -1} (the team and player All
    filters, HYPOTHESIS); a condition = nodes [left, operator, right] with element index 0; actions by catalogue
    index (Small Message 81, Set Move Speed 48). A node's is the value's identifier (low 16 bits: Event Player
    0x4C0F, Is Button Held 0x4BC9, Custom String 0x5C14, Number 0x4876, True 0x4878). is its arguments as a prefix
    stream of (kind, payload) pairs: 12 = a value (the full 0x0D8 identifier, its own arguments following: Button
    0x74D2 then 20 = an enum member, Interact 0x4BAA; Null 0x4E63); 11 = string index into the node's strings
    ("Hello {0}"); 6 = float bits (150 = 0x43160000). The operator node is all zeros for `==` (HYPOTHESIS: 0 = the
    first operator). The native receiver selects the part kind from its header field. Kind 0 appends a rule in arrival order.
    The extension field holds the kind 6 extension ID (the low half of an identifier of `0x1D5`), and a flag marks continuation across part kinds.
  - A completed preset upload can run from its numeric rule tree and declarations. The match binds each enabled
    rule before it admits players. A saved shared code carries provenance for the complete batch. Editor updates
    and text-only imports prepare a portable program before Start. A native upload can use its own text export if preparation
    needs it. Text preparation can need the install's locale assets.
  - The server's part had been losing the text: 24013's lists part overwrote with "", 24008 replaced the whole
    part, and 23317 went out as one part (kind 0), which the editor does not take as rules. That is why the editor showed
    NO RULES after Start or a restart (HYPOTHESIS for the editor's side).
  - Fixed (customrules.go). Each 24013 part updates only its own field, and 24008 keeps the room's text. The editor's
    snapshot and a preset or code go out as the two parts. Share Code keeps the room's text when the
    upload's part has none. Start runs the editor's rules when the text has a rule, else the imported script. Import Code
    writes the export into the part (`zstd.EncodeRaw`: a frame of raw blocks, uncompressed, which any zstd reader takes;
    HYPOTHESIS that the editor's own reader does), so the editor shows the imported rules. The zstd decoder is the Go
    project's internal/zstd (NOTICE "go").
  - Tests: `TestTheEditorsRulesStayWithTheRoomAndRunAtStart` (the client's own compressed frame of "Paste test"
    decodes; the two 24013 parts, a 24008 without text, the snapshot's two parts, Start runs the editor's rules over an
    imported script), `TestARetailCodeImportsItsSettingsAndScript` (40906 lists then the export's text),
    `TestARawFrameReadsBack`.

## 3i. Executor coverage of real scripts (ws12)

Method: `cmd/wscov` runs ParseText, Bind and Compile over a corpus of real text exports and lists every construct a rule
could not bind for, counted by the scripts that need it (`-why TEXT` prints the rules behind one, `-names` the catalogue's
names, members and heroes). Corpus (kept outside the repository, other people's work): 55 snippets from workshop.codes, the
most favourited codes created before 2022-10 (`search.json?sort=favorites`, pages 1-4, and the searches pve, parkour,
deathmatch, hero adjustments, minigame, 1v1, zombie, gun game, prop hunt; half the codes have no snippet), 3.2 s between
requests. Categories: PvE 13, Practice Mode 12, Free for all 11, Minigames 10, Miscellaneous 10, Survival 8, Hero
Adjustments 8, Solo 7, Boss Mode 4, one parkour. Rules are the enabled rules of the 53 scripts that parse.

| step | scripts bound fully | rules bound |
| --- | --- | --- |
| start (main f64bbf40) | 0 / 55 | 342 / 4368 (7.8%) |
| batch 1 | 4 / 55 | 3401 / 4518 (75.3%) |

The rule count grew (4368 -> 4518) because the infix reader reads statements the old reader merged or cut.

### Batch 1: the infix form, flow control, events, variables, 130 values (MEASURED: the corpus; HYPOTHESIS: each meaning)

- Text (parse.go): one expression reader for both forms. The later editors write `a + b`, `a == b`, `!a`, `a && b`,
  `a? b: c`, `x[i]`, `(...)` and wrapped lines; these read into the catalogue's values by name (Add, Subtract, Multiply,
  Divide, Modulo, Raise To Power, Compare, And, Or, Not, If-Then-Else, Value In Array). HYPOTHESIS: precedence ternary < ||
  < && < comparison < + - < * / % < ^ < unary < postfix (OverPy's documented form). A bare condition is `== True`. Names keep
  their dots, dashes and colons ("D.Va", "Create In-World Text", "Soldier: 76"); `X.Var` may follow a call; default variable
  names (A..Z, AA..DX = 0..127) work where the export declares none.
- Members the export writes without commas ("Visible To Position and Radius") are the catalogue's ("Visible To, Position,
  and Radius"): the text form drops them because ',' splits arguments. MEASURED: 44 corpus scripts use one.
- Flow control (flow.go), run by the executor: the 11 actions without a graph (0x155 136-140, 144-147, 151-152) and Skip, Skip
  If and Wait Until in place of their graphs. If / Else If / Else / End (an If left open at the end of the actions closes
  there: the editor writes no End for it, 22 corpus scripts), While, For Global / Player Variable (stop exclusive; a negative
  step counts down), Break, Continue, Skip, Skip If, Wait Until (condition, timeout in seconds), Call Subroutine, Start Rule
  (Restart Rule / Do Nothing). A rule runs as a thread with a call stack; a subroutine runs with its caller's event player
  and event values; Abort in a subroutine ends the whole thread. Wait's "Restart When True" starts the actions over when the
  conditions go false and then true during the wait. A thread runs at most 10000 actions in one frame and goes on in the
  next (stock stops a script that runs too long without a Wait; its limit is not in the client).
- Events: Ongoing - Global (once per tick, event player null, on a component of the settings entity: match
  `workshopRun.global`, or the mode's component while the mode runs from its graph), Subroutine rules (by name), Player
  Dealt / Took Damage (combat `Config.Damaged`), Player Died / Dealt Final Blow / Earned Elimination (combat.DeathWatcher),
  Player Dealt / Received Healing (`Executor.Healed`; no combat hook calls it yet), Player Joined / Left Match (a player first
  in / no longer in the tick's list). A player event fires its rules for its event player when the filters and conditions
  pass; one that comes while the rule runs for that player is dropped (HYPOTHESIS). Event values: Attacker, Victim, Healer,
  Healee, Event Damage, Event Healing, Event Was Critical Hit (false: combat's Damaged has no flag), Event Was Environment
  (no attacker).
- Variables: Set / Modify Global / Player Variable [At Index], both the `X.V[i] op= v` form and the call form, are written by
  the executor into the store the graphs use (Globals: the settings entity's or the player's variable 0xFF7F + i). MEASURED (a
  probe on this branch): graph 0x1367 given an array wrote its first element only, and Set Global Variable At Index on the
  settings entity wrote nothing (nodes.writeEntityVar takes one value and makes no indexed write of another entity), so the
  graphs lose arrays. Modify's operations: Add, Subtract, Multiply, Divide, Modulo, Raise To Power, Min, Max, Append To Array,
  Remove From Array By Value / By Index. An index past the end pads with 0; an index past 1000 is dropped (HYPOTHESIS).
- Values (values.go, server code written from the catalogue's names and descriptions): math and trigonometry, Round To Integer
  (Up / Down / To Nearest), Random Integer / Real, And / Or / Not / Compare / If-Then-Else; vectors (Vector; Up, Down, Left
  = +X, Right, Forward = +Z, Backward; X / Y / Z Component Of, Distance Between, Direction Towards, Vector Towards, Normalize,
  Magnitude Of, Dot / Cross Product, Angle Between Vectors, Angle Difference, Direction From Angles, Horizontal / Vertical
  Angle From Direction and Towards, World / Local Vector Of in the facing's horizontal frame); arrays (Array, Empty Array,
  Count Of, Value In Array, First / Last Of, Append To / Remove From Array, Array Contains, Index Of Array Value, Array Slice,
  Random Value In Array, Randomized Array, Filtered / Sorted / Mapped Array and Is True For Any / All with Current Array
  Element / Index); strings (String and Custom String with {0} {1} {2}: a player by its name, a number and a vector as the
  client writes them, 3k; String Length / Contains / Slice; the icon strings are empty and Input Binding String is
  "[member]", the client formats those); players (Position Of = the feet, Eye Position = the feet plus the mover's eye height,
  Facing Direction Of = the command aim, combat.Aim; Velocity / Speed / Vertical / Horizontal Speed Of, Speed Of In
  Direction, Throttle Of, Is On Ground / In Air / Crouching / Moving / Dead / Dummy Bot, Max Health, Normalized Health, Slot
  Of, Players In Slot, Is Firing Primary / Secondary / Meleeing / Reloading = that button held); the match (All Living / Dead
  Players, Number Of [Living / Dead] Players, Number Of Heroes, Is Hero Being Played, Players Within Radius, Closest /
  Farthest Player, Player Closest To Reticle, Opposite Team Of, Is Assembling Heroes / In Setup / Game In Progress =
  combat's round phase 1 / 2 / 3, Total Time Elapsed, All Heroes = the host's allowed heroes); the map (Ray Cast Hit Position
  / Normal on the map's collision with collision.Shots, Is In Line of Sight, Is In View Angle, Nearest Walkable Position = the
  floor below, Altitude Of); Workshop Setting Integer / Real / Toggle / Combo give their default until the lobby's settings
  are read. Values the 1.74 catalogue lacks but the later editors write (If-Then-Else, Mapped Array...) are evaluated too.
- Bound with a stand-in so that the rules that name them run (wrong where a script depends on them): Last Created Entity,
  Last Text ID, Last Created Health Pool, Last Damage / Heal Over Time ID and Last Assist ID are null (the Destroy and Stop
  actions given them do nothing); Ray Cast Hit Player and Local Player are null. Event Ability is the hit's button (3l).
- Tests: TestTheTextReaderReadsTheInfixForm, TestFlowBlocksLink, TestTheServerValuesCompute (no game data);
  TestTheExecutorRunsBlocksSubroutinesAndPlayerEvents (a synthetic script: For 0..4 sums to 10, If / Else If / Else, While
  doubling to 160, Skip If, a subroutine, a Filtered + Sorted Array kept whole in a variable, Player Died with Victim, Joined
  once per player).

### Batch 2: deaths from every respawn path, a match runs the executor's own parts

- MEASURED (TestAMatchRunsWorkshopBlocksWorldValuesAndDeaths, Elimination on Ecopoint, two players): combat.DeathWatcher is
  not told of a death whose respawn the controller's graph asks for (combat `died` returns before it), so Player Died never
  fired in a real match. combat.DeathTeller is told of every death before that return; the match's arena implements it for
  the rule set. In the same test Ongoing - Global runs on the settings entity (a For loop: Total 8), Position Of reads A's feet
  into a player variable and Distance Between from A to it is under 1, and one kill gives Deaths 1.
- Corpus unchanged by this batch (rules bound 3401 / 4518).

### What the corpus still misses (MEASURED, scripts that need each, after batch 2)

| construct | scripts | why it is not run yet |
| --- | --- | --- |
| Has Status | 27 | the match keeps no status set the Workshop's status members map onto (the 0x162 members against the statuses the graphs apply) |
| If / Wait Until / Else If / Skip If / While arguments | 23 / 15 / 9 / 4 / 4 | a value inside the condition is one of the missing ones below |
| Match Time | 19 | the mode's clock is in its graph; no reader of it for the Workshop yet |
| Is In Spawn Room | 17 | the spawn room volumes are the map entity's; not read for a player yet |
| Ability Cooldown, Ammo, Max Ammo, Ability Charge, Weapon | 16, 9, 9, 3, 6 | the body graphs' variables for these are not mapped to the Workshop's slots |
| Is In Alternate Form, Is Communicating, Is Duplicating, Hero Being Duplicated, Is On Wall, Is On Objective | 13, 9, 5, 5, 5, 4 | the body states that mean them are not derived |
| McCree (hero name, value and event filter) | 12, 8 | the 1.74 data's hero record is named Cassidy (HeroNames); the export's older name needs an alias table, not a hero name in generic code |
| Current Map, Objective Position, Spawn Points | 12, 7, 4 | the map's Workshop member and the objectives' positions are not mapped |
| Custom Color | 12 | the colour value the effect and text graphs take is not known |
| Server Load / Average / Peak | 10, 4 | no server load figure kept |
| hero-specific effect and sound members (Ana Nano Boosted Effect, Winston Primal Rage Effect,...) | 3 to 6 each | not in the 1.74 catalogue: added after 1.74, their scripts were saved by a later editor |
| Number of Players (lower-case "of") | 4 | not in the catalogue: a later editor's name |

Two snippets do not parse because they are no export (a project description, a game description). Bound fully, every
enabled rule (MEASURED, the corpus): 0T1SEJ "Portal gun" (7 rules), 5E5XE "get stick bugged lol", 9R161 "Mystery Heros
Deathmatch", A9B2N "Ana / Baptiste Healing Trainer". Binding is not playing: what those rules do still rests on
the action graphs and the values' HYPOTHESIS meanings above, and none was played on the client in this pass.

| step | scripts bound fully | rules bound |
| --- | --- | --- |
| start (main f64bbf40) | 0 / 55 | 342 / 4368 (7.8%) |
| batch 1 | 4 / 55 | 3401 / 4518 (75.3%) |
| batch 2 | 4 / 55 | 3401 / 4518 (75.3%) |
| batch 3 | 4 / 55 | 3622 / 4525 (80.0%) |
| batch 4 | 10 / 55 | 3794 / 4525 (83.8%) |

### Batch 3: statuses, spawn rooms, made ids, settings, aliases, critical hits, healing (MEASURED: the corpus; HYPOTHESIS: each meaning)

- Has Status answers the statuses Set Status put on (for its duration; 9999 or more is until cleared) and Clear Status took
  off: the executor records them (made.go). MEASURED (graph 0x1C4B, Set Status): its Switch takes the 10 status members
  0x0D8...4C34..4C3C and 4E1D to per-target states (STUStatescriptStateForEachTarget) whose sub-graphs run on each target; only 4 of the 10 write
  an entity-scope Stack (4C34: #7605 and #8912, 4C35: #19591, 4C39: #28370, 4C3C: #5995), so no one variable per status says
  a body has it. A status a hero's own graphs put on (a sleep dart, a freeze) is therefore not read (HYPOTHESIS: stock's
  Has Status is server code over the server's status set).
- Is In Spawn Room: the player's feet in a spawn room its team is served by (Match.inServedRoom, the room's own place test).
- Last Created Entity, Last Text ID, Last Created Health Pool, Last Damage / Heal Over Time ID: an id the executor hands out
  (an identifier of type 0x7EC, which no asset has) for the instance of the last Create Effect / Beam Effect / Icon / Dummy
  Bot, Create HUD / In-World / Progress Bar Text, Start Heal / Damage Over Time, Add Health Pool action of the event player
  (null for a global rule). Destroy Effect / Icon / HUD Text / In-World Text / Progress Bar texts, Stop Heal / Damage Over
  Time and Remove Health Pool given such an id stop that instance (runtime.Component.Stop, the StopScript path) instead of
  running their graph. Last Assist ID stays null.
- Workshop Setting Integer / Real / Toggle / Combo read the export's `settings { workshop { Name: value } }` line of their name
  (a Combo by its option's text or number), else their default.
- Hero names: hero_aliases.json maps the older names the earlier editors wrote to the 1.74 data's (12 corpus scripts).
- Event Was Critical Hit: combat calls Scale (critical given) and then Damaged for one hit; the match keeps Scale's flag for
  the Damaged that follows. Player Dealt / Received Healing: combat `Config.Healed`, told in tellHealed (every heal that gave
  health).
- An action's bare argument that is an enum member binds as that member when the parameter is no typed value (Create HUD
  Text's location Left, not the vector Left).
- Tests: TestMadeIdsStatusesAndSettingsRun (settings 7 / On / a missing one's default; Destroy HUD Text(Last Text ID) leaves no
  kept instance; Has Status after Set and Clear), TestTheExportsWorkshopSettingsAreKept.
- Still missing (scripts): Match Time 19 (no reader of the mode's clock), Ability Cooldown 16, Ammo / Max Ammo 9 / 9, Weapon 6
  (the body variables per slot are not mapped), Is In Alternate Form 13, Is Communicating 9, Is Duplicating / Hero Being
  Duplicated 5, Is On Wall 5, Is On Objective 4, Current Map 12, Objective Position 7, Custom Color 12, Server Load 10,
  Players in View Angle 5 (a later editor's name), the knockback events (combat's knock has no knocker to tell), the icon
  strings (empty).

### Batch 4: cooldowns, ammo, the match clock, knockback, counts (MEASURED: the data and the corpus; HYPOTHESIS: each meaning)

- Ability Cooldown: MEASURED (graph 0x2735, Set Ability Cooldown): n8 maps the Button member to its logical button (the same
  pairs as Press Button's), n7 STUStatescriptActionSetAbilityValue mode 0 writes the value into the cooldown variable (m_out_CooldownVar) of the
  target body's Ability on that button (nodes.showAbilityState). Ability Cooldown reads that variable back
  (nodes.Ability.CooldownLeft) on the Ability whose start button is the member's.
- Ammo / Max Ammo: MEASURED (graph 0x2996 Set Ammo / 0x2997 Set Max Ammo): they send 0x13CC / 0x13CD (params 0x932 the weapon,
  0xF9 the amount) to the targets; over the 28 graphs with an entry on 0x13CC, 27 write its amount into instance variable 53
  and 28 write 0x13CD's into 198 (0x1932 uses 31282 / 31283 / 18037). Ammo reads 53 (Max Ammo 198) of the body's first
  instance whose graph takes 0x13CC; the weapon argument is not applied (HYPOTHESIS for a hero with two weapon graphs).
- Match Time: MEASURED (graph 0x1ABC Set Match Time): it sends 0x8D8 {0x17E: the seconds, 0..3599} to the settings entity,
  whose mode graphs (0xF4A, 0x29A6 write 17192; 0xCE8, 0xD0B, 0xD76, 0xEC2, 0xF60, 0xF73 test first) take it; Pause / Unpause
  Match Time (0x1D53 / 0x1D54) send 0x6D5 {0x777: 2 / 1}. So the graphs change the mode's own clock, and Match Time reads it
  back: modescript.Runner.Seconds (the timer variable the mode graph's ChaseVar counts down). 0 when the mode does not run
  from its graph.
- Knockback: combat `Config.Knocked` is told at each push a package (modify.go), a direct impact (shots.go) or a blast
  (rockets.go) gave a body, with its shooter: Player Dealt / Received Knockback.
- Entity Count / Text Count: the made entities / texts (batch 3's ids) still kept. Server Load / Average / Peak are 0: the
  server keeps no load figure (scripts that throttle on it never throttle).
- Test: TestAMatchRunsWorkshopBlocksWorldValuesAndDeaths now also sets Ability 1's cooldown to 5 and reads it back a quarter
  second later, and reads the weapon's clip.
- Not done (scripts): Is In Alternate Form 13, Is Communicating 9 (and its Any / Voice line / Emote / Spray forms), Is
  Duplicating / Hero Being Duplicated 5, Is On Wall 5, Is On Objective 4 (no body state or mode answer mapped to them);
  Current Map 12 (the Map members are not mapped to the match's map), Objective Position 7, Custom Color 12 (the colour form
  the effect and text graphs take is not known); Weapon 6; the icon strings stay empty (the client's icon text form is not
  known).
- Bound fully after batch 4 (MEASURED, every enabled rule): the four of batch 1 and 3AJXE "Ana sleep trainer" (21 rules),
  DK0DP "12 Hooks 1 Hole: When Pigs Fly!", FH93A "Overwatch Pictionary", FRKYT "Jojo's Bizarre Deathmatch",
  NRCE7 "Genji Deflect", ZJHG0 "Mei's Snowball Deathmatch".

### Soak (2026-11-09): every script played, not only bound

`TestWorkshopCorpusSoak` (internal/game/match/workshop_soak_test.go) plays each export of `OW_WS_CORPUS` on the Eichenwalde
Hybrid bench as a custom game, two players, one pressing buttons, for `OW_WS_SOAK` seconds, and writes a line a script to
`OW_WS_SOAK_OUT`: rules bound, a rule set that stopped, rules that ran out of the frame's step budget, actions run (and in
the last 10 s: 0 is a stall), the tick's mean and worst time, and the mode entity's traffic (peak second / mean / last 10 s).
`OW_WS_ONLY`, `OW_WS_VERBOSE`, `OW_WS_DUMP=i,j` (globals to print) and `OW_WS_CMPCHECK` (run the condition graph beside the
direct comparison and log any disagreement) narrow it. Hand-made stress scripts (600 rules, 200 Wait loops, 230 effects and
texts, deep subroutines, 1000-item arrays, bots and damage) found, all fixed with a unit test each:

- an Abort in a called subroutine ended the caller (it returns to it);
- a reevaluation rewrote the parameters its option leaves out (they keep the run's value);
- Allow Button never ended Disallow Button (STUConfigVarGetStatescriptInstanceID unanswered);
- Wait, Loop and Abort ran as action graphs that went on only once a client acknowledged their frame: a Wait(0.016) loop
  counted a quarter of stock's 62.5 a second (the executor runs them; Loop goes on in the same frame after a wait);
- Append To Array / Remove From Array By Value dropped the operand 0;
- Damage and Kill hurt no one (STUConfigVarGetEntityGameModeParticipantPossessable unanswered); STUConfigVarIsCustomGame
  is answered from the match;
- every condition ran the condition graph each frame: numbers and booleans are compared directly (30 ms -> 3 ms a frame
  for 600 rules; OW_WS_CMPCHECK found no disagreement over the stress set).

## 3j. What the client draws: parameters as CGLogic maps (ws13)

Live 2026-11-08: rules fired and their actions ran (Set Move Speed changed the speed, a Play Effect sound played), but nothing
the client draws itself showed: no Small Message, HUD text, icon or ring:

- Every catalogue graph reads parameter i as STUConfigVarGetCGLogicValue over `0x4933[i]`. Its evaluator
  evaluates the parameter and goes on only when it is a map (type 13); anything else gives
  nothing. The server put plain values in `0x4933` (and could send no map at all), so every client-side presentation read
  nothing: Small Message's 0x1D7B n4 sends 0xF70 with its string `0x4933[1]`, HUD text reads its strings and visibility alike.
- The map is resolved by looking up `0x229A` (a Workshop value) and `0x4932` (its inputs, at most 8), each a map resolved
  the same way (one with `0x4E90` is passed as it is) or a literal (`0x0218` an entity id with `0x06F1`, `0x03AC`; typed asset
  GUIDs under `0x6933`, `0x1EE2`, `0x01D1`; `0x0C6B`), and anything else taken as it is. The inputs go to the value's
  implementation as STUConfigVarCGLogicValueInput0..7.
- The implementations are graph 0x1B4A's STUStatescriptStateCGLogicValues (`m_valueMap`: identifier -> config
  var, 267 entries, one per catalogue value). 0xCBB n91 (Entry) -> n110, n121 (ArrayClear) -> n95 (SubScript 0x1B4A) runs it on
  the mode entity. Number (0x4876) is `CGLogicValueInput0`, its input as it is.
- Wire (composite sub-tag 6): count, the keyed bit (a map), the untagged bit, then the
  slots in order, each after the first behind a presence bit, a 16-bit key and a tagged value. The client keeps the slots as
  they come and looks a key up as an open-addressed table (low 32 bits of the key, slot key % count, linear probe
  until the key or key 0). Sub-tags 4 and 5 add a start and end (ArrS, ArrE); 7 shares 6's reader.

So the server, which evaluates the parameters itself, sends each to the client as `{0x229A: Number, 0x4932: [value]}`
(`statescript.ClientValue`, for variable 0x4933 in both frame paths); the server's own graphs keep the plain values. Maps other
than that form stay unsent (ValueSendable), as before. Tests: `TestAMapGoesAsTheClientsKeyedTable`,
`TestWorkshopParametersGoToTheClientAsNumberMaps`, `TestTheModeFrameCarriesWorkshopParametersAsMaps`. UNVERIFIED in game.
- Still nothing showed with the maps (live 2026-11-08); further protocol and graph inspection established the client-side message path:
  - Small Message's send is node 4 (STUStatescriptActionSendClientOnlyGameMessage, remote index 1), run on the client by an RM small item: the reader
    finds the instance on the component (none: the item is skipped) and its node, and invokes its handler.
    That evaluates `m_condition` (`0x4ED0` holds the controller of the local player's view, or the
    omniscient-spectator form), the message, the targets (GetMasterEntity = the first component-114 entity;
    none means no send), then the parameters and posts 0xF70 to each target.
  - 0xF70's taker is 0x1FC0 n4 (launched on the client: 0xF4A n21 client-only -> 0x1FEB n1 -> 0x0CB6 n28 -> 0x1FC0): its
    parameters go to members of #22755 (0x04E9 the text -> 2464, 0x0955 -> 32740); n27 `!#32739 || #22755.id` plays the
    notice (n5) and Small Message sends 0x0955 true.
  - Play Effect (0x1DB1), which did play, has the same condition (n3) but no STUStatescriptStateForceSyncVars; every graph
    whose presentation did not show (0x1D7B, 0x1D8A, 0x1AB1, 0x1CE8,...) has one, naming 0x56C5 and 0x4C0B as its remote-sync
    prerequisites. 0x1B4A reads them: Event Player (0x4C0F) is `STUConfigVarDynamic` 0x4C0B; Attacker, Victim, Healer, Healee,
    Event Damage / Healing, Event Was Critical Hit, Health Pack, Direction, Ability and Environment are members of the map
    0x56C5. The executor set neither. It now sets both on every
    action instance (`workshop.eventVars`; the map's keys the event has), and the event map goes on the wire
    (`statescript.VarSendable`). That the prerequisites gate the client's run is INFERRED (the gate's code is not found).
- The cause (2026-11-09; Big Message failed too, the mode's own ELIMINATED notice showed): the send never reached the
  client. Read on the bench with the client model (package clientview), the action instance ran node 4 a frame after the frame
  that first carried it, and the executor freed it in that same tick (`done`: finished and Sent), before the mode entity's
  chunk went out. That chunk named no instance for the play, so no RM item went (observers `rm`: "its instance went"). Now an
  instance whose plays no frame has taken yet is not done (`Component.Playing`). Test `TestSmallMessagesSendRunsOnTheClient`
  (fails before: 0x1D7B n4 never ran). LIVE 2026-11-09: Small Message ("HELLO BOI") and Big Message both show.
- Taw's Mercy Parkour Editor (X98FK, 74 rules; live 2026-11-09: no HUD) bound 60 of 74 rules. Read from 0x1B4A's registry:
  Weapon (0x79D0) is dynamic var 31 of the player's controlled body (STUConfigVarExpressionTyped over STUConfigVarGetEntityGameModeParticipantPossessable), now
  `World.Weapon`; Current Map (0x6937, GetMap) and Current Game Mode (0x6C36, GetGameMode) against Map(X) / Game Mode(X)
  (0x6931 / 0x6C35: their literal input), now compared by name (`World.MapName` / `ModeName`; a `shortcut:` in values.go);
  Custom Color (0x7FAB) is STUConfigVarColorComp over inputs 0..3; it first went as the client's call (a 0x229A / 0x4932
  map), but Create Icon (0x1AB1) reads its colour copy #21825 plain (m_color), so every custom-coloured icon drew empty (live
  2026-11-10); as an int the parameter read's clamp (n37, no bounds: 0..0) made it 0. It is now the client's colour value
  (type 9, expr.Color: a byte per channel, R low, A high), sent as tag 15 sub-tag 1 and 32 bits (the tagged reader,
  case; `TestACustomColorIsAColourValue`, `TestAColourGoesAsTheClientsColourValue`); a Continue outside a loop (a comment's carrier) is a Skip 0. All 74 bind; on the bench the
  client gets the HUD text, in-world text, icon and effect instances. Test `TestTheParkourEditorsValuesBind`. Still open:
  Local Player is null on the server, so a text or icon whose Visible To or value reads it (the script's goal icon, hints,
  bot icons) shows to nobody; the client would have to evaluate those parameters itself.
- Create HUD Text still showed nothing (live 2026-11-09, the parkour script: rules ran, no HUD, no rings). Read on the bench:
  0x1D8A's Entry n12 begins the per-target state n10 (targets GetMasterEntity), whose begin plug links its own abort plug, so
  the state ends in the tick it begins and only launches its child for the master entity. That child holds the text: SetVars
  n6 copies the parameters (29763 = parent1.0x4933[0]... through STUConfigVarCGLogicMaybeCacheEvaluateOnce), n50 is a
  ClientOnlyPulser whose client-only plug starts the presenters (n5 ->... -> n23, all client-only, reading the child's own
  variables), with m_allowLatePulseIfClientJoinsLate set. Three server faults: the per-target state dropped its children at
  the abort (now kept while busy, `Instance.Orphan`, and swept once idle, `Component.SweepIdleSections`; every one of the 71
  self-aborting per-target states is a Workshop action graph's), MaybeCacheEvaluateOnce (STUConfigVarCGLogicMaybeCacheEvaluateOnce) had no answer (now its
  m_value), and the copies went as plain values though the client reads them through GetCGLogicValue (now any variable a
  graph hands GetCGLogicValue as it is goes in the client's form, `statescript.cgLogicVars`). Test
  `TestCreateHudTextsChildReachesTheClient`. LIVE 2026-11-09: the parkour editor's HUD texts show. Each Null header and
  subheader drew "0" and an empty icon: Null is entity 0 on the server, and the presenters test IsValueSpecified, so a Null
  parameter now goes as nothing (`statescript.clientArg`).
- The parkour on Eichenwalde (live 2026-11-09): no rings, no bots, the player never left the spawn. Read on the bench:
  - Teleport (0x1D45) runs TeleportTo in a per-target section on the player's body; the section runs in the mode entity's
    step, and `BodyScript.Run` then put the body's place back to the mover's before `TakeMove`, so the move was lost. A
    pending move now stays until the body's frame hands it over.
  - Create Dummy Bot (0x203A, STUStatescriptActionRequestDummy) found no DummyBotWorld on the mode entity's world (`modescript.Config.DummyBots`
    now), its team came from STUConfigVarGetTeamFromCGLogicTeam, which had no answer (Team 1 0, Team 2 1,
    All Teams -1 now), and the script's `Players In Slot(s, All Teams) == Null` never held (an empty slot gave an empty array:
    Null now, HYPOTHESIS from the script's use). Slot Of a dummy bot is the slot it was made in.
  - A dummy bot acts on Workshop actions only (DATA, the action's text 0x0DE000000000CA6B: "This bot will only move, fire, or use
    abilities if executing Workshop actions."). Its hero's AI controller runs, but none of its requests reach the bot
    (`match/herobrain.go` heroBrainOf; INFERRED: the text does not say how stock stops the AI, DECISIONS.md D52). The Practice Range's training partner is a dummy bot too (0x265F n5, the same action).
  - Create Effect (0x1CE8) makes an entity (n6) and runs its per-target section there (n13): with the sections kept (above)
    each made entity carries the effect's ClientOnlyControllers n59 / n60 to the client (bench, client model).
  Test `TestAWorkshopTeleportMovesThePlayerAndADummyBotIsMade`. LIVE 2026-11-09: the player starts at checkpoint 0 and the
  target bot is made; still no rings.
- The rings, read on the bench: Create Effect's section reads each parameter's copy one of two ways by the action's
  reevaluation (#20640 tested by n10, n17, n31 against the reevaluation members): reevaluated, through GetCGLogicValue in a
  Stack (n11, n16, n32; the client's map), else as it is (n57, n18, n33). The made entity's capture wrapped no copy
  (statescript.ClientValue had no graph there), and the mode entity's wrapped every one. Now a copy goes as a map only when
  a GetCGLogicValue site reads it in the branch the instance takes (`cgLogicSites`: each site's guarding Condition_Bool,
  through up to 6 single predecessors, evaluated on the instance), in both frame paths. Test
  `TestCreateEffectsParametersGoInTheFormItsBranchesRead` (Visible To, Position, and Radius: position and radius maps,
  colour plain). Still no rings live.
- Live behavioral inspection confirmed that the client creates Create Effect's section on every made entity and begins
  its StateEffect (state 2), but only the "None" effect resolved an asset (`0x2BCF`); every effect with a reevaluated
  visible-to was left hidden and destroyed because `m_hidden` evaluates the visible-to list `#20176`, which remote Stack
  n9 binds to `[GetCGLogicValue(#20176)]`, and the server's capture sent no binding for a section.
  Now an orphaned section's bindings go as an instance's (capture and the replica's isTold). Test
  `TestCreateEffectsVisibleToGoesBoundToItsStack`. Live: no change.
- Follow-up verification of the replicated variable state showed that the failing effects received `#20176` as a wrapped
  map with no binding (the frames carry a remote Stack's resolved output, which the server had wrapped), and the "None"
  sphere received its position `#1629` as a wrapped map (its copy was wrapped for n54, a server-only condition), so its
  offset `#34434` was wrapped too. The client runs only the client-only nodes of a remote
  instance and takes a remote Stack's output from the frames, so only a client-only node's GetCGLogicValue site counts now
  (`cgLogicSites`). The type #20641 (Ring 0x5346, Sphere 0x50A3, Light Shaft 0x50A4) and the reevaluation #20640 were right.
  LIVE 2026-11-09 (3de316db): all four test effects show (a ring following the player, a sphere with None, a light shaft with
  Visible To, a sphere with every reevaluation).
- The parkour's next checkpoint ring never showed (live 2026-11-09): it is made before its goal is set (`Event Player.currentGoalCoords
  ? Event Player: Null` at `currentGoalCoords`), and the executor evaluated an action's parameters once. Create Effect's
  section copies 0x4933[0..5] once (SetVars n15: #20176 visible-to, #20641 type, #145 colour, #1629 position, #2101 radius,
  #20640 reevaluation); what reevaluates a copy is a Stack reading it through GetCGLogicValue behind its test of #20640 (n9,
  n11, n16, n32). Now every lasting action's arguments are evaluated again each tick (with each Evaluate Once frozen at the
  run, `workshop.Freeze`); a change goes into the instance's 0x4933 and the sections it made (`runtime.Instance.Below`) run again
  the SetVar / SetVars pairs of the copies a Stack reevaluates (`statescript.Reevaluated`). Test
  `TestCreateEffectsReevaluatedParametersFollowTheirExpressions` (the colour, not reevaluated, keeps the run's value).
- Start Forcing Player To Be Hero (0x1A7B) did nothing mid-life, so the parkour's "Cancel ult when disallowed" (force Pharah,
  then Mercy) left Valkyrie on: 0x1A7B sends 0xCBC with the hero (param 0x5D) to the player's controller, whose entry 0x0C90
  n183 has a filter, `GetAllPlaytestReadyHeroes (STUConfigVarGetAllPlaytestReadyHeroes) contains param 0x5D`, and the controller's world had no roster,
  so it refused every one. The controller now has the match's roster (`objectHost.RosterHeroes`). Test
  `TestStartForcingPlayerToBeHeroSwapsTheHero`; on the bench, Mercy's Valkyrie under that rule swaps Pharah -> Mercy within 0.05 s.
  LIVE 2026-11-09: the ult cancels.
- Live 2026-11-09, still no next ring. The parkour on the bench (Eichenwalde Hybrid, mode from the graph) showed its position
  following the goal but its visible-to [Null] and radius nil: those copies are resolved by remote Stacks (n9, n16), which
  never watch their own variable (nodes.stackState), so a rewritten copy was not taken. The refresh now tells the variable's
  active Stack (DependencyChanged). The test now checks the visible-to holds the player (it passed on [Null] before).
- Chase Player Variable Over Time / At Rate (0x1CCA / 0x1CCC) play 0x1CD0 on the player; its ChaseVar n4 writes
  owner.var[index] (opcode 72) where it runs, the player's body, not the component that keeps the player's Workshop
  variables, so a chased variable never moved: the parkour's bot beam (a white beam from the bot's old place, shrunk by
  Chase(beamTimer, 0) and destroyed at 0) stayed on, and its run timer (Chase At Rate(runTime, 99999, 1)) stayed at 0. The
  executor now runs the six chase actions itself on its store (`workshop/chase.go`). Test
  `TestChasePlayerVariableOverTimeMovesTheVariable`.
- LIVE 2026-11-09: the next checkpoint's ring shows, its "Objective" text does not: it reads Local Player, which each client
  evaluates as itself (stock sends the CGLogic expression) and the server had as Null. A Create action whose parameters read
  Local Player now runs once per player (`workshop/localplayer.go`), for the players present and each that joins later, with
  Local Player that player and its visible-to cut down to that player when it holds them. Test
  `TestACreateThatReadsLocalPlayerRunsForEachPlayer` (a global rule made before anyone joined).
- LIVE 2026-11-09: the parkour froze after its first checkpoint: from rule 34 "Detect Entering Next Point" on no rule fired again
  (they wait on `resetting == 0`, which rule 34 holds at 1 until its SetupCheckpoint returns). Its Big Message (0x1D7A) was
  the last action graph done; the next never was. Not reproduced on the bench (with or without the client's acks). A thread
  now logs a wait on a graph longer than 3 s (running, updated, finished, sent, playing, states on) and goes on from a graph
  that finished but whose frame no client acknowledged after 2 s. Also: Count Of and the other array values take 0 as an
  empty array (`arrayOf`), as the scripts that zero and append to variables expect.
- LIVE 2026-11-09: in the parkour no Small / Big Message and no effect sound showed after its first checkpoint, while a two-rule
  script showed all three every time (with the parkour's setup actions too); a message rule pasted into the parkour showed at
  the spawn and not after the first checkpoint. Then the mode entity's chunks were large and frequent (the reevaluated HUD,
  the name text over the player, the run timer: 10-26 kbit, in 2-3 parts, every lazy tick while moving; a beam test that
  followed the player grew them to 50 kbit, 6 parts). An RM item goes again in every chunk until the client acknowledges one
  with it (observers deltaFrame.rm), but only while its instance is held, and the action's instance went the tick after the
  play (Component.Playing): a first chunk the client did not apply lost the message. The instance now stays 1 s after it last
  played for the clients (`Component.PlayedWithin`, `workshop.playHold`, kept in the lasting list), and the rule goes on at once.
  Test `TestASmallMessagesInstanceStaysAfterItsPlay`.
- LIVE 2026-11-09: with messages back, the later checkpoints showed no ring or orb "sometimes": every Create Effect and Create
  Icon entity (0x304A, 0x304B) went at once, exactly 120 s after it was made ("its life is over": entities.LifeSeconds, an
  unverified limit for an entity no state keeps). Create Effect's CreateEntity (0x1CE8 n6) makes it on its own, and the
  Workshop's presentations live until their Destroy action. The definitions the catalogue's action graphs make now have no
  such limit (entities.Config.Lasts, match.workshopMakes). Test `TestAWorkshopEffectOutlivesTheMadeEntitiesLife`.

- Share Code, Save Preset (live 2026-11-09): with Workshop rules in the room both waited for ever. The settings upload is
  40802 (header), 40803 maps, 40804 modes, 40805 heroes, then 40806, one Workshop rule each (the 0x78-byte rule-tree rule at
  more; the parkour sends 102), which nothing took, so the upload never ended and no 40913 went. 40806 is now
  taken (bulk: a hundred at once), the rules are kept with the preset, the code and the last settings (each an encoded
  40905, its download twin), and sent back as 40905 before the Workshop part. 40807 (the Workshop part, as 40906) is
  taken too, though no capture had one. Our share codes carry a U, which Blizzard's never do: a U code is never looked for on
  workshop.codes. Test `TestASharedCodeKeepsItsWorkshopRules`. Open: a retail code's import sends no rules (the editor's list
  stays empty): it needs a text -> rule-tree encoder (workshop.TreeFromScript lacks the nested values' grammar).

## 3k. Checked against the client's own text (2026-11-23)

The values, Modify's operations and the text of a value were checked against the client's description strings (0DE) and,
for the text, the client's formatter. Fixed:

- Angle Difference and Horizontal Angle Towards wrap the difference within [-180, 180) (`wrapAngle`): `mod` keeps the
  dividend's sign, so Angle Difference(170, -170) was -340, not 20 (the text, 0DE...BEBA: "positive when the second angle is
  greater").
- Raise To Power is 0 for a negative base (0DE...C415); Modify's Raise To Power is 0 for a variable of 0 or less (0DE...C457).
- The text of a value (Custom String's inputs, `textOfIn`) is the client's STUConfigVarGetCGLogicStringFromValue (PC,
  console, an exact pair; CODE): a number is its integer when within 1.19e-5 of one (rounded half away from zero in
  float32), else "%.2f" (2.5 is "2.50", no longer "2.5"); a vector "(%.2f, %.2f, %.2f)"; a colour "(r, g, b, a)"; an array its
  first element, "0" when empty (no longer every element joined); Null "0"; an entity with no name "Entity N" (0DE...BAC1).
- The values that had no server code now bind: Damage / Heal Over Time Count, Damage / Healing Modification Count (the
  executor's made records, as Entity Count), All Players On / Not On Objective (Is On Objective's answer). `shortcut:` stubs:
  Assist Count 0 (no assist is kept, as Last Assist ID), Is Control Mode Point Locked false, and the Capture The Flag values
  (Flag Position zero, Is Flag At Base / Being Carried / CTF In Sudden Death false). All 266 named values bind.
- Entity Count no longer counts dummy bots: they are Last Created Entity's but not Entity Count's ("created from the Create
  Effect, Create Beam Effect, or Create Icon Action").
- Set Player Health (0x2A32) did nothing: its STUStatescriptActionSetHealth (server-only; one node in the data) had no
  handler, so the action only followed its out plug. `nodes.setHealth` sets each body's pools together to the amount through
  the mode's world (`nodes.HealthSetter`, `combat.SetHealthTo`, `Vitals.SetTotal`): a raise in the heal's order (health,
  armour, shields), a lowering in the damage's (shields, armour, health) with no armour block; no credit, no stat, no event,
  dead players untouched. HYPOTHESIS: the orders (no client code). Tests `TestSetPlayerHealthSetsTheBodysHealth` (fails
  before: the health stayed 200), `TestSetTotalPutsThePoolsAtTheAmount`.
- Null compares as 0 ("Equivalent to the real number 0 for the purposes of comparison"; 0x1B4A's Null 0x4E63 is
  STUConfigVarInt 0): Compare and the rule conditions take the null entity as 0, so `Global.A == Null` holds for A = 0.
- Set / Modify Player Variable [At Index] given several players set each one's variable (they set none: an array is no
  entity), the player evaluated once; For Player Variable uses the first (its variable was never set, so the loop never
  ended). Set At Index makes a variable that holds no array an empty one ("its Value becomes an empty array").
- Start Rule of the running rule with Restart Rule begins it again in the same thread, as a Loop does: it ran the new run
  inside the old, whose end then deleted the new one, and with no Wait recursed without end (a stack overflow kills the
  server). Start Rule runs within each other stop at 32 (the rest begin the next frame); a run whose rule was restarted
  under it stops.
- Create Dummy Bot's slot -1 takes the team's first free slot ("-1 for first available slot"; graph 0x203A clamps the slot
  to -1..23): -1 was refused, so no bot came (the boxing script makes every bot with -1). Last Created Entity after it is
  the bot (the entity its STUStatescriptActionRequestDummy wrote), not an id of the executor's.
- Set / Modify Team Score of All Teams sets both teams ("one or both Teams"; the match's TeamsOf); Set Status of 0 s or
  less gives no status (it lasted for ever); the chase actions evaluate their inputs with the rule's Event Player (it was
  the chased player, or the settings entity for a global); Ray Cast Hit Position / Normal and Is In Line of Sight start 2 m
  above a given player's feet; Ray Cast Hit Normal with no hit points from End Pos to Start Pos (it was up); String Length
  of a non-string is 0; Array Slice keeps the range within the array (a negative start shifted the window); Custom String's
  double braces stay braces.
- Is Firing Primary / Secondary, Is Meleeing and Is Reloading ask every member of the button's name: they were false in a
  script that never named that member (the binder's table knew a member only once bound).
- Tests: `TestPlayerListsAndRulesThatRestartThemselves`, `TestCreateDummyBotTakesTheFirstFreeSlot`,
  `TestMadeIdsStatusesAndSettingsRun`, `TestTheServerValuesCompute`, `TestIsFiringPrimaryKnowsTheButtonUnnamed`.

Pasting `Start Holding Button(Event Player, Primary Fire)` or a HUD text with a bare `White` is refused by the client's
paste parser (PC: a name is matched only against the catalogue's values, so a bare enum member gives "Expected a
value after..." 0DE000000000C7D4; CODE). This is the retail client's own behaviour; the server's text reader takes both
forms. Still no server model: Move Player to Team (0x2FDA) and Remove Player (0x2FD9), both match/lobby changes; Log To
Inspector and Enable / Disable Inspector Recording.

Found against the texts and still open (2026-11-23, read in code, not fixed):

- Slot Of, Players In Slot and the "Slot N" filter use the match's join order, not the slot within the team ("each team
  has slots 0 through 5"); Team Of in free-for-all is Team 1 ("considered to be All").
- Players Within Radius ignores its line-of-sight check; the ray casts see the map only (no players, no include / exclude).
- A Create action that reads Local Player: its per-viewer copies get no id (Last Text ID, Destroy All and the counts miss
  them). A Destroy by id or Destroy All while the made instance is still pending leaves it for ever.
- Chase Over Time with "Destination and Duration" reads the duration once. Player Left Match filters on a stand-in player.
- No mode checks: Score Of / Team Score, Is Objective Complete. Is Waiting For Players and Is Match Complete never hold (no
  such match phase).
- Ammo / Max Ammo ignore the clip; Spawn Points gives vectors (the text: entities); All Heroes gives the host's allowed
  heroes; Event Was Environment fails for a death with no killer (the victim stands in as the attacker); Is Communicating
  takes 2 s for a voice line (the text: 4 s); Workshop Setting Integer / Real do not clamp; Value In Array, First Of and
  Last Of give nothing past the end (the text: 0); Entity Exists and Has Spawned see players only.
- Modify's Append To Array on a variable holding 0 gives [x], where the text says the variable "becomes an array of one
  element" first ([0, x]): the arrayOf hypothesis (scripts that zero, then append) is kept until a retail run says.

## 3l. Movement, buttons, statuses and Event Ability (2026-11-25)

A tester said that Press Button, Start Holding Button, Apply Impulse, Start Accelerating and Event Ability do not work, and
that Set Status may not work. Each was checked on a match bench (Genji or Soldier: 76, Ongoing - Each Player rules, Event
Player as the target).

- Press Button (0x1380), Start Holding Button (0x1D4F), Apply Impulse (0x137A) and Start Accelerating (0x1DAA) work on the
  server. 0x1380 plays 0x1381 (STUStatescriptStateAIPressButton). 0x1D4F holds the button with
  STUStatescriptStateAIPressButton n17 until Stop Holding Button (0x1D50). 0x137A plays 0x137B on each target's body
  (STUStatescriptActionMovementMod Add_Vec). 0x1DAA runs STUStatescriptStateAccelerate n3 on each target's body.
- The client has no runtime for STUStatescriptStateAIPressButton. So the
  server presses for the client, and the owner gets the ability states that the press starts. MEASURED on a bench: the
  owner's client model holds the instances of 0x1381, 0x137B, 0x1D4F and 0x1DAA.
- Fixed: Apply Impulse, Press Button (Jump) and Start Accelerating moved the player on the server but not on his own screen
  in correction mode Server (the match default; a served server starts in Always, internal/app/serve.go). MEASURED in the
  game: no record of his body went and his screen showed no rise. In mode Always
  his client was corrected, and through Start Accelerating each record was one frame of thrust (0.64 m/s) above his
  prediction: his client runs no thrust. Start Holding Button (Primary Fire) fired on his screen in both modes. After the
  fix the run shows the impulse, the jump and the thrust in mode Server as in mode Always (records and grabs).
- Cause: the client makes its copy of a server-made instance from the server's frames, and that copy runs no
  EntryPlayScript (Init skips EntryPlayScript entries).
  0x137B's ActionMovementMod hangs only from that entry. 0x1DAA's thrust runs in a per-target section; INFERRED from the
  game run: the client makes that section only from a state its copy began. A pressed Jump is the server's alone (above).
  So the owner takes these moves only from his body's movement records.
- Fix: every instance the executor makes is runtime.Instance.ServerRun (no client runs rules). A PlayScript launch and a
  per-target section pass it on. Its movement actions' entries are ServerOnly, its thrusts are ServerRun, and a button that
  the server pressed and the command lacked is noted (mover.ServerPressed). The owner gets his body's records until one of
  the frame after the move went (mover.ServerPushedUntil, match correctionPlayer.ServerMoves). INFERRED: retail sends the
  record every frame, so the owner sees these moves about one round trip late, as here. PERF_FIGHT's sums did not change.
- Set Status (0x1C4B) puts each status on the target's body. MEASURED on a bench: Rooted stops walking. Stunned, Frozen,
  Asleep and Knocked Down stop walking and abilities (each plays the crowd-control graph 0x224E). Hacked stops abilities
  only. Invincible takes no damage. Unkillable keeps health at 1 or more. Phased Out refuses only an enemy's damage
  (combat phasedFrom): a Damage with a Null damager still hurts ("avoids all enemy attacks", 0DE...C469). Burning has only
  client effects (0x1C4B n46 to n50). A duration of 9999 or more lasts until Clear Status. A duration of 0 s or less gives no
  status.
- Fixed: the Workshop Damage (0x1483 n0, STUStatescriptStateModifyHealth on the mode's world) went through Invincible and
  Unkillable. The mode world's health path (combat.ScriptHealthFrom) did not read the holds. Now it does, except for a
  package with m_evenIfInvincible 1, which Kill (0x1482 n1) sets. So Kill still kills an Invincible player. A map object's
  damage (combat.ScriptHealth, from mapobjs world.ModifyHealth) still passes the holds, as before: that path does not hand on
  m_evenIfInvincible, so it cannot tell a package that must pass from one that must not (KNOWN-GAP, not game-checked).
- Fixed: Event Ability was always null. Now it is the Button member of the hit's ability: the hit package's m_loadout
  (combat.Package.Loadout), that loadout's logical button (09E m_logicalButton, then 0A9 m_logicalButton:
  graphmap.Mapper.LoadoutButton, as the client's STUConfigVarGetLoadoutLogicalButton PC reads it), then the
  Button member that the Press Button graph maps to that button (workshop.ButtonMap). It is set for Player Dealt Damage and
  Player Took Damage. INFERRED: the stock value is server code; the text (0DE...109FF) says "associated by button". It is
  null for the Workshop's own Damage, for healing and for knockback.
- Tests: `TestWorkshopPressButtonPressesOnThePlayersBody`, `TestWorkshopStartHoldingButtonHoldsOnThePlayersBody`,
  `TestWorkshopApplyImpulseMovesThePlayer`, `TestWorkshopMovesReachTheOwner`, `TestWorkshopStartAcceleratingMovesThePlayer`,
  `TestWorkshopSetStatusActsOnTheBody`, `TestWorkshopEventAbilityIsTheHitsButton`.
- Tester notes: Start Holding Button needs the Button value (`Button(Ability 1)`), not a bare member (3k). A hold stays
  until Stop Holding Button. An Ongoing - Each Player rule with no condition runs its actions once per life, so Apply
  Impulse in it pushes once.

## 3m. Workshop Extensions (2026-12-21)

- DATA: record `0x1D5` holds ten extensions, each with an identifier, a name, a cost and its effects. An effect (`m_asset`) is a
  further member of the enum it names: Create Effect `0x50A2`, Play Effect `0x520F` or Create Beam Effect `0x5C57`. Play More
  Effects and Spawn More Dummy Bots have no effects. The server sets no limit of its own on either, so they change nothing here.
- An upload names each extension that is on in a part of kind 6. Until this date one such part refused the whole
  script: the match went without its rules.
- CODE: an extension's effect is an ordinary enum value whose identifier is the effect's asset. The client draws it
  only when the match's GameSetup names the extension: the rule tree's extensions field, a list of u32 identifiers
  (`STUConfigVarGetCGLogicExtensionAssetIfValid`). The 20300 handler loads the effects' asset packages from
  the same list (none with more than 32).
- The client empties that list when it parses the compact text. It does so only when the mode entity's ruleset
  differs from the setup's ruleset field; the server sends the same in both.
- A text export's `extensions` block gives the same list, by the names of the export's language. An unknown name is told to the
  room's owner with the skipped rules.
- A script whose rules fit no datagram goes without them in 20300 (`fitted`), and keeps this list. A script of one rule with a
  HUD text and three beams already fits none.
- SEEN in game (2026-12-21): Zarya Particle Beam and Mercy Heal Beam show with the list, for 1 rule and for 301. Without the
  list only Good Beam shows. The other extensions' effects are not checked in game.

## 3n. Scripts that ran only after some restarts (2026-12-21)

MEASURED in the live server's log of 2026-12-19 and with the 23 scripts saved in its profiles. A match started without its
script, and a Restart after another edit had it. The causes:

- CODE: an edit's sender builds the text export, which gives none when the client's check of its own settings
  reports an error. The rules (24012) go all the same, all of them (the receiver takes the whole setup). The server
  refused such an edit ("lacks its text export"). It now runs the rules.
- A preset or Start's upload runs from its rules. A String value (`0x519B`) names its text by an index into record `0x162`
  `m_cannedStrings`, and the server refused the script for it. It now reads the text from the install, in English, and keeps it
  with the script. 5 of the 23 scripts have one.
- A script with more than 32 subroutine names was refused. One of the 23 has 100. The limit is 128.

With the Workshop Extensions read too, all 23 compile with every enabled rule. One rule that does not compile still refuses an
upload that has no text. SEEN in game: a numeric script's HUD text with built-in string 534 shows WINS. The edit without text
is tested in Go only.

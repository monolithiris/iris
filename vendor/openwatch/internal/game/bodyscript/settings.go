// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

// Package bodyscript has the server's switches: their names, which the match and its parts use, what each does (Helps) and the
// lookup that reads them (Settings). The name is a leftover: the package once built a hero's static body script, before the VM of
// internal/game/script/driver ran every graph.
package bodyscript

import (
	"strconv"
	"strings"
)

// The names of the switches. Only the local admin surface sets them, and Helps describes each. They are read through the lookup at
// the moment they are needed, so a running server can change them. The exceptions are those a match reads when it is made and
// keeps for its life (STATE_TRACE, FRAME_BITS, WITHHOLD_STATES
// and every NO_ switch except NO_DAMAGE).
const (
	EnvNoDamage       = "OW174_NO_DAMAGE"
	EnvShotLog        = "OW174_SHOT_LOG"
	EnvStateTrace     = "OW174_STATE_TRACE"
	EnvFrameBits      = "OW174_FRAME_BITS"
	EnvMoveTrace      = "OW174_MOVE_TRACE"
	EnvRemoteTrace    = "OW174_REMOTE_TRACE"
	EnvVMTrace        = "OW174_VM_TRACE"
	EnvWithholdStates = "OW174_WITHHOLD_STATES"
	EnvPopup          = "OW174_POPUP"
	EnvNoMade         = "OW174_NO_MADE"
	EnvNoPlayScript   = "OW174_NO_PLAYSCRIPT"
	EnvNoTargetSearch = "OW174_NO_TARGET_SEARCH"
	EnvNoAuras        = "OW174_NO_AURAS"
	EnvNoCombatMods   = "OW174_NO_COMBAT_MODS"
	EnvNoComms        = "OW174_NO_COMMS"
	EnvNoReplays      = "OW174_NO_REPLAYS"
	// EnvGodMode `on` keeps every human player's hero whole: no strike, scripted damage or world's kill takes its pools, so
	// it is never downed or killed (combat.Config.Spared); bots and a mission's units take theirs as before. Read at each hit.
	EnvGodMode = "OW174_GOD_MODE"
	// EnvWorkshop is the path of a Workshop text export (the game's Copy Settings/export text) the next matches run as their
	// custom game rule set and send in their 20300 GameSetup; read when a match is made. Empty: no rule set.
	EnvWorkshop = "OW174_WORKSHOP"

	// When the owner gets its own body's state (correction.Mode): `server` (not set) only while a movement the client
	// cannot predict moves it, `always` in every frame (a server played over a network), `off` never. Read in every frame.
	EnvCorrection = "OW174_CORRECTION"
	// EnvRestart is how a custom game's Restart reloads: unset or `leave:MS` (the games leave and the new match's handoff
	// follows MS after), `inplace` (the match is made again under its id). The lobby reads it (handlers.RestartSwitch).
	EnvRestart = "OW174_RESTART"
	// EnvWorkshopFetch `off` keeps Import Code from asking workshop.codes for a retail code: only the codes kept under
	// local\workshop-codes import. The lobby reads it (handlers.WorkshopFetchSwitch).
	EnvWorkshopFetch = "OW174_WORKSHOP_FETCH"
	// EnvWorkshopCapture `on` writes every custom game message a client sends to logs\workshop-capture (lobby.CaptureSwitch).
	EnvWorkshopCapture = "OW174_WORKSHOP_CAPTURE"
	// EnvModePicks pins the mode graph's random picks (STUConfigVarGetFixedRNGInt) by table index: INDEX=NUMBER[,INDEX=NUMBER], the numbers an
	// input recording's "pick" lines hold, so a replayed Control match begins on the recorded place (s35).
	EnvModePicks = "OW174_MODE_PICKS"
	// EnvSeed is the seed of the next matches (a number, decimal or 0x hex): every draw of a match is seeded from it (the
	// scripts' random stream, the encounter, the units, the bots' heroes, the voice lines). Not set: each match draws its own
	// from the system's source. A match logs its seed when it is made, so a recording is replayed with the seed it had.
	EnvSeed = "OW174_SEED"
	// EnvLandingHold `0` turns the owner frames' landing window off (driver.Stream.NoLandingHold), an A/B; EnvFrameBurst N (2 or
	// more) sends the owner's body frames N at a time in one datagram, a slow link's test (match.burst). Read in every frame.
	EnvLandingHold = "OW174_LANDING_HOLD"
	EnvFrameBurst  = "OW174_FRAME_BURST"
	// EnvCommandLead N (0 to 4) is how many frames the time dilation keeps the client's newest command past the packet frame
	// (match.TimeDilation). At 1 or more each command runs at its frame's tick (server.CommandHolder), as retail's did, and the
	// others are shown a body a frame less behind for each (ShownDelayFrames), so their view of it is as old as at 0. Not set: 0,
	// a command runs when it comes. Read in every frame and datagram.
	EnvCommandLead = "OW174_COMMAND_LEAD"
	// EnvHandover: by default a change of a player's controls (a possession's take or release) is made when the client took the
	// 44 that told it, not when the server sent it (match.takeHandover); `off` makes it at the send, as before 2026-11-20. Read at
	// each change.
	EnvHandover = "OW174_HANDOVER"
	// EnvKeepCutPull `off`: a held MoveTo flight toward an entity cut while it still flies stops (1.74 caps it). By default (on
	// since 2026-11-30) it keeps its velocity (mover.KeepCutPull), the older OW1 hook slingshot, for every such flight, not only
	// Chain Hook's. Read in every frame.
	EnvKeepCutPull = "OW174_KEEP_CUT_PULL"
	// EnvFlightLostGround `on`: a held MoveTo flight whose destination, a breakable prop, broke stops there
	// (mover.StopOnLostGround; only a prop, not the cart or a made entity that goes from under the point). Off by default: the
	// client's flight (0xC42F30) has no such stop and goes on to the point; the user, 2026-12-07: "it shouldnt stop when the
	// prop breaks". Read in every frame.
	EnvFlightLostGround = "OW174_FLIGHT_LOST_GROUND"
	// EnvKillCamZlib `off`: a kill cam's reel goes as it is written. By default its frames go zlib compressed (reel.Compress,
	// file flag 0x01), so it is fewer pieces: MEASURED 2026-11-28 01:41 (two games on one PC), 6 kill cams of 95-111 KB went as
	// 16-18 KB and all played. Read at each kill cam.
	EnvKillCamZlib = "OW174_KILLCAM_ZLIB"
	// EnvKillCamFresh `off`: a kill cam's reel begins with the frame that creates its entities. By default a frame before it, the
	// reel's snapshot, destroys each of them (reel.ClearFirst), so none is still held from a kill cam the respawn cut. Read at each
	// kill cam.
	EnvKillCamFresh = "OW174_KILLCAM_FRESH"
	// EnvParallelSnapshot `off` takes every body snapshot and builds every frame on the match's own thread. By default the other
	// players' body snapshots and their frames (observers.Observers.Parallel) of different bodies are made on several threads, the
	// clients getting the same bytes (PROVEN 2026-11-30: three recorded matches' replay digests and the fight bench sums are the
	// same either way); a tick whose snapshots may reach past their bodies runs on the one thread. Read every tick.
	EnvParallelSnapshot = "OW174_PARALLEL_SNAPSHOT"
	// EnvRewindCap is the most a hit test draws the others back for a shooter's view delay, in ms (RewindCapSeconds): a shot, a
	// predicted projectile's flight and a command's cast (melee, an ability's sweep) test the bodies at the command's frame less the
	// smaller of the view delay its client claims and this. The default is the client's own limit (DefaultRewindCap). Under a lower
	// one a shooter over it sees hits the server does not take. No body is hit more than this long after its own client took it
	// behind cover (user, 2026-12-07: "hits behind walls/ need a proper way thats fair for both players"). Live 2026-12-07 03:02: claims of 93 to 267 ms (round trips 59 to 231 ms).
	// A command's searches and rays (Guardian Angel's ally pick) use the same capped view. Movement (the bodies a move meets) and
	// the graph's place reads keep the whole claim. Read on every hit test.
	EnvRewindCap = "OW174_REWIND_CAP"
	// EnvShownDelay N is how many frames behind the tick a player's body is shown to the others (match.Player.shownAt): its record
	// of a tick is the body as the command of the frame N before left it, so a command that comes a little late still makes its
	// tick's record. Not set: DefaultShownDelay; 0: the body as it is at the tick, as before. Read every tick.
	EnvShownDelay = "OW174_SHOWN_DELAY"
	// EnvClickCheck `off`: a shot goes where the client sent it, also where its crosshair never was. By default such a shot goes to the
	// nearest place the crosshair passed (commands.Command.HoldClick). Read on every click.
	EnvClickCheck = "OW174_CLICK_CHECK"
	// EnvFog `on`: a client gets no movement record of an enemy its player can neither see nor hear (match/fog.go). Read on every tick.
	EnvFog = "OW174_FOG"
)

// DefaultRewindCap is EnvRewindCap's value when it is not set, in seconds. CODE: the client's limit 0x2D16AC4. Of a view delay over
// it, the client draws a player's body ahead by the rest (0x799420), and so does its hit test, within 0.1 m of a second pose
// (0xDAAFF0; that pose is not read to its end); it holds back the hit's effect (0xB2B080). So its shooter aims at a body 250 ms old
// at most. Blizzard's "Let's Talk Netcode" (2016, 13:00) names the same 250 ms as the server's limit.
const DefaultRewindCap = 0.25

// RewindCapSeconds is the rewind cap a value of EnvRewindCap gives, in seconds: "" (or a value that is no number of ms over 0)
// DefaultRewindCap, "off" 0 (none).
func RewindCapSeconds(value string) float64 {
	value = strings.TrimSpace(value)
	if value == "off" {
		return 0
	}
	if ms, err := strconv.Atoi(value); err == nil && ms > 0 {
		return float64(ms) / 1000
	}
	return DefaultRewindCap
}

// DefaultShownDelay is EnvShownDelay's value when it is not set, in frames (16 ms each): a command up to a tick late keeps the
// others' view of the body smooth.
const DefaultShownDelay = 2

// ShownDelayFrames is the delay a value of EnvShownDelay gives: a whole number 0 to 6, else DefaultShownDelay less the command lead
// (EnvCommandLead): a client that leads by a frame sends each command a frame sooner, so its body is shown as old as without.
func ShownDelayFrames(value string, lead int) int {
	usual := max(DefaultShownDelay-lead, 0)
	if value == "" { // unset, as it is every search: Atoi would make an error to throw away
		return usual
	}
	if n, err := strconv.Atoi(strings.TrimSpace(value)); err == nil && n >= 0 && n <= 6 {
		return n
	}
	return usual
}

// CommandLeadFrames is the lead a value of EnvCommandLead gives: a whole number 0 to 4, else 0.
func CommandLeadFrames(value string) int {
	if value == "" {
		return 0
	}
	if n, err := strconv.Atoi(strings.TrimSpace(value)); err == nil && n >= 0 && n <= 4 {
		return n
	}
	return 0
}

// The groups of the admin surface's list of switches.
const (
	GroupTraces      = "Recording and traces"
	GroupPartsOff    = "Parts turned off"
	GroupExperiments = "Experiments"
	GroupCustomGame  = "Custom game"
)

// Help describes a switch to the admin.
type Help struct {
	Group   string
	Text    string   // one line
	Choices []string // the words it takes; none: any text
}

// on is the choice of a switch that is on or not set.
var on = []string{"on"}

// Helps are the switches the admin surface lists.
var Helps = map[string]Help{
	EnvStateTrace:       {GroupTraces, "Log the networked states of the bodies, the mode, the controller and the map objects (the payload cart, the doors), the kill feed frames and each knock's push (the live launcher turns it on; the sampler joins these lines to the client's recording).", on},
	EnvFrameBits:        {GroupTraces, "Log the bits each client's datagram has left after its commands.", on},
	EnvMoveTrace:        {GroupTraces, `Write the owner's mover state after each of its commands to logs\move_trace.csv.`, on},
	EnvRemoteTrace:      {GroupTraces, `Write every movement record of another body (player, hero bot, training bot, pet) each client is sent to remote_trace.csv beside the input recording (logs\ outside autotest), with the wall clock (tools/remotewatch.py puts it beside the client's drawn places).`, on},
	EnvVMTrace:          {GroupTraces, "Log the state of the body's script, one line a second.", on},
	EnvShotLog:          {GroupTraces, "Log how each projectile of a volley flew, and each candidate of a target search a player's own command runs.", on},
	EnvNoDamage:         {GroupPartsOff, "Hits count but take no health, for long tests on one target.", on},
	EnvGodMode:          {GroupPartsOff, "A human player's hero takes no damage from any source and is never downed or killed (a mission played alone); bots and units take theirs.", on},
	EnvNoMade:           {GroupPartsOff, "The graphs' nodes that create entities create none.", on},
	EnvNoPlayScript:     {GroupPartsOff, "The graphs' PlayScript nodes start no script.", on},
	EnvNoTargetSearch:   {GroupPartsOff, "The graphs' target searches (TrackTargets) find nothing.", on},
	EnvNoAuras:          {GroupPartsOff, "No aura is put on anybody.", on},
	EnvNoCombatMods:     {GroupPartsOff, "Strikes and heals keep their base amount: nothing raises or lowers it.", on},
	EnvNoComms:          {GroupPartsOff, "No communication wheel, voice lines or loadout.", on},
	EnvNoReplays:        {GroupPartsOff, "Matches made while it is on write no replay for the Replays tab.", on},
	EnvWithholdStates:   {GroupExperiments, "The states kept from the client, in place of the heroes' default list: graph:state with the graph in hex, commas between.", nil},
	EnvPopup:            {GroupExperiments, "A test bench for the crosshair packet, sent once each time this text changes: <player|all> <message> [+0xOFFSET=value ...].", nil},
	EnvCorrection:       {GroupExperiments, "When a player gets its own body's state: server (only while a movement its game cannot predict moves it; a match's own default), always (every frame; what a server starts in unless --correction or OW174_CORRECTION names another) or off.", []string{"server", "always", "off"}},
	EnvModePicks:        {GroupExperiments, "The mode graph's random picks by table index, INDEX=NUMBER with commas between (an input recording's pick lines): a replayed Control match begins on the recorded place.", nil},
	EnvSeed:             {GroupExperiments, "The seed of the next matches, a number: every random draw of the match is seeded from it, so a recorded match is replayed with the seed its log names. Not set: each match draws its own.", nil},
	EnvLandingHold:      {GroupExperiments, "0: no landing window, the owner frames before a flight's arrival or a held ability's begin go by the plain ack rule (an A/B for a slow link).", []string{"0"}},
	EnvFrameBurst:       {GroupExperiments, "N (2 or more): the owner's body frames wait until N of them are made and go together in one datagram, as over a slow link.", []string{"2", "4"}},
	EnvCommandLead:      {GroupExperiments, "N (0 to 4): the frames the client's newest command is kept past the packet frame. At 1 or more each command waits for its frame's tick, as Overwatch's servers did, so a jittery link moves the body evenly; not set: 0, a command runs when it comes.", []string{"0", "1", "2"}},
	EnvHandover:         {GroupExperiments, "off: a possession's take or release of the controls happens when the component 44 that tells it is sent, not when the client acknowledged it (the default).", []string{"off"}},
	EnvFlightLostGround: {GroupExperiments, "on: a flight to a point on a breakable prop that broke under it (Seismic Slam onto a planter its own blast breaks) stops, and the ability's graph lands the body on what is below; by default it goes on to the point in the air and ends there, as the client's own flight does.", []string{"on"}},
	EnvRewindCap:        {GroupExperiments, "MS or off: the most a hit test (a shot, a projectile, a melee or an ability's sweep) draws the others back for the shooter's view delay; not set: 250, the limit of the client itself. Under a lower one a shooter whose view delay is over it leads by the rest. off: the whole claim, as before.", []string{"150", "200", "250", "off"}},
	EnvShownDelay:       {GroupExperiments, "N (0 to 6): the frames behind the tick a player's body is shown to the others, so a command that comes up to N-1 ticks late keeps their view of it smooth; not set: 2, less OW174_COMMAND_LEAD. 0: the body as it is at the tick (the others see it stop and jump when its commands come unevenly).", []string{"0", "1", "2", "3"}},
	EnvClickCheck:       {GroupExperiments, "off: a shot goes where the client sent it, also where its crosshair never was (silent aim); by default it goes to the nearest place the crosshair passed.", []string{"off"}},
	EnvFog:              {GroupExperiments, "on: a game is not told where an enemy is that its player can neither see nor hear, so a wallhack has nothing to show (fog of war); by default every game is told where everyone is.", on},
	EnvParallelSnapshot: {GroupExperiments, "off: every body snapshot and frame is made on the match's own thread; by default those of different bodies are made on several threads at once, and the games get the same bytes.", []string{"off"}},
	EnvKillCamZlib:      {GroupExperiments, "off: a kill cam's reel is sent as it is written; by default its frames go zlib compressed (about a sixth of the pieces).", []string{"off"}},
	EnvKillCamFresh:     {GroupExperiments, "off: a kill cam's reel begins with the frame that creates its entities; by default a frame before it destroys each of them, so the client's replay world holds none from a kill cam the respawn cut (whose leftovers made the next one's create fail and the game leave).", []string{"off"}},
	EnvKeepCutPull:      {GroupExperiments, "off: a pull toward another entity cut while it still flies (Whole Hog during Chain Hook) stops, as 1.74 does; by default (on since 2026-11-30) it keeps its speed, the older OW1 slingshot, for every held MoveTo flight toward an entity, not only Chain Hook, so the pulled player's game may snap.", []string{"off"}},
	EnvRestart:          {GroupCustomGame, "How a custom game's Restart reloads: not set or leave:MS (the games leave; the new match's handoff follows MS milliseconds after, 1 to 5000), inplace (the match is made again under its id, no load).", []string{"leave:500", "inplace"}},
	EnvWorkshop:         {GroupCustomGame, "The path of a Workshop text export: every match made while it is set runs that rule set and shows it in its custom game settings (a room's imported code wins).", nil},
	EnvWorkshopCapture:  {GroupTraces, `On: every custom game message a client sends (room edits, settings uploads, presets, codes) is written to logs\workshop-capture, raw and decoded.`, []string{"on"}},
	EnvWorkshopFetch:    {GroupCustomGame, `Off: Import Code takes only the codes kept under local\workshop-codes and never asks workshop.codes.`, []string{"off"}},
}

// Settings reads the settings through a lookup that returns "" for a setting that is not set.
type Settings struct{ lookup func(name string) string }

// NewSettings returns Settings over a lookup (nil: nothing is set).
func NewSettings(lookup func(name string) string) *Settings {
	if lookup == nil {
		lookup = func(string) string { return "" }
	}
	return &Settings{lookup}
}

// Text is a setting as the lookup gives it, neither trimmed nor lower-cased ("" when it is not set).
func (s *Settings) Text(name string) string { return s.lookup(name) }

// Get is a setting: what the lookup gives (trimmed, lower case), else the default (lower case too).
func (s *Settings) Get(name, def string) string {
	text := strings.TrimSpace(s.lookup(name))
	if text == "" {
		text = def
	}
	return strings.ToLower(text)
}

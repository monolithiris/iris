// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"strconv"
	"strings"

	"openwatch/internal/game/bodyscript"
	"openwatch/internal/game/correction"
	"openwatch/internal/game/script/expr"
)

// Settings are the switches of the match and of the parts it runs. Nothing here is read from the environment: the
// program builds them, and Body reads the switches the local admin surface sets.
type Settings struct {
	// Body looks up the server's switches (package bodyscript).
	Body *bodyscript.Settings
	// Corrector says which bodies get their own state back (the owner's client compares it with its prediction).
	Corrector *correction.Corrector
	// Health is the body statescript's health (its HUD number); nil: the hero's own pools added up.
	Health *float64
	// Withheld are the (graph, state) the client does not get (OW174_WITHHOLD_STATES, read when a match is made).
	Withheld map[[2]int]bool
	// AssembleSeconds is how long "assemble your team" lasts in the PvP modes, 0 for 30. With a running mode graph it is a
	// fallback: once the graph has begun the assembly, the graph ends it (modeplay.go, assemblyOver).
	AssembleSeconds float64
	// SetupSeconds is how long the match's own setup phase lasts in the PvP modes, 0 for 45.
	SetupSeconds float64
	// StateTrace is OW174_STATE_TRACE=on (read when a match is made): the log gets a line for the kill feed's frames and for
	// the networked states of the map objects, the controller, the mode and the bodies.
	StateTrace bool
	// FrameBits is OW174_FRAME_BITS=on (read when a match is made): the game server logs the bits each of its games
	// sends after its commands, which nothing reads.
	FrameBits bool
	// Rules are the ruleset values a match plays with that differ from its mode's (a custom game): rule key to value. The
	// health packs read them (Spawn Health Packs, 0x2546, set to 0x25BF turns the packs off); nil: the mode's own.
	Rules map[int]expr.Value
	// NoMadeEntities turns the made entities off (package entities): the graphs' creating nodes make none. A hero
	// module's own entities and the health packs keep their own way.
	NoMadeEntities bool
	// NoPlayScript makes the PlayScript action launch nothing: it only follows its plug, as before it was modelled.
	NoPlayScript bool
	// NoTargetSearch makes a TrackTargets state find nothing and send the empty list it sent before.
	NoTargetSearch bool
	// NoAuras turns the auras off: an ApplyAura state is the plain state it was and a strike's package puts none.
	NoAuras bool
	// NoCombatMods turns the combat modifiers off: every strike and heal at its own amount.
	NoCombatMods bool
	// NoComms turns the communication off: a 21608 is not delivered, the bodies' own entity filters are not answered,
	// no voice line is said, no component 65 is sent and the wheel's evaluators are not answered (OW174_NO_COMMS). The
	// node and value changes made beside it stay (they are right with it off): the evaluated message of SendGameMessage,
	// the keyed config vars and map index, the variables whose values have no wire form, the Criteria and VoiceLine nodes'
	// evaluation (with no Speech nothing is said) and the spray state (reached only through a delivered choice).
	NoComms bool
	// NoReplays turns the whole match's recording off (OW174_NO_REPLAYS, replay.go): no file, no gamehost.ReplaySaved.
	NoReplays bool
	// VoiceSeed is the match's seed (seedOf, OW174_SEED): it seeds every draw of the match, the voice lines, the scripts'
	// random stream (the mode graph's: the place a Control round is played on, a Deathmatch spawn), the encounter, the units
	// and the bots' heroes (fillTeam); 0: a seed of the match's own from the system's source, another in every match, which
	// the match logs when it is made.
	VoiceSeed uint64
	// ModePicks pins the mode graph's random picks (STUConfigVarGetFixedRNGInt) by table index (OW174_MODE_PICKS, ParseModePicks): the
	// numbers an input recording's "pick" lines hold, so a replay begins a Control match on the recorded place.
	ModePicks map[int]uint32
	// NoAskedClasses leaves the config vars that ask about the game or an entity null, and the vector literals 0, 0, 0,
	// as before they were computed (expr.Asker).
	NoAskedClasses bool
	// NoSteering leaves the view's controllers out: no turn state steers the yaw, and no view lock or mod limits the yaw
	// or the pitch (package mover's turn.go).
	NoSteering bool
	// WorkshopFile is the Workshop text export the match runs as its custom game rule set and sends in its 20300 GameSetup
	// (OW174_WORKSHOP, read when a match is made; match/workshopload.go). "": none.
	WorkshopFile string
	// NoRewindDash leaves the bodies' rewinds and dashes to their clients: the mover does not walk them.
	NoRewindDash bool
	// NoViewerFrames stops the observers' delta frames once a viewer has its full frame (observers.Observers.Silent): for
	// tests that read the server state, not what the clients are sent.
	NoViewerFrames bool
	// NoAFK disables inactivity warnings and automatic/script AFK boots in tests with synthetic idle players.
	NoAFK bool
}

// ParseModePicks reads OW174_MODE_PICKS: INDEX=NUMBER pairs with commas between (decimal or 0x hex); a pair that does not
// read is left out.
func ParseModePicks(text string) map[int]uint32 {
	picks := map[int]uint32{}
	for _, pair := range strings.Split(text, ",") {
		index, number, ok := strings.Cut(strings.TrimSpace(pair), "=")
		if !ok {
			continue
		}
		i, err1 := strconv.ParseInt(strings.TrimSpace(index), 0, 32)
		n, err2 := strconv.ParseUint(strings.TrimSpace(number), 0, 32)
		if err1 == nil && err2 == nil {
			picks[int(i)&0x3fff] = uint32(n)
		}
	}
	return picks
}

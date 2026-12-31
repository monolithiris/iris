// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"math"
	"openwatch/internal/game/commands"
	"testing"

	"openwatch/internal/game/entities"
	"openwatch/internal/game/guidname"
	"openwatch/internal/game/messages"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/jamcodec"
)

// The tutorial's guide, Tracer, in the whole tutorial (the mode graph 0x13A3 and its steps): 0B55 makes her and blinks her round
// the player (the look step), 0B56 has her blink ahead and wait for the player (the movement step).
const (
	guideVar   = 0x16D4 // the mode entity's variable that holds the guide
	nearVar    = 0x181F // the guide's: a player is within 5 m (0956 on 4AB)
	lineLength = 6.0    // shortcut: every line lasts 6 s (the steps time their moves inside the lines); the real lengths are the voice data's
)

// The 0B40 variables of the player's body: it moved forwards, backwards, left and right (the movement step's first lesson).
var movedVars = []int{0x180A, 0x180B, 0x180C, 0x180D}

// The markers the guide stands at (data/map_markers_174.json, map 0x661): its spawn (tag 0x16D), its blinks of 0B55 (0x1A9, 0x1E5,
// 0x1BF) and of 0B56 (0x20D, 0x20E, 0x20F), and the jump's highlighted area (0x2B5).
var (
	guideSpawn = [3]float64{0, 0, -5.3}
	lookSpots  = [][3]float64{{11.434681, -1, 4.81303}, {0, 0.5, 8.5}, {0, 0, -3}}
	followWays = [][3]float64{{11.459474, -1, 5.404326}, {-3.775873, 0.5, 8.936491}, {-17.649612, 4, 2.621913}}
	jumpArea   = [3]float64{-26, 5, 2.6219}
)

type guideBench struct {
	*bench
	t      *testing.T
	player *Player
}

func newGuideBench(t *testing.T) *guideBench { return newGuideBenchWith(t, nil) }

// newGuideBenchWith is newGuideBench with the deps tuned first (nil: as they are).
func newGuideBenchWith(t *testing.T, tune func(*Deps)) *guideBench {
	t.Helper()
	game, ok := testDeps(t).Maps.Find(guidname.MapTutorial, guidname.ModeTutorial, "Tutorial", false, []int{1, 0})
	if !ok {
		t.Fatal("the data has no tutorial")
	}
	a := newBenchWith(t, game, func(d *Deps) {
		if tune != nil {
			tune(d)
		}
	})
	p := a.join(1, "A", 0)
	a.spawn(p)
	return &guideBench{bench: a, t: t, player: p}
}

// guide is the one guide, nil while there is none.
func (g *guideBench) guide() *entities.Entity {
	g.t.Helper()
	var found *entities.Entity
	if g.m.made != nil {
		for _, e := range g.m.made.Entities() {
			if e.Definition == guidname.EntityTutorialGuide {
				if found != nil {
					g.t.Fatal("two guides")
				}
				found = e
			}
		}
	}
	return found
}

// until plays the match with no key held until done holds, for at most seconds.
func (g *guideBench) until(seconds float64, what string, done func() bool) {
	g.t.Helper()
	for end := g.now + seconds; !done(); {
		if g.now >= end {
			g.t.Fatalf("%s: not within %.0f s (step %d)", what, seconds, g.phase())
		}
		g.lookAtGuide(0.1)
	}
}

// lookAtGuide plays the player for seconds aimed at the guide, as a player who follows her does (tu14, ours: the player's look
// search 0B40 n24 keeps its 15 degree cone, m_coneWidthInDegrees, round his facing, where main's bench found her anywhere).
func (g *guideBench) lookAtGuide(seconds float64) {
	p := g.player
	frame := uint32(200000)
	if p.lastCommand != nil {
		frame = p.lastCommand.Frame
	}
	for i := 0; i < int(seconds/0.016); i++ {
		yaw := 0
		if e := g.guide(); e != nil && p.mover != nil {
			at := p.mover.Position
			yaw = int(math.Round(math.Atan2(e.Position.X-at[0], e.Position.Z-at[2]) * 65536 / (2 * math.Pi)))
		}
		frame++
		p.TakeCommands([]commands.Command{{Frame: frame, Yaw: yaw, Subframe: commands.NoSubframe}})
		g.run(0.016)
	}
}

func (g *guideBench) guideAt(spot [3]float64) bool {
	e := g.guide()
	return e != nil && math.Hypot(math.Hypot(e.Position.X-spot[0], e.Position.Y-spot[1]), e.Position.Z-spot[2]) < 0.01
}

func (g *guideBench) near() bool {
	e := g.guide()
	return e != nil && expr.Truthy(madeVar(g.m, e.ID, nearVar))
}

// standBeside puts the player 1 m beside a spot.
func (g *guideBench) standBeside(spot [3]float64) {
	g.player.mover.Relocate([3]float64{spot[0] + 1, spot[1], spot[2]})
}

// The look step: the guide is made at the marker tagged 0x16D facing the player, as a body every client is sent with its records,
// runs its own graph 0956, says its line 0x5B8, carries the tag 0x1D2 that the player's 0B40 looks for (so the step ends without
// the test setting the player's 0x1790) and blinks to the step's three markers; she stays for the next step.
func TestTheTutorialsGuideAppearsSpeaksAndBlinksRoundThePlayer(t *testing.T) {
	t.Parallel()
	g := newGuideBench(t)
	g.until(40, "the guide is made at its spawn marker", func() bool { return g.guideAt(guideSpawn) })
	e := g.guide()
	if got := expr.ToEntity(g.m.mode.Comp.EntityVar(guideVar, false).Value()); got != e.ID {
		t.Fatalf("the mode's #0x16D4 is %08X, the guide %08X", got, e.ID)
	}
	if team, hasTeam := madeTeam(e); !madeIsBody(e) || !hasTeam || team != 1 || math.Abs(math.Abs(e.Yaw)-math.Pi) > 0.01 {
		t.Fatalf("the guide: body %v, team %v %d, yaw %.2f (want 1 and facing the player, pi)", madeIsBody(e), hasTeam, team, e.Yaw)
	}
	if e.Component().Running(0x956) == nil {
		t.Fatal("the guide does not run its own graph 0956")
	}
	if tags, known := g.m.madeTags(e.ID); !known || !tags[guidname.TagTutorialGuide] {
		t.Fatalf("the guide's tags %v (known %v), want the 0x1D2 its 0956 gives it", tags, known)
	}
	box := g.boxes[g.player]
	recorded := false
	g.until(2, "the player's client gets the guide and its records", func() bool {
		for _, u := range g.m.RemoteMovements(g.player) { // the transport's call
			recorded = recorded || (u.Entity == e.ID && u.Movement != nil)
		}
		return box.shows(e.ID) && recorded
	})
	g.until(20, "the guide says its first line to the player", func() bool { return box.said(e.ID, guidname.VoiceTutorialGuideWaitForMe) })
	for i, spot := range lookSpots {
		g.until(90, "the guide blinks to look spot "+string(rune('1'+i)), func() bool { return g.guideAt(spot) })
	}
	g.until(60, "the look step ends: step 2", func() bool { return g.phase() == 2 })
	if g.guide() == nil {
		t.Fatal("the guide went with the look step")
	}
}

// The movement step: once the player has moved every way the guide blinks ahead three times ("Follow Tracer", "Keep following
// Tracer", "Jump onto the ledge and join Tracer") and waits at each marker until the player is within 5 m of her (her 0x181F,
// which 0B56 waits for), then goes on; once the player reaches the jump's area she says goodbye and goes (0956 on 4BF).
func TestTheTutorialsGuideWaitsAtEachSpotUntilThePlayerJoinsHer(t *testing.T) {
	t.Parallel()
	g := newGuideBench(t)
	g.until(240, "the look step ends: step 2", func() bool { return g.phase() == 2 }) // the test above
	for _, v := range movedVars {
		g.player.bodyScript.Comp.Set(v, true)
	}
	for i, spot := range followWays {
		g.until(60, "the guide blinks to follow spot "+string(rune('1'+i)), func() bool { return g.guideAt(spot) })
		g.play(g.player, 0, 2)
		if g.near() || !g.guideAt(spot) {
			t.Fatalf("spot %d: the guide went on (near %v) before the player came", i+1, g.near())
		}
		g.standBeside(spot) // she sees him (0x181F) and 0B56 goes on at once: 4AC stops her search, she blinks on
	}
	g.play(g.player, 0, 1) // on the ledge beside her
	g.standBeside(jumpArea)
	g.until(30, "the guide goes once the player reached the jump's area", func() bool { return g.guide() == nil })
}

// said reports whether the client was told that the entity says a line of the stimulus.
func (o *testBox) said(speaker uint32, stimulus uint64) bool {
	for _, m := range o.sent {
		if m.id == messages.VoiceLineID && m.value["+0x88"] == stimulus {
			if who, ok := m.value["+0x78"].(jamcodec.Message); ok && who["+0x0"] == speaker {
				return true
			}
		}
	}
	return false
}

// The guide is its hero's body: its graphs read the hero's animation set, so 0x956's wave on 0x41F (node 4, alias 0x2DE, no
// duration of its own) ends at its clip's length rather than holding the pose for ever.
func TestTheTutorialsGuidesWaveEndsAtItsClipsLength(t *testing.T) {
	t.Parallel()
	g := newGuideBench(t)
	g.until(40, "the guide is made", func() bool { return g.guide() != nil })
	if hero := g.guide().Hero; hero != guidname.HeroTracer {
		t.Fatalf("the guide's hero is %X, want the hero whose body it copies", hero)
	}
	wave := func() bool {
		inst := g.guide().Component().Running(0x956)
		return inst != nil && inst.State(inst.Graph.Node(4).State).Active
	}
	g.until(90, "the guide waves", wave)
	g.until(3, "the wave ends", func() bool { return !wave() })
}

// The guide's bar: its 0x956 starts the bar graph 0D24 with ForceNameplateVisible (n42), and the server holds the plate up for
// it as for a training bot that forces its own (plateMade): 0D24's message state on guidname.MessagePlateForced (n67) takes it and holds #2267
// (n68), the remote state the client's copy of the bar shows on.
func TestTheTutorialsGuideHasItsPlateHeldUp(t *testing.T) {
	t.Parallel()
	g := newGuideBench(t)
	g.until(40, "the guide is made", func() bool { return g.guide() != nil })
	g.until(2, "the guide's bar graph holds its plate up", func() bool {
		bar := g.guide().Component().Running(0x0D24)
		return bar != nil && bar.State(bar.Graph.Node(68).State).Active
	})
}

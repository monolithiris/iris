// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package correction

import (
	"testing"

	"openwatch/internal/game/bodyscript"
	"openwatch/internal/game/mover"
	"openwatch/internal/game/world"
)

// player is a correction Player with its body and its server-moved state set by the test.
type player struct {
	mover       *mover.Mover
	serverMoves bool
	movedUntil  int
}

func (p *player) HasBody() bool         { return true }
func (p *player) CreateArrived() bool   { return true }
func (p *player) Mover() *mover.Mover   { return p.mover }
func (p *player) Body() uint32          { return 1 }
func (p *player) LastCommandFrame() int { return 0 }
func (p *player) ServerMoves() bool     { return p.serverMoves }
func (p *player) ServerMovedUntil() int { return p.movedUntil }

// corrector is a Corrector whose switch holds mode.
func corrector(mode string) *Corrector {
	return New(bodyscript.NewSettings(func(name string) string {
		if name == bodyscript.EnvCorrection {
			return mode
		}
		return ""
	}))
}

// TestParseModeNamesTheThreeModes: the empty word is the default server mode, the three words name their modes and any other
// word names none.
func TestParseModeNamesTheThreeModes(t *testing.T) {
	t.Parallel()
	for word, want := range map[string]Mode{"": ModeServer, "server": ModeServer, "always": ModeAlways, "off": ModeOff} {
		if m, ok := ParseMode(word); !ok || m != want {
			t.Errorf("ParseMode(%q) = %q, %v; want %q, true", word, m, ok, want)
		}
	}
	if m, ok := ParseMode("walked"); ok || m != ModeServer {
		t.Errorf("ParseMode(walked) = %q, %v; want the default, false", m, ok)
	}
}

// TestTheOwnerIsCorrectedOnlyWhileTheServerMovesTheBody: in the default mode the owner gets its body's state while a movement
// only the server runs moves it, and until the record of the frame after it went; whatever its hero, a body nothing moves
// the client cannot predict gets none.
func TestTheOwnerIsCorrectedOnlyWhileTheServerMovesTheBody(t *testing.T) {
	t.Parallel()
	c := corrector("")
	p := &player{mover: &mover.Mover{}}
	if c.Correcting(p) {
		t.Fatal("no server-moved state: corrected")
	}
	p.serverMoves = true
	if !c.Correcting(p) {
		t.Fatal("a server-moved state is on: not corrected")
	}
	p.serverMoves, p.movedUntil = false, 50
	p.mover.Corrected, p.mover.HasCorrected = 49, true
	if !c.Correcting(p) {
		t.Fatal("the record of the frame after the server's move has not gone: not corrected")
	}
	p.mover.Corrected = 50
	if c.Correcting(p) {
		t.Fatal("the record of the frame after the server's move went: still corrected")
	}
	p.mover.CorrectedSteering = true
	if !c.Correcting(p) {
		t.Fatal("the last record carried the turn state's flag: not corrected")
	}
}

// Catches: the owner's records replaying a contact with another character, which the client poses a few millimetres from the
// server (LIVE 2026-11-07: 112 corrections of 1-2 mm against moving units). In always mode a state NearBody goes unsent but
// counts as sent (the ack goes on); a server-moved one is still sent.
func TestAStateNextToACharacterIsNotSentInAlwaysMode(t *testing.T) {
	t.Parallel()
	c := corrector("always")
	p := &player{mover: &mover.Mover{}}
	near := mover.Snapshot{Frame: 10, NearBody: true}
	if u := c.record(p, near); u != nil || p.mover.Corrected != 10 || !p.mover.HasCorrected {
		t.Fatalf("a state next to a body: record %v, corrected %d", u, p.mover.Corrected)
	}
	if u := c.record(p, mover.Snapshot{Frame: 11}); u == nil {
		t.Fatal("a state with no body near: not sent")
	}
	p.serverMoves = true
	if u := c.record(p, mover.Snapshot{Frame: 12, NearBody: true}); u == nil {
		t.Fatal("a server-moved state next to a body: not sent")
	}
}

// Catches: a record of a frame the owner's client may have stepped either way (an Attach's hold it may begin a frame early)
// putting back the half that took the other way. It goes unsent, but counts as sent, even for a server-moved body.
func TestAnUnsureStateIsNotSent(t *testing.T) {
	t.Parallel()
	c := corrector("always")
	p := &player{mover: &mover.Mover{}, serverMoves: true}
	if u := c.record(p, mover.Snapshot{Frame: 10, Unsure: true}); u != nil || p.mover.Corrected != 10 || !p.mover.HasCorrected {
		t.Fatalf("an unsure state: record %v, corrected %d", u, p.mover.Corrected)
	}
	if u := c.record(p, mover.Snapshot{Frame: 11}); u == nil {
		t.Fatal("the next state: not sent")
	}
}

func TestTheOwnerGetsThePullReleaseRecordNearACharacter(t *testing.T) {
	t.Parallel()
	for _, mode := range []Mode{ModeServer, ModeAlways} {
		t.Run(string(mode), func(t *testing.T) {
			c := corrector(string(mode))
			p := &player{mover: &mover.Mover{}, serverMoves: true, movedUntil: 11}
			held := mover.Snapshot{Frame: 10, Flags: world.PulledFlag, Pull: &world.PullBlock{Status: mover.PullStopped}}
			if u := c.record(p, held); u == nil || u.Movement.Flags&world.PulledFlag == 0 {
				t.Fatal("the owner received no pulled record")
			}
			p.serverMoves = false
			if u := c.record(p, mover.Snapshot{Frame: 11, Unsure: true}); u != nil {
				t.Fatal("an unsure release record went to the owner")
			}
			if !c.Correcting(p) {
				t.Error("correction stopped before the owner got a release record")
			}
			if u := c.record(p, mover.Snapshot{Frame: 12, NearBody: true}); u == nil || u.Movement.Flags&world.PulledFlag != 0 || u.Movement.Pull != nil {
				t.Fatal("the owner received no release record beside the other character")
			}
			if c.Correcting(p) != (mode == ModeAlways) {
				t.Error("correction kept the release window open after sending the release")
			}
			if mode == ModeAlways {
				if u := c.record(p, mover.Snapshot{Frame: 13, NearBody: true}); u != nil {
					t.Error("the next ordinary contact record went to the owner")
				}
			}
		})
	}
}

// A pull the owner's client predicts (its own ability's flight: Seismic Slam's dive, no server-moved state) that ends beside
// another character keeps the client's own landing in always mode, as any other contact does. Catches: the release record
// of #382's Halt! fix sent at every pull's end beside a body, so a slam that landed touching an enemy was corrected there
// (the owner's "slidy" slam).
func TestAPredictedPullsEndBesideACharacterKeepsTheClientsLanding(t *testing.T) {
	t.Parallel()
	c := corrector("always")
	p := &player{mover: &mover.Mover{}}
	dive := mover.Snapshot{Frame: 10, Flags: world.PulledFlag, Pull: &world.PullBlock{Status: mover.PullStopped}}
	if u := c.record(p, dive); u == nil {
		t.Fatal("the dive's record did not go")
	}
	if u := c.record(p, mover.Snapshot{Frame: 11, NearBody: true}); u != nil {
		t.Fatal("the landing beside a character went to the owner: a predicted pull's end was corrected")
	}
	if corrector("server").Correcting(p) {
		t.Error("server mode kept correcting after a predicted pull")
	}
}

// TestTheCorrectionSwitchSetsTheMode: always corrects a body nothing server-moves, off never corrects even a server-moved
// one, and a word that names no mode runs the default and is reported once.
func TestTheCorrectionSwitchSetsTheMode(t *testing.T) {
	t.Parallel()
	idle := &player{mover: &mover.Mover{}}
	moved := &player{mover: &mover.Mover{}, serverMoves: true}
	if c := corrector("always"); c.Mode() != ModeAlways || !c.Correcting(idle) {
		t.Fatal("always: a body nothing server-moves is not corrected")
	}
	if c := corrector(" OFF "); c.Mode() != ModeOff || c.Correcting(moved) {
		t.Fatal("off: a server-moved body is corrected")
	}
	c := corrector("sometimes")
	warned := 0
	c.Warnf = func(string, ...any) { warned++ }
	if c.Mode() != ModeServer || c.Correcting(idle) || !c.Correcting(moved) || warned != 1 {
		t.Fatalf("an unknown word: mode %q, warned %d times; want the server mode, once", c.Mode(), warned)
	}
}

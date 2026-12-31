// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package eventlog

import (
	"reflect"
	"testing"

	"openwatch/internal/game/guidname"
	"openwatch/internal/game/stu/stuname"
)

// With the log on, each event is one "matrix: " line in the sink; a zero damage or heal writes none, and with the log off
// nothing is written.
func TestTheMatrixLinesAreWrittenOnlyWhenTheLogIsOn(t *testing.T) {
	var got []string
	SetSink(func(l string) { got = append(got, l) })
	defer SetSink(nil)
	was := On
	defer func() { On = was }()

	On = false
	AbilityBegan(35, 0x24, 90, "bare", "charges", 0xA0040024)
	if len(got) != 0 {
		t.Fatalf("off: %v", got)
	}
	On = true
	AbilityBegan(35, 0x24, 90, "bare", "charges", 0xA0040024)
	CooldownStarted(35, 3)
	AbilityEnded(35)
	Damaged(0, "client", 7, "bot", 9)
	Damaged(12.5, "client", 7, "bot", 9)
	VolleyBegan(2)
	Healed(0)
	Healed(4)
	want := []string{"matrix: ability begin button=35 graph=24 node=90 ends=bare cool=charges entity=2684616740", "matrix: cooldown start button=35 seconds=3.000",
		"matrix: ability end button=35", "matrix: damage amount=12.50 from=client by=7 to=bot on=9", "matrix: volley begin count=2", "matrix: heal amount=4.00"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %q\nwant %q", got, want)
	}
}

// A held change names the state that ended and the one that began, with the command frame; a hold that goes on writes nothing.
func TestHeldWritesTheEndAndTheBeginWithTheFrame(t *testing.T) {
	var got []string
	SetSink(func(l string) { got = append(got, l) })
	defer SetSink(nil)
	was := On
	defer func() { On = was }()
	On = true
	Held("", stuname.STUStatescriptStateSuppressMovementPrediction, 19073)
	Held(stuname.STUStatescriptStateSuppressMovementPrediction, "", 19278)
	want := []string{"matrix: held begin class=" + stuname.STUStatescriptStateSuppressMovementPrediction + " frame=19073", "matrix: held end class=" + stuname.STUStatescriptStateSuppressMovementPrediction + " frame=19278"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %q\nwant %q", got, want)
	}
}

// A made entity's pool, death and leave are one line each, with the entity and its definition: the checker matches them to
// the object damage lines (a barrier that took its pools and never died is the sh2 break bug).
func TestMadeEntityLinesNameTheEntityAndItsDefinition(t *testing.T) {
	var got []string
	SetSink(func(l string) { got = append(got, l) })
	defer SetSink(nil)
	was := On
	defer func() { On = was }()
	On = true
	MadePool(12, guidname.EntityBrigitteBarrier, 250)
	MadeDied(12, guidname.EntityBrigitteBarrier)
	MadeGone(12, guidname.EntityBrigitteBarrier, "its state ended")
	want := []string{"matrix: made pool entity=12 def=400000000002284 most=250.00", "matrix: made died entity=12 def=400000000002284",
		`matrix: made gone entity=12 def=400000000002284 why="its state ended"`}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %q\nwant %q", got, want)
	}
}

// A launch on another entity writes one "script on other entity" line; one on the launching entity itself writes a "script
// on own entity" line, so the checker knows the graphs a bot's or a made entity's own graphs launch there (sweep 2026-11-14:
// EMP's 0xB32 n6 starts 0xB1F on the hacked bot, 0x1CF starts 0x1901 on its own body; both were flagged as client-only).
func TestScriptOnOtherNamesTheGraphAndBothEntities(t *testing.T) {
	var got []string
	SetSink(func(l string) { got = append(got, l) })
	defer SetSink(nil)
	was := On
	defer func() { On = was }()
	On = true
	ScriptOnOther(0xE7D, 7, 7)
	ScriptOnOther(0xE7D, 7, 9)
	want := []string{"matrix: script on own entity graph=E7D on=7", "matrix: script on other entity graph=E7D by=7 on=9"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %q\nwant %q", got, want)
	}
}

// The capsule probe's verdict line (sb7): the step that decided, found, the probe point (the beacon) and the place, so a
// Translocator row's refusal reads off the server log.
func TestTheProbeLineCarriesTheStepThatDecided(t *testing.T) {
	var got []string
	SetSink(func(l string) { got = append(got, l) })
	defer SetSink(nil)
	was := On
	defer func() { On = was }()
	On = true
	Probe("end", "downray+sphere", false, [3]float64{50.688, -0.001, 13.686}, [3]float64{50.815, 1.017, 14.316})
	want := "matrix: probe end step=downray+sphere found=false at=50.688,-0.001,13.686 place=50.815,1.017,14.316"
	if len(got) != 1 || got[0] != want {
		t.Fatalf("lines %q, want %q", got, want)
	}
}

// An own record line names the frame of the owner's record: the desync judge runs a held window across the frames with none.
func TestOwnRecordWritesTheFrame(t *testing.T) {
	var got []string
	SetSink(func(l string) { got = append(got, l) })
	defer SetSink(nil)
	was := On
	defer func() { On = was }()
	On = true
	OwnRecord(2489)
	if want := "matrix: own record frame=2489"; len(got) != 1 || got[0] != want {
		t.Fatalf("lines %q, want %q", got, want)
	}
}

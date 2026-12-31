// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"math"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/runtime"
	"os"
	"path/filepath"
	"testing"

	"openwatch/internal/game/bots"
	"openwatch/internal/game/collision"
	"openwatch/internal/game/entities"
	"openwatch/internal/game/gamedata/gamedatatest"
	"openwatch/internal/game/stu/stuname"
)

// teleporterScene is Symmetra alone on the floor library pressing E while looking at the pitch, confirming with the primary
// fire a second later; it answers the scene, her player and the pads made (entrance 0x26F2, exit 0x272D; nil when not made).
func teleporterScene(t *testing.T, library *collision.Library, yaw, pitch int, seconds float64) (*scene, *Player, *entities.Entity, *entities.Entity) {
	t.Helper()
	return teleporterSceneWith(t, library, yaw, pitch, seconds, nil)
}

// teleporterSceneWith is teleporterScene calling picked (when not nil) once her hero is picked, before she drives.
func teleporterSceneWith(t *testing.T, library *collision.Library, yaw, pitch int, seconds float64, picked func(*scene, *Player)) (*scene, *Player, *entities.Entity, *entities.Entity) {
	t.Helper()
	deps := testDeps(t)
	var guid uint64
	for _, h := range deps.Heroes.All() {
		if h.Name == "Symmetra" {
			guid = h.GUID
		}
	}
	game := practice([2]int{1, 0})
	if library == nil {
		library = floorLibrary(t, game)
	}
	s := &scene{t: t, a: newBenchWith(t, game, func(d *Deps) { d.Bots, d.Collision = &bots.Table{}, library }), frames: map[*Player]uint32{}}
	p := s.a.join(1, "A", 0)
	s.order = append(s.order, p)
	s.a.spawn(p)
	s.a.pick(p, guid)
	if picked != nil {
		picked(s, p)
	}
	drive := ackedDrive(s, p)
	drive(1, &input{yaw: yaw, pitch: pitch})
	for i := 0; i < int(seconds/0.016); i++ {
		in := input{yaw: yaw, pitch: pitch}
		if i < 3 {
			in.buttons = zBtnE
		}
		if i >= 63 && i < 66 {
			in.buttons = btnPrimary
		}
		drive(0.016, &in)
	}
	var entrance, exit *entities.Entity
	for _, e := range s.madeAll() {
		switch e.Definition & 0xFFFF {
		case 0x26F2:
			entrance = e
		case 0x272D:
			exit = e
		}
	}
	return s, p, entrance, exit
}

// Catches: the exit pad made where the aim does not reach. Symmetra's 0x1571 makes the exit 0x272D (n3) at
// STUConfigVarGetWorldSpacePosition(#1883, #1626) + 0.05 up: the aim PlacementAim n69's point within its reach #15780 = 30 m (n75), so the exit
// stands within 30 m of her along her view, and the entrance 0x26F2 (n70) at her feet.
func TestSymmetrasTeleporterExitStandsWhereSheAims(t *testing.T) {
	t.Parallel()
	for _, pitch := range []int{-1500, 1500, 3000} {
		_, p, entrance, exit := teleporterScene(t, nil, 0, pitch, 2)
		if exit == nil || entrance == nil {
			t.Fatalf("pitch %d: entrance %v exit %v, want both made", pitch, entrance != nil, exit != nil)
		}
		feet := p.Feet()
		ex := exit.Position
		dx, dz := ex.X-feet[0], ex.Z-feet[2]
		far := math.Hypot(dx, dz)
		en := entrance.Position
		t.Logf("pitch %d: feet %.3f %.3f %.3f entrance %.3f %.3f %.3f exit %.3f %.3f %.3f (%.3f m)", pitch, feet[0], feet[1], feet[2], en.X, en.Y, en.Z, ex.X, ex.Y, ex.Z, far)
		if far > 30.5 || far < 1 {
			t.Errorf("pitch %d: the exit stands %.3f m from her, want within the 30 m reach", pitch, far)
		}
	}
}

// TestLv7RangeProbe is the Practice Range (real collision, SP2_COLDIR) at pitch 0 and eight yaws: where the exit stands.
func TestLv7RangeProbe(t *testing.T) {
	t.Parallel()
	if os.Getenv("LV7_PROBE") == "" {
		t.Skip("LV7_PROBE")
	}
	blob, err := os.ReadFile(filepath.Join(os.Getenv("SP2_COLDIR"), "0688.col"))
	if err != nil {
		t.Skip("no Practice Range collision cache: ", err)
	}
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "0688.col"), blob, 0o644)
	library := libraryBeside(t, dir, false, gamedatatest.Graphs(t))
	for yaw := 0; yaw < 36000; yaw += 4500 {
		_, p, entrance, exit := teleporterScene(t, library, yaw, 0, 2)
		feet := p.Feet()
		if exit == nil || entrance == nil {
			t.Logf("yaw %d: feet %.2f %.2f %.2f entrance %v exit %v", yaw, feet[0], feet[1], feet[2], entrance != nil, exit != nil)
			continue
		}
		ex := exit.Position
		t.Logf("yaw %d: feet %.2f %.2f %.2f exit %.2f %.2f %.2f (%.2f m) ", yaw, feet[0], feet[1], feet[2], ex.X, ex.Y, ex.Z, math.Hypot(ex.X-feet[0], ex.Z-feet[2]))
	}
}

// Catches: a teammate on the entrance not going to the exit when he presses Interact. The entrance 0x26F2's graph 0x157D
// copies the exit (n78: #1624 = STUConfigVarGetPrimaryPossessedEntity(GetPetMaster(self)).id(1624), the pawn of its master, Symmetra's player, is her
// body, where her 0x1571 n3 wrote it), tracks the allies within 1.5 m (n1 TrackTargets, targets #375) and, with the exit set
// (n2), plays 0x15F5 on each of them while they stay (n42, a play state that follows its targets); 0x15F5 n1 waits for the
// logical button 30 (Interact), n19 leads the exit's place by STUConfigVarGetEntitySurfaceVelocityVector(exit) (null before lv9: the place became the
// scalar 0) and n10 plays 0x1647, whose n1 TeleportTo moves the body there. Before lv8 GetPetMaster(self) was the body (its pawn null) and n42 read its targets once.
func TestSymmetrasTeleporterTakesATeammateToTheExit(t *testing.T) {
	t.Parallel()
	s, _, entrance, exit := teleporterScene(t, nil, 0, -1500, 2)
	if exit == nil || entrance == nil {
		t.Fatalf("entrance %v exit %v, want both made", entrance != nil, exit != nil)
	}
	mate := s.a.join(2, "B", 0)
	s.order = append(s.order, mate)
	s.a.spawn(mate)
	for _, h := range testDeps(t).Heroes.All() {
		if h.Name == "Reinhardt" {
			s.a.pick(mate, h.GUID)
		}
	}
	drive := ackedDrive(s, mate)
	drive(0.5, nil)
	en := entrance.Position
	mate.mover.Position = [3]float64{en.X, en.Y, en.Z}
	drive(0.5, nil)
	played := false
	if mate.bodyScript != nil {
		for _, inst := range mate.bodyScript.Comp.Instances() {
			played = played || inst.Graph.Index == 0x15F5
		}
	}
	if !played {
		t.Fatalf("the teammate on the entrance runs no 0x15F5 (the entrance's play state n42)")
	}
	for i := 0; i < 90; i++ {
		in := input{}
		if i < 5 {
			in.buttons = btnInteract
		}
		drive(0.016, &in)
	}
	feet, ex := mate.Feet(), exit.Position
	t.Logf("mate feet %.3f %.3f %.3f, exit %.3f %.3f %.3f, entrance %.3f %.3f %.3f", feet[0], feet[1], feet[2], ex.X, ex.Y, ex.Z, en.X, en.Y, en.Z)
	if d := math.Hypot(feet[0]-ex.X, feet[2]-ex.Z); d > 1.5 {
		t.Fatalf("the teammate who pressed Interact on the entrance stands %.3f m from the exit, want on it", d)
	}
}

// btnInteract is the Interact command bit (logical button 30).
const btnInteract = 0x04

// Catches: Symmetra herself not going through her own entrance, and the entrance's script not knowing the players' bodies.
// 0x157D n1 TrackTargets takes the allies within 1.5 m of the entrance (targets #375) with no exclusion of the maker, so she,
// standing on the entrance 0x1571 n70 made at her feet, runs 0x15F5 like any teammate and lands on the exit when she presses
// Interact; 0x1647 n1 TeleportTo turns the body to its own yaw and pitch (m_worldYawDegrees = STUConfigVarGetEntityYaw(self), m_pitchDegrees =
// STUConfigVarGetEntityPitch(self)), so she keeps her facing. 0x157D n44 watches STUConfigVarGameParticipantsBodyList and
// n43 plays 0x163E on them, n24 sends them the message 0xB7: unanswered in a made entity's world before tp1, they reached nobody.
func TestSymmetraTakesHerOwnTeleporterToTheExit(t *testing.T) {
	t.Parallel()
	s, p, entrance, exit := teleporterScene(t, nil, 0, -1500, 2)
	if exit == nil || entrance == nil {
		t.Fatalf("entrance %v exit %v, want both made", entrance != nil, exit != nil)
	}
	fw, ok := entrance.Component().World.(interface {
		Fact(string, uint32, expr.Config, *runtime.Instance) (expr.Value, bool)
	})
	if !ok {
		t.Fatalf("the entrance's world %T answers no native", entrance.Component().World)
	}
	bodies, known := fw.Fact(stuname.STUConfigVarGameParticipantsBodyList, 0, expr.Config{"$": stuname.STUConfigVarGameParticipantsBodyList}, nil)
	if list, _ := bodies.(expr.Array); !known || len(list) != 1 || expr.ToEntity(list[0]) != p.body {
		t.Errorf("the entrance's "+stuname.STUConfigVarGameParticipantsBodyList+" = %v (%v), want [Symmetra's body %08X]", bodies, known, p.body)
	}
	drive := ackedDrive(s, p)
	en := entrance.Position
	p.mover.Position = [3]float64{en.X, en.Y, en.Z}
	drive(0.5, &input{yaw: 0, pitch: -1500})
	yaw := p.yawNow()
	for i := 0; i < 90; i++ {
		in := input{yaw: 0, pitch: -1500}
		if i < 5 {
			in.buttons = btnInteract
		}
		drive(0.016, &in)
	}
	feet, ex := p.Feet(), exit.Position
	t.Logf("Symmetra feet %.3f %.3f %.3f yaw %d -> %d, exit %.3f %.3f %.3f", feet[0], feet[1], feet[2], yaw, p.yawNow(), ex.X, ex.Y, ex.Z)
	if d := math.Hypot(feet[0]-ex.X, feet[2]-ex.Z); d > 1.5 {
		t.Fatalf("Symmetra who pressed Interact on her entrance stands %.3f m from the exit, want on it", d)
	}
	if p.yawNow() != yaw {
		t.Errorf("Symmetra's yaw %d -> %d through the teleporter, want kept (0x1647 n1 turns to her own yaw)", yaw, p.yawNow())
	}
}

// Catches: a turret the entrance takes while it still flies put back where its flight ends. Thrown from a few metres behind
// the entrance, the turret passes within 1.5 m of it in the air (0x157D n1), 0x15F5 n23 (#7614e, set by the turret's 0x157F
// st14) plays 0x1647 and the TeleportTo puts it at the exit; the flight goes on to its stop past the entrance. The flight
// took the entity's moved mark at its first look (combat.displaced), so the stop (projectileEntities.Stuck) no longer saw it
// and moved the turret back to the stick: it stood on the floor past the entrance (live 20261114-124126-zz_sym_turret_tp).
func TestSymmetrasTurretTakenInFlightStaysAtTheExit(t *testing.T) {
	t.Parallel()
	for _, back := range []float64{2, 4} {
		a, p, other, exit := placedTeleporter(t)
		p.mover.Position[2] -= back
		pad := madeOf(a, symEntrance)[0].Position
		yaw, pitch := symAimAt(a, p, [3]float64{pad.X, pad.Y, pad.Z})
		aimed(a, p, aim{0x08, yaw, pitch}, other, aim{})
		for i := 0; i < 180; i++ {
			aimed(a, p, aim{0, yaw, pitch}, other, aim{})
		}
		turrets := madeOf(a, symTurret)
		if len(turrets) != 1 {
			t.Fatalf("%.0f m back: %d turrets, want one thrown", back, len(turrets))
		}
		at := turrets[0].Position
		if d := symFlat([3]float64{at.X, 0, at.Z}, exit); d > 0.5 || math.Abs(at.Y-pad.Y) > 0.05 {
			t.Errorf("thrown from %.0f m behind the entrance %v, the turret stands at %+v, %.2f m from the exit %v: want on the floor by it", back, pad, at, d, exit)
		}
	}
}

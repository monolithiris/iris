// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"math"
	"testing"

	"openwatch/internal/game/archives"
	"openwatch/internal/game/collision"
	"openwatch/internal/game/commands"
	"openwatch/internal/game/entities"
	"openwatch/internal/game/guidname"
	"openwatch/internal/game/mapobjs"
	"openwatch/internal/game/nav"
	"openwatch/internal/game/script/driver"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/nodes"
	"openwatch/internal/game/world"
)

const (
	uprisingNextObjective uint64 = 0x0240000000000712 // what a finished objective tells 0xD47
	uprisingPayloadTag    uint64 = 0x0D60000000000340 // the tag 0xD79 finds its target by, from the payload's definition
)

// startPayloadDefence plays the opening to its first objective and moves 0xD47 on to the payload defence (0xD4A).
func startPayloadDefence(t *testing.T) *bench {
	t.Helper()
	a, _ := payloadDefenceWithPlayer(t)
	return a
}

func payloadDefenceWithPlayer(t *testing.T, selected ...uint64) (*bench, *Player) {
	t.Helper()
	a, p := uprisingBench(t, true)
	for waited := 0.0; waited < 140 && a.m.stage() < 2; waited += 0.5 {
		if len(selected) == 0 {
			a.pickLineup()
		} else if p.selectOpen && !p.picked.IsSet() && !p.hasBody && a.m.mode.Comp.Running(archives.MovieGraph) == nil {
			pickOnScreen(a, p, selected[0])
		}
		a.run(0.5)
	}
	a.m.mode.Comp.SendMessage(uprisingNextObjective, nil, 0)
	a.run(1)
	a.m.mode.Comp.SendMessage(uprisingNextObjective, nil, 0)
	a.run(1)
	if a.m.mode.Comp.Running(0xD4A) == nil {
		t.Fatal("0xD4A is not running")
	}
	return a, p
}

// Isolate the throw in the actual King's Row escort stage. The payload moves
// under the mission graph and Torbjörn throws the kit with his ability button.
func TestUprisingTorbjornsTurretRidesTheMovingPayload(t *testing.T) {
	a, p := payloadDefenceWithPlayer(t, guidname.HeroTorbjorn)
	if !p.hasBody || p.hero.GUID != guidname.HeroTorbjorn {
		t.Fatal("the original Story line-up did not make Torbjörn")
	}
	finishPayloadDefence(t, a, p)
	ids := a.m.objects.Tagged(uprisingPayloadTag)
	if len(ids) != 1 {
		t.Fatalf("objects with the payload's tag: %x", ids)
	}
	payload := a.m.objects.Runner(ids[0])
	at, _, _ := payload.Pose()
	p.mover.Relocate([3]float64{at[0] + 2, at[1], at[2]})
	stationary := payload.Distance()
	for i := 0; i < 600 && payload.Distance() <= stationary+0.2; i++ {
		p.TakeCommands([]commands.Command{{Frame: uint32(a.tick + 1), Subframe: commands.NoSubframe}})
		a.step()
	}
	if payload.Distance() <= stationary+0.2 {
		t.Fatal("the escort did not move with Torbjörn beside it")
	}
	at, tangent, _ := payload.Pose()
	// Find the deck in the original collidable payload, where a vertical
	// throw will land. Start Torbjörn just above it and ahead of its motion.
	world := a.m.raysWorld()
	origin := [3]float64{at[0] + 0.5*float64(tangent[0]), at[1] + 7, at[2] + 0.5*float64(tangent[2])}
	gap, face, hit := world.RayHit(origin, [3]float64{0, -1, 0}, 8, collision.Shots, nil)
	if !hit || face.Object != ids[0] {
		t.Fatalf("ray over the original payload hit %X at %v, want %X", face.Object, origin, ids[0])
	}
	origin[1] -= gap - 2
	p.mover.Relocate(origin)
	start := payload.Distance()
	var turret *entities.Entity
	var local expr.Vec3
	var landedAt float32
	for i := range 180 {
		buttons := 0
		if i == 3 {
			buttons = btnShift
		}
		p.TakeCommands([]commands.Command{{Frame: uint32(a.tick + 1), Buttons: buttons, Pitch: 16384, Subframe: commands.NoSubframe}})
		a.step()
		if turret == nil && a.m.made != nil {
			for entity := range a.m.made.Each() {
				if entity.Definition&0xFFFF == 0x28B7 {
					turret = entity
					parent, offset, _, rides := a.m.made.ParentOf(turret.ID)
					if !rides || parent != ids[0] {
						t.Fatalf("turret at %v rides %X instead of the payload", turret.Position, parent)
					}
					local, landedAt = offset, payload.Distance()
					break
				}
			}
		}
	}
	if turret == nil {
		t.Fatalf("no turret landed, payload moved %.2f m and Torbjörn is at %v", payload.Distance()-start, p.feet())
	}
	if rolled := landedAt - start; rolled <= 0.05 {
		t.Fatalf("the payload moved only %.2f m during the throw", rolled)
	}
	if rolled := payload.Distance() - landedAt; rolled < 0.75 {
		t.Fatalf("the payload moved only %.2f m after the throw", rolled)
	}
	frame, ok := a.m.objectFrame(ids[0])
	if !ok {
		t.Fatal("payload lost its carrier frame")
	}
	now := frame.ToLocal(turret.Position)
	if drift := math.Hypot(math.Hypot(now.X-local.X, now.Y-local.Y), now.Z-local.Z); drift > 0.02 {
		t.Fatalf("turret drifted %.3f m in the moving payload's frame", drift)
	}
}

// Catches: the payload defence (0xD4A) with no waves: most of its launches of 0xD1C name a ring (m_radius 35..70 m around a tagged
// point), which the point finder only served from registered spawn locations, so the search failed for ever and only the fixed
// spawners made anyone. A wave's unit now lands on the walkable set.
func TestUprisingPayloadDefenceLandsItsRingWaves(t *testing.T) {
	a := startPayloadDefence(t)
	const ringUnit uint64 = 0x1842 // hero 0x178, the wave 0xD4A names at n12's launch
	for waited := 0.0; waited < 30; waited += 1 {
		a.run(1)
		grid := a.m.navigation()
		if grid == nil {
			continue // it loads off the tick
		}
		for e := range a.m.madeSet().Each() {
			if e.Definition&0xFFFFFF != ringUnit || e.Mover() == nil {
				continue
			}
			at := e.Mover().Position
			if _, ok := grid.Nearest([3]float32{float32(at[0]), float32(at[1]), float32(at[2])}); !ok {
				t.Fatalf("a wave's unit stands off the walkable set at %v (%v voxels)", at, nav.VoxelOf([3]float32{float32(at[0]), float32(at[1]), float32(at[2])}))
			}
			return
		}
	}
	t.Fatal("no unit of a ring wave in 30 s of the payload defence")
}

// Catches: Slicers standing idle for the whole defence (the payload's tag 0x340 lives on its definition, a placement's own tags hid
// it, and a map object was no valid entity to a made unit), then walking into the payload (a move's TowardTarget taken for its
// destination): the data sends them to 4-10 m of it (0xD79 n6), where they stop and burn it.
func TestUprisingSlicersGoForThePayloadAndStopAtTheirRange(t *testing.T) {
	a := startPayloadDefence(t)
	payload := a.m.objects.Tagged(uprisingPayloadTag)
	if len(payload) != 1 {
		t.Fatalf("objects with the payload's tag: %x", payload)
	}
	at, _, _ := (madeHost{a.m}).Place(payload[0])
	centre := [3]float64{at.X, at.Y, at.Z}
	for waited := 0; waited < 70; waited++ {
		a.run(1)
		for e := range a.m.madeSet().Each() {
			if e.Definition&0xFFFFFF != 0x1842 || e.Mover() == nil {
				continue
			}
			if d := flat(e.Mover().Position, centre); d >= 4 && d <= 10 {
				if in, _ := a.m.made.MovementIntent(e.ID); !in.Move {
					return
				}
			} else if d < 4 {
				t.Fatalf("a Slicer stands %.1f m from the payload, inside its 4 m", d)
			}
		}
	}
	t.Fatal("no Slicer stopped within 4-10 m of the payload in 70 s")
}

// Catches (L10, Detonators hurt the payload only some of the time): the Detonator's blast 0x0DA4 n54 starts n48, a TrackTargets
// of 4 m round it for the tag 0x2A0 the payload is placed with (line of sight required), whose n49 takes #8569 (n70: the AI
// tuning value 0x1962, default 2000) off each target. The search took the payload as the box round the shapes its wait clip
// poses, 4.5 m and more over the cart, so the Detonator blew up at 3 m from it and found nothing. The client's candidate is the
// model's bounding sphere where the object stands (searchWorld.objectFacts, objectSphere). The Detonator is made here as the
// defence's waves make it (the mode entity its maker, team 1): the test spawns, it does not move, heal or kill anyone. Asserts the
// payload loses at least #8569 when the Detonator dies by it, and its viewer is sent the new health (component 51).
func TestUprisingDetonatorReachesAndDamagesThePayload(t *testing.T) {
	a, p := payloadDefenceWithPlayer(t)
	ids := a.m.objects.Tagged(uprisingPayloadTag)
	if len(ids) != 1 {
		t.Fatalf("objects with the payload's tag: %x", ids)
	}
	payload := a.m.objects.Runner(ids[0])
	subject, known := payload.CombatSubject()
	if !known || subject.Vitals.Total() <= 0 {
		t.Fatal("the payload has no health")
	}
	at, _, _ := payload.Pose()
	spawn, ok := a.m.groundUnder([3]float64{at[0] - 8, at[1], at[2]})
	if !ok {
		t.Fatal("no ground by the payload")
	}
	id, made := a.m.madeSet().MakeEntity(nodes.Making{Definition: 0x040000000000187E,
		Maker: GameModeEntity, HasTeam: true, Team: 1, Position: expr.Vec3{X: spawn[0], Y: spawn[1], Z: spawn[2]}})
	if !made {
		t.Fatal("could not make the original Detonator")
	}
	pawn := a.m.made.Get(id)
	before := subject.Vitals.Total()
	box := a.boxes[p]
	sent := len(box.entities)
	var blast float64
	for range 36 * 30 {
		a.step()
		if script := pawn.Script(); blast == 0 && script != nil {
			if inst := script.Comp.Running(0xDA4); inst != nil {
				blast = expr.Float(inst.Context(nil).Var(expr.InstanceScope, 8569))
			}
		}
		if pawn.Died() && subject.Vitals.Total() < before {
			break
		}
	}
	after := subject.Vitals.Total()
	if !pawn.Died() || blast <= 0 || before-after < blast {
		t.Fatalf("Detonator at %v, died=%v, #8569 %.0f; payload at %v, health %.0f -> %.0f", pawn.Position, pawn.Died(), blast,
			at, before, after)
	}
	health, _ := payload.HealthComponent()
	want, err := world.Update(0, world.Components{health})
	if err != nil {
		t.Fatal(err)
	}
	wantBytes, _ := want.Bytes()
	for _, update := range box.entities[sent:] {
		if update.Entity != payload.Entity() || update.Op != world.OpUpdate || update.Build == nil {
			continue
		}
		record, err := update.Build(0)
		if err != nil {
			t.Fatal(err)
		}
		if got, _ := record.Bytes(); string(got) == string(wantBytes) {
			return
		}
	}
	t.Fatalf("the payload fell %.0f -> %.0f and its viewer was sent no component 51 holding it", before, after)
}

func TestUprisingDefenceTimerStartsEscort(t *testing.T) {
	a, p := payloadDefenceWithPlayer(t)
	ids := a.m.objects.Tagged(uprisingPayloadTag)
	if len(ids) != 1 {
		t.Fatalf("objects with the payload's tag: %x", ids)
	}
	payload := a.m.objects.Runner(ids[0])
	finishPayloadDefence(t, a, p)
	at, _, _ := payload.Pose()
	start := payload.Distance()
	at[0] += 2
	p.mover.Relocate(at)
	for range 1200 {
		p.TakeCommands([]commands.Command{{Frame: uint32(a.tick + 1), Subframe: commands.NoSubframe}})
		a.step()
		if payload.Distance() > start+0.2 {
			checkUprisingEscortBastion(t, a, p, payload)
			return
		}
	}
	inst := payload.Comp.Running(0xD57)
	if inst == nil {
		t.Fatal("the payload lost its original escort graph")
	}
	ctx := inst.Context(nil)
	for _, id := range []int{2272, 3033, 9464, 6451, 6815, 573} {
		t.Logf("D57 variable %d = %v", id, ctx.Var(expr.InstanceScope, id))
	}
	t.Fatalf("payload at %v stayed at distance %.3f with player at %v", at, payload.Distance(), p.feet())
}

func finishPayloadDefence(t *testing.T, a *bench, p *Player) {
	t.Helper()
	a.m.combat.SetInvincible(p.body, nil, true)
	for i := 0; i < 245 && uprisingPhase(a) == 2; i++ {
		for _, e := range a.m.madeSet().Entities() {
			if e.Body && !e.Died() && a.m.madeTeam(e) == 1 {
				a.m.scriptHealth(e.ID, -10000)
			}
		}
		a.run(1)
	}
	if got := uprisingPhase(a); got != 3 {
		t.Fatalf("defence timer expired with phase %d still active", got)
	}
}

// checkUprisingEscortBastion waits for the escort's Bastion (controller 0x1AA1, the only one that plays its behaviour 0x0EA0)
// and checks its own behaviour, the owner's L13: it takes its Tank configuration (0xEA3 n1 fills the pawn's #342, 0xEA0 n1's
// subgraph presses button 37 while #1216 != 6, 0x23B's ability sets #1216 4, 0x12F's Wait n100 sets it 6 1.5 s later) and then
// drives (0xEA0 n16 / n26 AIMoveDesire), with no condition on a target. ASSISTED: the player is kept beside the cart and every
// other living unit of team 1 is killed each second so the cart comes on; the Bastion's pawn is spared (an earlier form of this
// helper killed it too, and the Bastion sat at #1216 0 and never drove).
func checkUprisingEscortBastion(t *testing.T, a *bench, p *Player, payload *mapobjs.Runner) {
	t.Helper()
	const escortBastion = 0x0400000000001AA1
	const maxEscortTime = 140
	const tank = 6 // #1216, the Bastion's configuration: 0x12F n100 (Configuration: Tank)
	var pawn *entities.Entity
	var tankAt expr.Vec3
	tankFor, driven := 0, 0.0
	for range maxEscortTime + 30 {
		at, tangent, _ := payload.Pose()
		at[0] += 2 * float64(tangent[2])
		at[2] -= 2 * float64(tangent[0])
		p.mover.Relocate(at)
		spared := map[uint32]bool{}
		for _, e := range a.m.made.Entities() {
			if e.Definition == escortBastion && e.Pawn != 0 {
				spared[e.Pawn] = true
				if pawn == nil {
					pawn = a.m.made.Get(e.Pawn)
				}
			}
		}
		for _, e := range a.m.made.Entities() {
			if e.Body && !e.Died() && !spared[e.ID] && a.m.madeTeam(e) == 1 {
				a.m.scriptHealth(e.ID, -10000)
			}
		}
		a.run(1)
		if pawn == nil {
			continue
		}
		if pawn.Died() {
			t.Fatal("the escort's Bastion died")
		}
		configuration := 0.0
		if v := pawn.Script().Comp.EntityVar(1216, false); v != nil && v.Value() != nil {
			configuration = expr.Float(v.Value())
		}
		switch {
		case configuration != tank && tankFor == 0:
			continue
		case configuration != tank:
			t.Fatalf("the escort's Bastion left its Tank configuration (#1216 %v) after %d s", configuration, tankFor)
		case tankFor == 0:
			tankAt = pawn.Position
		}
		tankFor++
		driven = math.Max(driven, math.Hypot(float64(pawn.Position.X-tankAt.X), float64(pawn.Position.Z-tankAt.Z)))
		if driven >= 10 {
			return
		}
	}
	switch {
	case pawn == nil:
		t.Fatalf("the escort's 1AA1 Bastion never spawned, cart distance %.2f", payload.Distance())
	case tankFor == 0:
		t.Fatal("the escort's Bastion never took its Tank configuration (#1216 6)")
	}
	t.Fatalf("the escort's Bastion drove %.1f m in %d s in its Tank configuration", driven, tankFor)
}

// A Detonator walking to the payload with no target faces the way it walks at its default facing's chase rate (DATA: its AI
// 0x0DA4 n19, STUStatescriptStateDefaultAIFacing m_chaseRate 20, m_faceDesiredVelocity true; driver/ai_facing.go). Asserts
// its controller files that record, that its head never turns faster than 20 rad/s, and that it turns faster than the 1 rad/s
// of its orientation record (0x0ECF n4), at which alone it turned before the facing was read.
func TestUprisingDetonatorFacesItsWalkAtItsChaseRate(t *testing.T) {
	a := startPayloadDefence(t)
	ids := a.m.objects.Tagged(uprisingPayloadTag)
	if len(ids) != 1 {
		t.Fatalf("objects with the payload's tag: %x", ids)
	}
	at, _, _ := a.m.objects.Runner(ids[0]).Pose()
	spawn, ok := a.m.groundUnder([3]float64{at[0] - 20, at[1], at[2]})
	if !ok {
		t.Fatal("no ground by the payload")
	}
	id, made := a.m.madeSet().MakeEntity(nodes.Making{Definition: 0x040000000000187E,
		Maker: GameModeEntity, HasTeam: true, Team: 1, Position: expr.Vec3{X: spawn[0], Y: spawn[1], Z: spawn[2]}})
	if !made {
		t.Fatal("could not make the original Detonator")
	}
	filed, fastest, edges := false, 0.0, false
	for range 10 * 60 {
		h := a.m.madeHeads[id]
		last := 0.0
		if h != nil {
			last = h.yaw
		}
		a.step()
		if rate, faces := a.m.made.WalkFacingRate(id); faces && rate == 20 {
			filed = true
		}
		// its controller's 0xD80 n2 / 0xD8D n3 edge mutator as the fill reads it (update SLOW: 0.2 s)
		if a.m.made.MoveMutators(id).Edges == (driver.EdgeAvoidance{On: true, Lookahead: 2, Width: 2, Weight: 1, Period: 0.2, Moved: 1}) {
			edges = true
		}
		if h = a.m.madeHeads[id]; h != nil && filed && h.walkTick == a.m.tick {
			fastest = max(fastest, math.Abs(math.Remainder(h.yaw-last, 2*math.Pi))/world.TickSeconds)
		}
		if a.m.made.Get(id) == nil || a.m.made.Get(id).Died() {
			break
		}
	}
	if !filed {
		t.Fatal("the Detonator's controller never filed its 0x0DA4 n19 default facing (20, true)")
	}
	if !edges {
		t.Errorf("the Detonator's edge mutator never read as 0xD80 n2's (2, 2, 1, 0.2 s, 1): %+v", a.m.made.MoveMutators(id).Edges)
	}
	if fastest > 20+1e-6 || fastest <= 1 {
		t.Fatalf("walking with no target its head turned at most %.2f rad/s, want above its orientation's 1 and at most 20", fastest)
	}
}

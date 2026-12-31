// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"encoding/json"
	"fmt"
	"math"
	"sync"
	"testing"

	"openwatch/internal/game/animset"
	"openwatch/internal/game/combat"
	"openwatch/internal/game/commands"
	"openwatch/internal/game/guidname"
	"openwatch/internal/game/models"
	"openwatch/internal/game/props"
	"openwatch/internal/game/script/nodes"
	"openwatch/internal/game/script/runtime"
)

// idleFidgetAlias is the alias graph 0x2C5 n51 plays: every standing hero's idle fidget, on a random 6-12 s Wait (n49).
const idleFidgetAlias = guidname.AnimIdleFidget

// critY is the middle height of the critical volume, false for none.
func critY(volumes []props.HitVolume, critical uint64) (float64, bool) {
	for _, v := range volumes {
		if v.Region == critical {
			return float64(v.A[1]+v.B[1]) / 2, true
		}
	}
	return 0, false
}

// heroBody is the hero's own body definition.
func heroBody(deps *Deps, hero uint64) uint64 {
	for _, g := range deps.Graphs.BodyGUIDs() {
		if b := deps.Graphs.Bodies()[g]; b.Hero == hero && !b.NPC && b.Model != 0 {
			return g
		}
	}
	return 0
}

// Catches: a delta clip read as a whole pose. The idle fidget of a hero's set (Brigitte's 0x52D0, header word 0x104) holds offsets;
// as a pose it had the hips at the floor and the crit at 0.49 m for its 4 s. Every hero's stays within half a metre of its stance
// from the first frame to the last.
func TestEveryHerosIdleFidgetLeavesItsCritWhereItStands(t *testing.T) {
	t.Parallel()
	deps := testDeps(t)
	critical := deps.Names.CriticalRegion()
	checked := 0
	for _, h := range deps.Spawnable.All() {
		body := heroBody(deps, h.GUID)
		set := deps.Models.ModelBlendSet(body)
		model := deps.Graphs.Bodies()[body].Model
		stance, _ := deps.Models.BaseClip(set, 0)
		stand, known := critY(deps.Models.LayeredHitVolumes(model, models.LayersAt(stance, 0, 0, 0)), critical)
		fidget, plays := deps.Models.ClipAt(set, idleFidgetAlias, 0, nil)
		if !known || !plays {
			continue
		}
		if !deps.Models.IsDelta(fidget) {
			t.Errorf("%s: fidget %X is not a delta clip", h.Name, fidget)
		}
		for s := 0.0; s < 4; s += 0.5 {
			y, _ := critY(deps.Models.LayeredHitVolumes(model, models.LayersAt(stance, 0, fidget, s)), critical)
			if y < stand-0.5 || y > stand+0.5 {
				t.Errorf("%s: %X at %.1f s puts the crit at %.2f, stands at %.2f", h.Name, fidget, s, y, stand)
			}
		}
		checked++
	}
	if checked < 15 {
		t.Fatalf("only %d heroes checked", checked)
	}
}

// Catches: a whole pose that moves, as Brigitte's getting up (0x4ED9): a body rising from the floor keeps the first frame's height
// for as long as the state holds, where the client draws it rising.
func TestAClipThatGetsABodyUpRaisesItsCritThroughTheClip(t *testing.T) {
	t.Parallel()
	deps := testDeps(t)
	critical := deps.Names.CriticalRegion()
	model := deps.Graphs.Bodies()[heroBody(deps, heroGUID(t, deps, "Brigitte"))].Model
	first, _ := critY(deps.Models.LayeredHitVolumes(model, models.LayersAt(0x4ED9, 0, 0, 0)), critical)
	last, _ := critY(deps.Models.LayeredHitVolumes(model, models.LayersAt(0x4ED9, 1.57, 0, 0)), critical)
	if first > 0.6 || last < 1.3 {
		t.Errorf("crit %.2f at the clip's start and %.2f at its end, want low then standing", first, last)
	}
}

// Catches, on the live case (iv1: crit at 0.49 at a chest shot, server miss): Brigitte's fidget forced on, her pose has the fidget as
// a delta over her stance, its time runs, and a level chest shot from ahead meets her and a head-high one is critical.
func TestAFidgetingBodyIsHitWhereItStands(t *testing.T) {
	t.Parallel()
	deps := testDeps(t)
	sizes := [2]int{1, 1}
	s := newSceneTuned(t, sizes, func(d *Deps) { d.Collision = floorLibrary(t, practice(sizes)) },
		sceneHero{"Alpha", heroGUID(t, deps, "Soldier: 76"), 0}, sceneHero{"Bravo", heroGUID(t, deps, "Brigitte"), 1})
	foe := s.order[1]
	s.drive(1, actor{foe, steady(input{})})
	head := func(volumes []combat.Volume) float64 {
		for _, v := range volumes {
			if v.Head {
				return (v.A[1] + v.B[1]) / 2
			}
		}
		t.Fatal("no critical volume")
		return 0
	}
	stands := head(arena{s.a.m}.BodyVolumes(foe.body, foe.ownBodyGUID()))
	var fidget *runtime.State
	for _, inst := range foe.bodyScript.Comp.Instances() {
		if inst.Graph.Index != 0x2C5 {
			continue
		}
		for _, st := range inst.States() {
			if st.Node.Pos == 51 {
				fidget = st
			}
		}
	}
	if fidget == nil {
		t.Fatal("no fidget state 0x2C5 n51 on Brigitte")
	}
	if !fidget.Active {
		fidget.Begin(0)
	}
	if alias, _, _, _ := nodes.PlayingAnim(foe.bodyScript.Comp); alias != idleFidgetAlias {
		t.Fatalf("playing %X, want the fidget", alias)
	}
	if pose := s.a.m.entityPose(foe.body); pose.delta == props.ClipGUID(0x52D0) || pose.alias == idleFidgetAlias {
		t.Fatalf("pose %+v, the fidget reaches no hit shape", pose)
	}
	s.drive(0.5, actor{foe, steady(input{})})
	volumes := arena{s.a.m}.BodyVolumes(foe.body, foe.ownBodyGUID())
	crit := head(volumes)
	if math.Abs(crit-stands) > 0.2 {
		t.Fatalf("crit at %.2f during the fidget, stands at %.2f", crit, stands)
	}
	tg := combat.Target{Feet: foe.mover.Position, Yaw: float64(foe.mover.Yaw) * 2 * math.Pi / 65536, Volumes: volumes}
	for _, shot := range []struct {
		what string
		up   float64
		head bool
	}{{"chest", 1.1, false}, {"head", crit, true}} {
		o, d := shotAt(tg, 0, shot.up, 1)
		if _, gotHead, ok := tg.Trace(o, d, 30); !ok || gotHead != shot.head {
			t.Errorf("%s: met %v head %v, want met, head %v", shot.what, ok, gotHead, shot.head)
		}
	}
}

// clientStrafingSigma are the mid heights over the feet of the 17 hit capsules the client tested on a strafing Sigma (dll hitprobe
// hitshape, run 20261208-150721, 15:07:43.613: each capsule's ends through its bone's pose); its hit points lay on them within 5 mm.
var clientStrafingSigma = []float64{1.704, 1.973, 1.967, 1.747, 1.594, 2.092, 1.943, 1.753, 1.744, 2.125, 2.224, 1.832, 1.314, 0.714, 1.310, 0.758, 1.479}

// Catches: a moving body without the layer its tree plays over the move clip. Sigma's set plays 0x7099 at 0.6 over 0x70DB while he
// moves as while he stands; without it every capsule stood 11 to 19 cm under the client's, his head 15 cm, so shots at his head
// as drawn passed over the server's.
func TestAStrafingSigmaIsHitWhereItsClientPosesIt(t *testing.T) {
	t.Parallel()
	deps := testDeps(t)
	sizes := [2]int{1, 1}
	s := newSceneTuned(t, sizes, nil, sceneHero{"Alpha", heroGUID(t, deps, "Soldier: 76"), 0}, sceneHero{"Bravo", heroGUID(t, deps, "Sigma"), 1})
	foe := s.order[1]
	s.drive(0.5, actor{foe, steady(input{side: 127})})
	volumes := arena{s.a.m}.BodyVolumes(foe.body, foe.ownBodyGUID())
	if len(volumes) != len(clientStrafingSigma) {
		t.Fatalf("%d volumes, the client tests %d", len(volumes), len(clientStrafingSigma))
	}
	for i, v := range volumes {
		if d := (v.A[1]+v.B[1])/2 - clientStrafingSigma[i]; math.Abs(d) > 0.05 {
			t.Errorf("capsule %d: mid %.3f over the feet, the client's %.3f (%+.3f)", i, (v.A[1]+v.B[1])/2, clientStrafingSigma[i], d)
		}
	}
}

// posedShape is a hit capsule's middle: metres over the feet and from the body's axis, the same whichever way the body faces.
type posedShape struct{ up, out float64 }

// checkPosedShapes drives a hero with an input and sets the middles of the capsules a shot meets against the client's, in their order.
func checkPosedShapes(t *testing.T, hero string, in input, client []posedShape) {
	t.Helper()
	s := newSceneTuned(t, [2]int{1, 1}, nil, sceneHero{"Alpha", heroGUID(t, testDeps(t), "Soldier: 76"), 0}, sceneHero{"Bravo", heroGUID(t, testDeps(t), hero), 1})
	shooter, foe := s.order[0], s.order[1]
	s.drive(0.5, actor{foe, steady(input{})})
	s.drive(0.3, actor{foe, steady(in)})
	target, ok := s.a.m.combat.BodyAt(shooter, foe.body, float64(s.a.m.tick-1))
	if !ok || len(target.Volumes) != len(client) {
		t.Fatalf("%d volumes, the client tests %d", len(target.Volumes), len(client))
	}
	for i, v := range target.Volumes {
		up, out := (v.A[1]+v.B[1])/2, math.Hypot(v.A[0]+v.B[0], v.A[2]+v.B[2])/2
		if gap := math.Hypot(up-client[i].up, out-client[i].out); gap > 0.02 {
			t.Errorf("capsule %d: %.3f up and %.3f out, the client's %.3f and %.3f (%.3f off)", i, up, out, client[i].up, client[i].out, gap)
		}
	}
}

// Catches: a crouched body hit in its standing volumes let down by the eye's fall (up to 85 cm off the client's, the head 12 to 20 cm low),
// and Sigma posed with one of the three layers his crouch plays (52 cm off). The numbers are the capsules the client tested (dll hitprobe
// hitshape, runs 20261223-230009 and 20261223-231011).
func TestACrouchedBodyIsHitWhereItsClientPosesIt(t *testing.T) {
	t.Parallel()
	for hero, client := range map[string][]posedShape{
		"Sigma": {{1.352, 0.037}, {1.621, 0.269}, {1.608, 0.432}, {1.376, 0.595}, {1.223, 0.632}, {1.740, 0.388}, {1.587, 0.418}, {1.377, 0.571}, {1.344, 0.770},
			{1.770, 0.380}, {1.872, 0.078}, {1.480, 0.040}, {0.974, 0.203}, {0.527, 0.261}, {1.015, 0.292}, {0.570, 0.297}, {1.126, 0.066}},
		"Reaper": {{1.122, 0.075}, {0.894, 0.621}, {0.877, 0.453}, {0.926, 0.282}, {0.895, 0.591}, {0.876, 0.397}, {0.917, 0.231}, {0.733, 0.041}, {0.110, 0.256},
			{0.291, 0.265}, {0.367, 0.610}, {0.536, 0.335}, {0.551, 0.097}},
		"Widowmaker": {{0.835, 0.172}, {0.417, 0.655}, {0.820, 0.051}, {0.613, 0.092}, {0.713, 0.234}, {0.136, 0.249}, {0.392, 0.226}, {0.599, 0.293}, {0.710, 0.265},
			{0.667, 0.408}, {1.123, 0.086}, {0.700, 0.170}, {0.838, 0.181}},
	} {
		t.Run(hero, func(t *testing.T) {
			t.Parallel()
			checkPosedShapes(t, hero, input{buttons: 0x80, held: true}, client)
		})
	}
}

// maskless is the graph data as decoder 125 made it: the partition blends without their bone masks.
type maskless struct {
	models.Source
	sets sync.Map
}

func (s *maskless) BlendSet(guid uint64) *animset.Set {
	if kept, ok := s.sets.Load(guid); ok {
		return kept.(*animset.Set)
	}
	set := s.Source.BlendSet(guid)
	if set != nil {
		raw, err := json.Marshal(set) // a copy: the other tests share the set
		if err != nil {
			panic(err)
		}
		set = new(animset.Set)
		if err := json.Unmarshal(raw, set); err != nil {
			panic(err)
		}
		for _, tree := range set.Items {
			dropMasks(tree)
		}
	}
	kept, _ := s.sets.LoadOrStore(guid, set)
	return kept.(*animset.Set)
}

func dropMasks(t *animset.Tree) {
	if t == nil {
		return
	}
	for _, n := range t.Nodes {
		if n.Branch != nil {
			n.Branch.Partition = nil
		}
		dropMasks(n.Tree)
	}
}

// crouchedHead is how high the crit of a body of the hero is in its hit volumes after it crouched in place, and in its sunk volumes.
func crouchedHead(t *testing.T, s *scene, p *Player, body uint32, guid uint64) (posed, sunk float64) {
	t.Helper()
	data, ok := s.a.m.deps.Movers.Find(guid, nil)
	if !ok {
		t.Fatalf("no mover for %X", guid)
	}
	drop := data.Eye - data.EyeCrouched
	posed, ok1 := critOf(arena{s.a.m}.CrouchedVolumes(body, guid, drop))
	sunk, ok2 := critOf(arena{s.a.m}.sunkVolumes(guid, drop))
	if !ok1 || !ok2 {
		t.Fatalf("%s has no crit crouched", p.name)
	}
	return posed, sunk
}

// Catches: a crouched body posed whole in its standing clip on graph data of decoder 125 (a data pack without the install): the data has the
// crouch's partition node but no bone mask, so a crouched Reaper's head stayed at 1.60 m, as high as he stands.
func TestACrouchWithoutItsBoneMaskSinks(t *testing.T) {
	t.Parallel()
	for _, hero := range []string{"Reaper", "Cassidy"} {
		s := newSceneTuned(t, [2]int{1, 1}, func(d *Deps) { d.Models = models.New(&maskless{Source: d.Graphs}) },
			sceneHero{"Alpha", heroGUID(t, testDeps(t), hero), 0}, sceneHero{"Bravo", guidname.HeroReinhardt, 1})
		p := s.order[0]
		s.drive(0.5, actor{p, steady(input{})})
		stands, ok := critOf(arena{s.a.m}.BodyVolumes(p.body, p.bodyGUID()))
		s.drive(0.5, actor{p, steady(input{buttons: commands.Crouch, held: true})})
		if !ok || !p.Crouched() {
			t.Fatalf("%s stands with a crit %v, crouches %v", hero, ok, p.Crouched())
		}
		if !s.a.m.entityPose(p.body).under.Unmasked() {
			t.Fatalf("%s's crouch has its bone mask: the test tests nothing", hero)
		}
		if posed, sunk := crouchedHead(t, s, p, p.body, p.bodyGUID()); posed != sunk || stands-posed < 0.2 {
			t.Errorf("%s's head is at %.3f m crouched, %.3f standing, want the sunk volumes' %.3f", hero, posed, stands, sunk)
		}
	}
}

// Catches: a crouched body whose graphs play a whole clip over the crouch (Soldier's melee) hit in that clip, which stands.
func TestACrouchUnderAWholeClipSinks(t *testing.T) {
	t.Parallel()
	s := newSceneTuned(t, [2]int{1, 1}, nil, sceneHero{"Alpha", heroGUID(t, testDeps(t), "Soldier: 76"), 0}, sceneHero{"Bravo", guidname.HeroReinhardt, 1})
	p := s.order[0]
	s.drive(0.5, actor{p, steady(input{buttons: commands.Crouch, held: true})})
	over := 0
	for i := range 60 {
		buttons := commands.Crouch
		if i < 3 {
			buttons |= btnMelee
		}
		s.drive(0.016, actor{p, steady(input{buttons: buttons, held: true})})
		if pose := s.a.m.entityPose(p.body); pose.base || pose.clip == 0 {
			continue
		}
		over++
		if posed, sunk := crouchedHead(t, s, p, p.body, p.bodyGUID()); posed != sunk {
			t.Fatalf("tick %d: his head is at %.3f m, want the sunk volumes' %.3f", i, posed, sunk)
		}
	}
	if over == 0 {
		t.Fatal("no whole clip played over the crouch: the test tests nothing")
	}
}

// Catches: Echo as Sigma posed without the layers his crouch plays until her copy first moves: her head was 27 cm over a crouched Sigma's.
func TestEchosCopyCrouchesAsTheHeroBeforeItMoves(t *testing.T) {
	t.Parallel()
	const crouch = commands.Crouch
	x := dkNew(t, "Echo", "Sigma")
	if _, err := x.a.m.FillUltimate(x.me, 1); err != nil {
		t.Fatal(err)
	}
	x.idle(0.2)
	yaw, pitch := x.aim(x.foe)
	x.play(0.05, input{buttons: btnUltimate, yaw: yaw, pitch: pitch})
	x.play(1.6, input{yaw: yaw, pitch: pitch})
	d := x.me.driven()
	if d == nil {
		t.Fatal("Echo drives no copy of Sigma")
	}
	if _, known := x.a.m.standingFor(d.pet.ID); known {
		t.Fatal("the copy had an input: the test tests nothing")
	}
	x.drive(0.5, actor{x.me, steady(input{yaw: yaw, pitch: pitch, buttons: crouch, held: true})}, actor{x.foe, steady(input{buttons: crouch, held: true})})
	copied, _ := crouchedHead(t, x.scene, x.me, d.pet.ID, d.definition)
	own, _ := crouchedHead(t, x.scene, x.foe, x.foe.body, x.foe.bodyGUID())
	if math.Abs(copied-own) > 0.05 {
		t.Errorf("the crouched copy's head is at %.3f m, Sigma's at %.3f", copied, own)
	}
}

// clickScene is a Cassidy 30 m out of her spawn with a Reinhardt standing 10 m ahead of her, not turning, after a second of the
// Cassidy's warm-up input (strafing by side). It returns the scene, the two players and the yaw and pitch at Reinhardt's chest.
func clickScene(t *testing.T, side int) (*scene, *Player, *Player, int, int) {
	t.Helper()
	s := newSceneTuned(t, [2]int{1, 1}, nil, sceneHero{"Cassidy", guidname.HeroCassidy, 0}, sceneHero{"Reinhardt", guidname.HeroReinhardt, 1})
	so, foe := s.order[0], s.order[1]
	s.placeFrom(so, so, [3]float64{0, 0, 30})
	s.placeFrom(foe, so, [3]float64{float64(side) * -0.045, 0, 10}) // a strafing Cassidy passes it at the second's end
	yaw := hk20Yaw(so, foe)
	s.drive(1, actor{so, steady(input{yaw: yaw, side: side})}, actor{foe, steady(input{})})
	eye := s.a.m.combat.EyeOf(so)
	dx, dz := foe.mover.Position[0]-eye[0], foe.mover.Position[2]-eye[2]
	down := math.Atan2(eye[1]-(foe.mover.Position[1]+1.2), math.Hypot(dx, dz))
	return s, so, foe, hk20Yaw(so, foe), int(math.Round(down * 65536 / (2 * math.Pi)))
}

// fireClick fires one shot whose frame aims at frameYaw and whose click, at sub-frame sub, at clickYaw; it returns what Reinhardt lost.
func fireClick(s *scene, so, foe *Player, side, frameYaw, clickYaw, pitch, sub int) float64 {
	before := healthOf(s, foe)
	fire := input{yaw: frameYaw, pitch: pitch, side: side, buttons: btnPrimary, click: true, subframe: sub, clickYaw: clickYaw, clickPitch: pitch}
	s.drive(0.3, actor{so, steady(fire)}, actor{foe, steady(input{})})
	return before - healthOf(s, foe)
}

// Catches: a click's shot aimed by its frame's aim, not the aim at the click. Players' clicks carry their own aim (live: 26022 of
// one player's commands in match 81F3); no autotest ever sent one, so nothing held the shot to it. The crosshair turns past Reinhardt
// and the click comes on him, the frame's aim 8 degrees off: a hit. It turns onto him and the click came before: a miss. A click on him
// from a crosshair that stood 8 degrees off is silent aim, and misses (#769).
func TestAClickShotFliesAlongTheClicksAim(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name string
		off  [3]int // the frame before, the frame, the click: units off Reinhardt's chest
		hits bool
	}{{"the click on him", [3]int{-1500, 1500, 0}, true}, {"the frame on him", [3]int{1500, 0, 1500}, false},
		{"the click on him, the crosshair never", [3]int{1500, 1500, 0}, false}} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			s, so, foe, yaw, pitch := clickScene(t, 0)
			s.drive(0.016, actor{so, steady(input{yaw: yaw + c.off[0], pitch: pitch})}, actor{foe, steady(input{})})
			lost := fireClick(s, so, foe, 0, yaw+c.off[1], yaw+c.off[2], pitch, 128)
			if (lost > 0) != c.hits {
				t.Errorf("Reinhardt lost %.0f, want a hit %v", lost, c.hits)
			}
		})
	}
}

// Catches: a click's shot leaving from where the body stands after its frame's step, not where it stood at the click (shotEye:
// the client blends the body's states around the click's time). A strafing Cassidy (about 9 cm a tick) aims along a line
// that grazes Reinhardt from her eye before the step and passes him from her eye after it: a click at the frame's start (sub-frame 0,
// a whole tick's lead) hits, one at its end (255, no lead) misses.
func TestAClickShotLeavesFromWhereTheBodyStoodAtTheClick(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		sub  int
		hits bool
	}{{0, true}, {255, false}} {
		t.Run(fmt.Sprintf("sub-frame %d", c.sub), func(t *testing.T) {
			t.Parallel()
			const side = 127
			s, so, foe, yaw, pitch := clickScene(t, side)
			before := so.mover.Position
			s.drive(0.016, actor{so, steady(input{yaw: yaw, side: side})}, actor{foe, steady(input{})})
			at := so.mover.Position // where the shot's command starts from; its step moves the body on as the last one did
			after := [3]float64{2*at[0] - before[0], 2*at[1] - before[1], 2*at[2] - before[2]}
			height := s.a.m.combat.EyeOf(so)[1] - at[1]
			// the body as the shot's view meets it: the next command's frame less the sub-frame's lead (no view delay here)
			view := float64(s.frames[so]+1) - commands.Command{Subframe: c.sub, HasClick: true}.ClickLead(16000)/0.016
			tg, ok := s.a.m.combat.BodyAt(so, foe.body, view)
			if !ok {
				t.Fatal("no kept body for Reinhardt")
			}
			meets := func(feet [3]float64, y int) bool {
				_, _, ok := tg.Trace(combat.Vec{feet[0], feet[1] + height, feet[2]}, combat.Aim(y, pitch), 30)
				return ok
			}
			var band []int // the aims that meet him from the eye before the step and pass him from the eye after it
			for y := yaw - 3000; y <= yaw+3000; y++ {
				if meets(at, y) && !meets(after, y) {
					band = append(band, y)
				}
			}
			if len(band) < 20 {
				t.Fatalf("%d aims graze him from before the step only (the body moved %.3f m)", len(band), math.Hypot(after[0]-at[0], after[2]-at[2]))
			}
			aim := band[len(band)/2]
			lost := fireClick(s, so, foe, side, aim, aim, pitch, c.sub)
			if (lost > 0) != c.hits {
				t.Errorf("Reinhardt lost %.0f, want a hit %v", lost, c.hits)
			}
		})
	}
}

// Catches: a click's shot leaving from the height the eyes have after its frame's step, not the height at the click (shotEye: the
// client's setter 0xB405A0 takes the eye height of the state it sampled at the click). A crouching Cassidy aims along a line that
// meets Reinhardt's crown from her eye before the step and passes it from her eye after it, or the other way round.
func TestAClickShotLeavesFromTheHeightTheEyesHadAtTheClick(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		sub  int
		hits bool
	}{{0, false}, {255, true}} {
		t.Run(fmt.Sprintf("sub-frame %d", c.sub), func(t *testing.T) {
			t.Parallel()
			s, so, foe, yaw, _ := clickScene(t, 0)
			crouch := input{yaw: yaw, buttons: commands.Crouch, held: true}
			s.drive(0.048, actor{so, steady(crouch)}, actor{foe, steady(input{})}) // the spring is on its way down
			feet, at := so.mover.Position, so.mover.EyeHeight()
			before := so.EyeKept(1, 1, 0)
			after := 2*at - before // about: the crouch goes on
			if before-at < 0.02 {
				t.Fatalf("the eyes went from %.3f to %.3f m: the crouch does not move them", before, at)
			}
			view := float64(s.frames[so]+1) - commands.Command{Subframe: c.sub, HasClick: true}.ClickLead(16000)/0.016
			tg, ok := s.a.m.combat.BodyAt(so, foe.body, view)
			if !ok {
				t.Fatal("no kept body for Reinhardt")
			}
			meets := func(height float64, pitch int) bool {
				_, _, ok := tg.Trace(combat.Vec{feet[0], feet[1] + height, feet[2]}, combat.Aim(yaw, pitch), 30)
				return ok
			}
			var band []int // the aims that pass over him from the eye before the step and meet him from the eye after it
			for pitch := -2000; pitch <= 2000; pitch++ {
				if !meets(at, pitch) && meets(after, pitch) {
					band = append(band, pitch)
				}
			}
			if len(band) < 5 {
				t.Fatalf("%d aims meet him from after the step only (the eyes sank %.3f m)", len(band), at-after)
			}
			aim := band[len(band)/2]
			health := healthOf(s, foe)
			fire := crouch
			fire.buttons |= btnPrimary
			fire.pitch, fire.click, fire.subframe, fire.clickYaw, fire.clickPitch = aim, true, c.sub, yaw, aim
			s.drive(0.016, actor{so, steady(fire)}, actor{foe, steady(input{})})
			if lost := health - healthOf(s, foe); (lost > 0) != c.hits {
				t.Errorf("Reinhardt lost %.0f, want a hit %v", lost, c.hits)
			}
		})
	}
}

// Catches: a held-fire shot tested against the bodies at any other time than its command's view, the one the client computes for it
// (frame less view delay). A strafing Reinhardt (about 9 cm a tick) and a still Cassidy: an aim that meets him at the view hits,
// one that meets him only 1 or 2 ticks before it misses.
func TestAHeldShotMeetsTheBodyOnlyAtItsView(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		before int // the aim meets him this many ticks before the view, and at no later view
		delay  int // the shot's view delay, ms
		hits   bool
	}{{0, 160, true}, {1, 160, false}, {2, 160, false}, {0, 48, true}, {2, 48, false}} {
		t.Run(fmt.Sprintf("%d ticks before at %d ms", c.before, c.delay), func(t *testing.T) {
			t.Parallel()
			const side = 127
			delay := c.delay
			s := newSceneTuned(t, [2]int{1, 1}, nil, sceneHero{"Cassidy", guidname.HeroCassidy, 0}, sceneHero{"Reinhardt", guidname.HeroReinhardt, 1})
			so, foe := s.order[0], s.order[1]
			s.placeFrom(so, so, [3]float64{0, 0, 30})
			s.placeFrom(foe, so, [3]float64{-1, 0, 10})
			yaw := hk20Yaw(so, foe)
			s.drive(1, actor{so, steady(input{yaw: yaw})}, actor{foe, steady(input{side: side})})
			eye := s.a.m.combat.EyeOf(so)
			dx, dz := foe.mover.Position[0]-eye[0], foe.mover.Position[2]-eye[2]
			pitch := int(math.Round(math.Atan2(eye[1]-(foe.mover.Position[1]+1.2), math.Hypot(dx, dz)) * 65536 / (2 * math.Pi)))
			view := float64(s.frames[so]+1) - float64(delay)/16 // the shot's command: the next frame, no sub-frame
			meets := func(ticks, y int) bool {
				tg, ok := s.a.m.combat.BodyAt(so, foe.body, view-float64(ticks))
				if !ok {
					t.Fatalf("no kept body for Reinhardt %d ticks before the view", ticks)
				}
				_, _, ok = tg.Trace(eye, combat.Aim(y, pitch), 40)
				return ok
			}
			var band []int
			for y := yaw - 4000; y <= yaw+4000; y++ {
				if !meets(c.before, y) {
					continue
				}
				later := false
				for k := range c.before { // every later view, the shot's own first
					if meets(k, y) {
						later = true
						break
					}
				}
				if !later {
					band = append(band, y)
				}
			}
			if len(band) < 10 {
				t.Fatalf("%d aims meet him only %d ticks before the view", len(band), c.before)
			}
			aim := band[len(band)/2]
			before := healthOf(s, foe)
			s.drive(0.3, actor{so, steady(input{yaw: aim, pitch: pitch, buttons: btnPrimary, delay: delay})}, actor{foe, steady(input{side: side})})
			if lost := before - healthOf(s, foe); (lost > 0) != c.hits {
				t.Errorf("Reinhardt lost %.0f, want a hit %v (%d aims in the band)", lost, c.hits, len(band))
			}
		})
	}
}

// Catches: a crouched body posed standing, and a crouch-walking one posed as one that crouches still, whose clip has no stride: the client
// takes the moving crouch whenever the body counts as moving, at the crouch's 3 m/s too.
func TestACrouchedBodyIsPosedInItsCrouch(t *testing.T) {
	t.Parallel()
	const btnCrouch = 0x80
	s := newSceneTuned(t, [2]int{1, 1}, nil, sceneHero{"Alpha", heroGUID(t, testDeps(t), "Soldier: 76"), 0}, sceneHero{"Bravo", guidname.HeroReinhardt, 1})
	p := s.order[0]
	clips := map[string]uint64{}
	for _, c := range []struct {
		name     string
		in       input
		category uint64
		strides  bool
	}{
		{"stands", input{}, guidname.AnimCategoryStill, false},
		{"crouches", input{buttons: btnCrouch, held: true}, guidname.AnimCategoryCrouchStill, false},
		{"walks", input{forward: 127}, 0x05, true},
		{"crouch-walks", input{forward: 127, buttons: btnCrouch, held: true}, guidname.AnimCategoryCrouchMoving, true},
	} {
		s.drive(1.2, actor{p, steady(c.in)})
		pose := s.a.m.entityPose(p.body)
		if got, want := pose.in(animset.StanceParam), float64(c.category&0xFFFFFFFF); got != want {
			t.Errorf("a body that %s has category %#x, want %#x", c.name, int(got), int(want))
		}
		if pose.strided != c.strides {
			t.Errorf("a body that %s is posed at its stride: %v, want %v", c.name, pose.strided, c.strides)
		}
		clips[c.name] = pose.clip
	}
	if clips["crouches"] == clips["stands"] {
		t.Errorf("a crouched body is posed in the standing clip %#x", clips["stands"])
	}
}

// Catches: a crouched body of the heroes whose crouch trees blend by bone (Reaper, Cassidy and others) posed whole in its standing clip: the
// client puts the crouch clip on the hips and legs (animset.Partition), so the head comes down with them, near the eye's own fall.
func TestEveryHerosHeadComesDownInItsCrouch(t *testing.T) {
	t.Parallel()
	deps := testDeps(t)
	critical := deps.Names.CriticalRegion()
	blended := 0
	for _, h := range deps.Spawnable.All() {
		body := heroBody(deps, h.GUID)
		set, model := deps.Models.ModelBlendSet(body), deps.Graphs.Bodies()[body].Model
		data, known := deps.Movers.Find(body, nil)
		if !known || data.Eye <= data.EyeCrouched {
			continue
		}
		head := func(motion animset.Motion) (float64, bool, bool) {
			in := animset.MoveInputs(animset.AimInputs(0), motion)
			clip, plays := deps.Models.BaseClipAt(set, 0, in)
			layers := models.LayersAt(clip, 0, 0, 0).WithAims(set, deps.Models.BaseLayerAims(set, 0, in))
			layers.Under = deps.Models.BaseUnder(set, 0, in, 0)
			y, hit := critY(deps.Models.LayeredHitVolumes(model, layers), critical)
			return y, plays && hit, layers.Under.Clip != 0
		}
		walk := animset.Motion{Velocity: [3]float64{0, 0, 3}, Throttles: [2]int{127, 0}, InputThrottles: [2]int{127, 0}}
		for _, c := range []struct {
			name           string
			motion         animset.Motion
			stands, crouch uint64
		}{
			{"still", animset.Motion{}, guidname.AnimCategoryStill, guidname.AnimCategoryCrouchStill},
			{"walking", walk, 0x05, guidname.AnimCategoryCrouchMoving},
		} {
			up, down := c.motion, c.motion
			up.Category, down.Category = c.stands&0xFFFFFFFF, c.crouch&0xFFFFFFFF
			stands, ok1, _ := head(up)
			crouched, ok2, under := head(down)
			if !ok1 || !ok2 || !under {
				continue
			}
			blended++
			if fall, eye := stands-crouched, data.Eye-data.EyeCrouched; fall < eye/2 || fall > eye*1.3 {
				t.Errorf("%s %s: the head comes down %.3f m (%.3f to %.3f), the eye %.3f", h.Name, c.name, fall, stands, crouched, eye)
			}
		}
	}
	if blended < 20 {
		t.Errorf("%d crouches blend by bone, want 20", blended)
	}
}

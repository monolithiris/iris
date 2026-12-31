// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"math"
	"slices"
	"testing"

	"openwatch/internal/game/archives"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/world"
)

// The common hero-select screen carries the preview theme in entity variable
// 34707 (288B n291). Check it before a pawn exists and then read the body create.
func TestUprisingStorySelectionSendsEachAuthoredTheme(t *testing.T) {
	for _, row := range []struct {
		name        string
		hero, theme uint64
	}{
		{"Tracer", 0x02E0000000000003, 0x0A50000000001B66},
		{"Mercy", 0x02E0000000000004, 0x0A50000000001B7B},
		{"Torbjörn", 0x02E0000000000006, 0x0A50000000001BAD},
		{"Reinhardt", 0x02E0000000000007, 0x0A50000000001B87},
	} {
		t.Run(row.name, func(t *testing.T) {
			a := newUprisingBench(t)
			p, q := a.join(1, "A", 0), a.join(2, "B", 0)
			view := viewOf(t, a, p)
			ackP, ackQ := newClientCopies(t, a, p, nil), newClientCopies(t, a, q, nil)
			a.onTick = func() { ackP.apply(); ackQ.apply() }
			a.spawn(p)
			a.spawn(q)
			for waited := 0.0; waited < 125 && (a.m.stage() != 1 || a.m.mode.Comp.Running(archives.MovieGraph) != nil); waited += 0.5 {
				a.run(0.5)
			}
			if a.m.stage() != 1 || p.hasBody || p.controller == nil || p.controller.Comp.Running(0x288B) == nil {
				t.Fatal("original Uprising selection did not open")
			}
			pickOnScreen(a, p, row.hero)
			a.run(0.25)
			if p.hasBody || a.m.stage() != 1 {
				t.Fatal("preview check left the selection stage")
			}
			if got := view.Var(p.entity, 0, 34707); got != (expr.Asset{GUID: row.theme}) {
				t.Errorf("selection theme = %#v, want %X", got, row.theme)
			}
			// The native ForCodeSynced consumer checks the held-pick flag
			// (7A7B) and selected hero (1CBB) before it reads 8016.
			if !view.State(p.entity, 0x288B, 120) {
				t.Error("the viewer never received the selection code-value state")
			}
			if got := view.Var(p.entity, 0, 2114); !expr.Truthy(got) {
				t.Errorf("the viewer has no held selection flag: %#v", got)
			}
			if got := view.Var(p.entity, 0, 13161); got != (expr.Asset{GUID: row.hero}) {
				t.Errorf("the viewer's selected hero is %#v, want %X", got, row.hero)
			}
			for waited := 0.0; waited < 10 && !p.hasBody; waited += 0.25 {
				a.pickLineup()
				a.run(0.25)
			}
			if !p.hasBody || p.hero.GUID != row.hero {
				t.Fatal("the picked Story hero did not spawn")
			}
			for _, u := range a.boxes[p].entities {
				if u.Op == world.OpCreate && u.Entity == p.body {
					if theme, golden, ok := createSkin(t, u.Build); !ok || theme != uint32(row.theme) || golden {
						t.Errorf("gameplay body theme %X, golden %v, present %v; want %X", theme, golden, ok, uint32(row.theme))
					}
					return
				}
			}
			t.Fatal("player's client did not receive its gameplay body")
		})
	}
}

func TestUprisingStartCountdownPublishesEverySecond(t *testing.T) {
	a := newUprisingBench(t)
	p := a.join(1, "A", 0)
	view := viewOf(t, a, p)
	a.onTick = newClientCopies(t, a, p, nil).apply
	a.spawn(p)
	for waited := 0.0; waited < 125 && (a.m.stage() != 1 || a.m.mode.Comp.Running(archives.MovieGraph) != nil); waited += 0.5 {
		a.run(0.5)
	}
	if a.m.stage() != 1 || a.m.mode.Comp.Running(archives.MovieGraph) != nil {
		t.Fatal("the original selection did not open")
	}
	pickOnScreen(a, p, 0x02E0000000000007)
	var shown []int
	for end := a.now + 8; a.now < end && a.m.stage() == 1; {
		a.step()
		seconds := int(math.Ceil(expr.Float(view.Var(GameModeEntity, 0, countdownVar))))
		if len(shown) == 0 && seconds != 7 {
			continue // wait for the authored start countdown to begin
		}
		if seconds > 0 && (len(shown) == 0 || shown[len(shown)-1] != seconds) {
			shown = append(shown, seconds)
		}
	}
	if !slices.Equal(shown, []int{7, 6, 5, 4, 3, 2, 1}) {
		t.Errorf("start countdown shows %v, want each authored second from 7 to 1", shown)
	}
	if a.m.stage() != 2 {
		t.Fatal("the authored countdown did not advance to play")
	}
}

func TestUprisingReplicatesHackProgression(t *testing.T) {
	runUprisingStoryRoute(t, true)
}

// The probe watches the same mode and object updates a viewer acknowledges.
// The original controller switches terminals as players complete each hack.
func uprisingHackView(t *testing.T, a *bench, p *Player) func(int, uint32) {
	t.Helper()
	view := viewOf(t, a, p)
	a.onTick = newClientCopies(t, a, p, nil).apply
	last := uint32(0)
	return func(completed int, target uint32) {
		if last != 0 {
			if got := view.Var(last, 0, 1926); !expr.Truthy(got) {
				t.Errorf("terminal %X completion did not reach viewer: %#v", last, got)
			}
		}
		last = target
		if target == 0 {
			if inst := view.Instance(GameModeEntity, 0xD48); inst != 0 {
				t.Errorf("viewer retained the hacks after deployment: instance %d", inst)
			}
			return
		}
		if got := view.Var(GameModeEntity, 0, 7595); got != (expr.Entity{ID: target}) {
			t.Errorf("hack %d viewer active target = %#v, want %X", completed+1, got, target)
		}
		if got := view.Var(GameModeEntity, 0xD48, 8940); expr.Int(got) != completed {
			t.Errorf("hack %d viewer completed count = %#v, want %d", completed+1, got, completed)
		}
		if !view.State(target, 0xD56, 13) {
			t.Errorf("hack %d viewer lacks the terminal cosmetic state", completed+1)
		}
		t.Logf("viewer hack %d uses %X", completed+1, target)
	}
}

func TestUprisingReplicatesItsFirstHackObjective(t *testing.T) {
	a := newUprisingBench(t)
	p := a.join(1, "A", 0)
	view := viewOf(t, a, p)
	ack := newClientCopies(t, a, p, nil)
	positions := map[uint32][3]float64{}
	a.onTick = func() {
		ack.apply()
		if a.m.stage() == 2 {
			for _, update := range a.m.RemoteMovements(p) {
				if update.Movement != nil {
					positions[update.Entity] = update.Movement.Position
				}
			}
		}
	}
	a.spawn(p)
	for waited := 0.0; waited < 140 && a.m.stage() < 2; waited += 0.5 {
		a.pickLineup()
		a.run(0.5)
	}
	a.run(2)
	inst := a.m.mode.Comp.Running(0xD48)
	if a.m.stage() != 2 || inst == nil {
		t.Fatal("original Uprising terminal objective did not start")
	}
	const firstTerminalTag = 0x0D600000000003D1
	var first uint32
	for _, tag := range []uint64{firstTerminalTag, 0x0D6000000000036D, 0x0D6000000000036E} {
		for _, o := range a.m.deps.Objects.Markers(archives.UprisingMap, archives.UprisingMode) {
			if !slices.Contains(o.Tags, tag) {
				continue
			}
			server := a.m.componentOf(o.Entity())
			got := view.Entity(o.Entity())
			if at, ok := positions[o.Entity()]; !ok || at != o.Position {
				t.Errorf("terminal %X movement anchor = %v (sent %v), want %v", o.Entity(), at, ok, o.Position)
			}
			if tag != firstTerminalTag {
				if view.Instance(o.Entity(), 0xD56) != 0 {
					t.Errorf("later terminal %X already displays the original hack graph", o.Entity())
				}
				continue
			}
			first = o.Entity()
			if server == nil || server.Running(0xD56) == nil {
				t.Fatal("first terminal lacks the original hack graph")
			}
			if got == nil || !got.Created || got.Placeable != uint32(o.Placeable) {
				t.Fatalf("first terminal create mismatch: %+v", got)
			}
			if !view.State(o.Entity(), 0xD56, 13) {
				t.Error("first terminal's cosmetic state never reached the viewer")
			}
			if got := view.Var(o.Entity(), 0xD56, 10248); got != (expr.Asset{GUID: 0x0400000000001B29}) {
				t.Errorf("first terminal's authored capture markings definition = %#v", got)
			}
			if got := view.Var(o.Entity(), 0xD56, 9471); got != (expr.Asset{GUID: 0x0DE00000000058F2}) {
				t.Errorf("first terminal instruction = %#v", got)
			}
		}
	}
	if first == 0 {
		t.Fatal("missing original first terminal")
	}
	q := a.m.objects.Runner(first).Rotation
	wantFacing := expr.Vec3{
		X: expr.F32(2 * (q[0]*q[2] + q[3]*q[1])),
		Y: expr.F32(2 * (q[1]*q[2] - q[3]*q[0])),
		Z: expr.F32(1 - 2*(q[0]*q[0]+q[1]*q[1])),
	}
	if got := a.m.mode.Comp.EntityVar(10083, false); got == nil || !expr.Same(got.Value(), wantFacing) {
		t.Errorf("the mode lacks the first terminal's facing %v", wantFacing)
	}
	for _, id := range []int{8940, 9451, 154, 6627} {
		var server expr.Value
		if v := inst.FindVar(expr.InstanceScope, id, false); v != nil {
			server = v.Value()
		}
		got := view.Var(GameModeEntity, 0xD48, id)
		if !expr.Same(server, got) {
			t.Errorf("D48 #%d = %#v on viewer, want server value %#v", id, got, server)
		}
	}
	if got := view.Var(GameModeEntity, 0, 7595); got != (expr.Entity{ID: first}) {
		t.Errorf("initial active objective entity on viewer = %#v, want %X", got, first)
	}
	if view.Instance(GameModeEntity, 0xCB6) == 0 {
		t.Error("viewer's shared HUD root is missing")
	}
	firstGuides := 0
	for _, tag := range []uint64{0x0D600000000003F1, 0x0D600000000003F0, 0x0D600000000003F2} {
		for _, e := range a.m.mode.Tagged(tag) {
			r := a.m.componentOf(e)
			if r == nil || r.Running(0xEF3) == nil {
				continue
			}
			if got, want := view.State(e, 0xEF3, 0), tag == 0x0D600000000003F1; got != want {
				t.Errorf("guide %X tag %X active on viewer=%v, want %v", e, tag, got, want)
			}
			if tag == 0x0D600000000003F1 {
				firstGuides++
			}
		}
	}
	if firstGuides == 0 {
		t.Error("first terminal has no authored guide objects")
	}
	firstWave := 0
	for _, e := range a.m.madeSet().Entities() {
		if e.Body && e.Hero == 0x02E0000000000179 {
			firstWave++
			if !view.Exists(e.ID) {
				t.Errorf("viewer did not receive the original Nulltrooper %X", e.ID)
				continue
			}
			creates := a.boxes[p].entities
			i := slices.IndexFunc(creates, func(update *world.EntityUpdate) bool {
				return update.Op == world.OpCreate && update.Entity == e.ID
			})
			if i < 0 {
				t.Errorf("Nulltrooper %X has no queued create", e.ID)
				continue
			}
			record, err := creates[i].Build(0)
			if err != nil {
				t.Fatal(err)
			}
			if slices.Contains(record.Declared, 123) {
				t.Errorf("Nulltrooper %X create sends character-body component 123", e.ID)
			}
			if !slices.Contains(record.Declared, 26) || !slices.Contains(record.Declared, 51) {
				t.Errorf("Nulltrooper %X create lacks its team word or health pools: %v", e.ID, record.Declared)
			}
		}
	}
	if firstWave == 0 {
		t.Error("the original opening wave created no Nulltroopers")
	}
}

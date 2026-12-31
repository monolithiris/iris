// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"fmt"
	"sort"
	"strings"
	"testing"

	"openwatch/internal/game/bots"
	"openwatch/internal/game/entities"
)

// deployProbe is a hero alone on the floor that presses a button for a frame (then the primary fire a second later, for a
// placement that waits for it) and plays on; it answers the entities made since, each with the graphs it runs and how many of
// their states are on.
func deployProbe(t *testing.T, name string, buttons int, fire, ult bool, seconds float64) []string {
	t.Helper()
	_, out := deployRun(t, name, buttons, fire, ult, seconds)
	return out
}

// deployRun is deployProbe's run: the scene it played, for the records its player got, and the made entities.
func deployRun(t *testing.T, name string, buttons int, fire, ult bool, seconds float64) (*scene, []string) {
	t.Helper()
	deps := testDeps(t)
	var guid uint64
	for _, h := range deps.Heroes.All() {
		if h.Name == name {
			guid = h.GUID
		}
	}
	if guid == 0 {
		t.Fatalf("no hero %s", name)
	}
	game := practice([2]int{1, 0})
	library := floorLibrary(t, game)
	s := &scene{t: t, a: newBenchWith(t, game, func(d *Deps) { d.Bots, d.Collision = &bots.Table{}, library }), frames: map[*Player]uint32{}}
	p := s.a.join(1, "A", 0)
	s.order = append(s.order, p)
	s.a.spawn(p)
	s.a.pick(p, guid)
	drive := ackedDrive(s, p)
	drive(1, nil)
	if ult {
		if _, err := s.a.m.FillUltimate(p, 1); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		drive(0.2, nil)
	}
	before := map[uint32]bool{}
	for _, e := range s.madeAll() {
		before[e.ID] = true
	}
	for i := 0; i < int(seconds/0.016); i++ {
		in := input{}
		if i < 3 {
			in.buttons = buttons
		}
		if fire && i >= 63 && i < 66 {
			in.buttons = btnPrimary
		}
		drive(0.016, &in)
	}
	var out []string
	for _, e := range s.madeAll() {
		if before[e.ID] {
			continue
		}
		var graphs []string
		if c := e.Component(); c != nil {
			for _, inst := range c.Instances() {
				on := 0
				for _, st := range inst.States() {
					if st.Active {
						on++
					}
				}
				graphs = append(graphs, fmt.Sprintf("%X:%d", inst.Graph.Index, on))
			}
		}
		sort.Strings(graphs)
		out = append(out, fmt.Sprintf("%04X[%s]", e.Definition&0xFFFF, strings.Join(graphs, " ")))
	}
	return s, out
}

// madeAll are the made entities that stand now.
func (s *scene) madeAll() []*entities.Entity {
	if s.a.m.made == nil {
		return nil
	}
	return s.a.m.made.Entities()
}

// Catches: a thrown deployable whose projectile sticks and stops (stick block fuse 0) ending with nothing made. Torbjörn's
// turret (0x16C5 n3: stick on category 2, fuse 0, landing spec entity 0x28B7) must stand and run its own graphs (0x1688
// placed-object, 0x1689 turret fire) after the shift press; Ashe's ultimate entity (0x25C3, graphs 0x1537/0x153B) is the
// control of a deployable made by another path. Fails without combat.leave in the fuse-0 stick (the turret is never made).
// Symmetra's teleporter (E, then the primary fire confirms): 0x1571's join n73 waits for the aim's found plug and
// ValidatePlacement n72's valid plug, and n72 sets the condition m_extraValidateConditionClient, the preview cast m_clientInitialFindCast, the entity filter
// m_baseFilter and the list m_clearanceCheckIgnoreTags; with any of them refused the placement is never decided and 0x272D (graph 0x158E) is
// never made.
// TestAMadeEntitysControllerRunsItsGraphs: B.O.B. (25C3) names its AI controller 25CB (m_defaultController), whose graph 153A plays
// B.O.B. as its pawn; the controller is made with it and runs 153A.
func TestAMadeEntitysControllerRunsItsGraphs(t *testing.T) {
	t.Parallel()
	made := deployProbe(t, "Ashe", btnUltimate, false, true, 3)
	for _, m := range made {
		if strings.HasPrefix(m, "25CB[") && strings.Contains(m, "153A:") {
			return
		}
	}
	t.Fatalf("Ashe: 3 s after the ultimate the made entities are %v, want 25CB[153A:..]", made)
}

func TestThrownDeployablesStandAndRunTheirGraphs(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name    string
		buttons int
		fire    bool
		ult     bool
		want    string // the made entity and a graph it runs
	}{{"Torbjörn", btnShift, false, false, "28B7[1688:"}, {"Ashe", btnUltimate, false, true, "25C3[1537:"},
		{"Symmetra", zBtnE, true, false, "272D[158E:"}} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			made := deployProbe(t, c.name, c.buttons, c.fire, c.ult, 3)
			for _, m := range made {
				if strings.HasPrefix(m, c.want[:5]) && strings.Contains(m, c.want[5:]) {
					return
				}
			}
			t.Fatalf("%s: 3 s after the press the made entities are %v, want %s..]", c.name, made, c.want)
		})
	}
}

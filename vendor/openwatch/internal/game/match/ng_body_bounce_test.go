// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"math"
	"slices"
	"sort"
	"strings"
	"sync"
	"testing"

	"openwatch/internal/game/combat"
	"openwatch/internal/game/commands"
)

// Catches a thrown device flying on through a body: the client's entity hit runs the bounce for a volley whose bounce block has the entity
// byte, with the same response as a wall's. Every hero's every button with a bot 3 m ahead: a projectile of such a volley that puts a body on its hit list must
// leave it going another way, and not into the body. The log names the volleys that met one; the volleys whose impact reaches no enemy do not.
func TestAThrownDeviceBouncesOffABody(t *testing.T) {
	t.Parallel()
	deps := testDeps(t)
	var mu sync.Mutex
	met := map[string]bool{}
	seen := map[string]bool{}
	t.Run("all", func(t *testing.T) {
		for _, h := range deps.Heroes.All() {
			t.Run(h.Name, func(t *testing.T) {
				t.Parallel()
				a := newBenchWith(t, practice([2]int{2, 0}), knockTune(t, knockCase{ability: "Concussion Mine"}))
				p := a.join(1, "Alpha", 0)
				a.spawn(p)
				a.pick(p, h.GUID)
				a.run(1)
				var at [3]float64
				for _, c := range a.m.bots {
					if c.Team != 0 && !c.Dead && c.Health > 0 && !c.Shooter() && !c.Walking() {
						at = c.Position
						break
					}
				}
				frame := uint32(a.tick)
				a.m.FillUltimate(p, 1)
				for _, step := range []struct {
					name string
					bits int
				}{{"primary", btnPrimary}, {"secondary", btnSecondary}, {"shift", btnShift}, {"e", btnAbility2}, {"ult", btnUltimate}} {
					p.mover.Relocate([3]float64{at[0], at[1], at[2] - 3})
					a.run(0.2)
					for i := range 90 {
						frame++
						s := knockStep{0, 1}
						if i < 2 {
							s = knockStep{step.bits, 1}
						}
						type before struct {
							v      [3]float64
							passed int
						}
						was := map[*combat.Rocket]before{}
						rockets := slices.Clone(a.m.combat.Rockets())
						for _, r := range rockets {
							was[r] = before{r.Velocity, len(r.Passed())}
						}
						p.TakeCommands([]commands.Command{knockCommand(frame, s)})
						a.run(0.016)
						for _, r := range rockets {
							if r.Flight.Bounce == nil || !r.Flight.Bounce.Entity {
								continue
							}
							name := h.Name + "/" + step.name
							mu.Lock()
							seen[name] = true
							mu.Unlock()
							b := was[r]
							if len(r.Passed()) <= b.passed {
								continue
							}
							mu.Lock()
							met[name] = true
							mu.Unlock()
							if math.Abs(r.Velocity[0]-b.v[0])+math.Abs(r.Velocity[2]-b.v[2]) < 1e-6 && math.Hypot(b.v[0], b.v[2]) > 1 {
								t.Errorf("%s: met a body at %v and kept its velocity %v", name, r.Position, r.Velocity)
							}
						}
					}
				}
			})
		}
	})
	var names []string
	for n := range seen {
		v := n
		if met[n] {
			v += " MET"
		}
		names = append(names, v)
	}
	sort.Strings(names)
	t.Log("entity-bounce volleys fired: " + strings.Join(names, ", "))
	if len(met) == 0 {
		t.Error("no volley with the entity byte met a body")
	}
}

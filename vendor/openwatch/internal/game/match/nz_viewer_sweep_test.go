// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"encoding/json"
	"fmt"
	"os"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"testing"

	"openwatch/internal/game/clientview"
	"openwatch/internal/game/commands"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/stu/stuname"
)

// vectorVars are, per graph, the variables its nodes write a vector to (a literal or an expression with the vector opcode 58 / a hard point or
// place evaluator): the places effects read.
func vectorVars(a *bench) map[int]map[int]bool {
	out := map[int]map[int]bool{}
	vec := regexp.MustCompile(`"m_opcodes":\[[^\]]*\b58\b|"\$":"STUConfigVarVec3"|"\$":"STU_(C1F83245|FC99C77E|71A87E92|0BA27A07|0F9E2904)"`)
	for i := range 0x4000 {
		g := a.m.deps.Graphs.Graph(i)
		if g == nil {
			continue
		}
		for _, n := range g.Nodes {
			if n == nil || n.Fields["m_out_Var"] == nil || n.Fields["m_value"] == nil {
				continue
			}
			target, ok := expr.Dynamic(n.Fields["m_out_Var"])
			raw, _ := json.Marshal(n.Fields["m_value"])
			if ok && vec.Match(raw) {
				if out[i] == nil {
					out[i] = map[int]bool{}
				}
				out[i][target.ID] = true
			}
		}
	}
	return out
}

// effectVars are, per graph, the variables its presentation nodes read for an entity or a place (the fields of the beam STUStatescriptStateBeamEffect, the effect
// and the cosmetic entity: their client readers take the entity, its hard point or the place at begin and each tick, for the beam).
func effectVars(a *bench) map[int]map[int]bool {
	out := map[int]map[int]bool{}
	fields := map[string][]string{
		stuname.STUStatescriptStateBeamEffect: {stuname.M_destinationOwnerEntity, stuname.M_destinationCosmeticEntity, stuname.M_destinationOffset, stuname.M_sourceOffset, stuname.M_sourceOwnerEntity},
		"STUStatescriptActionEffect":          {stuname.M_parentEntity, stuname.M_offset_BD631144},
		"STUStatescriptStateEffect":           {stuname.M_parentEntity, stuname.M_offset_BD631144},
		"STUStatescriptStateCosmeticEntity":   {stuname.M_offset_BD631144, stuname.M_dataflowEntity, stuname.M_orientationPitch},
	}
	id := regexp.MustCompile(`"m_identifier":(\d+)`)
	for i := range 0x4000 {
		g := a.m.deps.Graphs.Graph(i)
		if g == nil {
			continue
		}
		for _, n := range g.Nodes {
			if n == nil {
				continue
			}
			for _, field := range fields[n.Class] {
				raw, _ := json.Marshal(n.Fields[field])
				for _, m := range id.FindAllSubmatch(raw, -1) {
					v, _ := strconv.Atoi(string(m[1]))
					if out[i] == nil {
						out[i] = map[int]bool{}
					}
					out[i][v] = true
				}
			}
		}
	}
	return out
}

// Catches the class behind effects drawn from the world's origin (nz). Every hero's every button near a bot, seen from the owner and another
// client: fails on a variable the data writes a vector to told as something else (a null operand, Steel Trap's #431: every effect that reads
// it is drawn at 0,0,0) and on a variable naming an entity the viewer was never sent. A fact unanswered in a made entity's world is the usual cause.
func TestEveryHerosAbilitiesTellEveryViewerPlacesAndKnownEntities(t *testing.T) {
	t.Parallel()
	deps := testDeps(t)
	var mu sync.Mutex
	faults := map[string]int{}
	t.Run("all", func(t *testing.T) {
		for _, h := range deps.Heroes.All() {
			if only := os.Getenv("NZ_HEROES"); only != "" && !strings.Contains(","+only+",", ","+h.Name+",") {
				continue
			}
			t.Run(h.Name, func(t *testing.T) {
				t.Parallel()
				a := newBenchWith(t, practice([2]int{2, 0}), knockTune(t, knockCase{ability: "Concussion Mine"}))
				p := a.join(1, "Alpha", 0)
				other := a.join(2, "Bravo", 0)
				clients := map[string]*clientview.Client{}
				flights := map[uint32]bool{} // a leased flight's entity: every client makes its copy from the shot record, no create goes (Entity.Leased)
				sent := func(name string, id uint32) bool { return clients[name].Entity(id) != nil || flights[id] }
				views := map[string]func() ([]uint32, func(uint32) (exists bool, vars map[[2]int]expr.Value, graphs map[int]int)){}
				for name, who := range map[string]*Player{"owner": p, "other": other} {
					v := viewOf(t, a, who)
					clients[name] = v
					views[name] = func() ([]uint32, func(uint32) (bool, map[[2]int]expr.Value, map[int]int)) {
						return v.IDs(), func(id uint32) (bool, map[[2]int]expr.Value, map[int]int) {
							e := v.Entity(id)
							if e == nil || e.Body == nil {
								return v.Exists(id), nil, nil
							}
							return v.Exists(id), e.Body.Vars, e.Body.Instances
						}
					}
				}
				a.spawn(p)
				a.spawn(other)
				a.pick(p, h.GUID)
				a.pick(other, heroNamed(t, "Reinhardt"))
				a.run(1)
				var at [3]float64
				for _, c := range a.m.bots {
					if c.Team != 0 && !c.Dead && c.Health > 0 && !c.Shooter() && !c.Walking() {
						at = c.Position
						break
					}
				}
				p.mover.Relocate([3]float64{at[0], at[1], at[2] - 4})
				other.mover.Relocate([3]float64{at[0] + 6, at[1], at[2]})
				a.run(0.5)
				vectors, effects := vectorVars(a), effectVars(a)
				frame := uint32(a.tick)
				seen := map[*Player]int{}
				a.m.FillUltimate(p, 1)
				check := func(btn string) {
					for name, view := range views {
						ids, of := view()
						for _, id := range ids {
							exists, vars, graphs := of(id)
							if !exists {
								continue
							}
							for key, v := range vars {
								gi := graphs[key[0]]
								if vectors[gi][key[1]] && effects[gi][key[1]] && v != nil {
									if _, ok := v.(expr.Vec3); !ok {
										mu.Lock()
										faults[fmt.Sprintf("VECTOR %s graph %X #%d told %v", h.Name, gi, key[1], v)]++
										mu.Unlock()
									}
								}
								if !effects[gi][key[1]] {
									continue
								}
								var named []expr.Value
								switch x := v.(type) {
								case expr.Entity:
									named = []expr.Value{x}
								case []expr.Value:
									named = x
								}
								for _, n := range named {
									if ent, ok := n.(expr.Entity); ok && !expr.NoEntity(ent.ID) {
										if !sent(name, ent.ID) {
											mu.Lock()
											faults[fmt.Sprintf("UNKNOWN %s %s graph %X #%d names %X (entity %X, %s)", h.Name, name, gi, key[1], ent.ID, id, btn)]++
											mu.Unlock()
										}
									}
								}
							}
						}
					}
				}
				for _, step := range []struct {
					name string
					bits int
					held int
				}{{"primary", btnPrimary, 20}, {"secondary", btnSecondary, 20}, {"shift", btnShift, 1}, {"e", btnAbility2, 1}, {"ult", btnUltimate, 1}} {
					for i := range 130 {
						frame++
						s := knockStep{0, 1}
						if i < step.held {
							s = knockStep{step.bits, 1}
						}
						p.TakeCommands([]commands.Command{knockCommand(frame, s)})
						a.run(0.016)
						for _, who := range []*Player{p, other} {
							box := a.boxes[who]
							for ; seen[who] < len(box.entities); seen[who]++ {
								u := box.entities[seen[who]]
								if ack, ok := u.Stream.(interface{ Arrived(int) }); ok {
									ack.Arrived(u.ChunkLast)
								}
							}
						}
						for _, e := range a.m.made.Entities() {
							if e.Leased {
								flights[e.ID] = true
							}
						}
						if i%3 == 0 {
							check(step.name)
						}
					}
				}
			})
		}
	})
	var keys []string
	for k := range faults {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		t.Errorf("%d x %s", faults[k], k)
	}
}

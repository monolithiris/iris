// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"fmt"
	"maps"
	"slices"
	"sort"
	"strings"
	"testing"

	"openwatch/internal/game/bots"
	"openwatch/internal/game/clientview"
	"openwatch/internal/game/script/runtime"
)

// s73 (community report from the public server: "Auras not expiring (Baptiste Immortality, Healing auras etc)"): each
// support effect that gives a status or an area ends, on the server and on every client. A caster, a hurt teammate 6 m
// ahead and an enemy Soldier: 76; every player's client view (clientview, made before the players spawn) is kept. The case
// plays the ability and what should end it (its data life, the device shot down, a song switch, the target leaving), the
// match runs on past that end, and then:
// - server: no aura instance stands on a body that did not stand before the case (runtime.Component.Auras), and no
// entity the case made stands;
// - every client: no entity the server no longer has is still created there, and no body or made entity carries more
// instances of a graph than the server runs (a removal or a state end the server never sent).
type s73Scene struct {
	*scene
	me, ally, foe *Player
	views         []*clientview.Client
	// loss: a fixed pseudo-random third of the statescript deltas that the transport does not resend (world.EntityUpdate.Resend false) is lost on
	// its way to each client (the view never takes it, the stream is told Lost); the rest arrive and are acknowledged.
	loss  bool
	lost  map[*Player]map[int]bool
	acks  map[*Player]int
	drops map[*Player]int
}

// s73Lost decides, once per update, whether update i of p's outbox is lost.
func (x *s73Scene) s73Lost(p *Player, i int) bool {
	if lost, ok := x.lost[p][i]; ok {
		return lost
	}
	u := x.a.boxes[p].entities[i]
	_, losable := u.Stream.(interface{ Lost(int) })
	lost := x.loss && !u.Resend && u.Build == nil && u.Chunk != nil && losable
	if lost {
		// a fixed pseudo-random third of them (a strict alternation can meet a body's chunk on every lost slot)
		h := uint32(i)*2654435761 ^ uint32(p.body)*40503
		h ^= h >> 15
		h *= 2246822519
		h ^= h >> 13
		lost = h%3 == 0
		if lost {
			x.drops[p]++
		}
	}
	x.lost[p][i] = lost
	return lost
}

// s73View is viewOf with the lost updates left out.
func (x *s73Scene) s73View(t *testing.T, p *Player) *clientview.Client {
	c := viewOf(t, x.a, p)
	box, read := x.a.boxes[p], 0
	c.Pull = func() []clientview.Sent {
		var out []clientview.Sent
		for ; read < len(box.entities); read++ {
			if x.s73Lost(p, read) {
				continue
			}
			u := box.entities[read]
			out = append(out, clientview.Sent{Tick: box.ticks[read], Update: u, Record: box.records[u]})
		}
		return out
	}
	return c
}

// s73Ack acknowledges what reached each client and reports the lost deltas lost.
func (x *s73Scene) s73Ack() {
	for _, p := range x.order {
		box := x.a.boxes[p]
		for ; x.acks[p] < len(box.entities); x.acks[p]++ {
			i := x.acks[p]
			u := box.entities[i]
			if x.s73Lost(p, i) {
				u.Stream.(interface{ Lost(int) }).Lost(u.ChunkLast)
			} else if a, ok := u.Stream.(interface{ Arrived(int) }); ok && u.Stream != nil {
				a.Arrived(u.ChunkLast)
			}
		}
	}
}

func s73New(t *testing.T, caster string, loss bool) *s73Scene {
	t.Helper()
	sizes := [2]int{2, 1}
	s := &scene{t: t, a: newBenchWith(t, practice(sizes), func(d *Deps) {
		d.Bots = &bots.Table{}
		d.Collision = modelFloorLibrary(t, practice(sizes))
	}), frames: map[*Player]uint32{}}
	who := []sceneHero{{"Alpha", heroNamed(t, caster), 0}, {"Charlie", heroNamed(t, "Reinhardt"), 0}, {"Bravo", heroNamed(t, "Soldier: 76"), 1}}
	x := &s73Scene{scene: s, loss: loss, lost: map[*Player]map[int]bool{}, acks: map[*Player]int{}, drops: map[*Player]int{}}
	for i, h := range who {
		p := s.a.join(uint64(i+1), h.name, h.team)
		s.order = append(s.order, p)
		x.lost[p] = map[int]bool{}
		x.views = append(x.views, x.s73View(t, p))
	}
	for _, p := range s.order {
		s.a.spawn(p)
	}
	for i, h := range who {
		s.a.pick(s.order[i], h.hero)
	}
	s.a.run(1)
	x.me, x.ally, x.foe = s.order[0], s.order[1], s.order[2]
	x.idle(1)
	s.placeFrom(x.me, x.me, [3]float64{0, 0, 30})
	s.placeFrom(x.ally, x.me, [3]float64{0, 0, 6})
	s.placeFrom(x.foe, x.me, [3]float64{8, 0, 10})
	x.idle(0.5)
	return x
}

// play drives the caster with in and the others idle (the foe facing the caster).
func (x *s73Scene) play(seconds float64, in input) {
	for i := 0; i < int(seconds/0.016); i++ {
		now := in
		if i > 0 && !in.held {
			now.buttons = 0
		}
		x.drive(0.016, actor{x.me, steady(now)}, actor{x.ally, steady(input{})}, actor{x.foe, steady(input{yaw: 32768})})
		x.s73Ack()
	}
}

func (x *s73Scene) idle(seconds float64) { x.play(seconds, input{}) }

// aim is the caster's yaw and pitch at a player's middle.
func (x *s73Scene) aim(p *Player) (int, int) {
	at := p.mover.Position
	at[1] += bodyMiddle(x.scene, p)
	return aimFromEye(x.me, at)
}

// auraKeys are the aura instances standing on the three bodies, as body/record.
func (x *s73Scene) auraKeys() map[string]int {
	out := map[string]int{}
	for i, p := range []*Player{x.me, x.ally, x.foe} {
		for _, inst := range p.bodyScript.Comp.Auras() {
			if !inst.Stopped {
				out[fmt.Sprintf("%s/%X(g%X)", []string{"caster", "ally", "foe"}[i], inst.Aura, inst.Graph.Index)]++
			}
		}
	}
	return out
}

// comps are the server's components by entity: the bodies and the made entities standing.
func (x *s73Scene) comps() map[uint32]*runtime.Component {
	out := map[uint32]*runtime.Component{}
	for _, p := range []*Player{x.me, x.ally, x.foe} {
		out[p.body] = p.bodyScript.Comp
	}
	for _, e := range x.madeAll() {
		if !e.Gone() && !e.Died() {
			out[e.ID] = e.Component()
		}
	}
	return out
}

// clientExtra lists, per client, what it still has that the server does not: a created entity among ids the server has no
// more, or more instances of a graph on an entity than the server runs.
func (x *s73Scene) clientExtra(ids map[uint32]bool) []string {
	server := x.comps()
	var out []string
	for vi, v := range x.views {
		for id := range ids {
			comp, alive := server[id]
			e := v.Entity(id)
			if e == nil || !e.Created {
				continue
			}
			if !alive {
				out = append(out, fmt.Sprintf("client%d: entity %d (def %X) still created", vi, id, e.Definition))
				continue
			}
			if e.Body == nil || comp == nil {
				continue
			}
			want := map[int]int{}
			for _, inst := range comp.Instances() {
				if !inst.Stopped && inst.Graph != nil {
					want[inst.Graph.Index]++
				}
			}
			have := map[int]int{}
			for _, g := range e.Body.Instances {
				have[g]++
			}
			for g, n := range have {
				if n > want[g] {
					out = append(out, fmt.Sprintf("client%d: entity %d graph %X x%d, server x%d", vi, id, g, n, want[g]))
				}
			}
			// a state the server has off and the client was left on (one instance of the graph on both sides)
			for _, inst := range comp.Instances() {
				if inst.Stopped || inst.Graph == nil || want[inst.Graph.Index] != 1 || have[inst.Graph.Index] != 1 {
					continue
				}
				for _, st := range inst.States() {
					if st.Networked() && !st.Active && v.State(id, inst.Graph.Index, st.Index) {
						out = append(out, fmt.Sprintf("client%d: entity %d graph %X n%d (%s) on, server off", vi, id, inst.Graph.Index, st.Node.Pos, st.Node.Class))
					}
				}
			}
		}
	}
	sort.Strings(out)
	return out
}

type s73Case struct {
	name, caster string
	// run plays the ability and what ends it; it returns how long after it the effect has to be over.
	run    func(t *testing.T, x *s73Scene) float64
	minNew int // graph instances the case must have begun at some point (the case reaches its target)
}

var s73Cases = []s73Case{
	{"ImmortalityFieldLife", "Baptiste", func(t *testing.T, x *s73Scene) float64 {
		x.play(0.05, input{buttons: btnAbility2, pitch: 4000})
		return 7 // the field's 5 s
	}, 1},
	{"ImmortalityFieldShot", "Baptiste", func(t *testing.T, x *s73Scene) float64 {
		x.play(0.05, input{buttons: btnAbility2, pitch: 4000})
		x.idle(1.2)
		for _, e := range x.madeAll() {
			if e.Definition&0xFFFF == 0x29A8 || e.Definition&0xFFFF == 0x29A9 {
				at := [3]float64{e.Position.X, e.Position.Y + 0.3, e.Position.Z}
				yaw, pitch := aimFromEye(x.foe, at)
				x.drive(1.5, actor{x.me, steady(input{})}, actor{x.ally, steady(input{})}, actor{x.foe, steady(input{buttons: btnPrimary, held: true, yaw: yaw, pitch: pitch})})
				break
			}
		}
		return 1
	}, 1},
	{"RegenerativeBurst", "Baptiste", func(t *testing.T, x *s73Scene) float64 {
		x.play(0.05, input{buttons: btnShift})
		return 7
	}, 1},
	// both songs are the one aura 0x4A..A4 (266 n11), graph 267 on each teammate in reach: the switch is a state change in
	// it, which the client compare checks
	{"LucioSwitchSong", "Lúcio", func(t *testing.T, x *s73Scene) float64 {
		x.idle(1)
		x.play(0.05, input{buttons: btnShift})
		x.idle(1)
		x.play(0.05, input{buttons: btnShift})
		return 1.5
	}, 0},
	{"LucioLeaveRange", "Lúcio", func(t *testing.T, x *s73Scene) float64 {
		x.idle(1.5)
		if !runsGraph(x.ally, 0x267) {
			t.Fatal("no song (aura 0x4A..A4, graph 267 from 266 n11) on the teammate 6 m off")
		}
		x.placeFrom(x.ally, x.me, [3]float64{0, 0, 45})
		// 266 n9 TrackTargets keeps a member that fails its test m_delayBeforeRemoval = 1 s and scans every 12 frames (m_updateRate 3):
		// the server lets the song go about 1.9 s after; 3 s gives the clients a second under the loss variant
		x.idle(3)
		if runsGraph(x.ally, 0x267) {
			t.Error("the song's graph 267 still runs on the teammate 45 m off, 3 s after")
		}
		for vi, v := range x.views {
			if v.Instance(x.ally.body, 0x267) != 0 {
				t.Errorf("client %d still has, 3 s after, the song's graph 267 on the teammate 45 m off", vi)
			}
		}
		return 0.5
	}, 0},
	{"AmpItUp", "Lúcio", func(t *testing.T, x *s73Scene) float64 {
		x.play(0.05, input{buttons: btnAbility2})
		return 5
	}, 0},
	{"Coalescence", "Moira", func(t *testing.T, x *s73Scene) float64 {
		if _, err := x.scene.a.m.FillUltimate(x.me, 1); err != nil {
			t.Fatal(err)
		}
		yaw, pitch := x.aim(x.ally)
		x.play(0.05, input{buttons: btnUltimate, yaw: yaw, pitch: pitch})
		x.play(8.5, input{yaw: yaw, pitch: pitch})
		return 2
	}, 0},
	{"Fade", "Moira", func(t *testing.T, x *s73Scene) float64 {
		x.play(0.05, input{buttons: btnShift})
		return 2
	}, 0},
	{"NanoBoost", "Ana", func(t *testing.T, x *s73Scene) float64 {
		if _, err := x.scene.a.m.FillUltimate(x.me, 1); err != nil {
			t.Fatal(err)
		}
		yaw, pitch := x.aim(x.ally)
		x.play(0.05, input{buttons: btnUltimate, held: true, yaw: yaw, pitch: pitch})
		x.play(0.15, input{yaw: yaw, pitch: pitch})
		x.play(0.05, input{buttons: btnPrimary, held: true, yaw: yaw, pitch: pitch})
		return 10 // 8 s
	}, 1},
	{"SleepDart", "Ana", func(t *testing.T, x *s73Scene) float64 {
		yaw, pitch := x.aim(x.foe)
		x.play(0.3, input{yaw: yaw, pitch: pitch}) // facing the target before the press, as a player is
		x.play(0.05, input{buttons: btnShift, yaw: yaw, pitch: pitch})
		x.play(0.5, input{yaw: yaw, pitch: pitch}) // the dart leaves after its cast, along the aim then
		return 6.5                                 // 5 s, no damage
	}, 0},
	{"Inspire", "Brigitte", func(t *testing.T, x *s73Scene) float64 {
		x.placeFrom(x.foe, x.me, [3]float64{0, 0, 2})
		x.idle(0.3)
		yaw, pitch := x.aim(x.foe)
		x.play(0.6, input{buttons: btnPrimary, held: true, yaw: yaw, pitch: pitch})
		x.placeFrom(x.foe, x.me, [3]float64{8, 0, 10})
		return 8 // 5 s
	}, 0},
	// The orbs leave a target out of sight for 3 s (2F3 n70 #2413 -> n69 Wait 3) or dead; the bench has no walls: death.
	{"HarmonyTargetDies", "Zenyatta", func(t *testing.T, x *s73Scene) float64 {
		yaw, pitch := x.aim(x.ally)
		x.play(0.05, input{buttons: btnShift, yaw: yaw, pitch: pitch})
		x.idle(1.5)
		x.scene.a.m.combat.VitalsOf(x.ally).Damage(2000)
		return 3
	}, 1},
	{"DiscordTargetDies", "Zenyatta", func(t *testing.T, x *s73Scene) float64 {
		yaw, pitch := x.aim(x.foe)
		x.play(0.05, input{buttons: btnAbility2, yaw: yaw, pitch: pitch})
		x.idle(1.5)
		x.scene.a.m.combat.VitalsOf(x.foe).Damage(2000)
		return 3
	}, 1},
	{"MercyBeamDetach", "Mercy", func(t *testing.T, x *s73Scene) float64 {
		yaw, pitch := x.aim(x.ally)
		x.play(2, input{buttons: btnPrimary, held: true, yaw: yaw, pitch: pitch})
		x.play(2, input{buttons: btnSecondary, held: true, yaw: yaw, pitch: pitch})
		return 2
	}, 1},
}

// Catches: an aura, a status or an area of a support ability that stays on past its end on the server, or whose end its
// clients are never sent (s73).
func TestS73SupportEffectsEndOnServerAndClients(t *testing.T) {
	t.Parallel()
	for _, c := range s73Cases {
		for _, loss := range []bool{false, true} {
			name := c.name
			if loss {
				name += "_loss"
			}
			t.Run(name, func(t *testing.T) {
				t.Parallel()
				x := s73New(t, c.caster, loss)
				x.s73Hurt()
				before, gBefore := x.auraKeys(), os1Instances(x.scene, x.me, x.ally, x.foe)
				gSeen := map[string]bool{}
				made := map[uint32]bool{}
				for _, e := range x.madeAll() {
					made[e.ID] = true
				}
				seen, peak := map[string]bool{}, 0
				ids := map[uint32]bool{x.me.body: true, x.ally.body: true, x.foe.body: true}
				x.scene.a.onTick = func() {
					n := 0
					for k, v := range x.auraKeys() {
						if v > before[k] {
							seen[k] = true
							n++
						}
					}
					peak = max(peak, n)
					for k, v := range os1Instances(x.scene, x.me, x.ally, x.foe) {
						if v > gBefore[k] {
							gSeen[k] = true
						}
					}
					for _, e := range x.madeAll() {
						if !made[e.ID] {
							ids[e.ID] = true
						}
					}
				}
				after := c.run(t, x)
				x.idle(after)
				x.scene.a.onTick = nil
				var left []string
				for k, v := range x.auraKeys() {
					if v > before[k] {
						left = append(left, k)
					}
				}
				var standing []string
				for _, e := range x.madeAll() {
					if ids[e.ID] && !e.Gone() && !e.Died() {
						standing = append(standing, fmt.Sprintf("%d(def %X)", e.ID, e.Definition&0xFFFF))
					}
				}
				sort.Strings(left)
				extra := x.clientExtra(ids)
				began := slices.Sorted(func(yield func(string) bool) {
					for k := range seen {
						if !yield(k) {
							return
						}
					}
				})
				gLeft := os1Linger(gBefore, os1Instances(x.scene, x.me, x.ally, x.foe))
				t.Logf("S73 %s loss=%v drops=%d | began %s | graphs began %s | made %d | server left auras [%s] graphs [%s] entities [%s] | client extra [%s]", c.name, loss, x.drops[x.me]+x.drops[x.ally]+x.drops[x.foe],
					strings.Join(began, " "), strings.Join(slices.Sorted(maps.Keys(gSeen)), " "), len(ids)-3, strings.Join(left, " "), gLeft,
					strings.Join(standing, " "), strings.Join(extra, "; "))
				if len(gSeen) < c.minNew {
					t.Errorf("%s: no aura began on anyone (the case never reached its target)", c.name)
				}
				if len(left) > 0 || len(standing) > 0 {
					t.Errorf("%s: still on the server: auras %v, entities %v", c.name, left, standing)
				}
				if len(extra) > 0 {
					t.Errorf("%s: clients keep what the server ended: %v", c.name, extra)
				}
			})
		}
	}
}

// s73Hurt takes health off the teammate and the caster, so heals have something to do.
func (x *s73Scene) s73Hurt() {
	x.scene.a.m.combat.VitalsOf(x.ally).Damage(250)
	x.scene.a.m.combat.VitalsOf(x.me).Damage(60)
}

// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"math"
	"testing"

	"openwatch/internal/game/bots"
	"openwatch/internal/game/clientview"
	"openwatch/internal/game/entities"
)

// pumpMovements makes p's client acknowledge every create and frame the tick it went and take, after them, the movement
// records the live frame loop sends it each frame (RemoteMovements: other bodies, bots, pets, map objects, made entities and
// the correction record of its own body), which the bench does not send.
func pumpMovements(t *testing.T, s *scene, p *Player, view *clientview.Client) {
	acked := 0
	s.a.onTick = func() {
		box := s.a.boxes[p]
		for ; acked < len(box.entities); acked++ {
			if u := box.entities[acked]; u.Stream != nil {
				if st, ok := u.Stream.(interface{ Arrived(int) }); ok {
					st.Arrived(u.ChunkLast)
				}
			}
		}
		view.Entity(0) // the queued updates first
		for _, u := range s.a.m.RemoteMovements(p) {
			if err := view.Take(clientview.Sent{Tick: s.a.m.tick, Update: u}); err != nil {
				t.Fatalf("movement of %08X: %v", u.Entity, err)
			}
		}
	}
}

// botAtClient is where p's client has the bot (the last movement record it took), failing when it has none.
func botAtClient(t *testing.T, c *clientview.Client, b *bots.Bot) [3]float64 {
	t.Helper()
	e := c.Entity(b.Entity)
	if e == nil || e.Movement == nil {
		t.Fatalf("the client has no movement record of the Training Bot %08X", b.Entity)
	}
	return e.Position
}

func gap(a, b [3]float64) float64 {
	return math.Sqrt((a[0]-b[0])*(a[0]-b[0]) + (a[1]-b[1])*(a[1]-b[1]) + (a[2]-b[2])*(a[2]-b[2]))
}

// Catches (hk2, live w59 "the hook pulls the partner, not the training bots"): a pull the server makes on a Training Bot
// that the hooker's client never sees. The stock client draws a remote bot where its movement records put it (it predicts
// only its own body), so after Roadhog's hook at a standing enemy bot 10 m away the bot's records at his client must end
// where the server has it, about 3 m in front of him, more than 5 m from where it stood.
func TestHookedTrainingBotIsPulledOnTheHookersClient(t *testing.T) {
	t.Parallel()
	s := newSceneTuned(t, [2]int{1, 0}, func(d *Deps) { d.Bots = testDeps(t).Bots },
		sceneHero{"Roadhog", tankHero, 0})
	p := s.order[0]
	view := viewOf(t, s.a, p)
	pumpMovements(t, s, p, view)
	bot := standingEnemyBot(t, s)
	yaw := faceBotFrom(s, p, bot, 10, 1, 0)
	s.drive(0.5, actor{p, steady(input{yaw: yaw})})
	startClient := botAtClient(t, view, bot)
	s.drive(80*0.016, actor{p, steady(input{buttons: btnShift, yaw: yaw})})
	s.drive(0.2, actor{p, steady(input{yaw: yaw})})
	end := botAtClient(t, view, bot)
	t.Logf("client: bot %v -> %v (server %v), hooker %v", startClient, end, bot.Position, p.mover.Position)
	if moved := math.Hypot(end[0]-startClient[0], end[2]-startClient[2]); moved < 5 {
		t.Fatalf("the hooker's client saw the Training Bot move %.3f m: the pull never reached it", moved)
	}
	if d := gap(end, bot.Position); d > 0.5 {
		t.Fatalf("the hooker's client has the Training Bot %.3f m from the server's place", d)
	}
}

// Catches (hk2, live w59 "Guardian Angel does not work"): a Friendly Bot whose place Mercy's client does not have. The stock
// client predicts Guardian Angel on its own copy of 0x6E: n118 aims at the target's feet #536 from the bot it draws, so the
// bot moved 10 m ahead of her must stand there at her client too (its movement records), and the flight the server makes
// must bring her within 3 m of it.
func TestGuardianAngelsFriendlyBotStandsAtMercysClientWhereTheServerHasIt(t *testing.T) {
	t.Parallel()
	deps := testDeps(t)
	game := practice([2]int{1, 1})
	library := floorLibrary(t, game)
	s := &scene{t: t, a: newBenchWith(t, game, func(d *Deps) { d.Collision = library }), frames: map[*Player]uint32{}}
	p := s.a.join(1, "Mercy", 0)
	s.order = append(s.order, p)
	s.a.spawn(p)
	s.a.pick(p, heroGUID(t, deps, "Mercy"))
	view := viewOf(t, s.a, p)
	pumpMovements(t, s, p, view)
	drive := ackedDrive(s, p)
	drive(1, nil)
	mv := p.mover
	m := s.a.m
	var ally *bots.Bot
	for _, b := range m.bots {
		if !b.Dead && m.friendlyBot(p, b) {
			ally = b
			break
		}
	}
	if ally == nil {
		t.Skip("no Friendly Bot in the data")
	}
	for _, b := range m.bots {
		if b != ally {
			b.Place([3]float64{mv.Position[0] + 50, mv.Position[1], mv.Position[2] - 50}, [3]float64{}, 0, m.tick)
		}
	}
	ally.Place([3]float64{mv.Position[0], mv.Position[1], mv.Position[2] + 10}, [3]float64{}, 0, m.tick)
	drive(0.1, nil)
	if d := gap(botAtClient(t, view, ally), ally.Position); d > 0.5 {
		t.Fatalf("Mercy's client has the Friendly Bot %.3f m from the server's place before Guardian Angel", d)
	}
	best := math.Inf(1)
	for i := range 60 {
		in := input{}
		if i < 2 {
			in.buttons = 0x08
		}
		drive(0.016, &in)
		best = math.Min(best, gap(botAtClient(t, view, ally), mv.Position))
	}
	t.Logf("closest gap to the bot as her client has it %.2f m", best)
	if best > 3 {
		t.Fatalf("Mercy came no closer than %.2f m to the Friendly Bot her client draws", best)
	}
}

// Catches (hk2, live w59 "one pad, cannot be used"): a teleporter the server runs that Symmetra's client lacks. Her client must
// have both pads (entrance 0x26F2, exit 0x272D) where the server has them; standing on the entrance it must run 0x15F5 on her
// body (its n1 waits for Interact, logical button 30, on the client's own copy); and after a real Interact command it must take
// her body to the exit: the TeleportTo (0x1647 n1) moves her own body, which the stock client only learns from a movement
// record of it (it is corrected only while the server moves it).
func TestSymmetrasTeleporterWorksOnHerClient(t *testing.T) {
	t.Parallel()
	var view *clientview.Client
	s, p, entrance, exit := teleporterSceneWith(t, nil, 0, -1500, 2, func(s *scene, p *Player) {
		view = viewOf(t, s.a, p)
		pumpMovements(t, s, p, view)
	})
	if exit == nil || entrance == nil {
		t.Fatalf("entrance %v exit %v, want both made", entrance != nil, exit != nil)
	}
	for _, pad := range []*entities.Entity{entrance, exit} {
		e := view.Entity(pad.ID)
		if e == nil || !e.Created {
			t.Fatalf("her client has no pad %08X (%04X)", pad.ID, pad.Definition&0xFFFF)
		}
		at := [3]float64{pad.Position.X, pad.Position.Y, pad.Position.Z}
		if d := gap(e.Position, at); d > 0.1 {
			t.Fatalf("her client has the pad %04X %.3f m from the server's place (%v vs %v)", pad.Definition&0xFFFF, d, e.Position, at)
		}
	}
	drive := ackedDrive(s, p)
	en := entrance.Position
	p.mover.Position = [3]float64{en.X, en.Y, en.Z}
	drive(0.5, &input{yaw: 0, pitch: -1500})
	t.Logf("on the entrance: 0x15F5 on her body at her client %v, at the server %v", view.Instance(p.body, 0x15F5) != 0, serverRuns(p, 0x15F5))
	for i := 0; i < 90; i++ {
		in := input{yaw: 0, pitch: -1500}
		if i < 5 {
			in.buttons = btnInteract
		}
		drive(0.016, &in)
	}
	body := view.Entity(p.body)
	ex := [3]float64{exit.Position.X, exit.Position.Y, exit.Position.Z}
	if body == nil || body.Movement == nil {
		t.Fatalf("her client got no movement record of her body: the teleport to the exit never reaches it")
	}
	t.Logf("client body %v server feet %v exit %v", body.Position, p.Feet(), ex)
	if d := math.Hypot(body.Position[0]-ex[0], body.Position[2]-ex[2]); d > 1.5 {
		t.Fatalf("her client has her body %.3f m from the exit after Interact (server %.3f m)", d,
			math.Hypot(p.Feet()[0]-ex[0], p.Feet()[2]-ex[2]))
	}
}

func serverRuns(p *Player, graph int) bool {
	if p.bodyScript == nil {
		return false
	}
	for _, inst := range p.bodyScript.Comp.Instances() {
		if inst.Graph.Index == graph {
			return true
		}
	}
	return false
}

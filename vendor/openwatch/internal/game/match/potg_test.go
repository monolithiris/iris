// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"fmt"
	"math"
	"math/rand/v2"
	"openwatch/internal/game/messages"
	"openwatch/internal/gamehost"
	"openwatch/internal/jamcodec"
	"testing"

	"openwatch/internal/game/guidname"
	"openwatch/internal/game/reel"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/nodes"
	"openwatch/internal/game/server/servertest"
	"openwatch/internal/game/stu/stuname"
	"openwatch/internal/testutil"
)

// potgOrder is a hero graph's STUStatescriptActionScorePOTG ledger order: one "potg" record of amount for target in category key.
func potgOrder(target uint32, key uint64, amount float64) nodes.Order {
	return nodes.Order{Class: stuname.STUStatescriptActionScorePOTG, Source: target,
		Ledger: []nodes.LedgerEntry{{Kind: nodes.LedgerPOTG, Target: target, Key: key, Amount: amount}}}
}

// The Play of the Game (potg.go): two kills of one body in 8 s (100) beat an earlier lone kill (50); the window 0xD94 reads
// is the play's anchor; the reel is 12 s ([anchor - 10 s, anchor + 2 s]); the make files an id and the send of kind 2 gives
// every client 25010 kind 2 and 25012 naming the star's player entity, its hero and the id.
func TestPlayOfTheGamePicksScoresAndSendsTheReel(t *testing.T) {
	t.Parallel()
	codec, err := messages.Load(testutil.DataDir(t))
	if err != nil {
		t.Skip(err)
	}
	a, ps := deathmatchBench(t, 2, nil)
	a.m.deps.Messages = codec
	a.onTick = func() {
		for _, p := range ps {
			a.m.RemoteMovements(p)
		}
	}
	a.run(11)
	const kill = guidname.PotgResurrection
	const potgSkin = guidname.SkinThemeSoldier76Classic // the star's skin theme: 25012 +0x18
	ps[1].skins = map[uint64]gamehost.Skin{ps[1].heroGUID(): {Theme: potgSkin}}
	if _, _, ok := a.m.potgWindow(); ok {
		t.Fatal("a window before any play")
	}
	a.m.takeOrder(potgOrder(ps[0].body, kill, 50))
	a.run(1)
	a.m.takeOrder(potgOrder(ps[1].body, kill, 50))
	a.m.takeOrder(potgOrder(ps[1].body, kill, -50+50)) // a 0 in the same category: no change
	a.run(0.5)
	a.m.takeOrder(potgOrder(ps[1].body, kill, 50))
	anchor := a.m.tick
	a.run(3)
	s := a.m.potg
	if s.star != ps[1] || s.score != 100 || s.best.tick != anchor || s.entity != ps[1].entity || s.hero != ps[1].heroGUID() {
		t.Fatalf("star %v score %g tick %d (want %d)", s.star == ps[1], s.score, s.best.tick, anchor)
	}
	start, end, ok := a.m.potgWindow()
	if want := float64(anchor) * reel.TickSeconds; !ok || start != want || end != want {
		t.Fatalf("window %g..%g %v, want %g", start, end, ok, want)
	}
	if len(s.reel) == 0 {
		t.Fatal("no reel cut 2 s after the play")
	}
	r, err := servertest.ReadReelWith(s.reel, codec)
	if err != nil {
		t.Fatalf("the client reader refuses the reel: %v", err)
	}
	if r.LengthMS < 11500 || r.LengthMS > 12100 {
		t.Fatalf("reel of %d ms, want 12 s", r.LengthMS)
	}
	if _, made := a.m.potgMake(nodes.Order{Class: stuname.STUStatescriptActionGenerateReplayReel, Fields: map[string]expr.Value{stuname.M_desiredStartTime: 3.0}}); made {
		t.Fatal("a make with another start (Lucioball's goal replay) took the Play of the Game")
	}
	id, made := a.m.potgMake(nodes.Order{Class: stuname.STUStatescriptActionGenerateReplayReel, Fields: map[string]expr.Value{stuname.M_desiredStartTime: start - 10}})
	if !made || id <= 0 {
		t.Fatal("0xD94's make filed no replay")
	}
	a.m.takeOrder(nodes.Order{Class: sendReplayClass, Fields: map[string]expr.Value{stuname.M_transferType: 1, stuname.M_reelID: id}})
	if a.m.potg.sent {
		t.Fatal("a send of kind 1 sent the Play of the Game")
	}
	a.m.takeOrder(nodes.Order{Class: sendReplayClass, Fields: map[string]expr.Value{stuname.M_transferType: 2, stuname.M_reelID: id}})
	for _, p := range ps {
		var announced, candidate bool
		for _, m := range a.boxes[p].sent {
			switch m.id {
			case reel.AnnouncementID:
				announced = announced || m.value["+0x94"] == int64(reel.KindPOTG)
			case reel.CandidateID:
				rec, _ := m.value["+0x78"].(jamcodec.Message)
				who, _ := rec["+0x74"].(jamcodec.Message)
				candidate = rec["+0x10"] == ps[1].heroGUID() && who["+0x0"] == uint64(ps[1].entity) && rec["+0x84"] == int64(id) &&
					rec["+0x90"] == ps[1].Name() && ps[1].Name() != "" && rec["+0x8C"] == true
				// the intro poses the star where its body stood at the play (+0x50), facing its forward (+0x5C), world up (+0x68)
				at, _ := rec["+0x50"].(jamcodec.Message)
				up, _ := rec["+0x68"].(jamcodec.Message)
				fwd, _ := rec["+0x5C"].(jamcodec.Message)
				pose := s.pose
				candidate = candidate && rec["+0x18"] == uint64(potgSkin) && pose != nil && at != nil && at["+0x0"] == pose.At[0] && at["+0x4"] == pose.At[1] &&
					at["+0x8"] == pose.At[2] && up != nil && up["+0x4"] == 1.0 && fwd != nil &&
					math.Abs(math.Hypot(fwd["+0x0"].(float64), fwd["+0x8"].(float64))-1) < 1e-6
			}
		}
		if !announced || !candidate {
			t.Fatalf("%s: 25010 kind 2 %v, 25012 %v", p.Name(), announced, candidate)
		}
	}
}

// potgMoment is one event of a hero graph's 0x1D8 kill chain: the points records and the factor records (m_operation = 1) of
// one kill message's id (parameter 0x0A4000000000035F into var 7407), as STUStatescriptActionScorePOTG ledger orders.
func potgMoment(target uint32, key uint64, id float64, points []float64, factors ...float64) []nodes.Order {
	var orders []nodes.Order
	for _, p := range points {
		orders = append(orders, nodes.Order{Class: stuname.STUStatescriptActionScorePOTG, Source: target, Ledger: []nodes.LedgerEntry{
			{Kind: nodes.LedgerPOTG, Target: target, Key: key, Amount: p, ID: id}}})
	}
	for _, f := range factors {
		orders = append(orders, nodes.Order{Class: stuname.STUStatescriptActionScorePOTG, Source: target, Ledger: []nodes.LedgerEntry{
			{Kind: nodes.LedgerPOTG, Target: target, Key: key, Amount: f, ID: id, Flag: true}}})
	}
	return orders
}

// The moments (potg.go): a factor record multiplies the points of its own kill (same id, same tick) and adds nothing; a
// sharpshooter kill with 0x1D8's growing factor var 176 (1.2 + 0.4 = 1.6: 30 points -> 48) beats an earlier one whose n37
// facing test failed (n61's 0.5: 30 -> 15) and an earlier plain 30; a factor of another id in the same tick leaves a
// moment alone; a factor arriving after the points in the same tick moves a play down again.
func TestPlayOfTheGameFactorsMultiplyTheirOwnKill(t *testing.T) {
	t.Parallel()
	a, ps := deathmatchBench(t, 2, nil)
	a.run(11)
	const sharp = guidname.PotgSharpshooter
	take := func(orders []nodes.Order) {
		for _, o := range orders {
			a.m.takeOrder(o)
		}
	}
	take(potgMoment(ps[0].body, sharp, 7, []float64{30}))
	if s := a.m.potg; s.star != ps[0] || s.score != 30 {
		t.Fatalf("plain kill: star %v score %g, want 30", s.star == ps[0], s.score)
	}
	a.run(9) // past the 8 s window: every play below stands alone
	take(potgMoment(ps[0].body, sharp, 8, []float64{30}))
	if s := a.m.potg; s.score != 30 || s.best.tick == a.m.tick {
		t.Fatalf("an equal later play took the best: score %g", s.score)
	}
	take(potgMoment(ps[0].body, sharp, 8, nil, 0.5)) // n61 after the points of the same kill
	if s := a.m.potg; s.score != 30 || s.best.tick == a.m.tick {
		t.Fatalf("the halved kill: score %g, want the first kill's 30", s.score)
	}
	a.run(9)
	take(potgMoment(ps[1].body, sharp, 9, []float64{30}, 1.6))
	take(potgMoment(ps[1].body, sharp, 10, nil, 0.1)) // another kill's factor: no points of its own
	s := a.m.potg
	if s.star != ps[1] || math.Abs(s.score-48) > 1e-9 || s.best.tick != a.m.tick {
		t.Fatalf("multi-kill factor: star %v score %g, want 48", s.star == ps[1], s.score)
	}
	if got := a.m.potgPlayScore(ps[0].body, sharp, s.best.tick-9*1000/16); got != 15 {
		t.Fatalf("the halved kill's play scores %g, want 15", got)
	}
}

// TestThePlayOfTheGameReckonsAsEveryRecordAndAnchorScanned: over a long match of random records (points, factors, equal
// scores, targets with no star, orders with none), the anchors and the best play are what a scan of every record and every
// anchor gives at every order (potgPlayScore's window start, potgPick's settled best, potgScore's return without a record),
// and so is each player's highlight best (highlightPick), while potgTrim drops the records and anchors no pick reads again: the
// anchors kept are the scan's last ones, and neither slice grows with the match.
func TestThePlayOfTheGameReckonsAsEveryRecordAndAnchorScanned(t *testing.T) {
	t.Parallel()
	a, ps := deathmatchBench(t, 3, nil)
	m := a.m
	var targets []uint32
	for _, p := range ps {
		targets = append(targets, p.body, p.entity)
	}
	targets = append(targets, 0x123456, expr.InvalidEntity) // a target no player is, one no record takes
	var ref struct {
		records []potgRecord
		anchors []potgAnchor
		best    potgRecord
		score   float64
		has     bool
	}
	refScore := func(target uint32, key uint64, tick int) float64 { // potgPlayScore as it was: every record
		type moment struct {
			tick int
			id   string
		}
		points, factors := map[moment]float64{}, map[moment]float64{}
		var order []moment
		for _, q := range ref.records {
			if q.target != target || q.key != key || q.tick <= tick-potgWindowTicks || q.tick > tick {
				continue
			}
			k := moment{q.tick, q.id}
			if _, seen := factors[k]; !seen {
				factors[k] = 1
				order = append(order, k)
			}
			if q.factor {
				factors[k] *= q.amount
			} else {
				points[k] += q.amount
			}
		}
		score := 0.0
		for _, k := range order {
			score += points[k] * factors[k]
		}
		return score
	}
	rng := rand.New(rand.NewPCG(7, 11))
	points := []float64{0, 5, 10, 25, 30, 50}
	factors := []float64{0.5, 1.2, 1.3, 1.6}
	tick, orders, moved := m.tick, 0, 0
	// two matches: points as they are (equal scores), then points that grow, so a play of this tick is often the best and a
	// later factor of the same tick takes it back below an earlier one
	for _, rising := range []bool{false, true} {
		m.potg, m.top, ref.records, ref.anchors, ref.has = potgState{}, highlightState{}, nil, nil, false
		most := 0 // the most records and anchors kept at once
		for i := range 6000 {
			tick += 1 + rng.IntN(4)
			m.tick = tick
			for range rng.IntN(4) {
				var o nodes.Order
				for range rng.IntN(4) {
					e := nodes.LedgerEntry{Kind: nodes.LedgerPOTG, Target: targets[rng.IntN(len(targets))], Key: uint64(1 + rng.IntN(2)), ID: rng.IntN(3)}
					if rng.IntN(5) == 0 {
						e.Flag, e.Amount = true, factors[rng.IntN(len(factors))]
					} else if e.Amount = points[rng.IntN(len(points))]; rising {
						e.Amount *= 1 + float64(i)/50
					}
					if rng.IntN(8) == 0 {
						e.Kind = nodes.LedgerPoints
					}
					o.Ledger = append(o.Ledger, e)
				}
				m.potgScore(o)
				m.highlightPick() // as takeOrder: its folded anchors are the ones potgTrim may drop
				orders++
				for _, e := range o.Ledger { // the reckoning as it was
					if e.Kind != nodes.LedgerPOTG || !expr.ValidEntity(e.Target) {
						continue
					}
					r := potgRecord{tick: tick, target: e.Target, key: e.Key, amount: e.Amount, id: fmt.Sprint(e.ID), factor: e.Flag}
					ref.records = append(ref.records, r)
					score, found := refScore(r.target, r.key, r.tick), false
					for i := len(ref.anchors) - 1; i >= 0 && ref.anchors[i].rec.tick == r.tick; i-- {
						if x := &ref.anchors[i]; x.rec.target == r.target && x.rec.key == r.key {
							x.score, found = score, true
							break
						}
					}
					if !found {
						ref.anchors = append(ref.anchors, potgAnchor{rec: r, score: score, star: m.potgStar(r.target)})
					}
				}
				var best *potgAnchor
				stars := map[*Player]*potgAnchor{} // each player's highlight best: his highest scored anchor, the earliest of equal ones
				for i := range ref.anchors {
					if x := &ref.anchors[i]; x.star != nil && (best == nil || x.score > best.score) {
						best = x
					}
					if x := &ref.anchors[i]; x.star != nil && x.score > 0 && (stars[x.star] == nil || x.score > stars[x.star].score) {
						stars[x.star] = x
					}
				}
				if best != nil && best.rec != ref.best {
					moved++
				}
				if best != nil {
					ref.best, ref.score, ref.has = best.rec, best.score, true
				}
				s := &m.potg
				if len(s.anchors) > len(ref.anchors) || s.has != ref.has || s.best != ref.best || math.Float64bits(s.score) != math.Float64bits(ref.score) {
					t.Fatalf("order %d at tick %d: %d anchors, best %+v score %g; scanned %d anchors, best %+v score %g", orders, tick,
						len(s.anchors), s.best, s.score, len(ref.anchors), ref.best, ref.score)
				}
				kept := ref.anchors[len(ref.anchors)-len(s.anchors):]
				for i, x := range kept {
					if y := s.anchors[i]; y.rec != x.rec || y.star != x.star || math.Float64bits(y.score) != math.Float64bits(x.score) {
						t.Fatalf("order %d: anchor %d scores %g, scanned %g", orders, i, y.score, x.score)
					}
				}
				most = max(most, len(s.records), len(s.anchors))
				for _, p := range ps {
					pl, best := m.top.playFor(p), stars[p]
					if (best != nil) != (pl != nil && pl.has) || best != nil && (pl.best.rec != best.rec || math.Float64bits(pl.best.score) != math.Float64bits(best.score)) {
						t.Fatalf("order %d: %s's highlight best %+v; scanned %+v", orders, p.Name(), pl, best)
					}
				}
			}
		}
		if len(ref.records) < 5000 || !ref.has {
			t.Fatalf("%d records, best %v: the test sees too little", len(ref.records), ref.has)
		}
		if most > len(ref.records)/4 { // a window's records are a few hundred; all kept, they were about 10000
			t.Fatalf("up to %d records or anchors kept of %d: the ledger grows with the match", most, len(ref.records))
		}
	}
	if moved < 100 {
		t.Fatalf("the best play moved %d times: the test sees too little", moved)
	}
	t.Logf("%d orders, the best moved %d times; the last match: %d records, %d anchors, best %+v score %g", orders, moved,
		len(ref.records), len(ref.anchors), ref.best, ref.score)
}

// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package e2e

import (
	"fmt"
	"maps"
	"math"
	"slices"

	"openwatch/internal/game/mapobjs"
	"openwatch/internal/game/script/decode"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/server"
	"openwatch/internal/game/stu/stuname"
)

// The escort bar shows how far a payload has come. The client draws it from variables of the cart's own statescript (graph 0x1225,
// presenter state 119; CODE: the client's update 0x9eac30). No graph writes the marks and the distance: they are outputs of the
// cart's route state, so a client has them only when the server sends them.
const (
	barMarks    = 0x1D9E // CheckpointDistances: where the phases end, as shares of the route
	barDistance = 0x1DF  // Distance: the metres travelled
	barTotal    = 0x1D9F // TotalDistance: the route's length
	barProgress = 0x1F3  // the share of the route travelled

	barMarkNear = 1e-4 // the wire carries the marks as 32-bit floats
	barMaxLines = 60   // the report's lines for each payload and client
)

// payloadBar is a payload of the run with the marks its bar must have, in phase order.
type payloadBar struct {
	object mapobjs.Object
	marks  []float64
}

// payloads lists what the run's clients must see an escort bar for. A payload without phase ends has no marks to check.
func (r *run) payloads() []payloadBar {
	var bars []payloadBar
	table := r.s.deps.Objects
	for _, o := range table.Objects(r.spec.MapGUID, r.spec.ModeGUID) {
		cfg, ok := table.PayloadConfig(r.spec.MapGUID, r.spec.ModeGUID, o, mapobjs.Config{})
		if !ok || len(cfg.PhaseEnds) == 0 || cfg.Route.Path.Length() <= 0 {
			continue
		}
		bar := payloadBar{object: o}
		for _, phase := range slices.Sorted(maps.Keys(cfg.PhaseEnds)) {
			bar.marks = append(bar.marks, float64(cfg.PhaseEnds[phase])/float64(cfg.Route.Path.Length()))
		}
		bars = append(bars, bar)
	}
	return bars
}

// cartValue is a variable of an entity's statescript as a client has it: the entity's own (instance 0), else that of the lowest
// instance that has one; nil when none has.
func cartValue(b *decode.ClientBody, id int) expr.Value {
	var value expr.Value
	from := math.MaxInt
	for key, v := range b.Vars {
		if key[1] != id {
			continue
		}
		if key[0] == 0 {
			return v
		}
		if key[0] < from {
			value, from = v, key[0]
		}
	}
	return value
}

// checkPayloadBar is the rule payload_bar: what each client is sent of a payload draws a true escort bar.
func (rep *report) checkPayloadBar(bars []payloadBar) *rule {
	r := &rule{name: "payload_bar", client: fmt.Sprintf("the escort bar (graph 0x1225, presenter state 119, drawn by 0x9eac30) needs of the cart's statescript a mark for each phase end (0x%X, shares of the route), the metres travelled (0x%X) and the route's length (0x%X), in step with the progress (0x%X); the marks and the metres are outputs of %s that no graph writes, so only the server can give them (live 2026-10-17, King's Row: neither was sent, so the bar had no mark and its marker stood still)", barMarks, barDistance, barTotal, barProgress, stuname.STUStatescriptStateParametricMoveTo)}
	for _, bar := range bars {
		for _, g := range rep.games {
			rep.judgeBar(r, bar, g)
		}
	}
	return r
}

// judgeBar judges one payload's bar as one client got it.
func (rep *report) judgeBar(r *rule, bar payloadBar, g *game) {
	entity := bar.object.Entity()
	if g.World[entity] == nil {
		r.cannot(g.name, "%s: no entity %08X in this client's world, so the payload has no bar to judge", g.name, entity)
		return
	}
	var graphs []int
	for _, o := range bar.object.Graphs {
		graphs = append(graphs, o.Index)
	}
	marked, moved, measured := false, false, false
	lines, lastMarks, lastTen := 0, "", 0
	err := rep.bodyChunks(g, entity, func(d *decode.Decoder) (*decode.ClientBody, error) { return d.NewClientBody(graphs), nil }, func(tick int, b *decode.ClientBody) {
		r.checked++
		marks, _ := cartValue(b, barMarks).(expr.Array)
		distance, total, progress := expr.Float(cartValue(b, barDistance)), expr.Float(cartValue(b, barTotal)), expr.Float(cartValue(b, barProgress))
		if len(marks) > 0 && !marksAre(marks, bar.marks) {
			r.fail("%s, tick %d: the payload %08X has the marks %v, its phases end at %v", g.name, tick, entity, marks, bar.marks)
		}
		if off := math.Abs(distance - progress*total); total > 0 && distance > 0 && off > 0.002*total+0.01 {
			r.fail("%s, tick %d: the payload %08X is at %.3f m, but its progress %.5f of %.3f m is %.3f m", g.name, tick, entity, distance, progress, total, progress*total)
		}
		marked, moved, measured = marked || len(marks) > 0, moved || progress > 0, measured || distance > 0

		text := "not sent"
		if len(marks) > 0 {
			text = fmt.Sprint(marks)
		}
		ten := int(distance / 10)
		if (text != lastMarks || ten != lastTen) && lines < barMaxLines {
			lines++
			rep.barLines = append(rep.barLines, fmt.Sprintf("%7.2f s  %s  %08X  marks %s, distance %.2f m, total %.2f m, progress %.4f",
				float64(tick)*server.TickSeconds, g.name, entity, text, distance, total, progress))
		}
		lastMarks, lastTen = text, ten
	})
	if err != nil {
		r.fail("%s: the payload %08X: a chunk the client cannot read: %v", g.name, entity, err)
	}
	switch {
	case !marked && !moved:
		r.cannot(g.name, "%s: the payload %08X never began to move", g.name, entity)
	case !marked:
		r.fail("%s: the payload %08X moved, but its bar never had a mark", g.name, entity)
	case moved && !measured:
		r.fail("%s: the payload %08X moved, but its distance stayed 0", g.name, entity)
	case !moved:
		r.cannot(g.name+" distance", "%s: the payload %08X had its marks but did not move, so its distance was not judged", g.name, entity)
	}
}

// marksAre reports whether a client's marks are the expected ones. What is no number is NaN, which is near nothing.
func marksAre(marks expr.Array, want []float64) bool {
	return slices.EqualFunc(marks, want, func(mark expr.Value, w float64) bool {
		return math.Abs(expr.ToFloat(mark, math.NaN())-w) <= barMarkNear
	})
}

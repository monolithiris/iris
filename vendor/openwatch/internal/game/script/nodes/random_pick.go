// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package nodes

import (
	"math"

	"openwatch/internal/game/script/data"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/runtime"
	"openwatch/internal/game/stu/stuname"
)

// randomPick is STUStatescriptStateArrayShuffle: a draw from a shuffled deck. From the entries of
// m_array (a map by key, or a list) it puts m_outputArrayCount of them (1 when it names none; clamped at 0) into the variable
// m_out_Value, starting at the position m_index names in a shuffled order of the entries: the graph advances m_index by what
// it drew, so each draw continues the deck, and when the position leaves the deck (or the list changed size) the order is
// shuffled again and the deck starts at the position asked.
//
// m_smartShuffle keeps a card from coming up twice in a row across a reshuffle: with it the first two thirds of the order are
// shuffled first, then everything from one third in (at least the first card past index 0), so the cards that ended the
// last deck are not the ones that start the next. A request for more than half of the deck with it set always reshuffles.
//
// The begin forgets the order (the client sets its length and its position to none), so the first refresh shuffles. The
// order is a draw from the instance's random source (the client's own is not the server's: the draw is not the client's).
//
// Evidence: CODE the client's refresh; MEASURED
// its use in the elimination graphs (0xD0B and its freeze/thaw copy 0x1A59, 0x112A): a team's pick of N players of a list
// with the position in a variable the graph advances, and its output a list that a BooleanSwitch and a message read.
type randomPick struct {
	runtime.Base
	order []int
	base  int
}

func (p *randomPick) OnBegin() {
	p.order, p.base = nil, math.MinInt32
	p.refresh()
}

func (p *randomPick) DependencyChanged() { p.refresh() }

// deck is the entries of m_array as a list, and whether they came as a map.
func (p *randomPick) deck() (entries []expr.MapItem, isMap bool) {
	switch v := p.EvalFieldRef(stuname.M_array, true).(type) {
	case expr.Map:
		return v.Items, true
	case expr.Array:
		for k, item := range v {
			entries = append(entries, expr.MapItem{Key: k, Value: item})
		}
	}
	return entries, false
}

func (p *randomPick) refresh() {
	if !p.Active {
		return
	}
	entries, isMap := p.deck()
	n := len(entries)
	changed := false
	if len(p.order) != n {
		p.order = make([]int, n)
		for k := range p.order {
			p.order[k] = k
		}
		changed = true
	}
	start := 0
	if cfg := p.Field("m_index"); cfg != nil {
		start = expr.Int(p.Evaluate(cfg, true))
	}
	count := 1
	if cfg := p.Field(stuname.M_outputArrayCount); cfg != nil {
		count = expr.Int(p.Evaluate(cfg, true))
	}
	count = max(count, 0)
	spread := data.Truthy(p.Field(stuname.M_smartShuffle))
	big := spread && count > n/2
	var picked []expr.MapItem
	for n > 0 && count > 0 {
		switch {
		case changed:
			p.redeal(false, n, start)
		case big, start < p.base || start-p.base >= n:
			p.redeal(spread, n, start)
		}
		picked = append(picked, entries[p.order[start-p.base]])
		count--
		start++
		changed, big = false, false
	}
	target, ok := expr.Lvalue(p.Field(stuname.M_out_Value))
	if !ok {
		return
	}
	if isMap {
		p.Inst.Write(target, true, expr.Map{Items: picked})
		return
	}
	list := make(expr.Array, len(picked))
	for k, item := range picked {
		list[k] = item.Value
	}
	p.Inst.Write(target, true, list)
}

// spreadFrom is where the second shuffle of a spread deck starts: one place in (never past the end), and not before a
// third of the deck.
func (p *randomPick) spreadFrom(n int) int {
	from := min(1, n-1)
	return max(from, n/3)
}

// redeal shuffles the order again for a draw at start: with spread the first two thirds first, then from the point
// spreadFrom gives; without it the whole deck.
func (p *randomPick) redeal(spread bool, n, start int) {
	from := 0
	if spread {
		p.shuffle(0, 2*n/3)
		from = p.spreadFrom(n)
	}
	p.shuffle(from, n)
	p.base = start
}

// shuffle is a Fisher-Yates shuffle of order[from:to] by the instance's random source.
func (p *randomPick) shuffle(from, to int) {
	rnd := p.Inst.Context(nil).Rand()
	if rnd == nil {
		return
	}
	for k := to - 1; k > from; k-- {
		j := from + rnd.IntRange(0, k-from)
		p.order[k], p.order[j] = p.order[j], p.order[k]
	}
}

func registerRandomPick(r *runtime.Registry) {
	r.State(func(s *runtime.State) runtime.Hooks { return &randomPick{Base: runtime.Base{State: s}} }, stuname.STUStatescriptStateArrayShuffle)
}

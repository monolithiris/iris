// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package workshop

import (
	"strings"

	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/runtime"
)

// Local Player is each client's own player: stock sends a presentation's parameters as CGLogic expressions that every client
// evaluates itself. The server sends values, so a Create action whose parameters read Local Player runs once per player
// (viewerCall), with Local Player that player and its visible-to cut down to that player alone when it holds them. The
// parkour's goal flag, its "Objective" text, the bot arrows and the hint HUD (`Local Player.currentGoalCoords ? Local Player
// : Null`) were visible to no one: Local Player was Null (live 2026-11-09).
// shortcut: a copy is made for each player present (and each that joins later) but not destroyed when its player leaves, and
// Last Created Entity / Last Text ID name the last copy; upgrade if a script destroys such a presentation by its id.

// localPlayer is the value Local Player (Event.LocalPlayer; Null outside a viewer's copy).
type localPlayer struct{}

func (localPlayer) Eval(ev Event) expr.Value { return expr.Entity{ID: ev.LocalPlayer} }

// visibleFor is a viewer copy's visible-to: its viewer when the action's own visible-to holds it, else Null.
type visibleFor struct {
	of     Value
	viewer uint32
}

func (v visibleFor) Eval(ev Event) expr.Value {
	for _, e := range entitiesOfValue(v.of.Eval(ev)) {
		if e == v.viewer {
			return expr.Entity{ID: v.viewer}
		}
	}
	return expr.Entity{}
}

// readsLocal reports whether a value reads Local Player.
func readsLocal(v Value) bool {
	switch x := v.(type) {
	case localPlayer:
		return true
	case evalOnce:
		return readsLocal(x.arg)
	case call:
		return anyReadsLocal(x.args)
	case lazyCall:
		return anyReadsLocal(x.args)
	case VarRead:
		return x.Of != nil && readsLocal(x.Of)
	}
	return false
}

func anyReadsLocal(vs []Value) bool {
	for _, v := range vs {
		if readsLocal(v) {
			return true
		}
	}
	return false
}

// viewerCall is a Create action that reads Local Player, run once for each player (served).
type viewerCall struct {
	c      Call
	ev     Event
	player Player
	served map[uint32]bool
}

// pendingCopy is a viewer copy's instance until its graph is done (Player.done), then finish keeps or drops it.
type pendingCopy struct {
	inst   *runtime.Instance
	player Player
}

// viewerAction takes a Create action whose parameters read Local Player (false: not one).
func (x *Executor) viewerAction(name string, c Call, ev Event, p Player, frame int) bool {
	if !strings.HasPrefix(name, "Create ") || len(c.Args) == 0 || !anyReadsLocal(c.Args) {
		return false
	}
	x.viewers = append(x.viewers, &viewerCall{c: c, ev: ev, player: p, served: map[uint32]bool{}})
	x.serveViewers(frame, ev.Players)
	return true
}

// serveViewers launches every viewer call's copy for each player it has none for, and finishes the copies that are done.
func (x *Executor) serveViewers(frame int, ids []uint32) {
	for _, vc := range x.viewers {
		for _, id := range ids {
			if vc.served[id] {
				continue
			}
			vc.served[id] = true
			c := vc.c
			c.Args = append([]Value{visibleFor{of: c.Args[0], viewer: id}}, c.Args[1:]...)
			ev := vc.ev
			ev.LocalPlayer, ev.Players = id, ids
			driven := vc.player.Actions != nil && vc.player.Driven
			if inst := x.launchOn(vc.player.actions(), !driven, frame, c, ev); inst != nil {
				x.copies = append(x.copies, pendingCopy{inst: inst, player: vc.player})
			}
		}
	}
	kept := x.copies[:0]
	for _, pc := range x.copies {
		if pc.inst.Held() && !pc.player.done(pc.inst) {
			kept = append(kept, pc)
			continue
		}
		if pc.inst.Held() {
			x.finish(pc.player, pc.inst)
		}
	}
	x.copies = kept
}

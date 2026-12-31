// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package e2e

import (
	"fmt"

	"openwatch/internal/game/guidname"
	"openwatch/internal/game/script/decode"
	"openwatch/internal/game/script/graph"
	"openwatch/internal/game/world"
)

// readChunks reads every entity's chunks of a game, as its client's queue and body would.
// An entity the graph data does not give is listed unknown, not read. The game mode entity of 003:16B2 is read against an empty
// body: the definition's m_componentMap is empty (studump.sh 003:16B2: no STUStatescriptComponent), so the client builds no
// graph at its create and holds no record until the first full frame (sc3).
//
// The bodies an entity's create makes are built of the graphs initialGraphs gives.
func (rep *report) readChunks(g *game, r *rule) {
	d := &decode.Decoder{Codecs: rep.s.deps.Encoder.Codecs, Graphs: rep.s.deps.Graphs}
	placed := map[uint32][]int{}
	for _, o := range rep.s.deps.Objects.Objects(rep.spec.MapGUID, rep.spec.ModeGUID) {
		for _, run := range o.Graphs {
			placed[o.Entity()] = append(placed[o.Entity()], run.Index)
		}
	}
	queues := map[uint32]*chunkQueue{}
	unknown := map[uint32]string{} // why an entity has no body
	broken := map[uint32]bool{}    // a chunk failed: the copies differ until the next create
	for _, f := range g.frames {
		for _, e := range f.frame.Entities {
			switch e.Op {
			case world.OpCreate:
				delete(queues, e.Entity)
				delete(unknown, e.Entity)
				delete(broken, e.Entity)
				graphs, why := rep.initialGraphs(e.Entity, e.Create.Placeable, e.Create.Definition, placed)
				if graphs == nil {
					unknown[e.Entity] = why
					break
				}
				q := &chunkQueue{}
				q.reset(d.NewClientBody(graphs))
				queues[e.Entity] = q
			case world.OpDestroy:
				delete(queues, e.Entity)
				delete(unknown, e.Entity)
				delete(broken, e.Entity)
			}
			if e.Chunk == nil || broken[e.Entity] {
				continue
			}
			q := queues[e.Entity]
			if q == nil {
				why := unknown[e.Entity]
				if why == "" {
					why = "an entity with no create"
				}
				r.cannot(why, "%s, tick %d: entity %08X's chunk is not read: %s", g.name, f.tick, e.Entity, why)
				continue
			}
			r.checked++
			if _, err := q.take(e.Chunk); err != nil {
				r.fail("%s, tick %d: entity %08X's chunk: %v", g.name, f.tick, e.Entity, err)
				broken[e.Entity] = true
			}
		}
	}
}

// initialGraphs are the graphs the client builds at an entity's create, or why they are not known (nil graphs).
func (rep *report) initialGraphs(entity uint32, placeable bool, definition uint64, placed map[uint32][]int) ([]int, string) {
	if placeable {
		if graphs, ok := placed[entity]; ok {
			return graphs, ""
		}
		return nil, "a placeable that is no map object"
	}
	if definition == guidname.EntityGameMode {
		return []int{}, "" // no component at all in the data (readChunks)
	}
	store := rep.s.deps.Graphs
	body, ok := store.Bodies()[definition]
	if !ok {
		var def graph.Entity
		def, ok = store.EntityDef(definition)
		body = def.Body
	}
	if !ok {
		return nil, fmt.Sprintf("no graph data for definition %016X", definition)
	}
	out := []int{}
	for _, g := range body.Graphs {
		out = append(out, g.Graph)
	}
	return out, ""
}

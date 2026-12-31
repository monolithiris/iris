// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package app

import (
	"sync"
	"sync/atomic"

	"openwatch/internal/game/guidname"
	"openwatch/internal/game/script/data"
	"openwatch/internal/game/script/graph"
	"openwatch/internal/game/stu/graphmap"
	"openwatch/internal/game/stu/schema"
	"openwatch/internal/logx"
)

// graphNames is how the log names a graph (guidname.Label): by the hero whose body loads it, and, once the install's kits
// are read (readKits), by the ability too, "Doomfist: Seismic Slam": the one loadout record (09E) of the hero's kit the
// graph references. A graph more than one hero loads has no name; one that references none of its hero's loadouts, or
// several, has the hero's. The names are the install's, read at run time.
type graphNames struct {
	store  *graph.Store
	owners map[int]graph.Body
	kits   atomic.Pointer[map[uint64]map[uint64]string] // hero -> loadout -> its name
	named  sync.Map                                     // graph index -> its name, once the kits are read
}

func newGraphNames(store *graph.Store) *graphNames {
	n := &graphNames{store: store, owners: map[int]graph.Body{}}
	shared := map[int]bool{}
	for _, b := range store.Bodies() {
		if b.Name == "" {
			continue
		}
		indexes := append([]int{b.Manager}, b.Weapons...)
		for _, g := range b.Graphs {
			indexes = append(indexes, g.Graph)
		}
		for _, i := range indexes {
			if o, ok := n.owners[i]; ok && o.Name != b.Name {
				shared[i] = true
			}
			if i != graph.NoGraph {
				n.owners[i] = b
			}
		}
	}
	for i := range shared {
		delete(n.owners, i)
	}
	return n
}

// name is the graph's name in the log, false for a graph no single hero loads.
func (n *graphNames) name(index int) (string, bool) {
	owner, ok := n.owners[index]
	if !ok {
		return "", false
	}
	kits := n.kits.Load()
	if kits == nil {
		return owner.Name, true
	}
	if v, ok := n.named.Load(index); ok {
		return v.(string), true
	}
	name := owner.Name
	if ability := n.ability(index, (*kits)[owner.Hero]); ability != "" {
		name += ": " + ability
	}
	n.named.Store(index, name)
	return name, true
}

// ability is the name of the one loadout of the kit the graph references, "" for none or several. A graph the log names is
// one a match runs, so it is decoded already.
func (n *graphNames) ability(index int, kit map[uint64]string) string {
	g := n.store.Graph(index)
	if g == nil || len(kit) == 0 {
		return ""
	}
	found := map[uint64]bool{}
	var walk func(v any)
	walk = func(v any) {
		switch x := v.(type) {
		case data.Object:
			for _, f := range x {
				walk(f)
			}
		case data.List:
			for _, f := range x {
				walk(f)
			}
		default:
			if guid := data.GUID(v); kit[guid] != "" {
				found[guid] = true
			}
		}
	}
	walk(g.Fields)
	for _, node := range g.Nodes {
		walk(node.Fields)
	}
	if len(found) != 1 {
		return ""
	}
	for guid := range found {
		return kit[guid]
	}
	return ""
}

// readKits reads the kits of the heroes whose graphs the log names from the install, in the background of the start: a
// server with no install keeps the heroes' names alone.
func (srv *Server) readKits(names *graphNames, log logx.Logger) {
	p := srv.installReader()
	p.mu.Lock()
	defer p.mu.Unlock()
	if err := p.open(); err != nil {
		log.Infof("[game] the log names graphs by hero alone: %v", err)
		return
	}
	kits := names.kitsOf(p.src, p.reg)
	names.kits.Store(&kits)
}

// kitsOf reads the kits of the heroes whose graphs the log names: hero -> loadout -> its name.
func (n *graphNames) kitsOf(src graphmap.Source, reg *schema.Registry) map[uint64]map[uint64]string {
	m := graphmap.NewMapper(reg)
	kits := map[uint64]map[uint64]string{}
	for _, b := range n.owners {
		if _, ok := kits[b.Hero]; ok {
			continue
		}
		kit, err := m.Kit(src, b.Hero)
		if err != nil {
			continue // a hero record the install does not hold: its graphs keep the hero's name
		}
		kits[b.Hero] = map[uint64]string{}
		for _, l := range kit {
			kits[b.Hero][l.GUID] = l.Name
		}
	}
	return kits
}

// nameGraphs has the log name graphs by hero now and by ability once the install's kits are read.
func (srv *Server) nameGraphs(store *graph.Store, log logx.Logger) {
	names := newGraphNames(store)
	guidname.SetGraphNamer(names.name)
	go srv.readKits(names, log)
}

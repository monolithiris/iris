// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"slices"

	"openwatch/internal/bits"
	"openwatch/internal/game/script/driver"
	"openwatch/internal/game/script/graph"
	"openwatch/internal/game/script/runtime"
	"openwatch/internal/game/statescript"
	"openwatch/internal/game/world"
)

const practiceGuideGraph = 0x0BD6

// Keep the Practice Range's owner full frame on the same stream as the guide's subsequent remote deltas.
func (p *Player) queuePracticeModeFrame(frame *bits.Writer) bool {
	mr := p.modeRemote
	if mr == nil || !mr.practice || mr.gaveUp {
		return false
	}
	if mr.stream.Last() == 0 {
		// The driver's snapshots here track only the guide. The owner frame already covers the two fixed UI records.
		p.out.QueueEntities([]*world.EntityUpdate{mr.stream.Full(frame, &driver.Snapshot{})})
	}
	return true
}

func practiceGuidePlays(comp *runtime.Component, plays []runtime.Play) []runtime.Play {
	return slices.DeleteFunc(plays, func(play runtime.Play) bool {
		inst := comp.Instance(play.Instance)
		return inst == nil || inst.Graph.Index != practiceGuideGraph
	})
}

// The compatibility full frame uses wire instance 1 for 13C0 and 2 for 0CB6. Keep the guide's actual instance and
// authored parent state on 13C0. A remote delta can create or remove that child without touching the root's owner states.
func practiceGuideSnapshot(snap *driver.Snapshot, guide *graph.Graph) *driver.Snapshot {
	out := &driver.Snapshot{K: snap.K, Instances: map[int]driver.InstanceInfo{}}
	for id, info := range snap.Instances {
		if info.Graph == practiceGuideGraph && id > 2 && info.Parent != nil && info.Parent[0] == 1 {
			out.Instances[id] = info
		}
	}
	if len(out.Instances) == 0 {
		return out
	}
	for _, entry := range snap.Vars.Flat() {
		owner, id := entry.Key[0], entry.Key[1]
		_, local := out.Instances[owner]
		if !local && (owner != 0 || !slices.ContainsFunc(guide.SyncVars, func(v graph.SyncVar) bool {
			return v.Scope == graph.EntityScope && v.Var == id
		})) {
			continue
		}
		// A binding's source must also be on the client. Where a source graph is private, send the sampled value.
		if len(entry.Value.Bindings) != 0 {
			entry.Value.Bindings = slices.DeleteFunc(slices.Clone(entry.Value.Bindings), func(b statescript.Binding) bool {
				_, public := out.Instances[b.Instance]
				return !public
			})
		}
		out.Vars.Put(entry.Key, entry.Value)
	}
	for _, entry := range snap.States.Flat() {
		if _, ok := out.Instances[entry.Key[0]]; ok {
			out.States.Put(entry.Key, entry.Value)
		}
	}
	return out
}

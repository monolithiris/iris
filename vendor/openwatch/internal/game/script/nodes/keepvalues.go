// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package nodes

import (
	"openwatch/internal/game/script/data"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/graph"
	"openwatch/internal/game/script/runtime"
	"openwatch/internal/game/stu/stuname"
)

// keepValuesClass is STUStatescriptStateReloader "Keep values". Stock slots:
// - begin: slot 55 puts the state on its world's list (+0xc40), then clears the two plug flags (+0x1c0).
// - tick slot 28 (keeps itself ticking, (1)): looks up an entry kept for this state (64-bucket
// table of slot 58's component); found: writes entry value i into m_vars[i].m_out_VarToLoadInto (i < min(count,
// len(m_vars))), drops the entry and, unless m_varsWereLoadedSubgraphPlug already runs (+0x1c1), exits m_varsWereNotLoadedSubgraphPlug and follows
// m_varsWereLoadedSubgraphPlug; not found: unless m_varsWereNotLoadedSubgraphPlug already runs (+0x1c0), exits m_varsWereLoadedSubgraphPlug and follows m_varsWereNotLoadedSubgraphPlug.
// - end: exits whichever of the two runs.
//
// The tick also writes m_out_GameReloadCount (int) and m_out_WasHotReload (bool) from slot 57's component; that component is not modelled, so
// those two are left alone (every instance in the cache leaves them nil).
const keepValuesClass = stuname.STUStatescriptStateReloader

// ValueKeeper is a world that holds values kept for a "Keep values" state (STUStatescriptStateReloader): TakeKeptValues hands them over
// once and forgets them. A world without one has nothing kept, the stock "not found" path.
type ValueKeeper interface {
	TakeKeptValues(entity uint32, node *graph.Node) ([]expr.Value, bool)
}

type keepValues struct {
	runtime.Base
	missing, kept bool // +0x1c0: m_varsWereNotLoadedSubgraphPlug runs; +0x1c1: m_varsWereLoadedSubgraphPlug runs
}

func registerKeepValues(r *runtime.Registry) {
	r.State(func(s *runtime.State) runtime.Hooks { return &keepValues{Base: runtime.Base{State: s}} }, keepValuesClass)
}

func (k *keepValues) OnBegin() {
	k.missing, k.kept = false, false
	k.Ticks()
	k.service()
}

func (k *keepValues) Tick() { k.service() }

func (k *keepValues) service() {
	var values []expr.Value
	found := false
	if w, ok := k.Inst.Comp.World.(ValueKeeper); ok {
		values, found = w.TakeKeptValues(k.Inst.Comp.Entity, k.Node)
	}
	if found {
		vars := data.Lst(k.Field("m_vars"))
		for i := 0; i < len(vars) && i < len(values); i++ {
			entry, _ := vars[i].(data.Object)
			target, ok := expr.Dynamic(entry[stuname.M_out_VarToLoadInto])
			k.Inst.Write(target, ok, values[i])
		}
		if !k.kept {
			k.exit(stuname.M_varsWereNotLoadedSubgraphPlug, &k.missing)
			k.Inst.Follow(k.Node, stuname.M_varsWereLoadedSubgraphPlug, k.State)
			k.kept = true
		}
		return
	}
	if !k.missing {
		k.exit(stuname.M_varsWereLoadedSubgraphPlug, &k.kept)
		k.Inst.Follow(k.Node, stuname.M_varsWereNotLoadedSubgraphPlug, k.State)
		k.missing = true
	}
}

func (k *keepValues) exit(plug string, running *bool) {
	if *running {
		k.Inst.ExitSubgraph(k.Node, plug)
		*running = false
	}
}

func (k *keepValues) OnEnd(finished bool) {
	k.exit(stuname.M_varsWereNotLoadedSubgraphPlug, &k.missing)
	k.exit(stuname.M_varsWereLoadedSubgraphPlug, &k.kept)
}

func (k *keepValues) Payload() runtime.Payload {
	return runtime.Payload{"missing": k.missing, "kept": k.kept}
}

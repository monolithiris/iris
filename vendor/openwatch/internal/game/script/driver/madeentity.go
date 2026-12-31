// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package driver

import (
	"slices"
	"sync"

	"openwatch/internal/game/script/data"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/graph"
	"openwatch/internal/game/script/runtime"
	"openwatch/internal/game/stu/stuname"
)

// A projectile volley the owner's client runs itself (its prediction byte m_localPrediction set: the volley update runs it on
// the owner's client, census.Classify) writes the entity it made into its made-entity variable (m_out_ProjectileID, +0x200) on the
// owner's client: the callback, called from the projectile spawn after the frame's Statescript update, queues
// the write through (a kind-4 event at the component's clock, drained at the next update's first stop). The id is
// the client's own: its allocator's lease id for the frame of the shot (projectiles.LeaseIDs, the id the server's
// confirmation creates). The server's variable names its own entity (nodes.WeaponVolley.madeEntity, combat's madeEntityVar),
// which its graphs need (they ask whether it exists, they send it messages).
//
// That write is in none of the client's records: the undo before a confirmation leaves it, and the re-run (which spawns no
// projectile) writes it again nowhere (p110_pingrb rows: the client holds the id at a CmFD 14 frames before its shot at 230 ms;
// Mei's 0x64A n33 zeroes #5875 at the volley's begin, so the re-run of the shot's frame left 0 there until a chunk carried the
// id). So the owner's frames carry the variable as the client wrote it: the server's entity is given as the owner's id of it
// (runtime.Component.SetOwnerID, combat.ownersID); any other value (0 from a SetVar, a number) goes as the server holds it; an
// entity the owner's client holds no id of known to the server (Doomfist's 0xD0A shell: no leased shot here, so the client's id is
// unknown) is kept from it (the server's own id would be another entity there: sent, it changed
// the variable again a round trip after each shot and ran its watchers on the client only, Doomfist's 0xD0A n66 -> Wait n68,
// DLL slot i10n64, 81 one-row real episodes in dll-game1-20261103-161746; 4b86829a kept every value from the owner). A
// variable the server never wrote goes as nothing, as before: a chunk from before the shot cannot know of it (9ca1c8cb sent
// none in every owner frame and took the client's projectile away from its present until the id came, 20261103-163113 3213).
// A volley the owner's client does not run (sync 1 without the byte: the server's entity is the one drawn, Orisa's Halt orb
// 0x0CCC) is no owner's: its variable goes as any other. Sync 3 without the byte (also run by the client) is not read here: no
// volley of the install with a projectile entity is known to be one.

var ownersMadeCache sync.Map // *graph.Graph -> []int

// ownersMadeVars are the instance variables the graph's owner-run projectile volleys write their made entity to.
func ownersMadeVars(g *graph.Graph) []int {
	if known, ok := ownersMadeCache.Load(g); ok {
		return known.([]int)
	}
	var ids []int
	for _, n := range g.Nodes {
		if n == nil || n.Class != volleyClass || n.Field("m_projectileEntity") == nil || !data.Truthy(n.Field(stuname.M_localPrediction)) {
			continue
		}
		if ref, ok := expr.Lvalue(n.Field(stuname.M_out_ProjectileID)); ok && ref.Scope == expr.InstanceScope {
			ids = append(ids, ref.ID)
		}
	}
	ownersMadeCache.Store(g, ids)
	return ids
}

var watchedMadeCache sync.Map // *graph.Graph -> bool

// watchesMade reports whether the instance's graph watches the made-entity variable of an owner-run projectile volley
// (ownersMadeVars) with a watch state (STUStatescriptStateWatch, m_watchedVal). The client's write of it comes from the projectile spawn,
// which its replay does not run, so a C = 1 frame with a CmFD before a shot that it applies after the shot undoes what the
// watcher began, and the replay never begins it again: Doomfist's 0xD0A n66 -> the 0.05 s Wait n68 (DLL slot i10n64). LIVE
// 2026-11-14 18:09 at OW174_NET_SIM 100,15,0.01 (primary held, state trace): the server's n68 began at 1896, 1916, 1937, 1958,
// 2019 and 2081, and the client logged n68 1/0 at the C = 1 frames of CmFD 1894, 1910, 1931, 1953, 2012 and 2075; none at 0 ms,
// where the frame before a shot reaches the client before the write is drained (the queued write is replayed with the frame).
// A refire is a timer of the graph's, so the frames within the client's lead of its timers go as acks (deltaBuild.landing); a
// press shot is no timer and keeps its row.
func (b *BodyScript) watchesMade(inst *runtime.Instance) bool {
	g := inst.Graph
	if g == nil {
		return false
	}
	if known, ok := watchedMadeCache.Load(g); ok {
		return known.(bool)
	}
	made, watched := ownersMadeVars(g), false
	for _, n := range g.Nodes {
		if n == nil || n.Class != "STUStatescriptStateWatch" || len(made) == 0 {
			continue
		}
		if ref, ok := expr.Lvalue(n.Field("m_watchedVal")); ok && ref.Scope == expr.InstanceScope && slices.Contains(made, ref.ID) {
			watched = true
			break
		}
	}
	watchedMadeCache.Store(g, watched)
	return watched
}

var volleyOutputsCache sync.Map // *graph.Graph -> []expr.VarRef

// volleyOutputsOf is the variables a graph's volleys publish their ammunition, rate and spread progress to (capture.go,
// volleyClass). The list is shared (made once per graph): callers only read it.
func volleyOutputsOf(g *graph.Graph) []expr.VarRef {
	if known, ok := volleyOutputsCache.Load(g); ok {
		return known.([]expr.VarRef)
	}
	var refs []expr.VarRef
	for _, n := range g.Nodes {
		if n == nil || n.Class != volleyClass {
			continue
		}
		for _, field := range []string{stuname.M_out_Ammo, stuname.M_out_FireRate, stuname.M_out_SpreadProgress} {
			if ref, ok := expr.Lvalue(n.Field(field)); ok && !slices.Contains(refs, ref) {
				refs = append(refs, ref)
			}
		}
	}
	volleyOutputsCache.Store(g, refs)
	return refs
}

// putOwnersVar is putVar for the owner's capture of an instance variable, made the volleys' made-entity variables (ownersMadeVars).
func (b *BodyScript) putOwnersVar(snap *Snapshot, owner int, v *runtime.Var, made []int) {
	if len(made) == 0 || !slices.Contains(made, v.ID) {
		b.putVar(snap, owner, v)
		return
	}
	e, ok := v.Value().(expr.Entity)
	if !ok {
		b.putVar(snap, owner, v)
		return
	}
	if id, known := b.Comp.OwnerID(e.ID); known && len(v.Links) == 0 {
		PutVar(&snap.Vars, VarKey{owner, v.ID}, &SnapVar{Value: expr.Entity{ID: id, Eye: e.Eye}})
	}
}

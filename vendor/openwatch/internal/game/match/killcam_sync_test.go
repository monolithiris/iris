// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"openwatch/internal/game/script/driver"
	"testing"

	"openwatch/internal/game/messages"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/graph"
	"openwatch/internal/game/script/nodes"
	"openwatch/internal/game/stu/stuname"
	"openwatch/internal/testutil"
)

// killCamIDVar is the death script's replay id (0x1CB m_out_reelID of n2, read by n4 as m_reelID).
const killCamIDVar = 0x55E

// Catches: the kill cam's replay id reaching the victim's game after (or never before) the play state n4 (STUStatescriptStateSpoolReel, state
// 2, remote-synced) that hands it to the client's play handler. The id is an
// instance variable of 0x1CB in its m_syncVars, so it travels in the victim's owner delta of the tick n2 writes it; n4 comes
// 0x3BB - n1's wait later.
func TestTheKillCamReplayIDIsSyncedBeforeThePlayState(t *testing.T) {
	t.Parallel()
	codec, err := messages.Load(testutil.DataDir(t))
	if err != nil {
		t.Skip(err)
	}
	a, ps := deathmatchBench(t, 2, func(d *Deps) { d.Messages = codec })
	a.onTick = func() {
		for _, p := range ps {
			a.m.RemoteMovements(p)
		}
	}
	a.run(8)
	killer, victim := ps[0], ps[1]
	inst := instanceOf(victim, 0x1CB)
	if inst == nil {
		t.Fatal("no death script on the victim's body")
	}
	synced := false
	for _, sv := range inst.Graph.SyncVars {
		if sv.Var == killCamIDVar && sv.Scope == graph.InstanceScope {
			synced = true
		}
	}
	if !synced {
		t.Fatalf("0x55E is not in 0x1CB's m_syncVars: the client never sees the replay id")
	}
	var play *graph.Node
	for _, n := range inst.Graph.Nodes {
		if n.Class == stuname.STUStatescriptStateSpoolReel {
			play = n
		}
	}
	if play == nil {
		t.Fatal("0x1CB has no play state")
	}
	if !a.m.combat.Kill(victim, killer) {
		t.Fatal("the kill did not kill")
	}
	killTick, idTick, playTick, id := a.tick, -1, -1, any(nil)
	for i := 0; i < 12*62 && playTick < 0; i++ {
		a.step()
		if v := inst.FindVar(expr.InstanceScope, killCamIDVar, false); v != nil && idTick < 0 && expr.Int(v.Value()) > 0 {
			idTick, id = a.tick, v.Value()
			// The owner delta is the snapshot's difference from the client's last one (driver.BodyScript.Delta): the id
			// must be in the snapshot of the tick it is written, under the death script's instance.
			if sv, ok := victim.bodyScript.Snapshot().Vars.Get(driver.VarKey{inst.ID, killCamIDVar}); !ok || expr.Int(sv.Value) != expr.Int(id) {
				t.Errorf("tick %d: the owner snapshot holds 0x55E %v (%v), the script %v", a.tick, sv.Value, ok, id)
			}
		}
		if s := inst.NodeState(play); s != nil && s.Active {
			playTick = a.tick
		}
	}
	sent, made := a.m.combat.KillCamReplay(victim.body, 0)
	var now any
	if v := inst.FindVar(expr.InstanceScope, killCamIDVar, false); v != nil {
		now = v.Value()
	}
	t.Logf("kill at tick %d; 0x55E = %v at tick %d (now %v), n4 on at tick %d; replay sent %d %v; same instance %v",
		killTick, id, idTick, now, playTick, sent, made, instanceOf(victim, 0x1CB) == inst)
	if idTick < 0 {
		t.Fatal("0x55E never got a replay id")
	}
	if playTick >= 0 && playTick <= idTick {
		t.Errorf("n4 on at tick %d, not after the id (tick %d)", playTick, idTick)
	}
	if want, ok := a.m.combat.KillCamReplay(victim.body, 0); !ok || expr.Int(id) != int(want) {
		t.Errorf("0x55E = %v, the replay sent at the death %d", id, want)
	}
}

// Catches: a player resurrected while still watching its death replay kept watching it (review of the in-place revive): a new
// body used to get the replay's stop (beginDeathKillCamExit), the same body does not. The dead variable 0x1DE false ends the
// death graph's n6 subtree, the play state n4 in it, and the body's next owner frame tells the client.
func TestAResurrectionDuringTheDeathReplayEndsIt(t *testing.T) {
	t.Parallel()
	codec, err := messages.Load(testutil.DataDir(t))
	if err != nil {
		t.Skip(err)
	}
	a, ps := deathmatchBench(t, 2, func(d *Deps) { d.Messages = codec })
	a.onTick = func() {
		for _, p := range ps {
			a.m.RemoteMovements(p)
		}
	}
	a.run(8)
	killer, victim := ps[0], ps[1]
	inst := instanceOf(victim, 0x1CB)
	var play *graph.Node
	for _, n := range inst.Graph.Nodes {
		if n.Class == stuname.STUStatescriptStateSpoolReel {
			play = n
		}
	}
	if !a.m.combat.Kill(victim, killer) {
		t.Fatal("the kill did not kill")
	}
	key := driver.StateKey{inst.ID, inst.NodeState(play).Index}
	on := func() bool { s := inst.NodeState(play); return s != nil && s.Active }
	for i := 0; i < 12*62 && !on(); i++ {
		a.step()
	}
	if !on() {
		t.Skip("the death replay never played: the case is not the one this test is for")
	}
	a.run(0.5)
	if _, sent := victim.bodyScript.Snapshot().States.Get(key); !sent {
		t.Fatal("the play state is on but not in the owner snapshot: the check below proves nothing")
	}
	body := victim.body
	a.m.controllerRespawn(victim, nodes.RespawnRequest{Controller: victim.entity, Targets: []uint32{body}, InPlace: true})
	a.run(0.2)
	if victim.body != body || a.m.combat.IsDead(victim) {
		t.Fatalf("not revived in place: body %08X (was %08X), dead %v", victim.body, body, a.m.combat.IsDead(victim))
	}
	if on() {
		t.Error("the death replay's play state n4 is still on after the resurrection")
	}
	if _, sent := victim.bodyScript.Snapshot().States.Get(key); sent {
		t.Error("the owner snapshot still holds the play state: the client is not told the replay ended")
	}
}

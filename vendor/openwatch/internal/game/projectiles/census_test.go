// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package projectiles

import (
	"fmt"
	"slices"
	"testing"

	"openwatch/internal/game/guidname"
	"openwatch/internal/game/script/driver"
	"openwatch/internal/game/script/graph"
	"openwatch/internal/game/script/nodes"
	"openwatch/internal/game/script/runtime"
	"openwatch/internal/game/script/scripttest"
)

// volleyState is the state of one weapon volley node with the given fields, in a component of the version's names.
func volleyState(t *testing.T, fields string) *runtime.State {
	t.Helper()
	text := `{"graphs": [{"index": 1, "fields": {}, "states": [0], "entries": [], "nodes": [{"pos": 0, "class": ` +
		`"STUStatescriptStateWeaponVolley", "uid": 0, "rid": 0, "remote": -1, "state": 0, "client_only": 0, "server_only": 0, ` +
		`"fields": {"m_isState": 1` + fields + `}}]}], "bodies": {}}`
	store, err := graph.Parse([]byte(text))
	if err != nil {
		t.Fatal(err)
	}
	c := runtime.NewComponent(runtime.Config{Names: scripttest.Names(), Entity: 1, World: &runtime.BaseWorld{}, Registry: nodes.New(), Graphs: store})
	inst, err := c.Create(store.Graph(1), runtime.NoID, nil, -1, nil, true)
	if err != nil {
		t.Fatal(err)
	}
	return inst.State(0)
}

// entity is a volley's projectile entity whose literal stores the definition ("null" for none).
func entity(definition string) string {
	return `, "m_projectileEntity": {"$": "STUStatescriptWeaponProjectileEntity", "m_entityDef": {"$": "STUConfigVarEntityDefinition", ` +
		`"m_jitPtr": 0, "m_entityDef": ` + definition + `}}`
}

func intField(name string, v int) string {
	return fmt.Sprintf(`, %q: {"$": "STUConfigVarInt", "m_jitPtr": 0, "m_value": %d}`, name, v)
}

// A volley whose projectile literal stores no GUID names the class default of the client's constructor, and is leased
// when it predicts; a sync 1 volley that does not predict is one its owner never runs: the server's copy is drawn.
func TestANamelessProjectileDefinitionIsTheClassDefault(t *testing.T) {
	t.Parallel()
	flown := intField("m_projectileLifetime", 5) + intField("m_numShotsPerSecond", 2)
	v := Classify(volleyState(t, `, "m_localPrediction": 1`+flown+entity("null")))
	if v.Named || !slices.Equal(v.Definitions, []uint64{guidname.EntityDefaultProjectile}) || v.Form != FormLeased {
		t.Fatalf("a nameless predicted volley reads %+v", v)
	}
	v = Classify(volleyState(t, `, "m_localPrediction": 0`+flown+entity(`"0x040000000000004A"`)))
	if !v.Named || !slices.Equal(v.Definitions, []uint64{guidname.EntityHellfireShot}) || v.Form != FormServer {
		t.Fatalf("a named volley that does not predict reads %+v", v)
	}
}

// leaser is a player of a slot with a body script, as the lease reads one.
type leaser struct {
	Player
	slot   int
	script *driver.BodyScript
}

func (l leaser) Slot() int                  { return l.slot }
func (l leaser) Script() *driver.BodyScript { return l.script }
func (l leaser) NewestFrame() int           { return 100 }

// A predicted volley of three projectiles a shot is granted four ids a frame (component 90's per-frame count), so the lease
// gives each projectile of a frame an id of its own, where one id a frame left the client to make only the first.
func TestAFanIsLeasedAnIdForEachProjectileOfAFrame(t *testing.T) {
	t.Parallel()
	state := volleyState(t, `, "m_localPrediction": 1`+intField("m_projectileLifetime", 5)+intField("m_numProjectilesPerShot", 3)+
		entity(`"0x040000000000004A"`))
	player := leaser{slot: 2, script: &driver.BodyScript{Comp: state.Inst.Comp}}
	fights := New(Config{Names: scripttest.Names()})
	blocks := fights.Lease(player)
	if len(blocks) != 2 || blocks[0].PerFrame != 4 || blocks[0].Stop-blocks[0].Start != LeaseSpan/4 {
		t.Fatalf("lease %+v", blocks)
	}
	ids := fights.LeaseIDs(player, guidname.EntityHellfireShot, 100, 3)
	if len(ids) != 3 || ids[1] != ids[0]+1 || ids[2] != ids[0]+2 || ids[0]&^0xA0000000 != blocks[0].FirstID+100*4 {
		t.Fatalf("ids %X of block %+v", ids, blocks[0])
	}
}

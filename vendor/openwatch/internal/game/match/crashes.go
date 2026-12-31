// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"encoding/json"
	"fmt"
	"os"
	"sync"
	"time"

	"openwatch/internal/game/script/driver"
	"openwatch/internal/game/script/runtime"
	"openwatch/internal/tasks"
	"openwatch/internal/version"
)

// crashRecord is one recovered panic of a match's scripts (a body's, a controller's, a pet's or made entity's, the mode's, a
// bot's), one JSON line of the crash log (Deps.CrashLogPath, logs/crashes.jsonl beside the rotated openwatch.log): a server
// fault, kept past the log's rotation so that it can be found after a playtest.
type crashRecord struct {
	Time    string `json:"time"`
	Version string `json:"version"`
	Match   string `json:"match"`
	Map     string `json:"map"`
	Mode    string `json:"mode"`
	Tick    int    `json:"tick"`
	// Kind is the script: body, told (a body told something from outside its command), controller, pet, made, mode, bot.
	Kind   string `json:"kind"`
	Player string `json:"player,omitempty"`
	Hero   string `json:"hero,omitempty"`
	Entity string `json:"entity,omitempty"`
	// Graphs are the graph indexes of the component's root instances; Graph, Instance and Node the node the runtime last
	// entered (runtime.Component.LastNode): the faulting one, or the last one it ran.
	Graphs   []string `json:"graphs,omitempty"`
	Graph    string   `json:"graph,omitempty"`
	Instance int      `json:"instance,omitempty"`
	Node     string   `json:"node,omitempty"`
	Panic    string   `json:"panic"`
	Stack    string   `json:"stack,omitempty"`
	// Action is what the server did about it.
	Action string `json:"action"`
}

// maxCrashRecords bounds the records one match writes: past it a failure is only counted (crashes), so a script that fails
// every tick cannot fill the disk. A server's guard, not a rule of the game.
const maxCrashRecords = 32

// crashFileMu orders the matches' appends to the one crash log.
var crashFileMu sync.Mutex

// noteCrash counts a recovered panic of the match and, within maxCrashRecords, appends its record to the crash log. comp is
// the faulting script's component (nil: none known), p its player (nil: none).
func (m *Match) noteCrash(kind string, p *Player, comp *runtime.Component, failure any, action string) {
	m.crashes++
	if m.crashes > maxCrashRecords {
		if m.crashes == maxCrashRecords+1 {
			m.warnf("%d script failures: the crash log takes no more of this match's (they are counted at its end)", maxCrashRecords)
		}
		return
	}
	r := crashRecord{
		Time: time.Now().UTC().Format(time.RFC3339Nano), Version: version.Commit, Match: m.Label(), Map: m.maps.Name,
		Mode: "0x" + hex(m.maps.ModeGUID), Tick: m.tick, Kind: kind, Action: action,
	}
	switch f := failure.(type) {
	case *tasks.Panic:
		r.Panic, r.Stack = f.Error(), f.Stack
	case error:
		r.Panic = f.Error()
	default:
		r.Panic = (&tasks.Panic{Value: f}).Error()
	}
	if p != nil {
		r.Player, r.Hero = p.name, p.hero.Name
	}
	if comp != nil {
		r.Entity = fmt.Sprintf("%08X", comp.Entity)
		for _, inst := range comp.Instances() {
			if inst.Parent == nil && inst.Graph != nil {
				r.Graphs = append(r.Graphs, fmt.Sprintf("%04X", inst.Graph.Index))
			}
		}
		if inst, node := comp.LastNode(); node != nil {
			r.Node = fmt.Sprintf("n%d %s", node.Pos, node.Class)
			if inst != nil {
				r.Instance = inst.ID
				if inst.Graph != nil {
					r.Graph = fmt.Sprintf("%04X", inst.Graph.Index)
				}
			}
		}
	}
	if m.crashSink != nil {
		m.crashSink(r)
		return
	}
	if m.deps == nil || m.deps.CrashLogPath == "" {
		return
	}
	line, err := json.Marshal(r)
	if err != nil {
		return
	}
	crashFileMu.Lock()
	defer crashFileMu.Unlock()
	f, err := os.OpenFile(m.deps.CrashLogPath, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
	if err != nil {
		m.warnf("the crash log %s: %v", m.deps.CrashLogPath, err)
		return
	}
	defer f.Close()
	_, _ = f.Write(append(line, '\n'))
}

// recovered is what a deferred recover gave as a *tasks.Panic with the stack of where it was raised; nil for no panic.
func recovered(r any) *tasks.Panic {
	if r == nil {
		return nil
	}
	if p, ok := r.(*tasks.Panic); ok {
		return p
	}
	return &tasks.Panic{Value: r, Stack: tasks.Stack()}
}

// compOf is a script's component; nil for none.
func compOf(script *driver.BodyScript) *runtime.Component {
	if script == nil {
		return nil
	}
	return script.Comp
}

// madeFailed ends a made entity (a pet, a deployable, a projectile's entity) whose statescript failed, as a graph's Destroy ends
// it (entities.Set.DestroyEntity: its script retires and its clients are sent its destroy), where it used to stay with a script
// that was told nothing more (m.deaf). A player who drove it has the controls back on his own body.
func (m *Match) madeFailed(script *driver.BodyScript, failure any) {
	entity := script.Comp.Entity
	kind, owner := "made", (*Player)(nil)
	for _, p := range m.players {
		if p.driving != nil && p.driving.ID == entity {
			kind, owner = "pet", p
			p.giveBack()
		}
	}
	if m.made != nil {
		for _, e := range m.made.Entities() {
			if e.ID == entity {
				if e.Master != 0 && kind == "made" {
					kind = "pet"
				}
				m.made.DestroyEntity(e.Master, entity)
				m.noteCrash(kind, owner, script.Comp, failure, "entity removed")
				return
			}
		}
	}
	script.Retire()
	m.noteCrash(kind, owner, script.Comp, failure, "script retired (no made entity of it)")
}

// petFailed is a panic in the script of the pet the player's controls drive (scriptFailed on the steered script): the pet ends
// (madeFailed) and the controls are back on the player's body.
func (m *Match) petFailed(p *Player, script *driver.BodyScript, failure any) {
	if m.deaf == nil {
		m.deaf = map[*driver.BodyScript]bool{}
	}
	m.deaf[script] = true
	m.madeFailed(script, failure)
}

// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"openwatch/internal/game/bodyscript"
	"openwatch/internal/game/bots"
	"openwatch/internal/game/guidname"
	"openwatch/internal/gamehost"
)

// OW174_STATE_TRACE on logs the states a viewer's client is sent of a hero bot, which has no owner client: the trace once noted
// only the owner frames' snapshots (BodyScript.Snapshot), so tools/remotewatch.py could not say which of a bot's states its
// observers never made (LIVE run 20261114-172539-rw1_remote_walk: no "sends" line of the Soldier bot 0xA0006501).
func TestTheStateTraceNamesAHeroBotsStatesItsObserversAreSent(t *testing.T) {
	game := practice([2]int{1, 1})
	log := &linesLog{}
	a := newBenchWith(t, game, func(d *Deps) {
		d.Collision = stageLibrary(t, game)
		d.Bots = &bots.Table{}
		d.Settings.StateTrace = true
		d.Log = log
	})
	p := a.join(1, "Viewer", 0)
	a.spawn(p)
	a.pick(p, guidname.HeroDoomfist)
	a.run(1)
	info, err := a.m.SpawnBot(p, heroNamed(t, "Soldier: 76"), gamehost.BotOptions{Team: gamehost.BotEnemy, Passive: true})
	if err != nil {
		t.Fatal(err)
	}
	acked := 0
	a.onTick = func() { // the transport: p's client takes every create the tick it went
		for box := a.boxes[p]; acked < len(box.entities); acked++ {
			if st, ok := box.entities[acked].Stream.(interface{ Arrived(int) }); ok {
				st.Arrived(box.entities[acked].ChunkLast)
			}
		}
	}
	a.run(1)
	var body uint32
	for _, h := range a.m.heroBots() {
		if h.entity == info.Entity {
			body = h.body
		}
	}
	if n := log.count(fmt.Sprintf("entity 0x%X sends graph", body)); body == 0 || n == 0 {
		t.Errorf("no state of the bot's body 0x%X is traced; viewer body 0x%X lines %d", body, p.body, log.count(fmt.Sprintf("entity 0x%X sends", p.body)))
	}
}

// OW174_REMOTE_TRACE on writes every movement record of the other body that a viewer's frames carry to remote_trace.csv beside
// the move trace, with the wall clock and the viewer's view delay (tools/remotewatch.py's server half); off, nothing.
func TestTheRemoteTraceSwitchWritesTheOtherBodysRecords(t *testing.T) {
	if !slices.Contains(SwitchNames(), bodyscript.EnvRemoteTrace) {
		t.Fatal("the admin surface cannot set OW174_REMOTE_TRACE: it is not in SwitchNames")
	}
	for _, value := range []string{"", "on"} {
		dir := t.TempDir()
		game := practice([2]int{1, 1})
		a := newBenchWith(t, game, func(d *Deps) {
			d.Collision = stageLibrary(t, game)
			d.Bots = &bots.Table{}
			d.InputsDir = dir
			d.Settings.Body = bodyscript.NewSettings(func(name string) string {
				if name == bodyscript.EnvRemoteTrace {
					return value
				}
				return ""
			})
		})
		t.Cleanup(func() { // runs before TempDir's removal (cleanups run last-first): Windows cannot remove an open file
			if a.m.remoteTrace != nil {
				_ = a.m.remoteTrace.Close()
			}
			a.m.inputs.close()
		})
		p, other := a.join(1, "Viewer", 0), a.join(2, "Other", 1)
		a.spawn(p)
		a.spawn(other)
		a.pick(p, guidname.HeroDoomfist)
		a.pick(other, guidname.HeroDoomfist)
		a.onTick = func() { a.m.RemoteMovements(p) } // the transport's call, once a frame
		a.run(1)
		text, err := os.ReadFile(filepath.Join(dir, "remote_trace.csv"))
		rows := 0
		for _, line := range strings.Split(string(text), "\n") {
			if strings.Contains(line, fmt.Sprintf(",Viewer,%08X,", other.body)) {
				rows++
			}
		}
		if on := value == "on"; on != (err == nil && rows >= 30) {
			t.Errorf("%q: %d rows of the other body for the viewer (err %v)", value, rows, err)
		}
		if value == "on" && strings.Contains(string(text), fmt.Sprintf(",Viewer,%08X,", p.body)) {
			t.Errorf("the viewer's own body is in its trace")
		}
	}
}

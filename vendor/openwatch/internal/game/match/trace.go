// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"openwatch/internal/game/bodyscript"
	"openwatch/internal/game/commands"
	"openwatch/internal/game/mover"
	"openwatch/internal/game/world"
)

// traceVM logs once a second how the body's script stands (OW174_VM_TRACE=on turns it on): its ultimate charge, and the
// chunks sent against the chunks the client acknowledged. For finding why the client's cooldowns and ultimate charge stop
// after an elimination: if the charge goes on here and the gap grows, the client has stopped taking the frames.
func (m *Match) traceVM(p *Player, command commands.Command) {
	if p.bodyScript == nil || command.Frame%60 != 0 || m.deps.Settings.Body.Get(bodyscript.EnvVMTrace, "off") != "on" {
		return
	}
	s := p.bodyScript.Stream
	m.logf("%s vm: frame %d, ult %.1f of %.1f, chunks sent %d acked %d (gap %d), owner dead %v", p.name, command.Frame,
		ultCharge(p.bodyScript), p.bodyScript.UltCost(), s.Last(), s.BaseLast(), s.Last()-s.BaseLast(), p.bodyScript.Comp.OwnerDead)
}

// traceMove writes the mover's state after every command to logs/move_trace.csv (OW174_MOVE_TRACE=on), one row each, with
// the wall clock, so that the rows can be laid beside a sampling of the client's memory: what the server's ledge controller
// does
// against what the client really does.
func (m *Match) traceMove(p *Player, command commands.Command) {
	if m.deps.MoveTracePath == "" || m.deps.Settings.Body.Get(bodyscript.EnvMoveTrace, "off") != "on" {
		return
	}
	if m.moveTrace == nil {
		file, err := os.OpenFile(m.deps.MoveTracePath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o644)
		if err != nil {
			m.logf("move trace: %v", err)
			return
		}
		m.moveTrace = file
		fmt.Fprintln(file, "time,tick,frame,buttons,x,y,z,vx,vy,vz,flags,ledge_grabbing,climbing,parent,local_x,local_y,local_z,spring,spring2,forward,right,yaw,pitch,extra,yaw_state,gravity,server_moves,mods")
	}
	mv := p.mover
	snap := mv.Snapshot(int(command.Frame))
	fmt.Fprintf(m.moveTrace, "%.4f,%d,%d,%d,%.4f,%.4f,%.4f,%.4f,%.4f,%.4f,%d,%v,%v,%d,%.4f,%.4f,%.4f,%d,%d,%d,%d,%d,%d,%d,%d,%.4f,%v,%s\n",
		float64(time.Now().UnixNano())/1e9, m.tick, command.Frame, command.Buttons,
		mv.Position[0], mv.Position[1], mv.Position[2], mv.Velocity[0], mv.Velocity[1], mv.Velocity[2],
		mv.Flags(), mv.LedgeGrabbing(), mv.ClimbAttached(),
		snap.Parent, snap.Local[0], snap.Local[1], snap.Local[2], snap.Spring[0], snap.Spring[1],
		command.Forward, command.Right, command.Yaw, command.Pitch, command.Extra, mv.Yaw,
		mv.GravityScale(), p.bodyScript != nil && p.bodyScript.ServerMoves(), traceMods(mv.ActiveMods()))
}

// closeTraces closes the move and remote traces when the match ends. The files stay set, so a late write fails quietly
// instead of reopening (and truncating) them.
func (m *Match) closeTraces() {
	for _, file := range []*os.File{m.moveTrace, m.remoteTrace} {
		if file != nil {
			_ = file.Close()
		}
	}
}

// traceRemote writes every movement record of another entity in a viewer's frame to remote_trace.csv beside the input recording
// (OW174_REMOTE_TRACE=on), with the wall clock and the view delay of the viewer's newest command: the server's half of
// tools/remotewatch.py, which puts it beside the places the viewer's client draws (the DLL's entxf lines).
func (m *Match) traceRemote(viewer *Player, updates []*world.EntityUpdate) {
	dir := m.deps.InputsDir // beside the input recording (an autotest run's folder), else beside the move trace
	if dir == "" && m.deps.MoveTracePath != "" {
		dir = filepath.Dir(m.deps.MoveTracePath)
	}
	if dir == "" || m.deps.Settings.Body.Get(bodyscript.EnvRemoteTrace, "off") != "on" {
		return
	}
	if m.remoteTrace == nil {
		file, err := os.OpenFile(filepath.Join(dir, "remote_trace.csv"), os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o644)
		if err != nil {
			m.logf("remote trace: %v", err)
			return
		}
		m.remoteTrace = file
		fmt.Fprintln(file, "time,tick,viewer,entity,x,y,z,yaw,pitch,flags,break,frame,view_delay_ms,ahead")
	}
	delay := -1.0
	if viewer.lastCommand != nil && viewer.quanta > 0 {
		delay = viewer.lastCommand.ViewDelay(viewer.quanta) * 1000
	}
	ahead := int(viewer.queue.LastFrame()) - m.tick // the viewer's newest command frame past the tick
	now := float64(time.Now().UnixNano()) / 1e9
	for _, u := range updates {
		mv := u.Movement
		if mv == nil || u.Entity == viewer.body {
			continue
		}
		frame := m.tick
		if mv.Frame != nil {
			frame = *mv.Frame
		}
		fmt.Fprintf(m.remoteTrace, "%.4f,%d,%s,%08X,%.4f,%.4f,%.4f,%d,%d,%d,%d,%d,%.1f,%d\n", now, m.tick, viewer.name, u.Entity,
			mv.Position[0], mv.Position[1], mv.Position[2], mv.Yaw, mv.Pitch, mv.Flags, mv.Break, frame, delay, ahead)
	}
}

// traceMods is the mover's mod list for the move trace: index:op:value[start-end] with ';' between (end "-" while open).
func traceMods(mods []mover.Mod) string {
	parts := make([]string, len(mods))
	for i, mod := range mods {
		end := "-"
		if mod.HasEnd {
			end = fmt.Sprint(mod.End)
		}
		parts[i] = fmt.Sprintf("%d:%d:%g[%d-%s]", mod.Index, mod.Op, mod.Value, mod.Start, end)
	}
	return strings.Join(parts, ";")
}

// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package app

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime/debug"

	"openwatch/internal/game/server"
	"openwatch/internal/logx"
)

// Defaults of the garbage collector of the process the game server runs in. A match holds little memory, so a high
// GOGC makes collections rare, and the soft limit keeps it from growing without bound; it must sit well above the live heap
// (graph data, navigation and aim sheets: ~0.7 GB; the models come from the pack's rigs, so no install stays open for one: pf2), or the collector runs without pause. A tick that a collection stalls
// past 16 ms makes the clients' frame numbers jump.
const (
	// gameGCPercent: MEASURED 2026-11-25, tools/capacity.py, 16 full matches on 16 threads for 60 s, alternated: the compact reel keys
	// (observers/reelkeys.go) took the live heap from 6.9 GB to 3.9, and at 200 the collector then ran twice as often (0.43 cores
	// against 0.35, ticks over 16 ms 6.4% against 4.8%). At 400: 0.19 cores, 4.2 to 4.4% over 16 ms, 19.5 GB of process memory
	// against the old 21.2 at 200. Past the soft limit (gameMemoryLimit, --max-ram) the limit decides, not this. The lobby's full-match
	// test, one match, 2026-11-06, before the keys: 3.3 GB at 200 against 4.9 at 400, with its ticks no later.
	gameGCPercent   = 400
	gameMemoryLimit = 8 << 30 // 8 GiB (user, for certainty); pf1: each hero a player swaps to parses its graphs once and keeps them (~18 MB per hero); ~40 heroes on ~0.7 GB base cross 1 GiB, and the collector then ran 200+ times/10 s (w158: ticks 5 -> 270 ms)
)

// MinMaxRAM is the least --max-ram takes, in GB: the graph data alone is about a gigabyte live, and the collector needs room over it.
const MinMaxRAM = 2

// memoryLimit is the limit of the process's memory in bytes: what the host chose (--max-ram, in GB), or else half of the machine's, as the
// host's own programs and often its game share it, and never under MinMaxRAM. A container's limit (container, the cgroup's: 0 for none)
// is the server's alone, so nine tenths of it count when that is less: the kernel ends the process past it, and the rest is for what the
// runtime holds outside the heap it limits (INFERRED share). A machine whose memory is not known (physical 0) and no container limit
// gets gameMemoryLimit. It is a ceiling, not a reservation: the process holds only what it uses. The match limit follows from it
// (server.Capacity.Memory).
func memoryLimit(chosenGB int, physical, container uint64) int64 {
	if chosenGB > 0 {
		return int64(chosenGB) << 30
	}
	limit := int64(physical / 2)
	if room := int64(container / 10 * 9); container > 0 && (limit == 0 || room < limit) {
		limit = room
	}
	if limit == 0 {
		return gameMemoryLimit
	}
	return max(limit, MinMaxRAM<<30)
}

// KeepCrashes has a fatal error of the process (a panic nothing caught, writes to a map at once, no memory left) written to crash.log beside
// the log as well as to the console: it ends every match at once, and the host's window is gone by the time anyone asks what happened.
func KeepCrashes(logFile string, log logx.Logger) {
	file, err := os.OpenFile(filepath.Join(filepath.Dir(logFile), "crash.log"), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
	if err == nil {
		defer file.Close() // the runtime keeps its own handle
		err = debug.SetCrashOutput(file, debug.CrashOptions{})
	}
	if err != nil {
		log.Warnf("A crash will leave no record: %v", err)
	}
}

// roundedGB is physical bytes to the nearest GB: a machine sold as 8 GB reports a little under it.
func roundedGB(physical uint64) int { return int((physical + 1<<29) >> 30) }

// overMachine says that the host chose more than the machine has. A machine whose memory is not known (physical 0) is never under it.
func overMachine(chosenGB int, physical uint64) bool {
	return physical != 0 && chosenGB > roundedGB(physical)
}

// TuneGC sets the garbage collector, except what GOGC or GOMEMLIMIT (in getenv) already set, and has the clock read finely
// (server.FineClock). maxRAMGB is the host's --max-ram, 0 for none.
//
// Go code keeps the runtime's own number of threads, the hardware's (or a container's share of them): a collection takes a quarter of
// them, and with fewer than the hardware has the matches wait for the rest. MEASURED 2026-12-27, e2e TestLoadMatches on a Ryzen 9955HX3D,
// full matches for 60 s, share of the ticks skipped: 24 matches on 16 cores 0.49 to 0.60% with 24 threads, 0.17 to 0.22 with the
// hardware's 32, 0.32 with 40 (a tick of 164 ms); on 8 of its cores 12 matches 0.22% with 12 threads, 0.00 and 0.03 with the 16 there are,
// and 14 matches 0.82% against 0.31 and 0.34.
func TuneGC(getenv func(string) string, maxRAMGB int, log logx.Logger) {
	var set []string
	if getenv("GOGC") == "" {
		debug.SetGCPercent(gameGCPercent)
		set = append(set, fmt.Sprintf("GOGC %d", gameGCPercent))
	}
	if getenv("GOMEMLIMIT") == "" {
		physical := server.PhysicalMemory()
		limit := memoryLimit(maxRAMGB, physical, server.ContainerMemory())
		if overMachine(maxRAMGB, physical) {
			log.Warnf("[game] --max-ram %d is more than this machine's %d GB: it will not hold the server back, and it can run the machine out of memory", maxRAMGB, roundedGB(physical))
		}
		debug.SetMemoryLimit(limit)
		set = append(set, fmt.Sprintf("memory limit %d MiB", limit>>20))
	}
	if len(set) > 0 {
		log.Infof("[game] Garbage collector: %v", set)
	}
	if err := server.FineClock(); err != nil {
		log.Warnf("[game] The clock stays coarse (%v): round trips and tick times read up to 10 ms off", err)
	}
}

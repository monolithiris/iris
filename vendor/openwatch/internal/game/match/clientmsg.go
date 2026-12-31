// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"openwatch/internal/game/guidname"
	"openwatch/internal/game/script/runtime"
	"openwatch/internal/logx"
)

// The stock rules a client's game message (21616 {+0x78 entity, +0x80 bag, +0xA8 message, +0xB0 instance}) is held to, as the
// game's data and the client's sender give them:
//
// - The client's only sender is the client-only action STUStatescriptActionSendGameMessageToServer: it
// addresses the message to the entity of the instance that runs the node and names
// that instance (+0x18); the message is the node's fixed gameMessage (+0x98). Its 13 nodes in the install (msgsend.sh: 0x2CF
// n40, 0x686 n68, 0x265F n23, 0x288B n27/n30/n39/n256/n285, 0x292E n9/n17/n18; message flow: 0x055A n230/n231) run on the player's own entities only: the
// controller's hero select (0x288B, 0x292E), the hero's own graphs on the body (0x2CF, 0x686), and the Practice Range
// computer's per-target instance on the player (0x265F n23 under its STUStatescriptStateForEachTarget), and the spectator camera's free cam (055A
// n230/n231 send 0x151F and 0x15D4 on the spectator's own camera, relaying the custom spectator options 2FCA's 0x17AC/0x17AB;
// camerascript.go). Another client's copy of a body or an object runs no client-only node (nodes/actions.go
// clientsMessage), so no stock client addresses an entity not its own.
// - The bag the node writes is sent only while it is under 0x191 bytes; a longer
// one is not sent at all. clientBagMax.
// - Each of those graphs lists in its whitelist m_validClientToServerGameMessages exactly the messages its own senders send (0x2CF / 0x686: 0x1313,
// 0x265F: 0x1213, 0x288B: 0x1360 0x1361 0x142E, 0x292E: 0x1370 0x1373, 0x055A: 0x151F 0x15D4), and no other graph has a whitelist. A message no
// graph on the addressed entity lists is one no stock client sends there.
//
// A message that breaks one is dropped (the sender stays) and counted per sender (refusedMessages).
//
// OPEN: m_paramCount of a whitelist entry (1, and 2 for 0x265F's per-target 0x1213) is not read here; what the stock server does
// with it (a sender class, a per-target origin?) is not in the client. The instance the client names (+0xB0) is not required to
// be the sending graph's: the deliveries fall back to the entity's other instances as before. A distance limit for 0x1213 is
// the per-target instance's own (TrackTargets radius 1.75 keeps it on the player only while he stands at the computer); no
// further range check is in the data.
const clientBagMax = 0x190

// refusedReason is why a client's game message breaks the stock send rules, "" when it keeps them. The messages the server
// handles itself in place of a graph (the hero select's pick and open or close for a controller that does not run its graph, the
// usage notice) are listed by the graphs they stand in for (0x288B, 0x2CF / 0x686), so only the target is asked of them.
func (m *Match) refusedReason(p *Player, target uint32, message uint64, parameters []byte) string {
	if len(parameters) > clientBagMax {
		return "a parameter bag over 400 bytes"
	}
	own := target == p.entity || (p.hasBody && target == p.body) || (p.cameraScript != nil && target == p.camera)
	if !own {
		return "addressed to an entity not its own"
	}
	switch message {
	case guidname.MessagePickHero, guidname.MessageOpenOrClose, guidname.MessageUsage:
		return ""
	}
	if !m.listedOn(p, target, message) {
		return "no graph on its entity takes it from a client"
	}
	return ""
}

// listedOn says whether a running graph on the player's entity the message is addressed to lists it in its whitelist of client
// messages (graph.TakesClientMessage): the controller's graphs and the per-target instances an object made on it for the
// player's entity, the body's graphs for the body, a spectator camera's for the camera.
func (m *Match) listedOn(p *Player, target uint32, message uint64) bool {
	var comps []*runtime.Component
	if target == p.entity {
		comps = append(comps, objectHost{m}.LaunchOn(nil, p.entity))
	}
	if p.hasBody && target == p.body && p.bodyScript != nil && !p.bodyScript.Retired() {
		comps = append(comps, p.bodyScript.Comp)
	}
	if p.cameraScript != nil && target == p.camera {
		comps = append(comps, p.cameraScript.Comp)
	}
	for _, comp := range comps {
		if comp == nil {
			continue
		}
		for _, inst := range comp.Instances() {
			if inst.Graph != nil && inst.Graph.TakesClientMessage(message) {
				return true
			}
		}
	}
	return false
}

// refusedLogGap is the match time between two lines of one sender's dropped messages.
const refusedLogGap = 60.0

// tokenBucket is a per-player burst-friendly rate limiter measured in match time (seconds).
type tokenBucket struct {
	tokens  float64
	last    float64
	started bool
}

// allow consumes one token if available after refilling at refillPerSec up to burst.
func (b *tokenBucket) allow(now float64, burst int, refillPerSec float64) bool {
	capTokens := float64(burst)
	if !b.started {
		b.tokens, b.last, b.started = capTokens, now, true
	} else if dt := now - b.last; dt > 0 {
		b.tokens = min(capTokens, b.tokens+dt*refillPerSec)
		b.last = now
	} else if dt < 0 {
		b.last = now
	}
	if b.tokens < 1.0 {
		return false
	}
	b.tokens -= 1.0
	return true
}

// refusedMessages counts a sender's dropped game messages and holds its per-player reliable message rate limiters.
type refusedMessages struct {
	total, since uint64
	logged       bool
	at           float64 // the match time of the last line
	settingRate  tokenBucket
	optionsRate  tokenBucket
	cameraRate   tokenBucket
	gameMsgRate  tokenBucket
	rateLog      logx.Limiter
}

// refuse drops a client's game message: it is counted, and the sender's line is logged at most once a minute of match time,
// with the drops since the last one.
func (m *Match) refuse(p *Player, now float64, target uint32, message uint64, why string) {
	r := &p.refused
	r.total++
	r.since++
	if r.logged && now-r.at < refusedLogGap {
		return
	}
	m.logf("%s's game message %X to entity %d dropped: %s (%d dropped since the last line, %d in all)", p.name,
		message&0xFFFFFFFF, target, why, r.since, r.total)
	r.logged, r.at, r.since = true, now, 0
}

// TakePaceRejects implements server.PaceReporter: returns and clears command pace rejections since the last check.
func (p *Player) TakePaceRejects() int {
	return p.pace.TakeRejected()
}

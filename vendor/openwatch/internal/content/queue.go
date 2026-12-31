// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package content

import (
	"openwatch/internal/game/guidname"
)

// Choosing roles for a role queue (Quick Play or Competitive with roles).
//
// What the client does (1.74, from its code and statescript graphs):
//
// - Picking a role queue opens the role screen (graph 01B/1FD3) and sends 44100. The whole party is then in
// the queue (44201), and the party state (20700) carries the queue entry (+0x18) and each member's choice
// (+0xC8). Without the entry the role cards are grey.
// - The entry's state (+0x54) drives the screens: 1 = "wait until group members pick roles", 2 = "match
// search starts in N..." (+0x50 seconds), 3 = searching: the role screen closes, the "while you wait"
// screen opens (01B/2240) and the menu shows the search timer (01B/02DA). 0 means no role check, like no
// entry at all.
// - A member whose choice has +0x68 off gets the group banner "pick a role now?" (01B/20AE): Accept sends
// 44104, Decline 44105. The member who started the queue is already on the role screen.
// - Ready on the role screen sends 44103 with the member's whole role list, then 44106 with the role to
// spend a priority pass on. Once +0x69 is on, the button reads Change Role and sends 44107; in a group it
// follows with an empty 44103.
// - A role is a number: 1 damage, 2 tank, 3 support.
// - The entry's roles with +0x39 on are the ones a priority pass can be spent on. A role card offers the
// pass only for them, and a member can spend one when every chosen role is among them.
// - The role cards show estimated waits from 56200 (protocol A1498A6A), which the client keeps in its
// system 0x7C and redraws the cards on. A card reads the record of its role: +0x18 the wait and +0x20 the
// wait with a pass, in seconds; 0 hides the time. The flex card reads the record of role 0. The card
// rounds up to whole minutes, "< N min" up to 20 minutes.

// RoleNumbers maps the role numbers the client's group check uses to role GUIDs, in the order the role
// records are listed.
var RoleNumbers = []struct {
	Number int
	Role   uint64
}{{1, guidname.IdentifierDamage}, {2, guidname.IdentifierTank}, {3, guidname.IdentifierSupport}}

// RoleGUID is the role GUID of a role number.
func RoleGUID(number int) (uint64, bool) {
	for _, r := range RoleNumbers {
		if r.Number == number {
			return r.Role, true
		}
	}
	return 0, false
}

// RoleNumberOf is the role number of a role GUID.
func RoleNumberOf(role uint64) (int, bool) {
	for _, r := range RoleNumbers {
		if r.Role == role {
			return r.Number, true
		}
	}
	return 0, false
}

// Queue entry states (+0x54).
const (
	QueuePicking   = 1
	QueueStarting  = 2
	QueueSearching = 3
)

// passRoles: damage takes priority passes when the player spends one (44106); its card shows the wait with a pass.
const flexRole uint64 = 0 // the flex card's role record

var passRoles = map[uint64]bool{guidname.IdentifierDamage: true}

const (
	// secondsPerPop is the wait per queued player while a card has no real waits of its own matches yet; once it has,
	// the matchmaker works the waits out from those (matchmaker/waits.go).
	secondsPerPop      = 60
	waitCapSeconds     = 20 * 60
	waitOverCapSeconds = waitCapSeconds + 1 // client "> 20 min" band
)

// TakesPasses says whether a priority pass can be spent on the role.
func TakesPasses(role uint64) bool { return passRoles[role] }

// RoleWait is one role's estimated wait for 56200, and its wait with a priority pass for a role that takes them.
type RoleWait struct {
	Role     uint64
	Seconds  int
	WithPass int
}

// CapRoleWaitSeconds clamps a wait for the client's 20-minute display.
func CapRoleWaitSeconds(seconds int) int {
	if seconds <= 0 {
		return 0
	}
	if seconds > waitCapSeconds {
		return waitOverCapSeconds
	}
	return seconds
}

// RoleWaitSeconds is the wait for one role: queued players times secondsPerPop.
func RoleWaitSeconds(queued int) int {
	if queued <= 0 || secondsPerPop <= 0 {
		return 0
	}
	return CapRoleWaitSeconds(queued * secondsPerPop)
}

func roleRecord(role uint64, openForPasses bool, wait, passWait int) Message {
	return Message{
		"+0x0": role, "+0x8": 0, "+0x10": 0, "+0x18": wait, "+0x20": passWait, "+0x28": 0, "+0x30": 0,
		"+0x38": false, "+0x39": openForPasses,
	}
}

// QueueEntry is the party's entry for the queue with this key (the key of the 44100 request).
func QueueEntry(key Message, state int) Message {
	roles := make([]any, len(RoleNumbers))
	for i, r := range RoleNumbers {
		roles[i] = roleRecord(r.Role, passRoles[r.Role], 0, 0)
	}
	return Message{"+0x0": Message{"+0x0": Message{"+0x0": roles}}, "+0x18": key, "+0x48": 0, "+0x50": 0.0, "+0x54": state}
}

// WaitTimes is 56200: the estimated waits the role cards show.
// waits lists flex (role 0), then tank, support, damage. A role that takes passes offers one when it has a wait with
// a pass.
func WaitTimes(waits []RoleWait) Message {
	roles := make([]any, len(waits))
	for i, w := range waits {
		pass := passRoles[w.Role] && w.WithPass > 0
		passWait := 0
		if pass {
			passWait = w.WithPass
		}
		roles[i] = roleRecord(w.Role, pass, w.Seconds, passWait)
	}
	return Message{"+0x78": Message{"+0x0": Message{"+0x0": roles}}}
}

// GroupSlot is a listed group's member (20700 member +0xA0): the slot types the member takes (52203) and the
// one they fill (+0x8). Slot types are the group finder's own: 1 any role, 2 tank, 3 support, 4 damage. Until
// a member has one, the client keeps its "choose role(s)" screen open.
func GroupSlot(slotTypes []int) Message {
	types := make([]any, len(slotTypes))
	for i, t := range slotTypes {
		types[i] = t
	}
	return Message{"+0x0": 0, "+0x8": slotTypes[0], "+0x9": 0, "+0x10": types}
}

// RoleChoice is a party member's choice (20700 member +0xC8).
//
// +0x0 is how many priority passes the member has for this queue, +0x8 the chosen roles. The role a pass is
// used for is in +0x38; +0x20 and +0x50 take roles out of +0x8 and +0x38, and a member with a pass role left
// makes "your team has priority search". +0x68 is on once the member is on the role screen (no banner), +0x69
// once they pressed Ready.
func RoleChoice(roles []uint64, accepted, ready bool, passes int, passRole uint64) Message {
	chosen := make([]any, len(roles))
	for i, r := range roles {
		chosen[i] = r
	}
	pass := []any{}
	if passRole != 0 {
		pass = []any{passRole}
	}
	return Message{
		"+0x0": passes, "+0x8": chosen, "+0x20": []any{}, "+0x38": pass, "+0x50": []any{},
		"+0x68": accepted, "+0x69": ready,
	}
}

// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package projectiles

import (
	"slices"

	"openwatch/internal/game/world"
)

// The shooter's reels (match/reels.go: what his client is sent, kept to cut kill cams, the Play of the Game, highlights and the
// whole match's replay from) take his own shots as every other client is sent them, not as his own client is. His client
// predicts a shot: it flies its own copy under a leased id, which the server confirms (confirm), sticks, turns and ends
// (tellStuck, holdCopy, endOwner), and it puts the Biotic Field on its own canister (openField own). A replay world predicts
// nothing, so those records draw nothing there: MEASURED 2026-11-12 (two-player bench, a Soldier's Helix Rocket and Biotic
// Field), the shooter's views held the confirmed rocket and canister with no movement and no shot record on his body, and the
// field parented to that canister, where the other player's held a stand-in rocket named by a shot record in the shooter's ch2
// and the field where the canister landed. So each send loop also goes to the shooter's reel viewer, which takes the other
// clients' form into his reels only, and what only his client can play goes to his client only. The same rule as his body
// (observers.ownReel: his H = 0 frames, built for his reels) and his movement (match.recordMovements).

// Reeler is a player whose reels are kept beside what its client is sent (match.Player).
type Reeler interface {
	// HasClient reports whether the player has a game, and so reels.
	HasClient() bool
	// ReelOwn puts updates into the player's reels only.
	ReelOwn(updates ...*world.EntityUpdate)
	// QueueClient puts updates in the client's next datagram, not in its reels.
	QueueClient(updates ...*world.EntityUpdate)
}

// reelSlots puts a reel viewer's slot apart from every player's (slots are small numbers), so the ids a shot keeps by slot
// (SeenIDs, FieldIDs) name the reel viewer's own.
const reelSlots = 1 << 20

// reelViewer is a shooter's reels as another client: it has every body the shooter's client has and his own, and what it is
// queued goes into his reels only. Its creates arrive at once: no transport carries them.
type reelViewer struct {
	Player
	reels Reeler
}

func (r reelViewer) Slot() int                            { return reelSlots + r.Player.Slot() }
func (r reelViewer) Seen(body uint32) bool                { return body == r.Player.Body() || r.Player.Seen(body) }
func (r reelViewer) Tracks(body uint32) bool              { return body == r.Player.Body() || r.Player.Tracks(body) }
func (r reelViewer) Queue(updates ...*world.EntityUpdate) { r.reels.ReelOwn(updates...) }

// clientOnly is the shooter's own client: what it is queued of his shots stays out of his reels (his reel viewer takes the
// other clients' form there).
type clientOnly struct {
	Player
	reels Reeler
}

func (c clientOnly) Queue(updates ...*world.EntityUpdate) { c.reels.QueueClient(updates...) }

// reeler is the player's Reeler when it has reels.
func reeler(pl Player) (Reeler, bool) {
	r, ok := pl.(Reeler)
	return r, ok && r.HasClient()
}

// viewers are the clients a send of shooter's shot goes to: every player, then shooter's reel viewer when he has reels.
func (p *Projectiles) viewers(shooter Player) []Player {
	players := p.cfg.Arena.Players()
	if r, ok := reeler(shooter); ok {
		players = append(players, reelViewer{shooter, r})
	}
	return players
}

// to is where a send to viewer of shooter's shot goes: the shooter's own client without his reels, anyone else as is.
func to(viewer, shooter Player) Player {
	if r, ok := reeler(viewer); ok && viewer.Slot() == shooter.Slot() {
		if _, twin := viewer.(reelViewer); !twin {
			return clientOnly{viewer, r}
		}
	}
	return viewer
}

// owner is the shooter's own client for a send that only it gets.
func owner(shooter Player) Player { return to(shooter, shooter) }

// has reports whether viewer's client holds body's statescript (Observers.Has); a reel viewer holds its shooter's own body's
// (ownReel) and the bodies his client holds.
func (p *Projectiles) has(viewer Player, body uint32) bool {
	if r, ok := viewer.(reelViewer); ok {
		return body == r.Player.Body() || p.cfg.Observers.Has(r.Player, body)
	}
	return p.cfg.Observers.Has(viewer, body)
}

// arrivesAtOnce reports whether viewer's creates arrive as they are queued (a reel viewer: no transport acks them).
func arrivesAtOnce(viewer Player) bool {
	_, ok := viewer.(reelViewer)
	return ok
}

// CopyOf names the shot a client's entity is a copy of: the shooter's slot, and whether he has reels, for an entity of slot's
// client that stands in for a shot (SeenIDs) or holds its Biotic Field (FieldIDs); slot is a player's (its reel viewer's
// copies are its own). false for any other entity, the shared made entities (BoundIDs) among them. The whole match's recording
// takes a shot's copies from the shooter's own reels alone when he has them (match/replay.go): each client's views hold their
// own copy of every shot, and two copies drew it twice.
func (p *Projectiles) CopyOf(slot int, entity uint32) (shooter int, reels bool, ok bool) {
	for _, shot := range p.shots {
		for _, id := range slices.Concat(shot.SeenIDs, shot.FieldIDs) {
			if id[1] == entity && (int(id[0]) == slot || int(id[0]) == reelSlots+slot) {
				_, has := reeler(shot.Player)
				return shot.Player.Slot(), has, true
			}
		}
	}
	return 0, false, false
}

// ClientIDs are the ids of a shot's list (SeenIDs, BoundIDs, FieldIDs) that players' clients hold, without its shooter's reel
// viewer's.
func ClientIDs(ids [][2]uint32) [][2]uint32 {
	var out [][2]uint32
	for _, id := range ids {
		if id[0] < reelSlots {
			out = append(out, id)
		}
	}
	return out
}

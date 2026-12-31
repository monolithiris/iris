// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package combat

// keepMadeThrough keeps the entities the flight of a projectile passed through on the entity it made, when it ends
// (endEntity): what that entity's own graphs then heal or hurt passed through them as the shot did. Baptiste's Biotic
// Launcher grenade 0x29AD runs 0x1C26 on its end (n3 StateTrackTargets in a radius, n5 StateModifyHealth): its area heal past
// the Amplification Matrix is doubled and credited (0xD9B, Window of Opportunity 0x1902 n70) as the direct impact's is
// (directPackage). HYPOTHESIS: the engine keeps the pass on the made entity's damage source; refuted by a retail area heal
// past the matrix that comes in undoubled.
func (c *Combat) keepMadeThrough(entity uint32, through []uint32) {
	if len(through) == 0 {
		delete(c.madeThrough, entity) // a reused entity id keeps nothing of an older shot's
		return
	}
	if c.madeThrough == nil {
		c.madeThrough = map[uint32][]uint32{}
	}
	c.madeThrough[entity] = through
}

// throughOf is what the shot that made one of the entities passed through (keepMadeThrough), the first that has a list; nil
// for none.
func (c *Combat) throughOf(entities ...uint32) []uint32 {
	for _, e := range entities {
		if through := c.madeThrough[e]; len(through) > 0 {
			return through
		}
	}
	return nil
}

// forgetMadeThrough drops the lists of the made entities that are no longer in the game (ProjectileLives).
func (c *Combat) forgetMadeThrough() {
	l, ok := c.cfg.Projectile.(ProjectileLives)
	if !ok {
		return
	}
	for e := range c.madeThrough {
		if !l.Lives(e) {
			delete(c.madeThrough, e)
		}
	}
}

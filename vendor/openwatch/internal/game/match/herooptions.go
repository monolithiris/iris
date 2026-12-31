// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"openwatch/internal/game/heroptions"
	"openwatch/internal/game/script/driver"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/server"
	"openwatch/internal/jamcodec"
)

// The hero options (Options > Controls > a hero: Lúcio's "Allow backwards wall ride", "Wall jump on release", "Hold for
// Crossfade"): STUHeroSettingBool and STUHeroSettingFloat in the generic settings 054.0126 (package heroptions), each
// named by an identifier (01C). The client sends the options that differ from their defaults, for every hero, as 21604
// when the map is loaded and again whenever one changes: {+0x78 [{+0x0 the hero, +0x8 the option's identifier, +0x10
// its value}], +0x90, +0x91}, the list in the shape the lobby's 22200 saves them (an option set back to its default drops
// out of it). The hero's graphs read an option as the entity variable of its identifier's index: Lúcio's wall-ride entry
// takes NoGate (+0x4D) from #9473 (01C.2501), his jump-off waits on #32856 (01C.8058), his songs' switch on #7766
// (01C.1E56). The client writes none of them itself (#32856 stayed empty in a live run that sent no option), so the
// server sets every option of the body's hero on the body, what the client sent or else the default, and its frames
// carry them to the client. The options every hero has that the client sends to the server come with hero 0
// (heroptions.Common: Allied Health Bars, Show Friendly Outlines) and go on every body of the player the same way.

// heroOptions are the options one player's client sent: hero (heroptions.Common for those every hero has) -> variable -> the
// value as sent.
type heroOptions map[uint64]map[int]uint64

const (
	// heroOptionsBurst / heroOptionsRefill allow join syncs and option toggles while blocking floods.
	heroOptionsBurst  = 32
	heroOptionsRefill = 5.0
	// maxHeroOptions bounds unique stored hero option entries per player (stock client has ~53 across all heroes).
	maxHeroOptions     = 128
	maxHeroOptionsScan = 256
)

// Keep only known options so an unfinished list cannot grow past the table.
func (out heroOptions) add(table *heroptions.Table, value jamcodec.Message) {
	list := jamcodec.ListAt(value, "+0x78")
	if len(list) > maxHeroOptionsScan {
		list = list[:maxHeroOptionsScan]
	}
	count := out.count()
	for _, item := range list {
		entry, ok := item.(jamcodec.Message)
		if !ok {
			continue
		}
		hero := jamcodec.UintAt(entry, "+0x0")
		id := int(uint32(jamcodec.UintAt(entry, "+0x8")))
		if _, ok := table.Heroes[hero][id]; !ok {
			continue
		}

		if out[hero] == nil {
			if count >= maxHeroOptions {
				break
			}
			out[hero] = map[int]uint64{}
		}
		if _, exists := out[hero][id]; !exists {
			if count >= maxHeroOptions {
				break
			}
			count++
		}
		out[hero][id] = jamcodec.UintAt(entry, "+0x10")
	}
}

// HeroOptions takes a full list in groups of up to four (+0x90 first, +0x91 last).
// Apply it only when complete so later groups do not reset earlier options to their defaults.
func (m *Match) HeroOptions(sp server.Player, value jamcodec.Message) {
	p := m.playerOf(sp)
	if p == nil || m.deps.HeroOptions == nil {
		return
	}
	if !p.refused.optionsRate.allow(m.now, heroOptionsBurst, heroOptionsRefill) {
		p.nextOptions = nil // a list with a message missing is not applied
		if n := p.refused.rateLog.Hit("hero options"); n > 0 {
			m.logf("%s's hero options dropped: rate limit exceeded (%d so far)", p.name, n)
		}
		return
	}
	m.recordMessage(p, recordedOptions, value)
	if jamcodec.BoolAt(value, "+0x90") {
		p.nextOptions = heroOptions{}
	}
	if p.nextOptions == nil {
		return
	}
	p.nextOptions.add(m.deps.HeroOptions, value)
	if !jamcodec.BoolAt(value, "+0x91") {
		return
	}
	p.heroOptions, p.nextOptions = p.nextOptions, nil
	if n := m.optionLog.Hit(p.name); n > 0 { // what the client sent is not logged, only how much, so a flood fills no log
		m.logf("%s's hero options: %d sent (21604 %d so far)", p.name, p.heroOptions.count(), n)
	}
	for _, script := range m.ownScripts(p) {
		m.applyHeroOptions(p, script)
	}
}

// applyHeroOptions sets every option of the body's hero as the body's entity variable: the hero the body is (a body pet's:
// D.Va's mech is hers, Echo's copy the copied hero's), else the player's, and the options every hero has. The ones the client
// sent the body also keeps over
// its controls when it spawns (driver.BodyScript.TakeHeroOptions; a body wired before its spawn); the others are then what
// the controls give them (the saved setting, else the default).
func (m *Match) applyHeroOptions(p *Player, script *driver.BodyScript) {
	hero := script.Hero
	if hero == 0 {
		hero = p.hero.GUID
	}
	kept := map[int]expr.Value{}
	for _, owner := range []uint64{hero, heroptions.Common} {
		sent := p.heroOptions[owner]
		for id, v := range m.deps.HeroOptions.Values(owner, sent) {
			script.Comp.Set(id, v)
			if _, ok := sent[id]; ok {
				kept[id] = v
			}
		}
	}
	script.TakeHeroOptions(kept)
}

// ownScripts are the living statescripts of the player's bodies: their own and every body pet their entity masters (D.Va's
// mech, Echo's copy), whose graphs read the player's options and controls on the pet (s121: the mech's Boosters 0x47E n58
// read #12259 on the mech, which the options never reached).
func (m *Match) ownScripts(p *Player) []*driver.BodyScript {
	var out []*driver.BodyScript
	if p.bodyScript != nil && !p.bodyScript.Retired() {
		out = append(out, p.bodyScript)
	}
	if m.made != nil && p.entity != 0 {
		for e := range m.made.Each() {
			if s := e.Script(); s != nil && e.Master == p.entity && !e.Gone() && !s.Retired() {
				out = append(out, s)
			}
		}
	}
	return out
}

// count is the number of options sent, of every hero.
func (o heroOptions) count() int {
	n := 0
	for _, options := range o {
		n += len(options)
	}
	return n
}

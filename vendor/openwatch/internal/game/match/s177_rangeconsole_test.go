// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"testing"

	"openwatch/internal/game/guidname"
	"openwatch/internal/game/messages"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/jamcodec"
)

// Catches: the Practice Range computer's hero gallery never opening (user 2026-11-09: "pressing at the console does not open the
// menu"). The computer's per-target child on the player's body listens for logical button 81 (0x265F n35), which no command
// bit presses: the client sends it as action byte 42, and the server's
// action table stopped at 19, so the press never reached n35 and its Stack n49 never set the player's 0x6370, which the
// client-only gallery (n65, STUConfigVarGetLocalPlayerPossessedView().id(25456)) waits for.
func TestTheComputersButtonActionOpensThePlayersGallery(t *testing.T) {
	t.Parallel()
	s, p, _, _, _, _ := atTheComputer(t)
	comp := p.bodyScript.Comp // the button child (section 12) targets the bodies (#375)
	open := func() bool {
		v := comp.EntityVar(0x6370, false)
		return v != nil && expr.Truthy(v.Value())
	}
	if open() {
		t.Fatal("0x6370 set before any press")
	}
	s.drive(0.1, actor{p, steady(input{action: 42})})
	s.drive(0.3, actor{p, steady(input{})})
	if !open() {
		t.Fatalf("after action 42 (logical 81) at the computer the player's 0x6370 is %v, want true", comp.EntityVar(0x6370, false))
	}
}

// Catches: the console's whole path broken at any step once the press reaches it: H at the computer (action 42), then the
// gallery's pick as the client sends it (0x1213 from the section-126 child, the picked hero and confirm) remakes the training
// partner as that hero.
func TestHAtTheComputerThenAPickMakesThePickedHeroThePartner(t *testing.T) {
	t.Parallel()
	s, p, partner, _, instance, _ := atTheComputer(t)
	m := s.a.m
	out := s.a.boxes[p]
	sentBefore := len(sentMessagesOf(out, messages.PlayerCardID))
	s.drive(0.1, actor{p, steady(input{action: 42})})
	s.drive(0.3, actor{p, steady(input{})})
	ana := heroGUID(t, m.deps, "Ana")
	m.GameMessage(p, jamcodec.Message{"+0x78": jamcodec.Message{"+0x0": uint32(p.entity)}, "+0x80": partnerPickBag(ana),
		"+0xA8": uint64(guidname.MessagePartnerPick), "+0xB0": instance}, s.a.now)
	s.drive(1, actor{p, steady(input{})})
	now := newPartner(m)
	if now == nil || now.hero.GUID != ana || now == partner {
		t.Fatalf("after H and the pick of Ana the partner is %v (want a new Ana)", now)
	}
	foundAna := false
	for _, card := range sentMessagesOf(out, messages.PlayerCardID)[sentBefore:] {
		if card["+0x78"] == true {
			t.Errorf("replacing the training partner sent a chat notice for %v", jamcodec.MessageAt(card, "+0x80")["+0x40"])
		}
		if jamcodec.MessageAt(card, "+0x80")["+0x40"] == now.card["+0x40"] {
			foundAna = true
		}
	}
	if !foundAna {
		t.Error("the client did not receive the new training partner's card")
	}
}

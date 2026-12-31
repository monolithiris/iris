// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"testing"

	"openwatch/internal/game/guidname"
	"openwatch/internal/game/script/decode"
	"openwatch/internal/game/script/expr"
)

const (
	optionAcknowledge uint64 = guidname.SlotAcknowledge // ACKNOWLEDGE (chat "Understood.", 0x1BA2), a callout of the option map (0x686 n57 builds #29862's records)
	calloutGraph             = 0x686                    // the callout's script: its Chat n59 shows #29862.id(2464)
	calloutRecord            = 29862                    // 0x74A6, synced (m_syncVars 6): the option's record, a map keyed by variable ids
	calloutTextKey           = 2464                     // 0x9A0, the record's text
	calloutChatNode          = 59
)

// Catches: an ally's chat line of ACKNOWLEDGE (and the other callouts of the option map) reading "Unspecified" (live 6908e64f,
// 2026-11-04): the Chat action 0x686 n59 (STUStatescriptActionBroadcastChat) runs on the ally's client from its RM item (CODE
// , which evaluates the text +0xa0 on the client's copy of the instance), and its text #29862.id(2464) reads the option's
// record 0x74A6, a map the frames left out for want of a wire form (statescript.ValueSendable), so the text was null. The ally's
// client must hold the record, with the text under 0x9A0, when it runs the Chat.
func TestAnAllysClientHoldsTheCalloutsTextWhenItRunsTheChat(t *testing.T) {
	t.Parallel()
	s := wheelScene(t)
	alpha, bravo := s.order[0], s.order[1]
	view := newRemoteView(t, s.a, bravo, alpha.body, guidname.HeroTracer)
	var record expr.Value
	ran := false
	view.frame = func(tick int, f *decode.Frame) {
		for _, run := range f.Runs {
			id := view.client.Instances[run.Instance]
			if n := view.graphs.Graph(id).ByRID(run.Node); id == calloutGraph && n != nil && n.Pos == calloutChatNode && !ran {
				ran = true
				record = view.client.Vars[[2]int{run.Instance, calloutRecord}]
			}
		}
	}
	s.a.onTick = func() { view.take(s.a.tick) }
	s.drive(1, actor{alpha, steady(input{})}, actor{bravo, steady(input{})})
	press(s, alpha, optionAcknowledge, false, 1.0)
	if !ran {
		t.Fatalf("the ally's client was not told to run the Chat 0x%X n%d (ran %v)", calloutGraph, calloutChatNode, view.ran)
	}
	m, ok := record.(expr.Map)
	if !ok {
		t.Fatalf("the ally's client ran the Chat with the record #%d %v, not a map: its text is null (\"Unspecified\")", calloutRecord, record)
	}
	if text, _ := m.Get(calloutTextKey).(expr.Asset); text.GUID>>48 != 0x0DE0 {
		t.Errorf("the record's text #%d.id(%d) is %v, not a text", calloutRecord, calloutTextKey, m.Get(calloutTextKey))
	}
}

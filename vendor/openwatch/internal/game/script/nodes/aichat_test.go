// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package nodes_test

import (
	"testing"

	"openwatch/internal/game/script/nodes"
	"openwatch/internal/game/script/runtime"
)

// chatWorld keeps the chat lines its graphs say.
type chatWorld struct {
	runtime.BaseWorld
	said []nodes.ChatLine
}

func (w *chatWorld) SayChat(line nodes.ChatLine) { w.said = append(w.said, line) }

// sayChat is the hero AI 0x456 n56's fields (DATA): its owner says the display text 0x0DE000000000412D, formatted for the
// gender of the body it possesses, to everyone.
func sayChat(allies int, text string) string {
	return `, "m_isAction": 1, "m_alliesOnly": ` + boolVar(allies) + `, "m_sender": {"$": "STUConfigVarGetOwner"}, "m_text": ` + text
}

const chatText = `{"$": "STUConfigVarFormatString", "m_formatSpecifier": {"$": "STUConfigVarUXDisplayText", "m_displayText": "0x0DE000000000412D"},
	"m_strings": null, "m_subjectGender": {"$": "STUConfigVarGetEntityGender", "m_entity": {"$": "STUConfigVarGetPrimaryPossessedEntity",
	"m_entity": {"$": "STUConfigVarGetOwner"}}}}`

// The AI's chat line is its sender, its text asset and its allies flag, as the client's Execute evaluates them; one
// with no text is not said (the client posts only a string), and the action goes on to its out plug either way.
func TestAnAIChatLineIsItsSenderAndText(t *testing.T) {
	t.Parallel()
	w := &chatWorld{}
	entryThen(t, w, actionNode(1, "STUStatescriptActionAISayChat", sayChat(0, chatText)), nil)
	if len(w.said) != 1 || w.said[0] != (nodes.ChatLine{Sender: victim, Text: 0x0DE000000000412D}) {
		t.Fatalf("said %+v, want one line of 0x0DE000000000412D from %#x to everyone", w.said, victim)
	}
	w = &chatWorld{}
	entryThen(t, w, actionNode(1, "STUStatescriptActionAISayChat", sayChat(1, chatText)), nil)
	if len(w.said) != 1 || !w.said[0].AlliesOnly {
		t.Fatalf("said %+v, want one line to the allies only", w.said)
	}
	w = &chatWorld{}
	entryThen(t, w, actionNode(1, "STUStatescriptActionAISayChat", sayChat(0, `{"$": "STUConfigVarUXDisplayText", "m_displayText": null}`)), nil)
	if len(w.said) != 0 {
		t.Fatalf("said %+v with no text, want nothing", w.said)
	}
}

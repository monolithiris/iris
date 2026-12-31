// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package nodes

import (
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/graph"
	"openwatch/internal/game/script/runtime"
)

// ChatLine is a line an AI says in the match's chat: the entity it is said as, the text asset and whether only the
// sender's allies are to read it.
type ChatLine struct {
	Sender     uint32
	Text       uint64
	AlliesOnly bool
}

// Chatter is a world that puts an AI's chat lines before the players. A world that is no Chatter says none.
type Chatter interface {
	SayChat(line ChatLine)
}

// aiSayChat is STUStatescriptActionAISayChat (the hero AI 0x456 n56 to n59: one of four texts after the match's end
// message 0x45). CODE: its Execute evaluates m_alliesOnly (+0xA0, truthy), m_sender
// (+0x90, an entity) and m_text (+0x98, a string); when the text is a string and the sender is an entity of the world's
// map, it posts "<sender's name>: <text>" to the local player's chat (formatting the
// name, ": " and the text) on channel 6, or 5 with m_alliesOnly. That is the client's own posting: the runtime type
// has the action type as parent, so an RM item naming the node runs it (
// slot 10) on a client that holds the instance, and the server, which sends no AI controller's script, posts the line by
// message 25804 instead (Chatter): {+0x78 entity, +0x80 text asset}, whose handler looks the entity up the same
// way and posts the asset's text through the same on channel 6. INFERRED: that the line goes by 25804 (the data's
// four nodes are all m_alliesOnly false, channel 6, the message's own) and that an allies-only line goes to the sender's
// team alone (the client only changes the channel). 25804 formats the text with the formatter's default flag (
// flag 1) where the node's m_subjectGender names the speaker's gender: a gendered text reads in its default form.
func aiSayChat(inst *runtime.Instance, node *graph.Node, caller *runtime.State) bool {
	if chat, ok := inst.Comp.World.(Chatter); ok {
		allies := expr.Truthy(inst.EvalFieldOf(node.Class, node.Fields, "m_alliesOnly", nil, false))
		sender := entityField(inst, node.Fields["m_sender"])
		text := assetOf(inst.EvalFieldOf(node.Class, node.Fields, "m_text", nil, false))
		if sender != 0 && text != 0 {
			chat.SayChat(ChatLine{Sender: sender, Text: text, AlliesOnly: allies})
		}
	}
	inst.Follow(node, "m_outPlug", nil)
	return true
}

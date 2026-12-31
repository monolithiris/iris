// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package nodes

import (
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/runtime"
)

// preloadClass is "Show a skin": it asks the client's streaming for the entity definition m_packageEntityDefinition and
// its parts.
// Begin and end first run, which drops those requests (vt+0x418) and ends the sub-graph m_preloadedSubgraph (
// , ExitSubgraph). Its update waits until every request is resident (vt+0x420 each, or none
// made), then once (+0x1EC) follows m_onPreloadCompletePlug and m_preloadedSubgraph. The server holds the
// game data itself, so its requests are resident at once: its first update (the frame after the begin, as every state
// first updates) follows both plugs.
const preloadClass = "STUStatescriptStatePreloadPackages"

type preload struct {
	runtime.Base
	followed bool
}

func registerPreload(r *runtime.Registry) {
	r.State(func(s *runtime.State) runtime.Hooks { return &preload{Base: runtime.Base{State: s}} }, preloadClass)
}

func (p *preload) OnBegin() {
	p.Inst.ExitSubgraph(p.Node, "m_preloadedSubgraph")
	p.followed = false
	p.Ticks()
}

func (p *preload) Tick() {
	if p.followed || !p.Active {
		return
	}
	p.followed = true
	p.Inst.Follow(p.Node, "m_onPreloadCompletePlug", p.State)
	p.Inst.Follow(p.Node, "m_preloadedSubgraph", p.State)
}

func (p *preload) OnEnd(finished bool) {
	p.Inst.ExitSubgraph(p.Node, "m_preloadedSubgraph")
}

// assetUseClass is "Use a setting": begin reads m_concept (+0xE8) and m_skin (+0xF0) by value
// as ids into +0x1C0 / +0x1C8 and, for a non-zero m_concept, asks the client's streaming for it
// and puts the state on its instance's update list. The update waits until
// the asset is resident, then follows m_packageSubgraphPlug and leaves the update list. End
// ends the sub-graph m_packageSubgraphPlug and drops the request. The follow and the exit are gated by the
// instance being predicted (+0x318 bit 19) or vt+0x140; the server runs every instance itself and holds the game data, so its
// request is resident at once: the first update after the begin follows the plug (as preloadClass).
const assetUseClass = "STUStatescriptStatePackage"

type assetUse struct {
	runtime.Base
	waiting bool
}

func registerAssetUse(r *runtime.Registry) {
	r.State(func(s *runtime.State) runtime.Hooks { return &assetUse{Base: runtime.Base{State: s}} }, assetUseClass)
}

func (a *assetUse) OnBegin() {
	a.waiting = assetID(a.EvalField("m_concept", false)) != 0
	if a.waiting {
		a.Ticks()
	}
}

func (a *assetUse) Tick() {
	if !a.waiting || !a.Active {
		return
	}
	a.waiting = false
	a.Inst.Follow(a.Node, "m_packageSubgraphPlug", a.State)
}

func (a *assetUse) OnEnd(finished bool) {
	a.waiting = false
	a.Inst.ExitSubgraph(a.Node, "m_packageSubgraphPlug")
}

// assetID is a value read as an id: an asset's GUID, an integer's bits, 0 for anything else.
func assetID(v expr.Value) uint64 {
	switch x := v.(type) {
	case expr.Asset:
		return uint64(x.GUID)
	case int:
		return uint64(x)
	}
	return 0
}

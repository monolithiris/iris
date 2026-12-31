// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package app

import (
	"bytes"
	"fmt"
	"strings"
	"sync"
	"time"

	"openwatch/internal/casc"
	"openwatch/internal/game/gamedata"
	"openwatch/internal/game/stu"
	"openwatch/internal/game/stu/schema"
)

const (
	// reopenAfter is how long a failure to open the install stands before the next ask tries again.
	reopenAfter = 30 * time.Second
	// stringAsset is the asset type of a localized string.
	stringAsset = 0x07C
)

// install is the player's game as the admin acts read it while the server runs. Opening it indexes its bundles, which is
// slow, so it waits for the first act that needs it and all acts share the one. A reader holds mu.
type install struct {
	game string // the path of Overwatch.exe

	mu       sync.Mutex
	src      *gamedata.Source // set with reg, once the install is open
	reg      *schema.Registry
	failure  error // why the last try did not open it
	failedAt time.Time
	texts    map[uint64]string // the strings read so far, by GUID, "" for one that cannot be read
}

// installReader is the server's one reader of the install.
func (srv *Server) installReader() *install {
	srv.installOnce.Do(func() { srv.install = &install{game: srv.cfg.Game} })
	return srv.install
}

// open opens the install when it is not open yet. The caller holds mu.
func (p *install) open() error {
	if p.src != nil {
		return nil
	}
	if p.failure != nil && time.Since(p.failedAt) < reopenAfter {
		return p.failure
	}
	src, reg, err := openGame(p.game)
	if err != nil {
		p.failure, p.failedAt = err, time.Now()
		return err
	}
	p.src, p.reg, p.failure = src, reg, nil
	return nil
}

func openGame(game string) (*gamedata.Source, *schema.Registry, error) {
	root, err := casc.GameRoot(game)
	if err != nil {
		return nil, nil, fmt.Errorf("no game install: %w", err)
	}
	src, err := gamedata.OpenSource(root)
	if err != nil {
		return nil, nil, err
	}
	reg, err := schema.Builtin()
	if err != nil {
		return nil, nil, err
	}
	return src, reg, nil
}

// ref is the GUID in the instance's asset reference field of that name, 0 when it has none.
func (p *install) ref(inst *stu.Instance, name string) uint64 {
	if inst == nil || inst.Class == nil {
		return 0
	}
	for _, f := range p.reg.Fields(inst.Class) {
		if f.Name != name {
			continue
		}
		if r, ok := inst.Fields[f.Hash].(stu.AssetRef); ok {
			return r.GUID
		}
	}
	return 0
}

// text is a string asset in English, "" for what is none or cannot be read. The caller holds mu and has opened the install.
func (p *install) text(g uint64) string {
	if g == 0 || casc.AssetType(g) != stringAsset {
		return ""
	}
	if text, ok := p.texts[g]; ok {
		return text
	}
	text := ""
	// two bytes of header, the text in UTF-8, a zero
	if raw, err := p.src.Open(g); err == nil && len(raw) > 2 {
		text = strings.TrimSpace(string(bytes.TrimRight(raw[2:], "\x00")))
	}
	if p.texts == nil {
		p.texts = map[uint64]string{}
	}
	p.texts[g] = text
	return text
}

// nameOf is the English name of an item, "" when the install gives none. The caller holds mu and has opened the install.
func (p *install) nameOf(unlock uint64) string {
	raw, err := p.src.Open(unlock)
	if err != nil {
		return ""
	}
	doc, err := stu.Decode(raw, p.reg)
	if err != nil || len(doc.Instances) == 0 {
		return ""
	}
	return p.text(p.ref(doc.Instances[0], "m_name"))
}

// itemNames are the English names of the items, "" for one without a name. It fails only when the install does not open.
func (srv *Server) itemNames(guids []uint64) (map[uint64]string, error) {
	p := srv.installReader()
	p.mu.Lock()
	defer p.mu.Unlock()
	if err := p.open(); err != nil {
		return nil, err
	}
	names := make(map[uint64]string, len(guids))
	for _, g := range guids {
		names[g] = p.nameOf(g)
	}
	return names, nil
}

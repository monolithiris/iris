// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package app

import (
	"fmt"

	"openwatch/internal/casc"
	"openwatch/internal/game/stu"
)

const (
	mapHeaderAsset = 0x09F
	textureAsset   = 0x004
)

// mapPictures finds the texture that pictures a map. The server hands out its GUID alone: a client takes the image from its
// own install with pkg/casc.
type mapPictures struct {
	*install
	found map[uint64]uint64 // map to texture, 0 for a map without one
}

// errInstall is the failure to open the install, which leaves every map without a picture; any other error of texture is about
// the one map.
type errInstall struct{ error }

// texture is the texture of a map's loading screen, else of its small icon, 0 when the install has neither.
func (p *mapPictures) texture(mapGUID uint64) (uint64, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	picture, known := p.found[mapGUID]
	if known {
		return picture, nil
	}
	err := p.open()
	if err != nil {
		return 0, errInstall{err}
	}
	if picture, err = p.read(mapGUID); err != nil {
		return 0, err
	}
	if p.found == nil {
		p.found = make(map[uint64]uint64)
	}
	p.found[mapGUID] = picture
	return picture, nil
}

func (p *mapPictures) read(mapGUID uint64) (uint64, error) {
	// a map's header has the map's own index (DataTool, MapHeader.LoadFromMap)
	header := casc.AssetGUID(mapHeaderAsset, mapGUID&0xFFFFFFFF)
	if !p.src.Has(header) {
		return 0, nil
	}
	raw, err := p.src.Open(header)
	if err != nil {
		return 0, err
	}
	doc, err := stu.Decode(raw, p.reg)
	if err != nil || len(doc.Instances) == 0 {
		return 0, fmt.Errorf("the map header %016X: %v", header, err)
	}
	// the loading screen is 1920 x 1080
	for _, field := range []string{"m_loadingScreen", "m_smallMapIcon"} {
		if tex := p.ref(doc.Instances[0], field); tex != 0 && casc.AssetType(tex) == textureAsset && p.src.Has(tex) {
			return tex, nil
		}
	}
	return 0, nil
}

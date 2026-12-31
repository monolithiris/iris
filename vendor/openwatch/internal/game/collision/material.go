// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package collision

import "openwatch/internal/game/props"

// ObjectMaterial is the rigid-body material of a map object definition's model (props.ModelMaterial), read from the player's game
// install; false when the library reads no models from the install (a data pack's rigs carry no material) or the model has none.
func (l *Library) ObjectMaterial(definition uint64) (props.Material, bool) {
	l.objectMu.Lock()
	defer l.objectMu.Unlock()
	if l.graphs == nil || l.rigs != nil || !l.openInstall() {
		return props.Material{}, false
	}
	model, found := l.graphs.ModelOf(definition)
	if !found || !model.HasKey {
		return props.Material{}, false
	}
	data, err := l.install.Read(model.Key)
	if err != nil {
		return props.Material{}, false
	}
	m, ok, err := props.ModelMaterial(data)
	if err != nil {
		l.log.Warnf("the material of definition %#x: %v", definition, err)
	}
	return m, ok && err == nil
}

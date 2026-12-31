// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package driver

import (
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/runtime"
	"openwatch/internal/game/stu/stuname"
)

// belongsQuestion is STUConfigVarGetHeroResponsible {m_entity}: the body the entity belongs to (unverified reading): a made entity's
// master's, any other entity itself, the asking body when it names none. The body graphs compare it with GetOwner (0251
// n8, 1007 n49, 10E4 n87, 0F76 n211), and the crowd-control script 224E puts its aura 0x26C on it (n93).
const belongsQuestion = stuname.STUConfigVarGetHeroResponsible

func (w *BodyWorld) belongsTo(cfg expr.Config, instance *runtime.Instance) expr.Value {
	entity := w.body
	if cfg["m_entity"] != nil && instance != nil {
		entity = expr.ToEntity(instance.Evaluate(cfg["m_entity"], nil))
	}
	if !expr.ValidEntity(entity) {
		return nil
	}
	if w.Belongs != nil {
		entity = w.Belongs(entity)
	}
	return expr.Entity{ID: entity}
}
